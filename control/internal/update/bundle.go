// Package update builds, verifies and installs Ckiiya SBC update bundles.
//
// A bundle is a plain tar file (the .deb files inside are already
// compressed) holding:
//
//	manifest.json      what the bundle contains, with a SHA-256 per file
//	manifest.json.sig  Ed25519 signature of manifest.json, base64
//	debs/*.deb         the packages
//
// Only manifest.json is signed; every other file is trusted through the hash
// that the signed manifest lists for it.
package update

import (
	"archive/tar"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	FormatVersion = 1
	// KeyDir holds the trusted public keys, one base64 key per *.pub file.
	KeyDir      = "/usr/share/ckiiya-sbc/update-keys"
	maxManifest = 1 << 20
)

// Package is one .deb in a bundle.
type Package struct {
	File    string `json:"file"` // path inside the bundle, debs/<name>
	Name    string `json:"name"`
	Version string `json:"version"`
	Arch    string `json:"arch"`
	SHA256  string `json:"sha256"`
	Size    int64  `json:"size"`
	// Managed packages (Ckiiya, OpenSIPS, rtpengine, FFmpeg) are installed
	// even when absent and are rolled back if the update fails. Other
	// packages are Debian security fixes: they only upgrade what is
	// installed and are never rolled back.
	Managed bool `json:"managed"`
}

// Manifest describes a bundle.
type Manifest struct {
	Format   int       `json:"format"`
	Product  string    `json:"product"`
	Version  string    `json:"version"`
	Arch     string    `json:"arch"`
	Base     string    `json:"base"` // Debian release, e.g. bookworm
	Created  time.Time `json:"created"`
	Notes    string    `json:"notes,omitempty"`
	Packages []Package `json:"packages"`
}

// ManagedPrefixes decides which packages are managed (see Package.Managed).
var ManagedPrefixes = []string{"ckiiya-", "opensips"}

func isManaged(name string) bool {
	for _, p := range ManagedPrefixes {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

// ---- keys ----

// GenerateKey returns a new private key (base64 seed) and its public key.
func GenerateKey() (priv, pub string, err error) {
	p, k, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return "", "", err
	}
	return base64.StdEncoding.EncodeToString(k.Seed()), base64.StdEncoding.EncodeToString(p), nil
}

// ParsePrivateKey reads a base64 seed as printed by GenerateKey.
func ParsePrivateKey(s string) (ed25519.PrivateKey, error) {
	b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(s))
	if err != nil || len(b) != ed25519.SeedSize {
		return nil, errors.New("signing key must be a base64 Ed25519 seed (32 bytes)")
	}
	return ed25519.NewKeyFromSeed(b), nil
}

// LoadKeys reads every *.pub file in dir.
func LoadKeys(dir string) ([]ed25519.PublicKey, error) {
	files, _ := filepath.Glob(filepath.Join(dir, "*.pub"))
	var keys []ed25519.PublicKey
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			return nil, err
		}
		b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(raw)))
		if err != nil || len(b) != ed25519.PublicKeySize {
			return nil, fmt.Errorf("%s: not a base64 Ed25519 public key", f)
		}
		keys = append(keys, ed25519.PublicKey(b))
	}
	if len(keys) == 0 {
		return nil, fmt.Errorf("no update keys in %s", dir)
	}
	return keys, nil
}

// ---- building ----

// debField reads control fields from a .deb with dpkg-deb.
func debField(path string, fields ...string) ([]string, error) {
	out, err := exec.Command("dpkg-deb", append([]string{"-f", path}, fields...)...).Output()
	if err != nil {
		return nil, fmt.Errorf("dpkg-deb -f %s: %w", path, err)
	}
	vals := map[string]string{}
	for _, line := range strings.Split(string(out), "\n") {
		if k, v, ok := strings.Cut(line, ":"); ok {
			vals[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	res := make([]string, len(fields))
	for i, f := range fields {
		if len(fields) == 1 {
			res[i] = strings.TrimSpace(string(out))
			continue
		}
		res[i] = vals[f]
	}
	return res, nil
}

func fileSHA256(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	return hex.EncodeToString(h.Sum(nil)), n, err
}

// Build writes a signed bundle to out.
func Build(out string, m Manifest, debs []string, key ed25519.PrivateKey) error {
	m.Format = FormatVersion
	if m.Product == "" {
		m.Product = "ckiiya-sbc"
	}
	if m.Created.IsZero() {
		m.Created = time.Now().UTC()
	}
	sort.Strings(debs)
	seen := map[string]bool{}
	for _, d := range debs {
		f, err := debField(d, "Package", "Version", "Architecture")
		if err != nil {
			return err
		}
		if seen[f[0]] {
			return fmt.Errorf("package %s appears twice", f[0])
		}
		seen[f[0]] = true
		sum, size, err := fileSHA256(d)
		if err != nil {
			return err
		}
		m.Packages = append(m.Packages, Package{
			File: "debs/" + filepath.Base(d), Name: f[0], Version: f[1], Arch: f[2],
			SHA256: sum, Size: size, Managed: isManaged(f[0]),
		})
	}
	mj, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	sig := base64.StdEncoding.EncodeToString(ed25519.Sign(key, mj))

	tmp := out + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	defer os.Remove(tmp)
	tw := tar.NewWriter(f)
	add := func(name string, data []byte) error {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(data)), ModTime: m.Created, Typeflag: tar.TypeReg}); err != nil {
			return err
		}
		_, err := tw.Write(data)
		return err
	}
	if err := add("manifest.json", mj); err != nil {
		return err
	}
	if err := add("manifest.json.sig", []byte(sig+"\n")); err != nil {
		return err
	}
	for i, d := range debs {
		src, err := os.Open(d)
		if err != nil {
			return err
		}
		err = tw.WriteHeader(&tar.Header{Name: m.Packages[i].File, Mode: 0o644, Size: m.Packages[i].Size, ModTime: m.Created, Typeflag: tar.TypeReg})
		if err == nil {
			_, err = io.Copy(tw, src)
		}
		src.Close()
		if err != nil {
			return err
		}
	}
	if err := tw.Close(); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, out)
}

