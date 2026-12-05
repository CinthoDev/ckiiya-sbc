// Package store keeps all ckiiya-sbc state in a single SQLite file: settings,
// trunks, routes, users, call records, security events, SIP traces and
// metric samples.
package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

type Store struct {
	DB *sql.DB
}

var ErrNotFound = errors.New("not found")

func Open(path string) (*Store, error) {
	dsn := fmt.Sprintf("file:%s?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_pragma=synchronous(NORMAL)", path)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1) // SQLite writes are serialized anyway; avoids SQLITE_BUSY.
	s := &Store{DB: db}
	if err := s.migrate(); err != nil {
		return nil, fmt.Errorf("migrate: %w", err)
	}
	return s, nil
}

func (s *Store) Close() error { return s.DB.Close() }

var migrations = []string{
	`CREATE TABLE settings (key TEXT PRIMARY KEY, value TEXT NOT NULL);
	CREATE TABLE users (
		id INTEGER PRIMARY KEY, username TEXT UNIQUE NOT NULL, password_hash TEXT NOT NULL,
		role TEXT NOT NULL DEFAULT 'admin', created_at INTEGER NOT NULL);
	CREATE TABLE sessions (token TEXT PRIMARY KEY, user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		expires_at INTEGER NOT NULL);
	CREATE TABLE endpoints (
		id INTEGER PRIMARY KEY, name TEXT UNIQUE NOT NULL, kind TEXT NOT NULL, host TEXT NOT NULL,
		port INTEGER NOT NULL DEFAULT 5060, transport TEXT NOT NULL DEFAULT 'udp', network TEXT NOT NULL DEFAULT 'pub',
		media TEXT NOT NULL DEFAULT 'rtp', allowed_ips TEXT NOT NULL DEFAULT '[]', max_calls INTEGER NOT NULL DEFAULT 0,
		cps INTEGER NOT NULL DEFAULT 0, strip INTEGER NOT NULL DEFAULT 0, prefix TEXT NOT NULL DEFAULT '',
		auth_user TEXT NOT NULL DEFAULT '', auth_pass TEXT NOT NULL DEFAULT '', register INTEGER NOT NULL DEFAULT 0,
		register_expiry INTEGER NOT NULL DEFAULT 600, probe INTEGER NOT NULL DEFAULT 1, enabled INTEGER NOT NULL DEFAULT 1,
		description TEXT NOT NULL DEFAULT '');
	CREATE TABLE routes (
		id INTEGER PRIMARY KEY, name TEXT NOT NULL, priority INTEGER NOT NULL DEFAULT 0, prefix TEXT NOT NULL DEFAULT '',
		sources TEXT NOT NULL DEFAULT '[]', destinations TEXT NOT NULL DEFAULT '[]', strategy TEXT NOT NULL DEFAULT 'failover',
		enabled INTEGER NOT NULL DEFAULT 1, description TEXT NOT NULL DEFAULT '');
	CREATE TABLE blocklist (
		id INTEGER PRIMARY KEY, cidr TEXT UNIQUE NOT NULL, reason TEXT NOT NULL DEFAULT '',
		created_at INTEGER NOT NULL, expires_at INTEGER NOT NULL DEFAULT 0);
	CREATE TABLE security_events (
		id INTEGER PRIMARY KEY, ts INTEGER NOT NULL, ip TEXT NOT NULL, reason TEXT NOT NULL,
		method TEXT NOT NULL DEFAULT '', ua TEXT NOT NULL DEFAULT '', ruri TEXT NOT NULL DEFAULT '');
	CREATE INDEX security_events_ts ON security_events(ts);
	CREATE INDEX security_events_ip ON security_events(ip, ts);
	CREATE TABLE cdrs (
		id INTEGER PRIMARY KEY, callid TEXT NOT NULL, start_ts INTEGER NOT NULL, setup_s INTEGER NOT NULL DEFAULT 0,
		duration_ms INTEGER NOT NULL DEFAULT 0, code INTEGER NOT NULL, reason TEXT NOT NULL DEFAULT '',
		status TEXT NOT NULL, src_ep INTEGER, dst_ep INTEGER, caller TEXT NOT NULL DEFAULT '',
		callee TEXT NOT NULL DEFAULT '', src_ip TEXT NOT NULL DEFAULT '', dst_uri TEXT NOT NULL DEFAULT '',
		mos REAL, hangup_by TEXT NOT NULL DEFAULT '');
	CREATE INDEX cdrs_start ON cdrs(start_ts);
	CREATE INDEX cdrs_callid ON cdrs(callid);
	CREATE TABLE sip_messages (
		id INTEGER PRIMARY KEY, ts_us INTEGER NOT NULL, callid TEXT NOT NULL, src TEXT NOT NULL, dst TEXT NOT NULL,
		proto TEXT NOT NULL, first_line TEXT NOT NULL, method TEXT NOT NULL DEFAULT '', status INTEGER NOT NULL DEFAULT 0,
		from_user TEXT NOT NULL DEFAULT '', to_user TEXT NOT NULL DEFAULT '', raw TEXT NOT NULL);
	CREATE INDEX sip_messages_callid ON sip_messages(callid, ts_us);
	CREATE INDEX sip_messages_ts ON sip_messages(ts_us);
	CREATE TABLE samples (
		ts INTEGER NOT NULL, name TEXT NOT NULL, value REAL NOT NULL, PRIMARY KEY (name, ts)) WITHOUT ROWID;
	CREATE INDEX samples_ts ON samples(ts);`,
}

