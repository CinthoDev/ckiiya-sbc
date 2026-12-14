package update

import (
	"bytes"
	"crypto/ed25519"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Paths on the appliance. Dir is inside the control service's data
// directory so that the (unprivileged) web UI can drop uploads there; the
// root-owned updater re-verifies everything it finds.
type Paths struct {
	Dir string // /var/lib/ckiiya-sbc/updates
}

func (p Paths) Inbox() string      { return filepath.Join(p.Dir, "inbox") }
func (p Paths) Request() string    { return filepath.Join(p.Dir, "request") }
func (p Paths) Status() string     { return filepath.Join(p.Dir, "status.json") }
func (p Paths) Installed() string  { return filepath.Join(p.Dir, "installed") } // .debs of the managed packages now installed
func (p Paths) Work() string       { return filepath.Join(p.Dir, "work") }
func (p Paths) History() string    { return filepath.Join(p.Dir, "history.jsonl") }
func (p Paths) Security() string   { return filepath.Join(p.Dir, "security.json") }
func (p Paths) SecurityOn() string { return filepath.Join(p.Dir, "security-updates-enabled") }

// Status is what the web UI shows about the last or current update.
type Status struct {
	State          string    `json:"state"` // idle, verifying, installing, checking, rolling_back, done, failed, rolled_back
	Version        string    `json:"version,omitempty"`
	File           string    `json:"file,omitempty"`
	Message        string    `json:"message,omitempty"`
	Started        time.Time `json:"started,omitempty"`
	Finished       time.Time `json:"finished,omitempty"`
	Changed        []string  `json:"changed,omitempty"`
	RebootRequired bool      `json:"reboot_required,omitempty"`
	Log            []string  `json:"log,omitempty"`
}

// Services maps managed packages to the units that run them.
var Services = map[string]string{
	"ckiiya-sbc":       "ckiiya-sbc.service",
	"ckiiya-rtpengine": "ckiiya-sbc-rtpengine.service",
	"ckiiya-ffmpeg":    "ckiiya-sbc-rtpengine.service",
	"opensips":         "ckiiya-sbc-opensips.service",
}

// AllServices are health-checked after every update.
var AllServices = []string{"ckiiya-sbc.service", "ckiiya-sbc-opensips.service", "ckiiya-sbc-rtpengine.service"}

func serviceFor(pkg string) string {
	if s, ok := Services[pkg]; ok {
		return s
	}
	if strings.HasPrefix(pkg, "opensips") {
		return "ckiiya-sbc-opensips.service"
	}
	return ""
}

// Runner applies bundles. Its hooks exist so tests can run without systemd.
type Runner struct {
	Paths Paths
	Keys  []ed25519.PublicKey
	// HealthTimeout bounds the post-update health check.
	HealthTimeout time.Duration
	// ControlURL is the control service's health endpoint.
	ControlURL string
	// SkipServices skips restarts and health checks (containers without systemd).
	SkipServices bool
	// FailHealth forces the health check to fail (tests the rollback).
	FailHealth bool

	status Status
}

func (r *Runner) logf(format string, a ...any) {
	line := time.Now().UTC().Format("15:04:05 ") + fmt.Sprintf(format, a...)
	fmt.Fprintln(os.Stderr, line)
	r.status.Log = append(r.status.Log, line)
	r.save()
}

func (r *Runner) set(state, msg string) {
	r.status.State, r.status.Message = state, msg
	r.save()
}

func (r *Runner) save() {
	b, _ := json.MarshalIndent(r.status, "", "  ")
	tmp := r.Paths.Status() + ".tmp"
	if os.WriteFile(tmp, b, 0o644) == nil {
		os.Rename(tmp, r.Paths.Status())
	}
}

// ReadStatus returns the last saved status (idle if none).
func ReadStatus(p Paths) Status {
	var s Status
	b, err := os.ReadFile(p.Status())
	if err != nil || json.Unmarshal(b, &s) != nil {
		return Status{State: "idle"}
	}
	return s
}

// RunRequest processes the bundle waiting in the inbox (called by the
// root-owned ckiiya-sbc-update.service when the web UI asks for it).
func (r *Runner) RunRequest() error {
	os.Remove(r.Paths.Request())
	files, _ := filepath.Glob(filepath.Join(r.Paths.Inbox(), "*.update"))
	if len(files) == 0 {
		return errors.New("no update file waiting")
	}
	sort.Strings(files)
	f := files[len(files)-1]
	err := r.Apply(f)
	for _, x := range files {
		os.Remove(x)
	}
	return err
}

// installedVersion returns the installed version of pkg, or "".
func installedVersion(pkg string) string {
	out, err := exec.Command("dpkg-query", "-W", "-f=${db:Status-Status} ${Version}", pkg).Output()
	if err != nil {
		return ""
	}
	st, v, _ := strings.Cut(strings.TrimSpace(string(out)), " ")
	if st != "installed" {
		return ""
	}
	return v
}

// newer reports whether version a is greater than b by dpkg's rules.
func newer(a, b string) bool {
	return exec.Command("dpkg", "--compare-versions", a, "gt", b).Run() == nil
}

func aptInstall(debs []string, allowDowngrade bool) ([]byte, error) {
	args := []string{"install", "-y", "--no-install-recommends",
		"-o", "Dpkg::Options::=--force-confold", "-o", "Dpkg::Options::=--force-confdef",
		// Offline: everything needed must be in the bundle.
		"-o", "Dir::Etc::SourceList=/dev/null", "-o", "Dir::Etc::SourceParts=/nonexistent"}
	if allowDowngrade {
		args = append(args, "--allow-downgrades")
	}
	for _, d := range debs {
		abs, _ := filepath.Abs(d)
		args = append(args, abs)
	}
	cmd := exec.Command("apt-get", args...)
	cmd.Env = append(os.Environ(), "DEBIAN_FRONTEND=noninteractive")
	return cmd.CombinedOutput()
}

func tail(b []byte, n int) string {
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

// Apply installs a bundle: verify, install, restart what changed, check
// health, and roll the managed packages back if the check fails.
func (r *Runner) Apply(bundle string) error {
	r.status = Status{State: "verifying", File: filepath.Base(bundle), Started: time.Now().UTC()}
	r.save()
	finish := func(state, msg string) error {
		r.status.Finished = time.Now().UTC()
		r.set(state, msg)
		h, _ := json.Marshal(r.status)
		if f, err := os.OpenFile(r.Paths.History(), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
			f.Write(append(h, '\n'))
			f.Close()
		}
		if state == "done" {
			return nil
		}
		return errors.New(msg)
	}

	os.RemoveAll(r.Paths.Work())
	defer os.RemoveAll(r.Paths.Work())
	m, err := Extract(bundle, r.Paths.Work(), r.Keys)
	if err != nil {
		return finish("failed", err.Error())
	}
	r.status.Version = m.Version
	r.logf("verified update %s (%d packages, signed)", m.Version, len(m.Packages))

	// Plan: managed packages are installed when their version differs from
	// what is installed (newer only); Debian packages only upgrade what is
	// already installed.
	var install []Package
	for _, p := range m.Packages {
		cur := installedVersion(p.Name)
		switch {
		case p.Managed && (cur == "" || newer(p.Version, cur)):
		case !p.Managed && cur != "" && newer(p.Version, cur):
		default:
			continue
		}
		install = append(install, p)
		r.logf("  %s %s -> %s", p.Name, orNone(cur), p.Version)
	}
	if len(install) == 0 {
		return finish("done", "Already up to date: nothing in this update is newer than what is installed.")
	}

	// Rollback set: the .debs of the managed packages we are about to replace.
	var rollback []string
	for _, p := range install {
		if !p.Managed {
			continue
		}
		cur := installedVersion(p.Name)
		if cur == "" {
			continue
		}
		matches, _ := filepath.Glob(filepath.Join(r.Paths.Installed(), p.Name+"_*.deb"))
		found := ""
		for _, mf := range matches {
			if v, err := debField(mf, "Version"); err == nil && v[0] == cur {
				found = mf
			}
		}
		if found == "" {
			r.logf("  note: no saved copy of %s %s, it cannot be rolled back", p.Name, cur)
			continue
		}
		rollback = append(rollback, found)
	}

	r.set("installing", "Installing packages")
	var debs []string
	for _, p := range install {
		debs = append(debs, filepath.Join(r.Paths.Work(), p.File))
	}
	if out, err := aptInstall(debs, false); err != nil {
		r.logf("apt-get failed:\n%s", tail(out, 15))
		// apt resolves before it changes anything, so a failure here
		// usually leaves the system as it was; make sure of it.
		if len(rollback) > 0 {
			aptInstall(rollback, true)
		}
		return finish("failed", "Installing the packages failed; nothing was changed. See the log for details.")
	}
	for _, p := range install {
		r.status.Changed = append(r.status.Changed, p.Name+" "+p.Version)
		if strings.HasPrefix(p.Name, "linux-image") {
			r.status.RebootRequired = true
		}
	}
	r.logf("installed %d packages", len(install))

	units := r.unitsToRestart(install)
	if err := r.restartAndCheck(units); err != nil {
		r.logf("health check failed: %v", err)
		if len(rollback) == 0 {
			return finish("failed", "The update installed but the SBC did not come back healthy, and no previous version was saved to roll back to. Check the services' logs.")
		}
		r.set("rolling_back", "Rolling back")
		if out, err := aptInstall(rollback, true); err != nil {
			r.logf("rollback failed:\n%s", tail(out, 15))
			return finish("failed", "The update failed its health check and the rollback also failed. Check the services' logs.")
		}
		if err := r.restartAndCheck(AllServices); err != nil {
			r.logf("still unhealthy after rollback: %v", err)
		}
		r.logf("rolled back to the previous versions")
		return finish("rolled_back", "The update failed its health check, so the previous version was restored. Debian security fixes in the update stay installed.")
	}

	// Keep the new managed .debs as the rollback set for the next update.
	os.MkdirAll(r.Paths.Installed(), 0o755)
	for _, p := range install {
		if !p.Managed {
			continue
		}
		old, _ := filepath.Glob(filepath.Join(r.Paths.Installed(), p.Name+"_*.deb"))
		for _, o := range old {
			os.Remove(o)
		}
		copyFile(filepath.Join(r.Paths.Work(), p.File), filepath.Join(r.Paths.Installed(), filepath.Base(p.File)))
	}
	msg := "Update " + m.Version + " installed."
	if r.status.RebootRequired {
		msg += " Restart the SBC to start the new Linux kernel."
	}
	return finish("done", msg)
}

func orNone(s string) string {
	if s == "" {
		return "(not installed)"
	}
	return s
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// unitsToRestart returns the services whose packages changed, plus any
// service still running deleted (replaced) library files.
func (r *Runner) unitsToRestart(changed []Package) []string {
	set := map[string]bool{}
	for _, p := range changed {
		if s := serviceFor(p.Name); s != "" {
			set[s] = true
		}
	}
	for _, s := range StaleServices(AllServices) {
		set[s] = true
	}
	var out []string
	for s := range set {
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}

// StaleServices returns the units whose main process maps a file that has
// since been replaced on disk (for example a library a security update
// changed), so they need a restart to use the new one.
func StaleServices(units []string) []string {
	var stale []string
	for _, u := range units {
		out, err := exec.Command("systemctl", "show", "-p", "ControlGroup", "--value", u).Output()
		if err != nil || strings.TrimSpace(string(out)) == "" {
			continue
		}
		procs, err := os.ReadFile(filepath.Join("/sys/fs/cgroup", strings.TrimSpace(string(out)), "cgroup.procs"))
		if err != nil {
			continue
		}
		for _, pid := range strings.Fields(string(procs)) {
			maps, err := os.ReadFile("/proc/" + pid + "/maps")
			if err == nil && bytes.Contains(maps, []byte(".so")) && bytes.Contains(maps, []byte("(deleted)")) {
				stale = append(stale, u)
				break
			}
		}
	}
	return stale
}

func (r *Runner) restartAndCheck(units []string) error {
	if r.SkipServices {
		if r.FailHealth {
			return errors.New("forced failure (test)")
		}
		return nil
	}
	if len(units) > 0 {
		r.set("checking", "Restarting "+strings.Join(units, ", "))
		if out, err := exec.Command("systemctl", append([]string{"restart"}, units...)...).CombinedOutput(); err != nil {
			return fmt.Errorf("restart: %s", tail(out, 5))
		}
	}
	r.set("checking", "Checking that calls can flow")
	if r.FailHealth {
		return errors.New("forced failure (test)")
	}
	timeout := r.HealthTimeout
	if timeout == 0 {
		timeout = 90 * time.Second
	}
	deadline := time.Now().Add(timeout)
	var last error
	for time.Now().Before(deadline) {
		if last = r.healthy(); last == nil {
			r.logf("health check passed")
			return nil
		}
		time.Sleep(3 * time.Second)
	}
	return last
}

// healthy checks the three services the way an operator would: systemd
// says they run, OpenSIPS answers its management interface, rtpengine
// answers a ping, and the web UI answers.
func (r *Runner) healthy() error {
	for _, u := range AllServices {
		if exec.Command("systemctl", "is-active", "--quiet", u).Run() != nil {
			return fmt.Errorf("%s is not running", u)
		}
	}
	if err := udpProbe("127.0.0.1:8899", []byte(`{"jsonrpc":"2.0","method":"version","id":1}`), []byte("Server")); err != nil {
		return fmt.Errorf("OpenSIPS does not answer: %w", err)
	}
	if err := udpProbe("127.0.0.1:2223", []byte("ckiiya d7:command4:pinge"), []byte("pong")); err != nil {
		return fmt.Errorf("rtpengine does not answer: %w", err)
	}
	if r.ControlURL != "" {
		c := &http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}}
		resp, err := c.Get(r.ControlURL)
		if err != nil {
			return fmt.Errorf("web UI does not answer: %w", err)
		}
		resp.Body.Close()
		if resp.StatusCode != 200 {
			return fmt.Errorf("web UI answers %d", resp.StatusCode)
		}
	}
	return nil
}

func udpProbe(addr string, req, want []byte) error {
	c, err := net.DialTimeout("udp", addr, 2*time.Second)
	if err != nil {
		return err
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(2 * time.Second))
	if _, err := c.Write(req); err != nil {
		return err
	}
	buf := make([]byte, 4096)
	n, err := c.Read(buf)
	if err != nil {
		return err
	}
	if !bytes.Contains(buf[:n], want) {
		return fmt.Errorf("unexpected answer %q", buf[:min(n, 80)])
	}
	return nil
}
