package opensips

import (
	"encoding/json"
	"fmt"
	"net"
	"sync"
	"sync/atomic"
	"time"
)

// MI is a client for OpenSIPS's JSON-RPC management interface over UDP
// (the mi_datagram module).
type MI struct {
	Addr    string
	Timeout time.Duration
	mu      sync.Mutex
	id      atomic.Int64
}

func NewMI(addr string) *MI { return &MI{Addr: addr, Timeout: 3 * time.Second} }

type miResponse struct {
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

// Call runs an MI command. params may be nil, a map or a slice.
func (m *MI) Call(method string, params any) (json.RawMessage, error) {
	req := map[string]any{"jsonrpc": "2.0", "method": method, "id": m.id.Add(1)}
	if params != nil {
		req["params"] = params
	}
	body, _ := json.Marshal(req)

	// One request at a time keeps the protocol simple: replies are not tagged
	// with our socket, and mi_datagram handles them sequentially anyway.
	m.mu.Lock()
	defer m.mu.Unlock()
	raddr, err := net.ResolveUDPAddr("udp", m.Addr)
	if err != nil {
		return nil, err
	}
	conn, err := net.DialUDP("udp", nil, raddr)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(m.Timeout))
	if _, err := conn.Write(body); err != nil {
		return nil, err
	}
	buf := make([]byte, 65535)
	n, err := conn.Read(buf)
	if err != nil {
		return nil, fmt.Errorf("opensips MI %s: %w", method, err)
	}
	var resp miResponse
	if err := json.Unmarshal(buf[:n], &resp); err != nil {
		return nil, fmt.Errorf("opensips MI %s: bad reply: %w", method, err)
	}
	if resp.Error != nil {
		return nil, fmt.Errorf("opensips MI %s: %s", method, resp.Error.Message)
	}
	return resp.Result, nil
}

// Statistics returns the requested OpenSIPS statistics ("group:" for a whole group).
func (m *MI) Statistics(names ...string) (map[string]float64, error) {
	raw, err := m.Call("get_statistics", map[string]any{"statistics": names})
	if err != nil {
		return nil, err
	}
	var res map[string]any
	if err := json.Unmarshal(raw, &res); err != nil {
		return nil, err
	}
	out := map[string]float64{}
	for k, v := range res {
		switch n := v.(type) {
		case float64:
			out[k] = n
		case string:
			var f float64
			fmt.Sscan(n, &f)
			out[k] = f
		}
	}
	return out, nil
}

// Reload re-reads the db_text tables and refreshes the modules that use them.
func (m *MI) Reload(changed []string) error {
	if len(changed) == 0 {
		return nil
	}
	if _, err := m.Call("dbt_reload", nil); err != nil {
		return err
	}
	need := map[string]bool{}
	for _, t := range changed {
		need[t] = true
	}
	if need["address"] {
		if _, err := m.Call("address_reload", nil); err != nil {
			return err
		}
	}
	if need["dr_gateways"] || need["dr_rules"] || need["dr_carriers"] || need["dr_groups"] {
		if _, err := m.Call("dr_reload", nil); err != nil {
			return err
		}
	}
	if need["registrant"] {
		if _, err := m.Call("reg_reload", nil); err != nil {
			return err
		}
	}
	return nil
}
