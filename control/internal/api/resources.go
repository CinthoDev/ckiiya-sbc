package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/CinthoDev/ckiiya-sbc/control/internal/config"
	"github.com/CinthoDev/ckiiya-sbc/control/internal/store"
)

func contextWithUser(ctx context.Context, u store.User) context.Context {
	return context.WithValue(ctx, ctxUser{}, u)
}

// ---- endpoints ----

var (
	hostRe   = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9.-]{0,252})$`)
	prefixRe = regexp.MustCompile(`^[0-9+*#]{0,32}$`)
	nameRe   = regexp.MustCompile(`^[\p{L}\p{N} _.()-]{1,64}$`)
	safeRe   = regexp.MustCompile(`^[^\x00-\x1f"'\\;:]*$`)
)

func validateEndpoint(e *store.Endpoint) string {
	e.Name = strings.TrimSpace(e.Name)
	e.Host = strings.TrimSpace(e.Host)
	if !nameRe.MatchString(e.Name) {
		return "name must be 1-64 letters, digits, spaces or _ . ( ) -"
	}
	if e.Kind != "carrier" && e.Kind != "pbx" {
		return "kind must be carrier or pbx"
	}
	if !hostRe.MatchString(e.Host) && net.ParseIP(e.Host) == nil {
		return "host must be an IP address or hostname"
	}
	if e.Port == 0 {
		e.Port = 5060
	}
	if e.Port < 1 || e.Port > 65535 {
		return "port must be 1-65535"
	}
	if e.Transport == "" {
		e.Transport = "udp"
	}
	if e.Transport != "udp" && e.Transport != "tcp" && e.Transport != "tls" {
		return "transport must be udp, tcp or tls"
	}
	if e.Network == "" {
		e.Network = map[string]string{"carrier": "pub", "pbx": "priv"}[e.Kind]
	}
	if e.Network != "pub" && e.Network != "priv" {
		return "network must be pub or priv"
	}
	if e.Media == "" {
		e.Media = "rtp"
	}
	if e.Media != "rtp" && e.Media != "srtp" {
		return "media must be rtp or srtp"
	}
	clean := []string{}
	for _, ip := range e.AllowedIPs {
		ip = strings.TrimSpace(ip)
		if ip == "" {
			continue
		}
		if net.ParseIP(ip) == nil {
			if _, _, err := net.ParseCIDR(ip); err != nil {
				return fmt.Sprintf("%q is not an IP address or CIDR range", ip)
			}
		}
		clean = append(clean, ip)
	}
	e.AllowedIPs = clean
	if e.MaxCalls < 0 || e.CPS < 0 || e.Strip < 0 || e.Strip > 20 {
		return "limits must not be negative"
	}
	if !prefixRe.MatchString(e.Prefix) {
		return "prefix may only contain digits, +, * and #"
	}
	if !safeRe.MatchString(e.AuthUser) || len(e.AuthUser) > 128 || len(e.AuthPass) > 128 || strings.ContainsAny(e.AuthPass, "\x00\n\r") {
		return "username/password contain characters that are not allowed"
	}
	if e.Register && e.AuthUser == "" {
		return "registration needs a username and password"
	}
	if e.RegisterExpiry == 0 {
		e.RegisterExpiry = 600
	}
	if e.RegisterExpiry < 60 || e.RegisterExpiry > 86400 {
		return "registration interval must be 60-86400 seconds"
	}
	if len(e.Description) > 500 {
		return "description is too long"
	}
	return ""
}

