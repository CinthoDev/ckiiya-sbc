package api

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/CinthoDev/ckiiya-sbc/control/internal/update"
)

const maxUpload = 2 << 30 // 2 GiB

func (s *Server) updates(w http.ResponseWriter, r *http.Request) {
	u := s.App.Updates
	out := map[string]any{
		"appliance": update.Appliance(),
		"version":   s.App.Version,
		"status":    update.ReadStatus(u.Paths),
		"security":  update.ReadSecurity(u.Paths),
		"online":    s.App.UpdateInfo(),
	}
	_, err := os.Stat(u.Paths.Request())
	out["queued"] = err == nil
	writeJSON(w, 200, out)
}

func (s *Server) needAppliance(w http.ResponseWriter) bool {
	if !update.Appliance() {
		writeErr(w, 409, "This SBC runs in containers: update it by pulling the new images (docker compose pull && docker compose up -d).")
		return false
	}
	return true
}

func (s *Server) checkUpdates(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, s.App.CheckUpdates())
}

func (s *Server) installOnline(w http.ResponseWriter, r *http.Request) {
	if !s.needAppliance(w) {
		return
	}
	if !s.App.UpdateInfo().Available {
		writeErr(w, 409, "no newer release is known; check for updates first")
		return
	}
	s.App.DownloadAndInstall()
	writeJSON(w, 202, map[string]any{"ok": true})
}

// uploadUpdate receives an update file (offline updates). The custom
// header keeps it out of reach of cross-site forms, like the JSON-only rule
// does for the other endpoints.
func (s *Server) uploadUpdate(w http.ResponseWriter, r *http.Request) {
	if !s.needAppliance(w) {
		return
	}
	if r.Header.Get("X-Ckiiya-Upload") != "1" {
		writeErr(w, 400, "missing upload header")
		return
	}
	u := s.App.Updates
	if err := os.MkdirAll(u.Paths.Inbox(), 0o750); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	tmp := filepath.Join(u.Paths.Inbox(), "upload.part")
	f, err := os.Create(tmp)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	_, err = io.Copy(f, http.MaxBytesReader(w, r.Body, maxUpload))
	f.Close()
	if err != nil {
		os.Remove(tmp)
		writeErr(w, 400, "upload failed: "+err.Error())
		return
	}
	keys, err := update.LoadKeys(u.KeyDir)
	if err != nil {
		os.Remove(tmp)
		writeErr(w, 500, err.Error())
		return
	}
	m, err := update.ReadManifest(tmp, keys)
	if err != nil {
		os.Remove(tmp)
		writeErr(w, 400, err.Error())
		return
	}
	dst := filepath.Join(u.Paths.Inbox(), fmt.Sprintf("upload-%d.update", time.Now().Unix()))
	if err := os.Rename(tmp, dst); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if err := update.RequestInstall(u.Paths); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	s.Log.Info("offline update uploaded", "version", m.Version, "by", userFrom(r).Username)
	writeJSON(w, 202, map[string]any{"version": m.Version, "packages": len(m.Packages)})
}
