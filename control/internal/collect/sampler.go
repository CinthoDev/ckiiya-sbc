package collect

import (
	"bufio"
	"context"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/CinthoDev/ckiiya-sbc/control/internal/opensips"
	"github.com/CinthoDev/ckiiya-sbc/control/internal/store"
)

// Snapshot is the most recent view of the box, served to the dashboard.
type Snapshot struct {
	TS            int64              `json:"ts"`
	OpenSIPSUp    bool               `json:"opensips_up"`
	RTPEngineUp   bool               `json:"rtpengine_up"`
	ActiveCalls   float64            `json:"active_calls"`
	CPS           float64            `json:"cps"`
	SIPRate       float64            `json:"sip_rps"`
	RejectRate    float64            `json:"rejected_ps"`
	MediaSessions float64            `json:"media_sessions"`
	MediaPPS      float64            `json:"media_pps"`
	MediaMbps     float64            `json:"media_mbps"`
	CPU           float64            `json:"cpu"`
	Mem           float64            `json:"mem"`
	MemTotalMB    float64            `json:"mem_total_mb"`
	Disk          float64            `json:"disk"`
	Load1         float64            `json:"load1"`
	NetRxMbps     float64            `json:"net_rx_mbps"`
	NetTxMbps     float64            `json:"net_tx_mbps"`
	UptimeS       float64            `json:"uptime_s"`
	Rejected      map[string]float64 `json:"rejected"`
	OpenSIPS      map[string]float64 `json:"opensips"`
}

type Sampler struct {
	MI           *opensips.MI
	RTPEngineURL string // http://127.0.0.1:9101/metrics
	Store        *store.Store
	DataDir      string
	Interval     time.Duration
	Log          *slog.Logger

	mu   sync.RWMutex
	last Snapshot

	prevCounters map[string]float64
	prevTS       time.Time
	prevCPU      [2]float64 // idle, total
}

func (s *Sampler) Latest() Snapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.last
}

func (s *Sampler) Run(ctx context.Context) {
	if s.Interval == 0 {
		s.Interval = 10 * time.Second
	}
	s.sample()
	t := time.NewTicker(s.Interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.sample()
		}
	}
}

// rate turns a monotonically increasing counter into a per-second rate.
func (s *Sampler) rate(name string, v float64, dt float64) float64 {
	prev, ok := s.prevCounters[name]
	s.prevCounters[name] = v
	if !ok || dt <= 0 || v < prev {
		return 0
	}
	return (v - prev) / dt
}

func (s *Sampler) sample() {
	now := time.Now()
	if s.prevCounters == nil {
		s.prevCounters = map[string]float64{}
	}
	dt := now.Sub(s.prevTS).Seconds()
	if s.prevTS.IsZero() {
		dt = 0
	}
	s.prevTS = now
	snap := Snapshot{TS: now.Unix(), Rejected: map[string]float64{}, OpenSIPS: map[string]float64{}}

	if st, err := s.MI.Statistics("dialog:", "core:", "tm:", "shmem:", "script:", "pike:", "drouting:"); err == nil {
		snap.OpenSIPSUp = true
		snap.OpenSIPS = st
		snap.ActiveCalls = st["dialog:active_dialogs"]
		snap.CPS = s.rate("processed_dialogs", st["dialog:processed_dialogs"], dt)
		snap.SIPRate = s.rate("rcv_requests", st["core:rcv_requests"], dt)
		var rej float64
		for k, v := range st {
			if strings.HasPrefix(k, "script:sbc_rejected_") {
				name := strings.TrimPrefix(k, "script:sbc_rejected_")
				snap.Rejected[name] = v
				rej += v
			}
		}
		snap.RejectRate = s.rate("rejected", rej, dt)
	}

	if m, err := scrapeProm(s.RTPEngineURL); err == nil {
		snap.RTPEngineUp = true
		snap.MediaSessions = firstOf(m, "rtpengine_sessions{type=\"own\"}", "rtpengine_sessions", "rtpengine_sessions_total{type=\"own\"}")
		pk := firstOf(m, "rtpengine_packets_total{type=\"userspace\"}", "rtpengine_packetrate", "rtpengine_packets_total")
		by := firstOf(m, "rtpengine_bytes_total{type=\"userspace\"}", "rtpengine_byterate", "rtpengine_bytes_total")
		snap.MediaPPS = s.rate("rtp_packets", pk, dt)
		snap.MediaMbps = s.rate("rtp_bytes", by, dt) * 8 / 1e6
	}

	snap.CPU = s.cpu()
	snap.Mem, snap.MemTotalMB = memUsage()
	snap.Disk = diskUsage(s.DataDir)
	snap.Load1 = loadAvg()
	snap.UptimeS = uptime()
	rx, tx := netBytes()
	snap.NetRxMbps = s.rate("net_rx", rx, dt) * 8 / 1e6
	snap.NetTxMbps = s.rate("net_tx", tx, dt) * 8 / 1e6

	s.mu.Lock()
	s.last = snap
	s.mu.Unlock()

	if dt > 0 {
		err := s.Store.AddSamples(snap.TS, map[string]float64{
			"active_calls": snap.ActiveCalls, "cps": snap.CPS, "sip_rps": snap.SIPRate, "rejected_ps": snap.RejectRate,
			"media_sessions": snap.MediaSessions, "media_mbps": snap.MediaMbps,
			"cpu": snap.CPU, "mem": snap.Mem, "net_rx_mbps": snap.NetRxMbps, "net_tx_mbps": snap.NetTxMbps,
		})
		if err != nil {
			s.Log.Error("store samples", "err", err)
		}
	}
}