func (s *Server) listEndpoints(w http.ResponseWriter, r *http.Request) {
	eps, err := s.App.Store.ListEndpoints()
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	status := s.gatewayStatus()
	regs := s.registrations()
	type epOut struct {
		store.Endpoint
		HasPassword bool   `json:"has_password"`
		State       string `json:"state"`
		RegState    string `json:"reg_state,omitempty"`
		ActiveCalls int    `json:"active_calls"`
	}
	in, out := s.profileCounts("calls_in"), s.profileCounts("calls_out")
	res := make([]epOut, 0, len(eps))
	for _, e := range eps {
		o := epOut{Endpoint: e, HasPassword: e.AuthPass != ""}
		o.AuthPass = ""
		o.State = status[fmt.Sprintf("ep%d", e.ID)]
		if !e.Enabled {
			o.State = "disabled"
		}
		if e.Register {
			o.RegState = regs[strings.ToLower(fmt.Sprintf("sip:%s@%s", e.AuthUser, e.Host))]
		}
		id := strconv.FormatInt(e.ID, 10)
		o.ActiveCalls = in[id] + out[id]
		res = append(res, o)
	}
	writeJSON(w, 200, res)
}

func (s *Server) saveEndpoint(w http.ResponseWriter, r *http.Request) {
	var e store.Endpoint
	if !decode(w, r, &e) {
		return
	}
	if r.Method == http.MethodPut {
		e.ID = pathID(r)
		old, err := s.App.Store.GetEndpoint(e.ID)
		if err != nil {
			respond(w, nil, err)
			return
		}
		if e.AuthPass == "" && e.AuthUser == old.AuthUser {
			e.AuthPass = old.AuthPass // blank password field means "keep"
		}
	} else {
		e.ID = 0
	}
	if msg := validateEndpoint(&e); msg != "" {
		writeErr(w, 400, msg)
		return
	}
	if err := s.App.Store.SaveEndpoint(&e); err != nil {
		respond(w, nil, err)
		return
	}
	e.AuthPass = ""
	writeJSON(w, 200, map[string]any{"endpoint": e, "apply": s.App.Apply()})
}

func (s *Server) deleteEndpoint(w http.ResponseWriter, r *http.Request) {
	id := pathID(r)
	routes, _ := s.App.Store.ListRoutes()
	for _, rt := range routes {
		used := false
		for _, src := range rt.Sources {
			used = used || src == id
		}
		for _, d := range rt.Destinations {
			used = used || d.Endpoint == id
		}
		if used {
			writeErr(w, 409, fmt.Sprintf("route %q still uses this endpoint; change or delete it first", rt.Name))
			return
		}
	}
	if err := s.App.Store.DeleteEndpoint(id); err != nil {
		respond(w, nil, err)
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "apply": s.App.Apply()})
}

// ---- routes ----

func (s *Server) listRoutes(w http.ResponseWriter, r *http.Request) {
	rs, err := s.App.Store.ListRoutes()
	respond(w, rs, err)
}

func (s *Server) saveRoute(w http.ResponseWriter, r *http.Request) {
	var rt store.Route
	if !decode(w, r, &rt) {
		return
	}
	if r.Method == http.MethodPut {
		rt.ID = pathID(r)
	} else {
		rt.ID = 0
	}
	rt.Name = strings.TrimSpace(rt.Name)
	if !nameRe.MatchString(rt.Name) {
		writeErr(w, 400, "name must be 1-64 letters, digits, spaces or _ . ( ) -")
		return
	}
	if !prefixRe.MatchString(rt.Prefix) {
		writeErr(w, 400, "prefix may only contain digits, +, * and #")
		return
	}
	if rt.Strategy == "" {
		rt.Strategy = "failover"
	}
	if rt.Strategy != "failover" && rt.Strategy != "balance" {
		writeErr(w, 400, "strategy must be failover or balance")
		return
	}
	if len(rt.Destinations) == 0 {
		writeErr(w, 400, "a route needs at least one destination")
		return
	}
	eps, _ := s.App.Store.ListEndpoints()
	known := map[int64]bool{}
	for _, e := range eps {
		known[e.ID] = true
	}
	for _, id := range rt.Sources {
		if !known[id] {
			writeErr(w, 400, fmt.Sprintf("unknown source endpoint %d", id))
			return
		}
	}
	for _, d := range rt.Destinations {
		if !known[d.Endpoint] {
			writeErr(w, 400, fmt.Sprintf("unknown destination endpoint %d", d.Endpoint))
			return
		}
		if d.Weight < 0 || d.Weight > 1000 {
			writeErr(w, 400, "weights must be 0-1000")
			return
		}
	}
	if err := s.App.Store.SaveRoute(&rt); err != nil {
		respond(w, nil, err)
		return
	}
	writeJSON(w, 200, map[string]any{"route": rt, "apply": s.App.Apply()})
}

