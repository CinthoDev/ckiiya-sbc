// ckiiya-sbc is the Ckiiya SBC control service: web UI and API, configuration
// generator for OpenSIPS and rtpengine, and collector for call records,
// SIP traces, security events and statistics.
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/CinthoDev/ckiiya-sbc/control/internal/api"
	"github.com/CinthoDev/ckiiya-sbc/control/internal/app"
	"github.com/CinthoDev/ckiiya-sbc/control/internal/collect"
	"github.com/CinthoDev/ckiiya-sbc/control/internal/opensips"
	"github.com/CinthoDev/ckiiya-sbc/control/internal/store"
	"github.com/CinthoDev/ckiiya-sbc/control/internal/update"
	"github.com/CinthoDev/ckiiya-sbc/control/internal/webui"
)

var version = "dev"

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "update" {
		os.Exit(updateCmd(os.Args[2:]))
	}
	dataDir := flag.String("data", env("SBC_DATA_DIR", "/var/lib/ckiiya-sbc"), "data directory")
	listen := flag.String("listen", env("SBC_LISTEN", ":8080"), "web UI / API listen address")
	adminUser := flag.String("admin-user", env("SBC_ADMIN_USER", ""), "create this admin on first start (optional)")
	adminPass := flag.String("admin-password", env("SBC_ADMIN_PASSWORD", ""), "password for -admin-user")
	tlsCert := flag.String("web-cert", env("SBC_WEB_CERT", ""), "serve the UI over HTTPS with this certificate")
	tlsKey := flag.String("web-key", env("SBC_WEB_KEY", ""), "key for -web-cert")
	showVersion := flag.Bool("version", false, "print version and exit")
	flag.Parse()
	if *showVersion {
		fmt.Println(version)
		return
	}

	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
	if err := os.MkdirAll(*dataDir, 0o750); err != nil {
		log.Error("data dir", "err", err)
		os.Exit(1)
	}
	st, err := store.Open(filepath.Join(*dataDir, "sbc.db"))
	if err != nil {
		log.Error("open database", "err", err)
		os.Exit(1)
	}
	defer st.Close()

	if *adminUser != "" && *adminPass != "" {
		if n, _ := st.CountUsers(); n == 0 {
			if _, err := st.CreateUser(*adminUser, *adminPass, "admin"); err != nil {
				log.Error("create admin", "err", err)
			} else {
				log.Info("created admin user", "user", *adminUser)
			}
		}
	}

	// While no user exists, the web setup screen needs a one-time token that
	// only someone with access to this machine can read.
	setupToken, tokenFile := "", filepath.Join(*dataDir, "setup-token")
	if n, err := st.CountUsers(); err == nil && n == 0 {
		setupToken = env("SBC_SETUP_TOKEN", "")
		if setupToken == "" {
			b := make([]byte, 16)
			if _, err := rand.Read(b); err != nil {
				log.Error("setup token", "err", err)
				os.Exit(1)
			}
			setupToken = hex.EncodeToString(b)
		}
		if err := os.WriteFile(tokenFile, []byte(setupToken+"\n"), 0o600); err != nil {
			log.Warn("write setup token file", "err", err)
		}
		log.Info("no admin yet: open the web UI and enter this setup token", "token", setupToken, "file", tokenFile)
	} else {
		os.Remove(tokenFile)
	}

	pl := opensips.DefaultPlumbing()
	mi := opensips.NewMI(fmt.Sprintf("127.0.0.1:%d", pl.MIPort))
	sampler := &collect.Sampler{MI: mi, RTPEngineURL: fmt.Sprintf("http://127.0.0.1:%d/metrics", pl.RTPEngineHTTP), Store: st, DataDir: *dataDir, Log: log}
	a := &app.App{Store: st, Renderer: opensips.NewRenderer(*dataDir, pl), MI: mi, Sampler: sampler, Log: log, Version: version,
		Updates: &app.Updates{Paths: update.Paths{Dir: filepath.Join(*dataDir, "updates")}, KeyDir: update.KeyDir}}

	// Render everything once at boot so OpenSIPS and rtpengine can start.
	if res := a.Apply(); !res.OK {
		log.Error("initial render failed", "err", res.Error)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	ev := &collect.EventListener{Addr: fmt.Sprintf("127.0.0.1:%d", pl.EventPort), Store: st, Sink: a, Log: log}
	hep := &collect.HEPListener{Addr: fmt.Sprintf("127.0.0.1:%d", pl.HEPPort), Store: st, Log: log}
	go func() {
		if err := ev.Run(ctx); err != nil {
			log.Error("event listener", "err", err)
		}
	}()
	go func() {
		if err := hep.Run(ctx); err != nil {
			log.Error("HEP listener", "err", err)
		}
	}()
	go sampler.Run(ctx)
	go a.Housekeeping(ctx)

	srv := &api.Server{App: a, UI: webui.FS(), Log: log, Secure: *tlsCert != "",
		SetupToken: setupToken, OnSetupDone: func() { os.Remove(tokenFile) }}
	hs := &http.Server{Addr: *listen, Handler: srv.Handler(), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 120 * time.Second}
	go func() {
		<-ctx.Done()
		sh, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		hs.Shutdown(sh)
	}()
	log.Info("ckiiya-sbc started", "version", version, "listen", *listen, "data", *dataDir)
	if *tlsCert != "" {
		err = hs.ListenAndServeTLS(*tlsCert, *tlsKey)
	} else {
		err = hs.ListenAndServe()
	}
	if err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Error("http", "err", err)
		os.Exit(1)
	}
}
