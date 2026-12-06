package opensips

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CinthoDev/ckiiya-sbc/control/internal/config"
	"github.com/CinthoDev/ckiiya-sbc/control/internal/store"
)

func testRenderer(t *testing.T) *Renderer {
	r := NewRenderer(t.TempDir(), DefaultPlumbing())
	r.Resolve = func(h string) ([]string, error) { return []string{"203.0.113.9"}, nil }
	return r
}

func TestBuildTables(t *testing.T) {
	r := testRenderer(t)
	s := config.Defaults()
	s.SipIP = "10.0.0.2"
	s.PublicIP = "41.0.0.2"
	eps := []store.Endpoint{
		{ID: 1, Name: "Carrier", Kind: "carrier", Host: "sip.carrier.example", Port: 5060, Transport: "udp", Network: "pub", Media: "rtp",
			AuthUser: "acct:1", AuthPass: "p@ss", Register: true, Probe: true, Enabled: true, AllowedIPs: []string{"196.0.0.0/24"}},
		{ID: 2, Name: "Asterisk", Kind: "pbx", Host: "10.0.0.20", Port: 5060, Transport: "tcp", Network: "priv", Media: "rtp", MaxCalls: 30, Enabled: true},
		{ID: 3, Name: "Off", Kind: "pbx", Host: "10.0.0.30", Port: 5060, Enabled: false},
	}
	routes := []store.Route{
		{ID: 1, Name: "out", Sources: []int64{2}, Destinations: []store.Destination{{Endpoint: 1}}, Strategy: "failover", Enabled: true},
		{ID: 2, Name: "in", Prefix: "256", Destinations: []store.Destination{{Endpoint: 2, Weight: 3}, {Endpoint: 3}}, Strategy: "balance", Enabled: true},
		{ID: 3, Name: "dead", Sources: []int64{3}, Destinations: []store.Destination{{Endpoint: 1}}, Enabled: true},
	}
	blocks := []store.Block{{CIDR: "45.0.0.0/8"}}
	tb, warn := r.BuildTables(s, eps, routes, blocks)

	if got := tb["address"][0]; !strings.HasPrefix(got, "1:9999:45.0.0.0:8:") {
		t.Errorf("blocklist row = %q", got)
	}
	if got := tb["address"][1]; got != "2:1:196.0.0.0:24:0:any::ep=1;media=rtp;net=pub;limit=0;cps=0" {
		t.Errorf("carrier address row = %q", got)
	}
	if len(tb["address"]) != 3 {
		t.Errorf("want 3 address rows (disabled endpoint skipped), got %d", len(tb["address"]))
	}
	gw := tb["dr_gateways"]
	if len(gw) != 2 {
		t.Fatalf("want 2 gateways, got %d", len(gw))
	}
	// colons inside values must be escaped for db_text; credentials are hex-encoded.
	if !strings.Contains(gw[0], `sip.carrier.example\:5060`) || !strings.Contains(gw[0], "user=616363743a31;pass=70407373") {
		t.Errorf("carrier gateway row = %q", gw[0])
	}
	if !strings.Contains(gw[0], `udp\:10.0.0.2\:5060`) || !strings.Contains(gw[1], `tcp\:10.0.0.2\:5080`) {
		t.Errorf("gateway sockets wrong: %q / %q", gw[0], gw[1])
	}
	if !strings.Contains(gw[1], "10.0.0.20\\:5060;transport=tcp") {
		t.Errorf("pbx gateway row = %q", gw[1])
	}
	rules := tb["dr_rules"]
	if len(rules) != 2 {
		t.Fatalf("want 2 rules, got %d: %v", len(rules), rules)
	}
	if rules[0] != "1:2:::0::ep1:N::route=1:out" {
		t.Errorf("rule 1 = %q", rules[0])
	}
	// No sources means PBXs only: carriers must be picked explicitly.
	if rules[1] != "2:2:256::0::ep2=3:W::route=2:in" {
		t.Errorf("rule 2 = %q", rules[1])
	}
	if len(warn) != 1 || !strings.Contains(warn[0], "dead") {
		t.Errorf("warnings = %v", warn)
	}
	reg := tb["registrant"]
	if len(reg) != 1 || !strings.Contains(reg[0], `sip\:acct\:1@41.0.0.2\:5060`) {
		t.Errorf("registrant = %v", reg)
	}
}

func TestCarrierTransitWarning(t *testing.T) {
	r := testRenderer(t)
	eps := []store.Endpoint{
		{ID: 1, Name: "A", Kind: "carrier", Host: "198.51.100.1", Enabled: true},
		{ID: 2, Name: "B", Kind: "carrier", Host: "198.51.100.2", Enabled: true},
	}
	routes := []store.Route{{ID: 1, Name: "hairpin", Sources: []int64{1}, Destinations: []store.Destination{{Endpoint: 2}}, Enabled: true}}
	_, warn := r.BuildTables(config.Defaults(), eps, routes, nil)
	if len(warn) != 1 || !strings.Contains(warn[0], "transit") {
		t.Errorf("warnings = %v", warn)
	}
}

func TestRenderConfigAndTables(t *testing.T) {
	r := testRenderer(t)
	s := config.Defaults()
	s.SipIP = "10.0.0.2"
	s.PublicIP = "41.0.0.2"
	s.TLS = true
	changed, err := r.RenderConfig(s)
	if err != nil || !changed {
		t.Fatalf("first render: changed=%v err=%v", changed, err)
	}
	cfg, _ := os.ReadFile(r.CfgPath())
	for _, want := range []string{
		"socket=udp:10.0.0.2:5060 as 41.0.0.2:5060",
		"socket=udp:10.0.0.2:5080\n",
		"socket=tls:10.0.0.2:5061 as 41.0.0.2:5061",
		`$var(myhost) = "41.0.0.2"`,
		"check_source_address(9999)",
		`modparam("permissions", "db_url", "text://` + r.DBTextDir() + `")`,
	} {
		if !strings.Contains(string(cfg), want) {
			t.Errorf("config missing %q", want)
		}
	}
	// Scanner reports must only come from unknown sources, or forged packets
	// could get a trunk auto-banned.
	if trusted, scan := strings.Index(string(cfg), "check_source_address(0,"), strings.Index(string(cfg), `update_stat("sbc_rejected_scanner"`); trusted < 0 || scan < trusted {
		t.Error("scanner check must come after the trusted-source check")
	}
	if strings.Contains(string(cfg), "{{") {
		t.Error("unrendered template action left in config")
	}
	rtp, _ := os.ReadFile(filepath.Join(r.RTPEngineDir(), "rtpengine.conf"))
	if !strings.Contains(string(rtp), "interface = priv/10.0.0.2;pub/10.0.0.2!41.0.0.2") {
		t.Errorf("rtpengine interfaces wrong:\n%s", rtp)
	}
	if changed, _ := r.RenderConfig(s); changed {
		t.Error("re-render of identical settings must not report a change (it would restart OpenSIPS)")
	}

	tb, _ := r.BuildTables(s, nil, nil, nil)
	ch, err := r.WriteTables(tb)
	if err != nil || len(ch) != len(tableHeaders) {
		t.Fatalf("write tables: %v %v", ch, err)
	}
	if ch, _ := r.WriteTables(tb); len(ch) != 0 {
		t.Errorf("unchanged tables reported as changed: %v", ch)
	}
}