func (s *Server) deleteRoute(w http.ResponseWriter, r *http.Request) {
	if err := s.App.Store.DeleteRoute(pathID(r)); err != nil {
		respond(w, nil, err)
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "apply": s.App.Apply()})
}

// ---- security ----

func (s *Server) security(w http.ResponseWriter, r *http.Request) {
	blocks, err := s.App.Store.ListBlocks()
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	events, _ := s.App.Store.ListSecurityEvents(200)
	top, _ := s.App.Store.TopOffenders(time.Now().Add(-24*time.Hour).Unix(), 10)
	snap := s.App.Sampler.Latest()
	writeJSON(w, 200, map[string]any{"blocklist": blocks, "events": events, "top_offenders": top, "rejected": snap.Rejected})
}

func (s *Server) addBlock(w http.ResponseWriter, r *http.Request) {
	var in struct {
		CIDR    string `json:"cidr"`
		Reason  string `json:"reason"`
		Minutes int    `json:"minutes"`
	}
	if !decode(w, r, &in) {
		return
	}
	in.CIDR = strings.TrimSpace(in.CIDR)
	if net.ParseIP(in.CIDR) == nil {
		if _, _, err := net.ParseCIDR(in.CIDR); err != nil {
			writeErr(w, 400, "enter an IP address or CIDR range")
			return
		}
	}
	if len(in.Reason) > 200 {
		writeErr(w, 400, "reason is too long")
		return
	}
	b := store.Block{CIDR: in.CIDR, Reason: in.Reason, CreatedAt: time.Now().Unix()}
	if in.Minutes > 0 {
		b.ExpiresAt = time.Now().Add(time.Duration(in.Minutes) * time.Minute).Unix()
	}
	if _, err := s.App.Store.AddBlock(&b); err != nil {
		respond(w, nil, err)
		return
	}
	writeJSON(w, 200, map[string]any{"block": b, "apply": s.App.Apply()})
}

func (s *Server) deleteBlock(w http.ResponseWriter, r *http.Request) {
	if err := s.App.Store.DeleteBlock(pathID(r)); err != nil {
		respond(w, nil, err)
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "apply": s.App.Apply()})
}

// ---- live data from OpenSIPS ----

// gatewayStatus maps gateway id -> "up" | "down" | "probing".
func (s *Server) gatewayStatus() map[string]string {
	out := map[string]string{}
	raw, err := s.App.MI.Call("dr_gw_status", nil)
	if err != nil {
		return out
	}
	var res struct {
		Gateways []map[string]any `json:"Gateways"`
	}
	json.Unmarshal(raw, &res)
	for _, g := range res.Gateways {
		id, _ := g["ID"].(string)
		state, _ := g["State"].(string)
		switch {
		case strings.Contains(state, "Probing"):
			out[id] = "down"
		case strings.Contains(state, "Active"):
			out[id] = "up"
		default:
			out[id] = strings.ToLower(state)
		}
	}
	return out
}

// registrations maps lower-case AOR -> state text.
func (s *Server) registrations() map[string]string {
	out := map[string]string{}
	raw, err := s.App.MI.Call("reg_list", nil)
	if err != nil {
		return out
	}
	var res struct {
		Records []map[string]any `json:"Records"`
	}
	json.Unmarshal(raw, &res)
	for _, rec := range res.Records {
		aor, _ := rec["AOR"].(string)
		state, _ := rec["state"].(string)
		out[strings.ToLower(aor)] = state
	}
	return out
}

func (s *Server) profileCounts(profile string) map[string]int {
	out := map[string]int{}
	raw, err := s.App.MI.Call("profile_get_values", map[string]any{"profile": profile})
	if err != nil {
		return out
	}
	var res []struct {
		Value string `json:"value"`
		Count int    `json:"count"`
	}
	json.Unmarshal(raw, &res)
	for _, v := range res {
		out[v.Value] = v.Count
	}
	return out
}

