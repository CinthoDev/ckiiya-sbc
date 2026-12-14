package update

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const aptDir = "/usr/lib/ckiiya-sbc/apt"

// aptSecurityArgs points apt at the security-only sources and pinning that
// ship with the ckiiya-sbc package, leaving the system's own apt config alone.
func aptSecurityArgs() []string {
	return []string{
		"-o", "Dir::Etc::SourceList=/dev/null",
		"-o", "Dir::Etc::SourceParts=" + filepath.Join(aptDir, "sources"),
		"-o", "Dir::Etc::Preferences=" + filepath.Join(aptDir, "preferences"),
		"-o", "Dir::Etc::PreferencesParts=/nonexistent",
		"-o", "Dpkg::Options::=--force-confold", "-o", "Dpkg::Options::=--force-confdef",
	}
}

func installedSet() map[string]string {
	out, _ := exec.Command("dpkg-query", "-W", "-f=${db:Status-Status} ${Package} ${Version}\n").Output()
	m := map[string]string{}
	for _, l := range strings.Split(string(out), "\n") {
		f := strings.Fields(l)
		if len(f) == 3 && f[0] == "installed" {
			m[f[1]] = f[2]
		}
	}
	return m
}

// RunSecurity installs Debian security updates (online), restarts the
// services that still use replaced libraries and records the result for
// the web UI.
func RunSecurity(p Paths) error {
	res := SecurityStatus{LastRun: time.Now().UTC()}
	save := func() {
		b, _ := json.MarshalIndent(res, "", "  ")
		os.WriteFile(p.Security(), b, 0o644)
	}
	before := installedSet()
	run := func(args ...string) ([]byte, error) {
		cmd := exec.Command("apt-get", append(aptSecurityArgs(), args...)...)
		cmd.Env = append(os.Environ(), "DEBIAN_FRONTEND=noninteractive")
		return cmd.CombinedOutput()
	}
	if out, err := run("update"); err != nil {
		res.Message = "Could not reach the Debian security archive: " + tail(out, 3)
		save()
		return err
	}
	if out, err := run("-y", "--with-new-pkgs", "upgrade"); err != nil {
		res.Message = "Installing security updates failed: " + tail(out, 5)
		save()
		return err
	}
	after := installedSet()
	for name, v := range after {
		if before[name] != v {
			res.Upgraded = append(res.Upgraded, name+" "+v)
		}
	}
	sort.Strings(res.Upgraded)
	if stale := StaleServices(AllServices); len(stale) > 0 {
		exec.Command("systemctl", append([]string{"try-restart"}, stale...)...).Run()
	}
	res.RebootRequired = newerKernelInstalled()
	res.OK = true
	if len(res.Upgraded) == 0 {
		res.Message = "No security updates were needed."
	} else {
		res.Message = "Installed security updates."
	}
	save()
	return nil
}

// newerKernelInstalled reports whether a kernel newer than the running one
// is installed.
func newerKernelInstalled() bool {
	out, err := exec.Command("uname", "-r").Output()
	if err != nil {
		return false
	}
	running := strings.TrimSpace(string(out))
	dirs, _ := filepath.Glob("/usr/lib/modules/*")
	for _, d := range dirs {
		v := filepath.Base(d)
		if v != running && exec.Command("dpkg", "--compare-versions", v, "gt", running).Run() == nil {
			return true
		}
	}
	return false
}
