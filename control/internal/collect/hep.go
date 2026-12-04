package collect

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/CinthoDev/ckiiya-sbc/control/internal/store"
)

// HEPListener is a tiny HEPv3 collector: OpenSIPS's tracer module mirrors
// every SIP message of a traced call here, and we keep them for the SIP
// trace / call-flow view. It replaces a separate Homer install for v1.
type HEPListener struct {
	Addr  string
	Store *store.Store
	Log   *slog.Logger
}

type HEPPacket struct {
	SrcIP, DstIP     string
	SrcPort, DstPort uint16
	TS               time.Time
	Proto            uint8 // IP protocol: 17 udp, 6 tcp
	PayloadType      uint8 // 1 = SIP
	Payload          []byte
	CorrelationID    string
}

func ParseHEP3(b []byte) (*HEPPacket, error) {
	if len(b) < 6 || !bytes.Equal(b[:4], []byte("HEP3")) {
		return nil, errors.New("not HEP3")
	}
	total := int(binary.BigEndian.Uint16(b[4:6]))
	if total > len(b) || total < 6 {
		return nil, errors.New("bad HEP3 length")
	}
	p := &HEPPacket{}
	var sec, usec uint32
	off := 6
	for off+6 <= total {
		ctype := binary.BigEndian.Uint16(b[off+2 : off+4])
		clen := int(binary.BigEndian.Uint16(b[off+4 : off+6]))
		if clen < 6 || off+clen > total {
			return nil, errors.New("bad HEP3 chunk")
		}
		d := b[off+6 : off+clen]
		switch ctype {
		case 2:
			if len(d) > 0 {
				p.Proto = d[0]
			}
		case 3, 5:
			p.SrcIP = net.IP(d).String()
		case 4, 6:
			p.DstIP = net.IP(d).String()
		case 7:
			if len(d) >= 2 {
				p.SrcPort = binary.BigEndian.Uint16(d)
			}
		case 8:
			if len(d) >= 2 {
				p.DstPort = binary.BigEndian.Uint16(d)
			}
		case 9:
			if len(d) >= 4 {
				sec = binary.BigEndian.Uint32(d)
			}
		case 10:
			if len(d) >= 4 {
				usec = binary.BigEndian.Uint32(d)
			}
		case 11:
			if len(d) > 0 {
				p.PayloadType = d[0]
			}
		case 15:
			p.Payload = append([]byte(nil), d...)
		case 17:
			p.CorrelationID = string(d)
		}
		off += clen
	}
	p.TS = time.Unix(int64(sec), int64(usec)*1000)
	if sec == 0 {
		p.TS = time.Now()
	}
	return p, nil
}

// ParseSIPSummary pulls the fields the trace view needs from a raw SIP message.
func ParseSIPSummary(raw []byte) (firstLine, method string, status int, callID, fromUser, toUser string) {
	s := string(raw)
	head := s
	if i := strings.Index(s, "\r\n\r\n"); i >= 0 {
		head = s[:i]
	}
	lines := strings.Split(head, "\r\n")
	if len(lines) == 0 {
		return
	}
	firstLine = lines[0]
	if strings.HasPrefix(firstLine, "SIP/2.0 ") {
		parts := strings.SplitN(firstLine, " ", 3)
		if len(parts) >= 2 {
			status, _ = strconv.Atoi(parts[1])
		}
	} else if i := strings.IndexByte(firstLine, ' '); i > 0 {
		method = firstLine[:i]
	}
	for _, l := range lines[1:] {
		i := strings.IndexByte(l, ':')
		if i <= 0 {
			continue
		}
		name := strings.ToLower(strings.TrimSpace(l[:i]))
		val := strings.TrimSpace(l[i+1:])
		switch name {
		case "call-id", "i":
			callID = val
		case "from", "f":
			fromUser = uriUser(val)
		case "to", "t":
			toUser = uriUser(val)
		}
	}
	return
}

func uriUser(h string) string {
	i := strings.Index(h, "sip:")
	if i < 0 {
		i = strings.Index(h, "sips:")
		if i < 0 {
			return ""
		}
		i++
	}
	rest := h[i+4:]
	if at := strings.IndexByte(rest, '@'); at >= 0 {
		return rest[:at]
	}
	return ""
}

func (l *HEPListener) Run(ctx context.Context) error {
	pc, err := net.ListenPacket("udp", l.Addr)
	if err != nil {
		return err
	}
	go func() { <-ctx.Done(); pc.Close() }()

	ch := make(chan store.SIPMessage, 4096)
	go l.writer(ctx, ch)

	buf := make([]byte, 65535)
	for {
		n, _, err := pc.ReadFrom(buf)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			continue
		}
		pkt, err := ParseHEP3(buf[:n])
		if err != nil || (pkt.PayloadType != 1 && pkt.PayloadType != 0) || len(pkt.Payload) == 0 {
			continue
		}
		fl, method, status, callID, fu, tu := ParseSIPSummary(pkt.Payload)
		if callID == "" {
			continue
		}
		proto := "udp"
		if pkt.Proto == 6 {
			proto = "tcp"
		}
		m := store.SIPMessage{
			TSUS: pkt.TS.UnixMicro(), CallID: callID,
			Src: fmt.Sprintf("%s:%d", pkt.SrcIP, pkt.SrcPort), Dst: fmt.Sprintf("%s:%d", pkt.DstIP, pkt.DstPort),
			Proto: proto, FirstLine: fl, Method: method, Status: status, FromUser: fu, ToUser: tu, Raw: string(pkt.Payload),
		}
		select {
		case ch <- m:
		default: // overloaded: drop traces rather than slow down
		}
	}
}

// writer batches inserts so a busy box does one transaction per second.
func (l *HEPListener) writer(ctx context.Context, ch <-chan store.SIPMessage) {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	var batch []store.SIPMessage
	flush := func() {
		if len(batch) == 0 {
			return
		}
		if err := l.Store.AddSIPMessages(batch); err != nil {
			l.Log.Error("store sip messages", "err", err)
		}
		batch = batch[:0]
	}
	for {
		select {
		case <-ctx.Done():
			flush()
			return
		case m := <-ch:
			batch = append(batch, m)
			if len(batch) >= 500 {
				flush()
			}
		case <-t.C:
			flush()
		}
	}
}