type activeCall struct {
	CallID   string `json:"callid"`
	From     string `json:"from"`
	To       string `json:"to"`
	State    string `json:"state"`
	Start    int64  `json:"start"`
	SrcEP    string `json:"src_ep"`
	DstEP    string `json:"dst_ep"`
	Duration int64  `json:"duration_s"`
}

var dlgStates = map[float64]string{1: "unconfirmed", 2: "ringing", 3: "connecting", 4: "connected", 5: "ended"}

func (s *Server) activeCalls(w http.ResponseWriter, r *http.Request) {
	raw, err := s.App.MI.Call("dlg_list_ctx", nil)
	if err != nil {
		writeErr(w, 503, "OpenSIPS is not reachable: "+err.Error())
		return
	}
	var res struct {
		Dialogs []map[string]any `json:"Dialogs"`
	}
	json.Unmarshal(raw, &res)
	now := time.Now().Unix()
	calls := []activeCall{}
	for _, d := range res.Dialogs {
		c := activeCall{}
		c.CallID, _ = d["callid"].(string)
		c.From, _ = d["from_uri"].(string)
		c.To, _ = d["to_uri"].(string)
		st, _ := d["state"].(float64)
		c.State = dlgStates[st]
		if st >= 5 {
			continue // ended, waiting to be cleaned up
		}
		if ts, ok := d["timestart"].(float64); ok && ts > 0 {
			c.Start = int64(ts)
			c.Duration = now - c.Start
		}
		ctxm, _ := d["context"].(map[string]any)
		if vals, ok := ctxm["values"].([]any); ok {
			for _, v := range vals {
				m, _ := v.(map[string]any)
				if x, ok := m["src_ep"]; ok {
					c.SrcEP = fmt.Sprint(x)
				}
				if x, ok := m["dst_ep"]; ok {
					c.DstEP = fmt.Sprint(x)
				}
			}
		}
		calls = append(calls, c)
	}
	writeJSON(w, 200, calls)
}

// ---- dashboard and metrics ----

func (s *Server) dashboard(w http.ResponseWriter, r *http.Request) {
	snap := s.App.Sampler.Latest()
	now := time.Now()
	today, _ := s.App.Store.Summary(now.Add(-24 * time.Hour).Unix())
	hour, _ := s.App.Store.Summary(now.Add(-time.Hour).Unix())
	traffic, _ := s.App.Store.TrafficByEndpoint(now.Add(-24 * time.Hour).Unix())
	eps, _ := s.App.Store.ListEndpoints()
	status := s.gatewayStatus()
	type epState struct {
		ID    int64  `json:"id"`
		Name  string `json:"name"`
		Kind  string `json:"kind"`
		State string `json:"state"`
	}
	states := []epState{}
	for _, e := range eps {
		st := status[fmt.Sprintf("ep%d", e.ID)]
		if !e.Enabled {
			st = "disabled"
		}
		states = append(states, epState{e.ID, e.Name, e.Kind, st})
	}
	sec, _ := s.App.Store.TopOffenders(now.Add(-24*time.Hour).Unix(), 5)
	blocks, _ := s.App.Store.ListBlocks()
	writeJSON(w, 200, map[string]any{
		"live": snap, "last_24h": today, "last_hour": hour, "traffic": traffic,
		"endpoints": states, "top_offenders": sec, "blocked": len(blocks),
	})
}

var metricNames = map[string]bool{
	"active_calls": true, "cps": true, "sip_rps": true, "rejected_ps": true, "media_sessions": true, "media_mbps": true,
	"cpu": true, "mem": true, "net_rx_mbps": true, "net_tx_mbps": true,
}

