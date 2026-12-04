package collect

import (
	"encoding/binary"
	"net"
	"testing"
)

func chunk(typ uint16, data []byte) []byte {
	b := make([]byte, 6+len(data))
	binary.BigEndian.PutUint16(b[2:], typ)
	binary.BigEndian.PutUint16(b[4:], uint16(6+len(data)))
	copy(b[6:], data)
	return b
}

func TestParseHEP3(t *testing.T) {
	sip := "INVITE sip:256700000001@10.0.0.2 SIP/2.0\r\nVia: SIP/2.0/UDP 1.2.3.4\r\nFrom: \"A\" <sip:alice@1.2.3.4>;tag=1\r\nTo: <sip:256700000001@10.0.0.2>\r\ni: abc@1.2.3.4\r\nCSeq: 1 INVITE\r\n\r\n"
	port := func(p uint16) []byte { b := make([]byte, 2); binary.BigEndian.PutUint16(b, p); return b }
	u32 := func(v uint32) []byte { b := make([]byte, 4); binary.BigEndian.PutUint32(b, v); return b }
	var body []byte
	body = append(body, chunk(2, []byte{17})...)
	body = append(body, chunk(3, net.ParseIP("1.2.3.4").To4())...)
	body = append(body, chunk(4, net.ParseIP("10.0.0.2").To4())...)
	body = append(body, chunk(7, port(5060))...)
	body = append(body, chunk(8, port(5080))...)
	body = append(body, chunk(9, u32(1700000000))...)
	body = append(body, chunk(10, u32(250))...)
	body = append(body, chunk(11, []byte{1})...)
	body = append(body, chunk(15, []byte(sip))...)
	pkt := append([]byte("HEP3\x00\x00"), body...)
	binary.BigEndian.PutUint16(pkt[4:], uint16(len(pkt)))

	p, err := ParseHEP3(pkt)
	if err != nil {
		t.Fatal(err)
	}
	if p.SrcIP != "1.2.3.4" || p.DstIP != "10.0.0.2" || p.SrcPort != 5060 || p.DstPort != 5080 || p.PayloadType != 1 {
		t.Errorf("bad header fields: %+v", p)
	}
	if p.TS.UnixMicro() != 1700000000000250 {
		t.Errorf("timestamp = %v", p.TS.UnixMicro())
	}
	fl, m, st, cid, fu, tu := ParseSIPSummary(p.Payload)
	if fl != "INVITE sip:256700000001@10.0.0.2 SIP/2.0" || m != "INVITE" || st != 0 || cid != "abc@1.2.3.4" || fu != "alice" || tu != "256700000001" {
		t.Errorf("summary: %q %q %d %q %q %q", fl, m, st, cid, fu, tu)
	}
	_, _, st, _, _, _ = ParseSIPSummary([]byte("SIP/2.0 486 Busy Here\r\nCall-ID: x\r\n\r\n"))
	if st != 486 {
		t.Errorf("status = %d", st)
	}
	if _, err := ParseHEP3([]byte("HEP2....")); err == nil {
		t.Error("expected error for non-HEP3")
	}
}

func TestParseCDR(t *testing.T) {
	c := ParseCDR("E_ACC_CDR", map[string]any{
		"callid": "x", "sip_code": "200", "sip_reason": "OK", "time": float64(100), "created": float64(90),
		"ms_duration": float64(12500), "setuptime": float64(3), "src_ep": "2", "dst_ep": "1", "mos": "43", "hangup_by": "callee",
	})
	if c.Status != "answered" || c.StartTS != 90 || c.DurationMS != 12500 || *c.SrcEP != 2 || *c.DstEP != 1 || *c.MOS != 4.3 {
		t.Errorf("cdr = %+v", c)
	}
	m := ParseCDR("E_ACC_MISSED_EVENT", map[string]any{"callid": "y", "sip_code": "487", "time": float64(5), "dst_ep": nil})
	if m.Status != "cancelled" || m.DstEP != nil || m.MOS != nil {
		t.Errorf("missed = %+v", m)
	}
}