func (s *Store) migrate() error {
	if _, err := s.DB.Exec(`CREATE TABLE IF NOT EXISTS schema_version (v INTEGER NOT NULL)`); err != nil {
		return err
	}
	var v int
	if err := s.DB.QueryRow(`SELECT COALESCE(MAX(v),0) FROM schema_version`).Scan(&v); err != nil {
		return err
	}
	for i := v; i < len(migrations); i++ {
		tx, err := s.DB.Begin()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(migrations[i]); err != nil {
			tx.Rollback()
			return fmt.Errorf("migration %d: %w", i+1, err)
		}
		if _, err := tx.Exec(`INSERT INTO schema_version(v) VALUES (?)`, i+1); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

// ---- settings ----

func (s *Store) GetSettingsRaw() (map[string]string, error) {
	rows, err := s.DB.Query(`SELECT key, value FROM settings`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	m := map[string]string{}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		m[k] = v
	}
	return m, rows.Err()
}

func (s *Store) PutSettingsRaw(m map[string]string) error {
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	for k, v := range m {
		if _, err := tx.Exec(`INSERT INTO settings(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, k, v); err != nil {
			tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}

// ---- endpoints (trunks and PBXs) ----

type Endpoint struct {
	ID             int64    `json:"id"`
	Name           string   `json:"name"`
	Kind           string   `json:"kind"` // carrier | pbx
	Host           string   `json:"host"`
	Port           int      `json:"port"`
	Transport      string   `json:"transport"` // udp | tcp | tls
	Network        string   `json:"network"`   // pub | priv
	Media          string   `json:"media"`     // rtp | srtp
	AllowedIPs     []string `json:"allowed_ips"`
	MaxCalls       int      `json:"max_calls"`
	CPS            int      `json:"cps"`
	Strip          int      `json:"strip"`
	Prefix         string   `json:"prefix"`
	AuthUser       string   `json:"auth_user"`
	AuthPass       string   `json:"auth_pass,omitempty"`
	Register       bool     `json:"register"`
	RegisterExpiry int      `json:"register_expiry"`
	Probe          bool     `json:"probe"`
	Enabled        bool     `json:"enabled"`
	Description    string   `json:"description"`
}

const endpointCols = `id,name,kind,host,port,transport,network,media,allowed_ips,max_calls,cps,strip,prefix,auth_user,auth_pass,register,register_expiry,probe,enabled,description`

func scanEndpoint(sc interface{ Scan(...any) error }) (Endpoint, error) {
	var e Endpoint
	var ips string
	err := sc.Scan(&e.ID, &e.Name, &e.Kind, &e.Host, &e.Port, &e.Transport, &e.Network, &e.Media, &ips, &e.MaxCalls, &e.CPS,
		&e.Strip, &e.Prefix, &e.AuthUser, &e.AuthPass, &e.Register, &e.RegisterExpiry, &e.Probe, &e.Enabled, &e.Description)
	if err != nil {
		return e, err
	}
	_ = json.Unmarshal([]byte(ips), &e.AllowedIPs)
	if e.AllowedIPs == nil {
		e.AllowedIPs = []string{}
	}
	return e, nil
}

func (s *Store) ListEndpoints() ([]Endpoint, error) {
	rows, err := s.DB.Query(`SELECT ` + endpointCols + ` FROM endpoints ORDER BY kind, name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Endpoint{}
	for rows.Next() {
		e, err := scanEndpoint(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (s *Store) GetEndpoint(id int64) (Endpoint, error) {
	e, err := scanEndpoint(s.DB.QueryRow(`SELECT `+endpointCols+` FROM endpoints WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return e, ErrNotFound
	}
	return e, err
}

func (s *Store) SaveEndpoint(e *Endpoint) error {
	ips, _ := json.Marshal(e.AllowedIPs)
	if e.ID == 0 {
		res, err := s.DB.Exec(`INSERT INTO endpoints(name,kind,host,port,transport,network,media,allowed_ips,max_calls,cps,strip,prefix,auth_user,auth_pass,register,register_expiry,probe,enabled,description)
			VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			e.Name, e.Kind, e.Host, e.Port, e.Transport, e.Network, e.Media, string(ips), e.MaxCalls, e.CPS, e.Strip, e.Prefix,
			e.AuthUser, e.AuthPass, e.Register, e.RegisterExpiry, e.Probe, e.Enabled, e.Description)
		if err != nil {
			return err
		}
		e.ID, _ = res.LastInsertId()
		return nil
	}
	res, err := s.DB.Exec(`UPDATE endpoints SET name=?,kind=?,host=?,port=?,transport=?,network=?,media=?,allowed_ips=?,max_calls=?,cps=?,strip=?,prefix=?,
		auth_user=?,auth_pass=?,register=?,register_expiry=?,probe=?,enabled=?,description=? WHERE id=?`,
		e.Name, e.Kind, e.Host, e.Port, e.Transport, e.Network, e.Media, string(ips), e.MaxCalls, e.CPS, e.Strip, e.Prefix,
		e.AuthUser, e.AuthPass, e.Register, e.RegisterExpiry, e.Probe, e.Enabled, e.Description, e.ID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) DeleteEndpoint(id int64) error {
	_, err := s.DB.Exec(`DELETE FROM endpoints WHERE id=?`, id)
	return err
}

// ---- routes ----

type Destination struct {
	Endpoint int64 `json:"endpoint"`
	Weight   int   `json:"weight"`
}

type Route struct {
	ID           int64         `json:"id"`
	Name         string        `json:"name"`
	Priority     int           `json:"priority"`
	Prefix       string        `json:"prefix"`
	Sources      []int64       `json:"sources"` // empty = any endpoint
	Destinations []Destination `json:"destinations"`
	Strategy     string        `json:"strategy"` // failover | balance
	Enabled      bool          `json:"enabled"`
	Description  string        `json:"description"`
}

func scanRoute(sc interface{ Scan(...any) error }) (Route, error) {
	var r Route
	var src, dst string
	if err := sc.Scan(&r.ID, &r.Name, &r.Priority, &r.Prefix, &src, &dst, &r.Strategy, &r.Enabled, &r.Description); err != nil {
		return r, err
	}
	_ = json.Unmarshal([]byte(src), &r.Sources)
	_ = json.Unmarshal([]byte(dst), &r.Destinations)
	if r.Sources == nil {
		r.Sources = []int64{}
	}
	if r.Destinations == nil {
		r.Destinations = []Destination{}
	}
	return r, nil
}

func (s *Store) ListRoutes() ([]Route, error) {
	rows, err := s.DB.Query(`SELECT id,name,priority,prefix,sources,destinations,strategy,enabled,description FROM routes ORDER BY priority DESC, length(prefix) DESC, name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Route{}
	for rows.Next() {
		r, err := scanRoute(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) SaveRoute(r *Route) error {
	src, _ := json.Marshal(r.Sources)
	dst, _ := json.Marshal(r.Destinations)
	if r.ID == 0 {
		res, err := s.DB.Exec(`INSERT INTO routes(name,priority,prefix,sources,destinations,strategy,enabled,description) VALUES(?,?,?,?,?,?,?,?)`,
			r.Name, r.Priority, r.Prefix, string(src), string(dst), r.Strategy, r.Enabled, r.Description)
		if err != nil {
			return err
		}
		r.ID, _ = res.LastInsertId()
		return nil
	}
	res, err := s.DB.Exec(`UPDATE routes SET name=?,priority=?,prefix=?,sources=?,destinations=?,strategy=?,enabled=?,description=? WHERE id=?`,
		r.Name, r.Priority, r.Prefix, string(src), string(dst), r.Strategy, r.Enabled, r.Description, r.ID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) DeleteRoute(id int64) error {
	_, err := s.DB.Exec(`DELETE FROM routes WHERE id=?`, id)
	return err
}

// ---- blocklist ----

type Block struct {
	ID        int64  `json:"id"`
	CIDR      string `json:"cidr"`
	Reason    string `json:"reason"`
	CreatedAt int64  `json:"created_at"`
	ExpiresAt int64  `json:"expires_at"` // 0 = permanent
}

func (s *Store) ListBlocks() ([]Block, error) {
	rows, err := s.DB.Query(`SELECT id,cidr,reason,created_at,expires_at FROM blocklist ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Block{}
	for rows.Next() {
		var b Block
		if err := rows.Scan(&b.ID, &b.CIDR, &b.Reason, &b.CreatedAt, &b.ExpiresAt); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// AddBlock inserts or refreshes a block. Returns true if a new row was created.
func (s *Store) AddBlock(b *Block) (bool, error) {
	var existing int64
	err := s.DB.QueryRow(`SELECT id FROM blocklist WHERE cidr=?`, b.CIDR).Scan(&existing)
	if err == nil {
		_, err = s.DB.Exec(`UPDATE blocklist SET reason=?, expires_at=? WHERE id=?`, b.Reason, b.ExpiresAt, existing)
		b.ID = existing
		return false, err
	}
	res, err := s.DB.Exec(`INSERT INTO blocklist(cidr,reason,created_at,expires_at) VALUES(?,?,?,?)`, b.CIDR, b.Reason, b.CreatedAt, b.ExpiresAt)
	if err != nil {
		return false, err
	}
	b.ID, _ = res.LastInsertId()
	return true, nil
}

func (s *Store) DeleteBlock(id int64) error {
	_, err := s.DB.Exec(`DELETE FROM blocklist WHERE id=?`, id)
	return err
}

// ExpireBlocks removes timed blocks that have run out. Returns rows removed.
func (s *Store) ExpireBlocks(now int64) (int64, error) {
	res, err := s.DB.Exec(`DELETE FROM blocklist WHERE expires_at > 0 AND expires_at <= ?`, now)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// ---- security events ----

type SecurityEvent struct {
	ID     int64  `json:"id"`
	TS     int64  `json:"ts"`
	IP     string `json:"ip"`
	Reason string `json:"reason"`
	Method string `json:"method"`
	UA     string `json:"ua"`
	RURI   string `json:"ruri"`
}

func (s *Store) AddSecurityEvent(e SecurityEvent) error {
	_, err := s.DB.Exec(`INSERT INTO security_events(ts,ip,reason,method,ua,ruri) VALUES(?,?,?,?,?,?)`, e.TS, e.IP, e.Reason, e.Method, e.UA, e.RURI)
	return err
}

func (s *Store) CountSecurityEvents(ip string, since int64) (int, error) {
	var n int
	err := s.DB.QueryRow(`SELECT COUNT(*) FROM security_events WHERE ip=? AND ts>=?`, ip, since).Scan(&n)
	return n, err
}

func (s *Store) ListSecurityEvents(limit int) ([]SecurityEvent, error) {
	rows, err := s.DB.Query(`SELECT id,ts,ip,reason,method,ua,ruri FROM security_events ORDER BY ts DESC, id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SecurityEvent{}
	for rows.Next() {
		var e SecurityEvent
		if err := rows.Scan(&e.ID, &e.TS, &e.IP, &e.Reason, &e.Method, &e.UA, &e.RURI); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

type Offender struct {
	IP      string `json:"ip"`
	Count   int    `json:"count"`
	LastTS  int64  `json:"last_ts"`
	Reasons string `json:"reasons"`
}

func (s *Store) TopOffenders(since int64, limit int) ([]Offender, error) {
	rows, err := s.DB.Query(`SELECT ip, COUNT(*), MAX(ts), GROUP_CONCAT(DISTINCT reason) FROM security_events WHERE ts>=? GROUP BY ip ORDER BY COUNT(*) DESC LIMIT ?`, since, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Offender{}
	for rows.Next() {
		var o Offender
		if err := rows.Scan(&o.IP, &o.Count, &o.LastTS, &o.Reasons); err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

// ---- CDRs ----

type CDR struct {
	ID         int64    `json:"id"`
	CallID     string   `json:"callid"`
	StartTS    int64    `json:"start_ts"`
	SetupS     int64    `json:"setup_s"`
	DurationMS int64    `json:"duration_ms"`
	Code       int      `json:"code"`
	Reason     string   `json:"reason"`
	Status     string   `json:"status"` // answered | failed | cancelled
	SrcEP      *int64   `json:"src_ep"`
	DstEP      *int64   `json:"dst_ep"`
	Caller     string   `json:"caller"`
	Callee     string   `json:"callee"`
	SrcIP      string   `json:"src_ip"`
	DstURI     string   `json:"dst_uri"`
	MOS        *float64 `json:"mos"`
	HangupBy   string   `json:"hangup_by"`
}

func (s *Store) AddCDR(c CDR) error {
	_, err := s.DB.Exec(`INSERT INTO cdrs(callid,start_ts,setup_s,duration_ms,code,reason,status,src_ep,dst_ep,caller,callee,src_ip,dst_uri,mos,hangup_by)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, c.CallID, c.StartTS, c.SetupS, c.DurationMS, c.Code, c.Reason, c.Status, c.SrcEP, c.DstEP,
		c.Caller, c.Callee, c.SrcIP, c.DstURI, c.MOS, c.HangupBy)
	return err
}

type CDRQuery struct {
	Q      string
	Status string
	From   int64
	To     int64
	Limit  int
	Offset int
}

func (s *Store) ListCDRs(q CDRQuery) ([]CDR, int, error) {
	where := []string{"1=1"}
	args := []any{}
	if q.Q != "" {
		where = append(where, "(caller LIKE ? OR callee LIKE ? OR callid LIKE ? OR src_ip LIKE ?)")
		like := "%" + q.Q + "%"
		args = append(args, like, like, like, like)
	}
	if q.Status != "" {
		where = append(where, "status=?")
		args = append(args, q.Status)
	}
	if q.From > 0 {
		where = append(where, "start_ts>=?")
		args = append(args, q.From)
	}
	if q.To > 0 {
		where = append(where, "start_ts<?")
		args = append(args, q.To)
	}
	w := strings.Join(where, " AND ")
	var total int
	if err := s.DB.QueryRow(`SELECT COUNT(*) FROM cdrs WHERE `+w, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	if q.Limit <= 0 || q.Limit > 500 {
		q.Limit = 50
	}
	rows, err := s.DB.Query(`SELECT id,callid,start_ts,setup_s,duration_ms,code,reason,status,src_ep,dst_ep,caller,callee,src_ip,dst_uri,mos,hangup_by
		FROM cdrs WHERE `+w+` ORDER BY start_ts DESC, id DESC LIMIT ? OFFSET ?`, append(args, q.Limit, q.Offset)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []CDR{}
	for rows.Next() {
		var c CDR
		if err := rows.Scan(&c.ID, &c.CallID, &c.StartTS, &c.SetupS, &c.DurationMS, &c.Code, &c.Reason, &c.Status, &c.SrcEP, &c.DstEP,
			&c.Caller, &c.Callee, &c.SrcIP, &c.DstURI, &c.MOS, &c.HangupBy); err != nil {
			return nil, 0, err
		}
		out = append(out, c)
	}
	return out, total, rows.Err()
}

type CallSummary struct {
	Total     int     `json:"total"`
	Answered  int     `json:"answered"`
	ASR       float64 `json:"asr"` // answer-seizure ratio, percent
	ACD       float64 `json:"acd"` // average call duration, seconds
	AvgMOS    float64 `json:"avg_mos"`
	TotalMins float64 `json:"total_minutes"`
}

func (s *Store) Summary(since int64) (CallSummary, error) {
	var cs CallSummary
	var acd, mos, mins sql.NullFloat64
	err := s.DB.QueryRow(`SELECT COUNT(*), COALESCE(SUM(status='answered'),0),
		AVG(CASE WHEN status='answered' THEN duration_ms/1000.0 END), AVG(mos), SUM(duration_ms)/60000.0
		FROM cdrs WHERE start_ts>=?`, since).Scan(&cs.Total, &cs.Answered, &acd, &mos, &mins)
	if err != nil {
		return cs, err
	}
	if cs.Total > 0 {
		cs.ASR = float64(cs.Answered) * 100 / float64(cs.Total)
	}
	cs.ACD, cs.AvgMOS, cs.TotalMins = acd.Float64, mos.Float64, mins.Float64
	return cs, nil
}

type EndpointTraffic struct {
	Endpoint int64   `json:"endpoint"`
	Calls    int     `json:"calls"`
	Answered int     `json:"answered"`
	Minutes  float64 `json:"minutes"`
}

// TrafficByEndpoint returns per-endpoint totals, counting both directions.
func (s *Store) TrafficByEndpoint(since int64) ([]EndpointTraffic, error) {
	rows, err := s.DB.Query(`SELECT ep, COUNT(*), SUM(status='answered'), SUM(duration_ms)/60000.0 FROM (
		SELECT src_ep ep, status, duration_ms FROM cdrs WHERE start_ts>=? AND src_ep IS NOT NULL
		UNION ALL SELECT dst_ep, status, duration_ms FROM cdrs WHERE start_ts>=? AND dst_ep IS NOT NULL)
		GROUP BY ep ORDER BY 2 DESC`, since, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []EndpointTraffic{}
	for rows.Next() {
		var t EndpointTraffic
		if err := rows.Scan(&t.Endpoint, &t.Calls, &t.Answered, &t.Minutes); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// ---- SIP messages ----

type SIPMessage struct {
	ID        int64  `json:"id"`
	TSUS      int64  `json:"ts_us"`
	CallID    string `json:"callid"`
	Src       string `json:"src"`
	Dst       string `json:"dst"`
	Proto     string `json:"proto"`
	FirstLine string `json:"first_line"`
	Method    string `json:"method"`
	Status    int    `json:"status"`
	FromUser  string `json:"from_user"`
	ToUser    string `json:"to_user"`
	Raw       string `json:"raw,omitempty"`
}

func (s *Store) AddSIPMessages(msgs []SIPMessage) error {
	if len(msgs) == 0 {
		return nil
	}
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	st, err := tx.Prepare(`INSERT INTO sip_messages(ts_us,callid,src,dst,proto,first_line,method,status,from_user,to_user,raw) VALUES(?,?,?,?,?,?,?,?,?,?,?)`)
	if err != nil {
		tx.Rollback()
		return err
	}
	for _, m := range msgs {
		if _, err := st.Exec(m.TSUS, m.CallID, m.Src, m.Dst, m.Proto, m.FirstLine, m.Method, m.Status, m.FromUser, m.ToUser, m.Raw); err != nil {
			tx.Rollback()
			return err
		}
	}
	st.Close()
	return tx.Commit()
}

type TraceSummary struct {
	CallID   string `json:"callid"`
	FirstUS  int64  `json:"first_us"`
	LastUS   int64  `json:"last_us"`
	Count    int    `json:"count"`
	FromUser string `json:"from_user"`
	ToUser   string `json:"to_user"`
	Method   string `json:"method"`
	Final    int    `json:"final"`
}

func (s *Store) ListTraces(q string, limit int) ([]TraceSummary, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	args := []any{}
	where := ""
	if q != "" {
		where = "WHERE callid LIKE ? OR from_user LIKE ? OR to_user LIKE ?"
		like := "%" + q + "%"
		args = append(args, like, like, like)
	}
	rows, err := s.DB.Query(`SELECT callid, MIN(ts_us), MAX(ts_us), COUNT(*),
		COALESCE(MAX(CASE WHEN method!='' AND status=0 THEN from_user END),''),
		COALESCE(MAX(CASE WHEN method!='' AND status=0 THEN to_user END),''),
		COALESCE((SELECT method FROM sip_messages m2 WHERE m2.callid=m.callid AND status=0 ORDER BY ts_us LIMIT 1),''),
		COALESCE(MAX(CASE WHEN status>=200 THEN status END),0)
		FROM sip_messages m `+where+` GROUP BY callid ORDER BY MAX(ts_us) DESC LIMIT ?`, append(args, limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TraceSummary{}
	for rows.Next() {
		var t TraceSummary
		if err := rows.Scan(&t.CallID, &t.FirstUS, &t.LastUS, &t.Count, &t.FromUser, &t.ToUser, &t.Method, &t.Final); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *Store) GetTrace(callid string) ([]SIPMessage, error) {
	rows, err := s.DB.Query(`SELECT id,ts_us,callid,src,dst,proto,first_line,method,status,from_user,to_user,raw FROM sip_messages WHERE callid=? ORDER BY ts_us, id`, callid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SIPMessage{}
	for rows.Next() {
		var m SIPMessage
		if err := rows.Scan(&m.ID, &m.TSUS, &m.CallID, &m.Src, &m.Dst, &m.Proto, &m.FirstLine, &m.Method, &m.Status, &m.FromUser, &m.ToUser, &m.Raw); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// ---- metric samples ----

func (s *Store) AddSamples(ts int64, values map[string]float64) error {
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	for k, v := range values {
		if _, err := tx.Exec(`INSERT OR REPLACE INTO samples(ts,name,value) VALUES(?,?,?)`, ts, k, v); err != nil {
			tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}

type Point struct {
	TS    int64   `json:"t"`
	Value float64 `json:"v"`
}

// Series returns samples for name since a time, averaged into buckets of step seconds.
func (s *Store) Series(name string, since, step int64) ([]Point, error) {
	if step < 1 {
		step = 1
	}
	rows, err := s.DB.Query(`SELECT (ts/?)*?, AVG(value) FROM samples WHERE name=? AND ts>=? GROUP BY 1 ORDER BY 1`, step, step, name, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Point{}
	for rows.Next() {
		var p Point
		if err := rows.Scan(&p.TS, &p.Value); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// Prune drops old data so the database stays small on a lightweight box.
func (s *Store) Prune(ctx context.Context, now time.Time, sampleDays, cdrDays, traceHours, eventDays int) error {
	stmts := []struct {
		q   string
		arg int64
	}{
		{`DELETE FROM samples WHERE ts < ?`, now.Add(-time.Duration(sampleDays) * 24 * time.Hour).Unix()},
		{`DELETE FROM cdrs WHERE start_ts < ?`, now.Add(-time.Duration(cdrDays) * 24 * time.Hour).Unix()},
		{`DELETE FROM sip_messages WHERE ts_us < ?`, now.Add(-time.Duration(traceHours) * time.Hour).UnixMicro()},
		{`DELETE FROM security_events WHERE ts < ?`, now.Add(-time.Duration(eventDays) * 24 * time.Hour).Unix()},
		{`DELETE FROM sessions WHERE expires_at < ?`, now.Unix()},
	}
	for _, st := range stmts {
		if _, err := s.DB.ExecContext(ctx, st.q, st.arg); err != nil {
			return err
		}
	}
	return nil
}
