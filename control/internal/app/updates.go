package app

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/CinthoDev/ckiiya-sbc/control/internal/update"
)

// Updates tracks what the update server offers. Installing is done by the
// root-owned updater (ckiiya-sbc-update.service); this side only checks,
// downloads, verifies the signature and asks for the install.
type Updates struct {
	Paths   update.Paths
	KeyDir  string
	mu      sync.Mutex
	latest  *update.Latest
	err     string
	checked time.Time
	busy    bool
}

type UpdateInfo struct {
	Latest    *update.Latest `json:"latest,omitempty"`
	Available bool           `json:"available"`
	Error     string         `json:"error,omitempty"`
	Checked   time.Time      `json:"checked,omitempty"`
	Busy      bool           `json:"busy"`
}

func (a *App) UpdateInfo() UpdateInfo {
	u := a.Updates
	u.mu.Lock()
	defer u.mu.Unlock()
	return UpdateInfo{Latest: u.latest, Available: u.latest != nil && update.NewerVersion(u.latest.Version, a.Version), Error: u.err, Checked: u.checked, Busy: u.busy}
}

// CheckUpdates asks the update server for the latest release.
func (a *App) CheckUpdates() UpdateInfo {
	l, err := update.Check(a.Settings().UpdateURL)
	a.Updates.mu.Lock()
	a.Updates.checked = time.Now().UTC()
	a.Updates.latest, a.Updates.err = l, ""
	if err != nil {
		a.Updates.err = err.Error()
	}
	a.Updates.mu.Unlock()
	return a.UpdateInfo()
}

// DownloadAndInstall fetches the latest release in the background, checks
// its signature and hands it to the updater.
func (a *App) DownloadAndInstall() {
	u := a.Updates
	u.mu.Lock()
	if u.busy || u.latest == nil {
		u.mu.Unlock()
		return
	}
	u.busy = true
	l := u.latest
	u.mu.Unlock()
	go func() {
		defer func() { u.mu.Lock(); u.busy = false; u.mu.Unlock() }()
		err := a.fetchAndRequest(l)
		if err != nil {
			a.Log.Error("update download", "err", err)
			u.mu.Lock()
			u.err = err.Error()
			u.mu.Unlock()
		}
	}()
}

func (a *App) fetchAndRequest(l *update.Latest) error {
	f, err := update.Download(a.Settings().UpdateURL, l, a.Updates.Paths.Inbox())
	if err != nil {
		return err
	}
	if err := a.QueueBundle(f); err != nil {
		os.Remove(f)
		return err
	}
	return nil
}

// QueueBundle checks a bundle's signature and asks for it to be installed.
func (a *App) QueueBundle(path string) error {
	keys, err := update.LoadKeys(a.Updates.KeyDir)
	if err != nil {
		return err
	}
	if _, err := update.ReadManifest(path, keys); err != nil {
		return err
	}
	a.Log.Info("update queued for install", "file", filepath.Base(path))
	return update.RequestInstall(a.Updates.Paths)
}

// syncUpdateFlags tells the nightly security updater whether it may run.
func (a *App) syncUpdateFlags() {
	if a.Updates == nil {
		return
	}
	os.MkdirAll(a.Updates.Paths.Dir, 0o750)
	if a.Settings().SecurityUpdates {
		os.WriteFile(a.Updates.Paths.SecurityOn(), []byte("1\n"), 0o640)
	} else {
		os.Remove(a.Updates.Paths.SecurityOn())
	}
}

// updateLoop checks for new releases once a day and, if the admin chose
// so, installs them.
func (a *App) updateLoop(ctx context.Context) {
	if a.Updates == nil || !update.Appliance() {
		return
	}
	a.syncUpdateFlags()
	timer := time.NewTimer(5 * time.Minute)
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		timer.Reset(24 * time.Hour)
		info := a.CheckUpdates()
		if info.Available && a.Settings().UpdateAutoInstall {
			a.Log.Info("installing update automatically", "version", info.Latest.Version)
			a.DownloadAndInstall()
		}
	}
}
