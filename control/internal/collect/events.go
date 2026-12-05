// Package collect receives data pushed by OpenSIPS (events, HEP traces)
// and samples statistics from OpenSIPS, rtpengine and the host.
package collect

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/CinthoDev/ckiiya-sbc/control/internal/store"
)

// EventSink is told about security events so it can decide to ban.
type EventSink interface {
	OnSecurityEvent(ev store.SecurityEvent)
}

type EventListener struct {
	Addr  string
	Store *store.Store
	Sink  EventSink
	Log   *slog.Logger
	// Calls receives call-ended notifications for live dashboards (optional).
	OnCDR func(store.CDR)
}

type evNotification struct {
	Method string         `json:"method"`
	Params map[string]any `json:"params"`
}

func str(p map[string]any, k string) string {
	switch v := p[k].(type) {
	case nil:
		return ""
	case string:
		return v
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	default:
		return fmt.Sprint(v)
	}
}

func num(p map[string]any, k string) int64 {
	s := str(p, k)
	if s == "" {
		return 0
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0
	}
	return int64(f)
}

func optID(p map[string]any, k string) *int64 {
	s := str(p, k)
	if s == "" || s == "<null>" {
		return nil
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return nil
	}
	return &n
}

func (l *EventListener) Run(ctx context.Context) error {
	pc, err := net.ListenPacket("udp", l.Addr)
	if err != nil {
		return err
	}
	go func() { <-ctx.Done(); pc.Close() }()
	buf := make([]byte, 65535)
	for {
		n, _, err := pc.ReadFrom(buf)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			l.Log.Warn("event read", "err", err)
			continue
		}
		var ev evNotification
		if err := json.Unmarshal(buf[:n], &ev); err != nil {
			l.Log.Warn("bad event", "err", err)
			continue
		}
		l.handle(ev)
	}
}

func (l *EventListener) handle(ev evNotification) {
	p := ev.Params
	switch ev.Method {
	case "E_ACC_CDR", "E_ACC_MISSED_EVENT":
		c := ParseCDR(ev.Method, p)
		if err := l.Store.AddCDR(c); err != nil {
			l.Log.Error("store cdr", "err", err)
		}
		if l.OnCDR != nil {
			l.OnCDR(c)
		}
	case "E_SBC_SECURITY":
		se := store.SecurityEvent{
			TS: time.Now().Unix(), IP: str(p, "ip"), Reason: str(p, "reason"),
			Method: str(p, "method"), UA: unescape(str(p, "ua")), RURI: unescape(str(p, "ruri")),
		}
		if err := l.Store.AddSecurityEvent(se); err != nil {
			l.Log.Error("store security event", "err", err)
		}
		if l.Sink != nil {
			l.Sink.OnSecurityEvent(se)
		}
	default:
		l.Log.Debug("ignored event", "method", ev.Method)
	}
}

// ParseCDR maps an acc event to a call record.
func ParseCDR(method string, p map[string]any) store.CDR {
	c := store.CDR{
		CallID: str(p, "callid"), Reason: str(p, "sip_reason"),
		SrcEP: optID(p, "src_ep"), DstEP: optID(p, "dst_ep"),
		Caller: str(p, "caller"), Callee: str(p, "callee"), SrcIP: str(p, "src_ip"),
		DstURI: str(p, "dst_uri"), HangupBy: str(p, "hangup_by"),
	}
	c.Code = int(num(p, "sip_code"))
	if method == "E_ACC_CDR" {
		c.Status = "answered"
		c.StartTS = num(p, "time")
		c.SetupS = num(p, "setuptime")
		c.DurationMS = num(p, "ms_duration")
		if c.DurationMS == 0 {
			c.DurationMS = num(p, "duration") * 1000
		}
		if created := num(p, "created"); created > 0 {
			c.StartTS = created
		}
	} else {
		c.StartTS = num(p, "time")
		if c.Code == 487 {
			c.Status = "cancelled"
		} else {
			c.Status = "failed"
		}
	}
	if c.StartTS == 0 {
		c.StartTS = time.Now().Unix()
	}
	if m := str(p, "mos"); m != "" {
		if f, err := strconv.ParseFloat(m, 64); err == nil && f > 0 {
			// rtpengine reports MOS multiplied by 10.
			if f > 5 {
				f = f / 10
			}
			c.MOS = &f
		}
	}
	return c
}

// unescape reverses OpenSIPS's {s.escape.common} transformation.
func unescape(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	r := strings.NewReplacer(`\'`, `'`, `\"`, `"`, `\\`, `\`, `\0`, "")
	return r.Replace(s)
}