func (s *Server) metrics(w http.ResponseWriter, r *http.Request) {
	rng := r.URL.Query().Get("range")
	dur := map[string]time.Duration{"15m": 15 * time.Minute, "1h": time.Hour, "6h": 6 * time.Hour, "24h": 24 * time.Hour, "7d": 7 * 24 * time.Hour}[rng]
	if dur == 0 {
		dur = time.Hour
	}
	step := int64(dur.Seconds() / 180) // ~180 points per chart
	if step < 10 {
		step = 10
	}
	names := strings.Split(r.URL.Query().Get("names"), ",")
	out := map[string]any{}
	since := time.Now().Add(-dur).Unix()
	for _, n := range names {
		if !metricNames[n] {
			continue
		}
		pts, err := s.App.Store.Series(n, since, step)
		if err != nil {
			writeErr(w, 500, err.Error())
			return
		}
		out[n] = pts
	}
	writeJSON(w, 200, map[string]any{"step": step, "from": since, "series": out})
}

func (s *Server) cdrs(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	atoi := func(k string) int { n, _ := strconv.Atoi(q.Get(k)); return n }
	atoi64 := func(k string) int64 { n, _ := strconv.ParseInt(q.Get(k), 10, 64); return n }
	rows, total, err := s.App.Store.ListCDRs(store.CDRQuery{Q: q.Get("q"), Status: q.Get("status"), From: atoi64("from"), To: atoi64("to"), Limit: atoi("limit"), Offset: atoi("offset")})
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if q.Get("format") == "csv" {
		w.Header().Set("Content-Type", "text/csv")
		w.Header().Set("Content-Disposition", "attachment; filename=calls.csv")
		fmt.Fprintln(w, "start,caller,callee,status,code,reason,duration_s,setup_s,src_ep,dst_ep,src_ip,mos,hangup_by,callid")
		for _, c := range rows {
			mos := ""
			if c.MOS != nil {
				mos = fmt.Sprintf("%.1f", *c.MOS)
			}
			ep := func(p *int64) string {
				if p == nil {
					return ""
				}
				return strconv.FormatInt(*p, 10)
			}
			fmt.Fprintf(w, "%s,%s,%s,%s,%d,%s,%.1f,%d,%s,%s,%s,%s,%s,%s\n", time.Unix(c.StartTS, 0).UTC().Format(time.RFC3339),
				csvCell(c.Caller), csvCell(c.Callee), c.Status, c.Code, csvCell(c.Reason), float64(c.DurationMS)/1000, c.SetupS,
				ep(c.SrcEP), ep(c.DstEP), c.SrcIP, mos, c.HangupBy, csvCell(c.CallID))
		}
		return
	}
	writeJSON(w, 200, map[string]any{"total": total, "rows": rows})
}

// csvCell quotes a value and defuses spreadsheet formula injection.
func csvCell(v string) string {
	if v != "" && strings.ContainsAny(v[:1], "=+-@") {
		v = "'" + v
	}
	return `"` + strings.ReplaceAll(v, `"`, `""`) + `"`
}

func (s *Server) traces(w http.ResponseWriter, r *http.Request) {
	t, err := s.App.Store.ListTraces(r.URL.Query().Get("q"), 200)
	respond(w, t, err)
}

func (s *Server) trace(w http.ResponseWriter, r *http.Request) {
	msgs, err := s.App.Store.GetTrace(r.PathValue("callid"))
	respond(w, msgs, err)
}

func (s *Server) status(w http.ResponseWriter, r *http.Request) {
	snap := s.App.Sampler.Latest()
	st := s.App.Settings()
	var osVersion string
	if raw, err := s.App.MI.Call("version", nil); err == nil {
		var v map[string]string
		json.Unmarshal(raw, &v)
		osVersion = v["Server"]
	}
	writeJSON(w, 200, map[string]any{
		"version": s.App.Version, "opensips_version": osVersion,
		"opensips_up": snap.OpenSIPSUp, "rtpengine_up": snap.RTPEngineUp,
		"config": s.App.ConfigStatus(), "last_apply": s.App.LastApply(),
		"sip_ip": st.EffectiveSipIP(), "public_ip": st.PublicIP,
		"uptime_s": snap.UptimeS, "mem_total_mb": snap.MemTotalMB, "disk": snap.Disk,
	})
}

