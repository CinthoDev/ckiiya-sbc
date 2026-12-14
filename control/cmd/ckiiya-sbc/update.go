package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/CinthoDev/ckiiya-sbc/control/internal/update"
)

const updateUsage = `usage: ckiiya-sbc update <command>

  apply FILE      verify and install an update file (as root), e.g. from USB
  run-request     install the file the web UI queued (used by ckiiya-sbc-update.service)
  security        install Debian security updates now (online; run nightly by a timer)
  status          show the last update's result
  verify FILE     check an update file's signature and list what it holds
  keygen          create a signing key pair (keep the private key secret)
  build -o OUT -version V [-notes TEXT] DEB...
                  build a signed update file; the key is read from $CKIIYA_UPDATE_KEY
`

func updateCmd(args []string) int {
	if len(args) == 0 {
		fmt.Fprint(os.Stderr, updateUsage)
		return 2
	}
	fs := flag.NewFlagSet("update "+args[0], flag.ExitOnError)
	data := fs.String("data", env("SBC_DATA_DIR", "/var/lib/ckiiya-sbc"), "data directory")
	keyDir := fs.String("keys", env("CKIIYA_UPDATE_KEYS", update.KeyDir), "directory of trusted public keys")
	listen := fs.String("listen", env("SBC_LISTEN", ":8080"), "web UI address, for the health check")
	skip := fs.Bool("no-services", false, "do not restart or health-check services (containers, tests)")
	fail := fs.Bool("fail-health", false, "pretend the health check failed (tests the rollback)")
	out := fs.String("o", "", "output file (build)")
	ver := fs.String("version", "", "release version (build)")
	notes := fs.String("notes", "", "release notes (build)")
	fs.Parse(args[1:])

	paths := update.Paths{Dir: filepath.Join(*data, "updates")}
	runner := func() (*update.Runner, error) {
		keys, err := update.LoadKeys(*keyDir)
		if err != nil {
			return nil, err
		}
		for _, d := range []string{paths.Dir, paths.Inbox(), paths.Installed()} {
			os.MkdirAll(d, 0o750)
		}
		return &update.Runner{Paths: paths, Keys: keys, SkipServices: *skip, FailHealth: *fail,
			ControlURL: healthURL(*listen), HealthTimeout: 90 * time.Second}, nil
	}
	die := func(err error) int { fmt.Fprintln(os.Stderr, "error:", err); return 1 }

	switch args[0] {
	case "apply":
		if fs.NArg() != 1 {
			return die(fmt.Errorf("apply needs one file"))
		}
		r, err := runner()
		if err != nil {
			return die(err)
		}
		if err := r.Apply(fs.Arg(0)); err != nil {
			return die(err)
		}
		fmt.Println(update.ReadStatus(paths).Message)
	case "run-request":
		r, err := runner()
		if err != nil {
			return die(err)
		}
		if err := r.RunRequest(); err != nil {
			return die(err)
		}
	case "security":
		os.MkdirAll(paths.Dir, 0o750)
		if err := update.RunSecurity(paths); err != nil {
			return die(err)
		}
		fmt.Println(update.ReadSecurity(paths).Message)
	case "status":
		s := update.ReadStatus(paths)
		fmt.Printf("%s %s: %s\n", s.State, s.Version, s.Message)
		for _, l := range s.Log {
			fmt.Println(" ", l)
		}
	case "verify":
		keys, err := update.LoadKeys(*keyDir)
		if err != nil {
			return die(err)
		}
		m, err := update.ReadManifest(fs.Arg(0), keys)
		if err != nil {
			return die(err)
		}
		fmt.Printf("Ckiiya SBC update %s (%s, %s), signature OK\n", m.Version, m.Base, m.Created.Format(time.RFC3339))
		for _, p := range m.Packages {
			kind := "debian"
			if p.Managed {
				kind = "ckiiya"
			}
			fmt.Printf("  %-7s %s %s\n", kind, p.Name, p.Version)
		}
	case "keygen":
		priv, pub, err := update.GenerateKey()
		if err != nil {
			return die(err)
		}
		fmt.Printf("private key (GitHub secret CKIIYA_UPDATE_KEY, keep a backup offline):\n%s\n\npublic key (save as packaging/update-keys/<name>.pub):\n%s\n", priv, pub)
	case "build":
		if *out == "" || *ver == "" || fs.NArg() == 0 {
			return die(fmt.Errorf("build needs -o, -version and .deb files"))
		}
		key, err := update.ParsePrivateKey(os.Getenv("CKIIYA_UPDATE_KEY"))
		if err != nil {
			return die(err)
		}
		m := update.Manifest{Version: *ver, Arch: "amd64", Base: "bookworm", Notes: *notes}
		if err := update.Build(*out, m, fs.Args(), key); err != nil {
			return die(err)
		}
		fmt.Println("wrote", *out)
	default:
		fmt.Fprint(os.Stderr, updateUsage)
		return 2
	}
	return 0
}

func healthURL(listen string) string {
	host, port := "127.0.0.1", "8080"
	if h, p, ok := cutLast(listen, ":"); ok {
		if h != "" && h != "0.0.0.0" && h != "[::]" {
			host = h
		}
		port = p
	}
	scheme := "http"
	if os.Getenv("SBC_WEB_CERT") != "" {
		scheme = "https"
	}
	return fmt.Sprintf("%s://%s:%s/api/health", scheme, host, port)
}

func cutLast(s, sep string) (string, string, bool) {
	for i := len(s) - len(sep); i >= 0; i-- {
		if s[i:i+len(sep)] == sep {
			return s[:i], s[i+len(sep):], true
		}
	}
	return "", "", false
}
