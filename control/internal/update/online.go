package update

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Latest is the latest.json published next to each release's files.
type Latest struct {
	Version   string    `json:"version"`
	File      string    `json:"file"`
	SHA256    string    `json:"sha256"`
	Size      int64     `json:"size"`
	Published time.Time `json:"published"`
	Notes     string    `json:"notes,omitempty"`
}

var safeName = regexp.MustCompile(`^[A-Za-z0-9._-]+\.update$`)

var client = &http.Client{Timeout: 30 * time.Minute}

// Check fetches latest.json from base (a URL directory).
func Check(base string) (*Latest, error) {
	c := &http.Client{Timeout: 20 * time.Second}
	resp, err := c.Get(strings.TrimRight(base, "/") + "/latest.json")
	if err != nil {
		return nil, fmt.Errorf("could not reach the update server: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("update server answered %s", resp.Status)
	}
	var l Latest
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(&l); err != nil {
		return nil, fmt.Errorf("bad latest.json: %w", err)
	}
	if !safeName.MatchString(l.File) || len(l.SHA256) != 64 {
		return nil, errors.New("bad latest.json: file name or checksum missing")
	}
	return &l, nil
}

// Download fetches the update file into dir and checks its SHA-256. The
// signature is checked separately (ReadManifest) before anything is
// installed.
func Download(base string, l *Latest, dir string) (string, error) {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return "", err
	}
	resp, err := client.Get(strings.TrimRight(base, "/") + "/" + l.File)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return "", fmt.Errorf("download answered %s", resp.Status)
	}
	dst := filepath.Join(dir, l.File)
	tmp := dst + ".part"
	f, err := os.Create(tmp)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(f, h), io.LimitReader(resp.Body, 4<<30))
	f.Close()
	if err == nil && hex.EncodeToString(h.Sum(nil)) != strings.ToLower(l.SHA256) {
		err = errors.New("downloaded file does not match its checksum")
	}
	if err != nil {
		os.Remove(tmp)
		return "", err
	}
	return dst, os.Rename(tmp, dst)
}

// RequestInstall asks the root-owned updater to install what is in the inbox.
func RequestInstall(p Paths) error {
	return os.WriteFile(p.Request(), []byte(time.Now().UTC().Format(time.RFC3339)+"\n"), 0o640)
}

// NewerVersion compares dotted release versions (1.2.10 > 1.2.9). A
// pre-release or build suffix after '-' or '+' is ignored.
func NewerVersion(a, b string) bool {
	pa, pb := vparts(a), vparts(b)
	for i := 0; i < max(len(pa), len(pb)); i++ {
		var x, y int
		if i < len(pa) {
			x = pa[i]
		}
		if i < len(pb) {
			y = pb[i]
		}
		if x != y {
			return x > y
		}
	}
	return false
}

func vparts(v string) []int {
	v = strings.TrimPrefix(v, "v")
	if i := strings.IndexAny(v, "-+"); i >= 0 {
		v = v[:i]
	}
	var out []int
	for _, p := range strings.Split(v, ".") {
		n, _ := strconv.Atoi(p)
		out = append(out, n)
	}
	return out
}

// Appliance reports whether this is the appliance image (updates are
// handled by bundles) rather than a container deployment.
func Appliance() bool {
	_, err := os.Stat("/usr/lib/ckiiya-sbc/appliance")
	return err == nil
}

// SecurityStatus is written by the nightly security updater.
type SecurityStatus struct {
	LastRun        time.Time `json:"last_run"`
	OK             bool      `json:"ok"`
	Upgraded       []string  `json:"upgraded"`
	RebootRequired bool      `json:"reboot_required"`
	Message        string    `json:"message,omitempty"`
}

func ReadSecurity(p Paths) *SecurityStatus {
	b, err := os.ReadFile(p.Security())
	if err != nil {
		return nil
	}
	var s SecurityStatus
	if json.Unmarshal(b, &s) != nil {
		return nil
	}
	return &s
}
