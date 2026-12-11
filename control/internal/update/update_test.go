package update

import (
	"archive/tar"
	"crypto/ed25519"
	"encoding/base64"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// makeDeb builds a tiny .deb with dpkg-deb.
func makeDeb(t *testing.T, dir, name, version string) string {
	t.Helper()
	root := filepath.Join(dir, name+"-"+version)
	os.MkdirAll(filepath.Join(root, "DEBIAN"), 0o755)
	os.MkdirAll(filepath.Join(root, "usr/share", name), 0o755)
	os.WriteFile(filepath.Join(root, "usr/share", name, "v"), []byte(version), 0o644)
	ctl := "Package: " + name + "\nVersion: " + version + "\nArchitecture: all\nMaintainer: test <t@example.com>\nDescription: test\n"
	os.WriteFile(filepath.Join(root, "DEBIAN/control"), []byte(ctl), 0o644)
	out := filepath.Join(dir, name+"_"+version+"_all.deb")
	if b, err := exec.Command("dpkg-deb", "--root-owner-group", "-Zgzip", "-b", root, out).CombinedOutput(); err != nil {
		t.Fatalf("dpkg-deb: %v %s", err, b)
	}
	return out
}

func TestBuildVerifyExtract(t *testing.T) {
	if _, err := exec.LookPath("dpkg-deb"); err != nil {
		t.Skip("dpkg-deb not installed")
	}
	dir := t.TempDir()
	privS, pubS, err := GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	priv, _ := ParsePrivateKey(privS)
	pubB, _ := base64.StdEncoding.DecodeString(pubS)
	keys := []ed25519.PublicKey{pubB}

	debs := []string{makeDeb(t, dir, "ckiiya-sbc", "1.1.0"), makeDeb(t, dir, "libssl3", "3.0.15-1~deb12u1")}
	bundle := filepath.Join(dir, "x.update")
	if err := Build(bundle, Manifest{Version: "1.1.0", Arch: "amd64", Base: "bookworm"}, debs, priv); err != nil {
		t.Fatal(err)
	}
	m, err := Extract(bundle, filepath.Join(dir, "out"), keys)
	if err != nil {
		t.Fatal(err)
	}
	if m.Version != "1.1.0" || len(m.Packages) != 2 {
		t.Fatalf("manifest %+v", m)
	}
	for _, p := range m.Packages {
		if p.Managed != (p.Name == "ckiiya-sbc") {
			t.Errorf("%s managed=%v", p.Name, p.Managed)
		}
	}

	// Another key must be rejected.
	_, otherPub, _ := GenerateKey()
	ob, _ := base64.StdEncoding.DecodeString(otherPub)
	if _, err := ReadManifest(bundle, []ed25519.PublicKey{ob}); err == nil || !strings.Contains(err.Error(), "signature") {
		t.Fatalf("wrong key accepted: %v", err)
	}

	// A modified package must be rejected even though the manifest is intact.
	tampered := filepath.Join(dir, "t.update")
	rewrite(t, bundle, tampered, func(name string, b []byte) []byte {
		if strings.HasSuffix(name, ".deb") && strings.Contains(name, "libssl3") {
			b = append([]byte{}, b...)
			b[len(b)-1] ^= 0xff
		}
		return b
	})
	if _, err := Extract(tampered, filepath.Join(dir, "out2"), keys); err == nil || !strings.Contains(err.Error(), "damaged") {
		t.Fatalf("tampered package accepted: %v", err)
	}

	// A modified manifest must be rejected.
	rewrite(t, bundle, tampered, func(name string, b []byte) []byte {
		if name == "manifest.json" {
			return []byte(strings.Replace(string(b), "1.1.0", "9.9.9", 1))
		}
		return b
	})
	if _, err := ReadManifest(tampered, keys); err == nil {
		t.Fatal("tampered manifest accepted")
	}
}

func rewrite(t *testing.T, src, dst string, fn func(string, []byte) []byte) {
	in, _ := os.Open(src)
	defer in.Close()
	out, _ := os.Create(dst)
	defer out.Close()
	tr, tw := tar.NewReader(in), tar.NewWriter(out)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		b, _ := io.ReadAll(tr)
		b = fn(h.Name, b)
		h.Size = int64(len(b))
		tw.WriteHeader(h)
		tw.Write(b)
	}
	tw.Close()
}

func TestNewerVersion(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{{"1.0.1", "1.0.0", true}, {"1.0.10", "1.0.9", true}, {"1.0.0", "1.0.0", false}, {"1.0", "1.0.1", false}, {"v2.0.0", "1.9.9", true}, {"1.1.0-rc1", "1.0.0", true}}
	for _, c := range cases {
		if got := NewerVersion(c.a, c.b); got != c.want {
			t.Errorf("NewerVersion(%s,%s)=%v", c.a, c.b, got)
		}
	}
}
