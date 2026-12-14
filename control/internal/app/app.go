// Package app ties the pieces together: it applies settings and tables to
// OpenSIPS and rtpengine, and runs housekeeping such as automatic bans.
package app

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/CinthoDev/ckiiya-sbc/control/internal/collect"
	"github.com/CinthoDev/ckiiya-sbc/control/internal/config"
	"github.com/CinthoDev/ckiiya-sbc/control/internal/opensips"
	"github.com/CinthoDev/ckiiya-sbc/control/internal/store"
)

type App struct {
	Store    *store.Store
	Renderer *opensips.Renderer
	MI       *opensips.MI
	Sampler  *collect.Sampler
	Log      *slog.Logger
	Version  string
	Updates  *Updates

	mu        sync.Mutex
	lastApply ApplyResult
}

type ApplyResult struct {
	TS        int64    `json:"ts"`
	OK        bool     `json:"ok"`
	Restarted bool     `json:"restarted"`
	Reloaded  []string `json:"reloaded"`
	Warnings  []string `json:"warnings"`
	Error     string   `json:"error,omitempty"`
}

func (a *App) Settings() config.Settings {
	m, err := a.Store.GetSettingsRaw()
	if err != nil {
		a.Log.Error("read settings", "err", err)
	}
	return config.FromMap(m)
}

func (a *App) LastApply() ApplyResult {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.lastApply
}

// Apply renders everything and pushes it to OpenSIPS. Table changes are
// reloaded live; script/listener changes make the supervisor restart
// OpenSIPS (it watches opensips.cfg).
func (a *App) Apply() ApplyResult {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.syncUpdateFlags()
	res := ApplyResult{TS: time.Now().Unix()}
	fail := func(err error) ApplyResult {
		res.Error = err.Error()
		a.lastApply = res
		a.Log.Error("apply failed", "err", err)
		return res
	}
	s := a.Settings()
	eps, err := a.Store.ListEndpoints()
	if err != nil {
		return fail(err)
	}
	routes, err := a.Store.ListRoutes()
	if err != nil {
		return fail(err)
	}
	blocks, err := a.Store.ListBlocks()
	if err != nil {
		return fail(err)
	}
	if s.TLS {
		if _, err := os.Stat(s.TLSCert); err != nil {
			res.Warnings = append(res.Warnings, "TLS is on but the certificate file is missing; generating a self-signed one")
			if err := EnsureSelfSigned(s.TLSCert, s.TLSKey); err != nil {
				return fail(fmt.Errorf("tls: %w", err))
			}
		}
	}
	tables, warn := a.Renderer.BuildTables(s, eps, routes, blocks)
	res.Warnings = append(res.Warnings, warn...)
	changed, err := a.Renderer.WriteTables(tables)
	if err != nil {
		return fail(err)
	}
	restarted, err := a.Renderer.RenderConfig(s)
	if err != nil {
		return fail(err)
	}
	res.Restarted = restarted
	if !restarted && len(changed) > 0 {
		if err := a.MI.Reload(changed); err != nil {
			// OpenSIPS may be (re)starting; it reads the files at boot anyway.
			res.Warnings = append(res.Warnings, "live reload failed: "+err.Error())
		} else {
			res.Reloaded = changed
		}
	}
	res.OK = true
	a.lastApply = res
	a.Log.Info("applied", "restarted", restarted, "reloaded", strings.Join(changed, ","), "warnings", len(res.Warnings))
	return res
}

// ConfigStatus reports what the OpenSIPS supervisor wrote after its last
// syntax check of opensips.cfg (see opensips/supervise.sh).
func (a *App) ConfigStatus() map[string]any {
	b, err := os.ReadFile(filepath.Join(a.Renderer.OpenSIPSDir(), "status.json"))
	if err != nil {
		return map[string]any{"state": "unknown"}
	}
	var m map[string]any
	if json.Unmarshal(b, &m) != nil {
		return map[string]any{"state": "unknown"}
	}
	return m
}

// OnSecurityEvent implements collect.EventSink: ban sources that keep misbehaving.
func (a *App) OnSecurityEvent(ev store.SecurityEvent) {
	s := a.Settings()
	if !s.AutoBan || ev.IP == "" {
		return
	}
	// Never ban a configured trunk or PBX: over UDP its address can be forged.
	if a.isEndpointAddr(ev.IP) {
		return
	}
	n, err := a.Store.CountSecurityEvents(ev.IP, time.Now().Unix()-int64(s.AutoBanWindow))
	if err != nil || n < s.AutoBanThreshold {
		return
	}
	b := store.Block{CIDR: ev.IP, Reason: "auto: " + ev.Reason, CreatedAt: time.Now().Unix(), ExpiresAt: time.Now().Unix() + int64(s.AutoBanDuration)}
	created, err := a.Store.AddBlock(&b)
	if err != nil {
		a.Log.Error("autoban", "err", err)
		return
	}
	if created {
		a.Log.Warn("auto-banned source", "ip", ev.IP, "reason", ev.Reason, "events", n)
		a.Apply()
	}
}

// Housekeeping expires bans and prunes old data.
func (a *App) Housekeeping(ctx context.Context) {
	go a.updateLoop(ctx)
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	prune := time.Now()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if n, err := a.Store.ExpireBlocks(time.Now().Unix()); err == nil && n > 0 {
			a.Log.Info("expired bans", "count", n)
			a.Apply()
		}
		if time.Since(prune) > 10*time.Minute {
			prune = time.Now()
			s := a.Settings()
			if err := a.Store.Prune(ctx, time.Now(), s.SampleDays, s.CDRDays, s.TraceHours, 30); err != nil {
				a.Log.Error("prune", "err", err)
			}
		}
	}
}

// isEndpointAddr reports whether ip belongs to an enabled trunk or PBX, by
// its allowed addresses or its host.
func (a *App) isEndpointAddr(ip string) bool {
	p := net.ParseIP(ip)
	if p == nil {
		return false
	}
	eps, err := a.Store.ListEndpoints()
	if err != nil {
		return false
	}
	for _, e := range eps {
		if !e.Enabled {
			continue
		}
		for _, src := range append([]string{e.Host}, e.AllowedIPs...) {
			if _, n, err := net.ParseCIDR(src); err == nil {
				if n.Contains(p) {
					return true
				}
			} else if q := net.ParseIP(src); q != nil && q.Equal(p) {
				return true
			}
		}
	}
	return false
}