// ---- reading ----

// ReadManifest verifies the signature of a bundle's manifest without
// extracting the packages. It is cheap enough to run on upload.
func ReadManifest(path string, keys []ed25519.PublicKey) (*Manifest, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	tr := tar.NewReader(f)
	var mj, sig []byte
	for mj == nil || sig == nil {
		h, err := tr.Next()
		if err != nil {
			return nil, errors.New("not a Ckiiya SBC update file (manifest missing)")
		}
		switch h.Name {
		case "manifest.json":
			mj, err = io.ReadAll(io.LimitReader(tr, maxManifest))
		case "manifest.json.sig":
			sig, err = io.ReadAll(io.LimitReader(tr, 1024))
		default:
			return nil, errors.New("not a Ckiiya SBC update file (manifest must come first)")
		}
		if err != nil {
			return nil, err
		}
	}
	return verifyManifest(mj, sig, keys)
}

func verifyManifest(mj, sig []byte, keys []ed25519.PublicKey) (*Manifest, error) {
	s, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(sig)))
	if err != nil {
		return nil, errors.New("bad signature encoding")
	}
	ok := false
	for _, k := range keys {
		if ed25519.Verify(k, mj, s) {
			ok = true
			break
		}
	}
	if !ok {
		return nil, errors.New("signature check failed: this file was not signed by a trusted Ckiiya SBC key")
	}
	var m Manifest
	if err := json.Unmarshal(mj, &m); err != nil {
		return nil, fmt.Errorf("manifest: %w", err)
	}
	if m.Format != FormatVersion || m.Product != "ckiiya-sbc" {
		return nil, fmt.Errorf("unsupported update format %d for %q", m.Format, m.Product)
	}
	for _, p := range m.Packages {
		if p.File != "debs/"+filepath.Base(p.File) || !strings.HasSuffix(p.File, ".deb") {
			return nil, fmt.Errorf("bad file name in manifest: %q", p.File)
		}
	}
	return &m, nil
}

// Extract verifies a bundle and writes its packages to dir. It returns the
// manifest only if the signature and every file hash match.
func Extract(path, dir string, keys []ed25519.PublicKey) (*Manifest, error) {
	m, err := ReadManifest(path, keys)
	if err != nil {
		return nil, err
	}
	want := map[string]Package{}
	for _, p := range m.Packages {
		want[p.File] = p
	}
	if err := os.MkdirAll(filepath.Join(dir, "debs"), 0o755); err != nil {
		return nil, err
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	tr := tar.NewReader(f)
	got := map[string]bool{}
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		if h.Name == "manifest.json" || h.Name == "manifest.json.sig" {
			continue
		}
		p, ok := want[h.Name]
		if !ok || got[h.Name] || h.Typeflag != tar.TypeReg {
			return nil, fmt.Errorf("unexpected file in bundle: %q", h.Name)
		}
		dst := filepath.Join(dir, h.Name)
		out, err := os.Create(dst)
		if err != nil {
			return nil, err
		}
		hs := sha256.New()
		n, err := io.Copy(io.MultiWriter(out, hs), io.LimitReader(tr, p.Size+1))
		out.Close()
		if err != nil {
			return nil, err
		}
		if n != p.Size || hex.EncodeToString(hs.Sum(nil)) != p.SHA256 {
			return nil, fmt.Errorf("%s is damaged (hash mismatch)", h.Name)
		}
		got[h.Name] = true
	}
	if len(got) != len(want) {
		return nil, errors.New("bundle is incomplete")
	}
	return m, nil
}