func firstOf(m map[string]float64, keys ...string) float64 {
	for _, k := range keys {
		if v, ok := m[k]; ok {
			return v
		}
	}
	return 0
}

var promClient = &http.Client{Timeout: 3 * time.Second}

// scrapeProm reads a Prometheus text endpoint into "name{labels}" -> value.
func scrapeProm(url string) (map[string]float64, error) {
	resp, err := promClient.Get(url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	out := map[string]float64{}
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		l := sc.Text()
		if l == "" || l[0] == '#' {
			continue
		}
		i := strings.LastIndexByte(l, ' ')
		if i <= 0 {
			continue
		}
		v, err := strconv.ParseFloat(l[i+1:], 64)
		if err != nil {
			continue
		}
		out[l[:i]] = v
	}
	return out, sc.Err()
}

// ---- host metrics from /proc ----

func (s *Sampler) cpu() float64 {
	b, err := os.ReadFile("/proc/stat")
	if err != nil {
		return 0
	}
	line := strings.SplitN(string(b), "\n", 2)[0]
	f := strings.Fields(line)
	if len(f) < 5 {
		return 0
	}
	var total, idle float64
	for i, x := range f[1:] {
		v, _ := strconv.ParseFloat(x, 64)
		total += v
		if i == 3 || i == 4 { // idle + iowait
			idle += v
		}
	}
	pIdle, pTotal := s.prevCPU[0], s.prevCPU[1]
	s.prevCPU = [2]float64{idle, total}
	if pTotal == 0 || total <= pTotal {
		return 0
	}
	return 100 * (1 - (idle-pIdle)/(total-pTotal))
}

func memUsage() (pct, totalMB float64) {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return 0, 0
	}
	defer f.Close()
	var total, avail float64
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fs := strings.Fields(sc.Text())
		if len(fs) < 2 {
			continue
		}
		v, _ := strconv.ParseFloat(fs[1], 64)
		switch fs[0] {
		case "MemTotal:":
			total = v
		case "MemAvailable:":
			avail = v
		}
	}
	if total == 0 {
		return 0, 0
	}
	return 100 * (total - avail) / total, total / 1024
}

func diskUsage(path string) float64 {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil || st.Blocks == 0 {
		return 0
	}
	return 100 * (1 - float64(st.Bavail)/float64(st.Blocks))
}

func loadAvg() float64 {
	b, err := os.ReadFile("/proc/loadavg")
	if err != nil {
		return 0
	}
	f := strings.Fields(string(b))
	if len(f) == 0 {
		return 0
	}
	v, _ := strconv.ParseFloat(f[0], 64)
	return v
}

func uptime() float64 {
	b, err := os.ReadFile("/proc/uptime")
	if err != nil {
		return 0
	}
	f := strings.Fields(string(b))
	if len(f) == 0 {
		return 0
	}
	v, _ := strconv.ParseFloat(f[0], 64)
	return v
}

// netBytes sums traffic on all non-loopback, non-virtual interfaces.
func netBytes() (rx, tx float64) {
	f, err := os.Open("/proc/net/dev")
	if err != nil {
		return 0, 0
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		l := sc.Text()
		i := strings.IndexByte(l, ':')
		if i < 0 {
			continue
		}
		name := strings.TrimSpace(l[:i])
		if name == "lo" || strings.HasPrefix(name, "veth") || strings.HasPrefix(name, "docker") || strings.HasPrefix(name, "br-") {
			continue
		}
		fs := strings.Fields(l[i+1:])
		if len(fs) < 9 {
			continue
		}
		r, _ := strconv.ParseFloat(fs[0], 64)
		t, _ := strconv.ParseFloat(fs[8], 64)
		rx += r
		tx += t
	}
	return
}