// ---- backup / restore ----

type backup struct {
	Version   int              `json:"version"`
	Created   int64            `json:"created"`
	Settings  config.Settings  `json:"settings"`
	Endpoints []store.Endpoint `json:"endpoints"`
	Routes    []store.Route    `json:"routes"`
	Blocklist []store.Block    `json:"blocklist"`
}

func (s *Server) backup(w http.ResponseWriter, r *http.Request) {
	eps, err1 := s.App.Store.ListEndpoints()
	rs, err2 := s.App.Store.ListRoutes()
	bl, err3 := s.App.Store.ListBlocks()
	for _, err := range []error{err1, err2, err3} {
		if err != nil {
			writeErr(w, 500, err.Error())
			return
		}
	}
	b := backup{Version: 1, Created: time.Now().Unix(), Settings: s.App.Settings(), Endpoints: eps, Routes: rs, Blocklist: bl}
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=ckiiya-sbc-backup-%s.json", time.Now().Format("20060102-1504")))
	writeJSON(w, 200, b)
}

// restore replaces settings, endpoints, routes and the blocklist with a backup.
func (s *Server) restore(w http.ResponseWriter, r *http.Request) {
	var b backup
	if !decode(w, r, &b) {
		return
	}
	if b.Version != 1 {
		writeErr(w, 400, "unsupported backup version")
		return
	}
	if err := b.Settings.Validate(); err != nil {
		writeErr(w, 400, "settings: "+err.Error())
		return
	}
	for i := range b.Endpoints {
		if msg := validateEndpoint(&b.Endpoints[i]); msg != "" {
			writeErr(w, 400, b.Endpoints[i].Name+": "+msg)
			return
		}
	}
	db := s.App.Store.DB
	tx, err := db.Begin()
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	defer tx.Rollback()
	for _, q := range []string{"DELETE FROM routes", "DELETE FROM endpoints", "DELETE FROM blocklist", "DELETE FROM settings"} {
		if _, err := tx.Exec(q); err != nil {
			writeErr(w, 500, err.Error())
			return
		}
	}
	for k, v := range b.Settings.ToMap() {
		tx.Exec(`INSERT INTO settings(key,value) VALUES(?,?)`, k, v)
	}
	for _, e := range b.Endpoints {
		ips, _ := json.Marshal(e.AllowedIPs)
		if _, err := tx.Exec(`INSERT INTO endpoints(id,name,kind,host,port,transport,network,media,allowed_ips,max_calls,cps,strip,prefix,auth_user,auth_pass,register,register_expiry,probe,enabled,description)
			VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, e.ID, e.Name, e.Kind, e.Host, e.Port, e.Transport, e.Network, e.Media, string(ips),
			e.MaxCalls, e.CPS, e.Strip, e.Prefix, e.AuthUser, e.AuthPass, e.Register, e.RegisterExpiry, e.Probe, e.Enabled, e.Description); err != nil {
			writeErr(w, 400, "endpoint "+e.Name+": "+err.Error())
			return
		}
	}
	for _, rt := range b.Routes {
		src, _ := json.Marshal(rt.Sources)
		dst, _ := json.Marshal(rt.Destinations)
		if _, err := tx.Exec(`INSERT INTO routes(id,name,priority,prefix,sources,destinations,strategy,enabled,description) VALUES(?,?,?,?,?,?,?,?,?)`,
			rt.ID, rt.Name, rt.Priority, rt.Prefix, string(src), string(dst), rt.Strategy, rt.Enabled, rt.Description); err != nil {
			writeErr(w, 400, "route "+rt.Name+": "+err.Error())
			return
		}
	}
	for _, bl := range b.Blocklist {
		tx.Exec(`INSERT INTO blocklist(cidr,reason,created_at,expires_at) VALUES(?,?,?,?)`, bl.CIDR, bl.Reason, bl.CreatedAt, bl.ExpiresAt)
	}
	if err := tx.Commit(); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "apply": s.App.Apply()})
}
