// Package config holds the SBC-wide settings edited from the UI.
package config

import (
	"fmt"
	"net"
	"net/url"
	"reflect"
	"strconv"
)

// Settings are stored as key/value rows; the `key` tag names the row.
type Settings struct {
	// Network
	SipIP       string `json:"sip_ip" key:"sip_ip"`             // local address to bind; empty = auto-detect
	PublicIP    string `json:"public_ip" key:"public_ip"`       // advertised address when behind NAT
	PublicPort  int    `json:"public_port" key:"public_port"`   // carriers / internet side
	PrivatePort int    `json:"private_port" key:"private_port"` // PBX / LAN side
	TCP         bool   `json:"tcp" key:"tcp"`
	TLS         bool   `json:"tls" key:"tls"`
	TLSPort     int    `json:"tls_port" key:"tls_port"`
	TLSCert     string `json:"tls_cert" key:"tls_cert"`
	TLSKey      string `json:"tls_key" key:"tls_key"`
	RTPMin      int    `json:"rtp_min" key:"rtp_min"`
	RTPMax      int    `json:"rtp_max" key:"rtp_max"`

	// Calls
	RingTimeout     int    `json:"ring_timeout" key:"ring_timeout"`
	MaxCallDuration int    `json:"max_call_duration" key:"max_call_duration"`
	UserAgent       string `json:"user_agent" key:"user_agent"`

	// Security
	PikeWindow       int    `json:"pike_window" key:"pike_window"`
	PikeRequests     int    `json:"pike_requests" key:"pike_requests"`
	ScannerRegex     string `json:"scanner_regex" key:"scanner_regex"`
	AutoBan          bool   `json:"autoban" key:"autoban"`
	AutoBanThreshold int    `json:"autoban_threshold" key:"autoban_threshold"`
	AutoBanWindow    int    `json:"autoban_window" key:"autoban_window"`
	AutoBanDuration  int    `json:"autoban_duration" key:"autoban_duration"`

	// Housekeeping
	LogLevel   int `json:"log_level" key:"log_level"`
	CDRDays    int `json:"cdr_days" key:"cdr_days"`
	TraceHours int `json:"trace_hours" key:"trace_hours"`
	SampleDays int `json:"sample_days" key:"sample_days"`

	// Updates (appliance only)
	SecurityUpdates   bool   `json:"security_updates" key:"security_updates"`       // nightly Debian security fixes when online
	UpdateURL         string `json:"update_url" key:"update_url"`                   // where to look for Ckiiya SBC releases
	UpdateAutoInstall bool   `json:"update_auto_install" key:"update_auto_install"` // install new releases without asking
}

func Defaults() Settings {
	return Settings{
		PublicPort: 5060, PrivatePort: 5080, TCP: true, TLSPort: 5061,
		TLSCert: "/var/lib/ckiiya-sbc/tls/cert.pem", TLSKey: "/var/lib/ckiiya-sbc/tls/key.pem",
		RTPMin: 20000, RTPMax: 30000,
		RingTimeout: 60, MaxCallDuration: 14400, UserAgent: "",
		PikeWindow: 2, PikeRequests: 30,
		ScannerRegex:     "(friendly-scanner|sipvicious|sipcli|sip-scan|sipsak|VaxSIPUserAgent|pplsip|iWar|sundayddr|SIPDROID-scan|Ozeki|smap)",
		AutoBan:          true,
		AutoBanThreshold: 10, AutoBanWindow: 60, AutoBanDuration: 3600,
		LogLevel: 3, CDRDays: 90, TraceHours: 24, SampleDays: 14,
		SecurityUpdates: true, UpdateURL: DefaultUpdateURL,
	}
}

// DefaultUpdateURL serves latest.json and the update files of each release.
const DefaultUpdateURL = "https://github.com/CinthoDev/ckiiya-sbc/releases/latest/download"

// FromMap overlays stored values on top of defaults.
func FromMap(m map[string]string) Settings {
	s := Defaults()
	v := reflect.ValueOf(&s).Elem()
	t := v.Type()
	for i := 0; i < t.NumField(); i++ {
		raw, ok := m[t.Field(i).Tag.Get("key")]
		if !ok {
			continue
		}
		f := v.Field(i)
		switch f.Kind() {
		case reflect.String:
			f.SetString(raw)
		case reflect.Int:
			if n, err := strconv.Atoi(raw); err == nil {
				f.SetInt(int64(n))
			}
		case reflect.Bool:
			f.SetBool(raw == "1" || raw == "true")
		}
	}
	return s
}

func (s Settings) ToMap() map[string]string {
	m := map[string]string{}
	v := reflect.ValueOf(s)
	t := v.Type()
	for i := 0; i < t.NumField(); i++ {
		m[t.Field(i).Tag.Get("key")] = fmt.Sprint(v.Field(i).Interface())
	}
	return m
}

func (s Settings) Validate() error {
	if s.SipIP != "" && net.ParseIP(s.SipIP) == nil {
		return fmt.Errorf("sip_ip must be an IP address")
	}
	if s.PublicIP != "" && net.ParseIP(s.PublicIP) == nil {
		return fmt.Errorf("public_ip must be an IP address")
	}
	ports := []int{s.PublicPort, s.PrivatePort, s.TLSPort}
	for _, p := range ports {
		if p < 1 || p > 65535 {
			return fmt.Errorf("ports must be between 1 and 65535")
		}
	}
	if s.PublicPort == s.PrivatePort {
		return fmt.Errorf("public and private SIP ports must differ")
	}
	if s.RTPMin < 1024 || s.RTPMax > 65535 || s.RTPMax-s.RTPMin < 100 {
		return fmt.Errorf("RTP range must be within 1024-65535 and hold at least 100 ports")
	}
	if s.RingTimeout < 5 || s.MaxCallDuration < 60 {
		return fmt.Errorf("ring timeout must be at least 5s and max call duration at least 60s")
	}
	if s.PikeWindow < 1 || s.PikeRequests < 1 {
		return fmt.Errorf("flood protection values must be positive")
	}
	if s.LogLevel < -3 || s.LogLevel > 4 {
		return fmt.Errorf("log level must be between -3 and 4")
	}
	for _, r := range s.ScannerRegex {
		if r == '"' || r == '\n' {
			return fmt.Errorf("scanner pattern may not contain quotes or newlines")
		}
	}
	if len(s.UserAgent) > 64 {
		return fmt.Errorf("product name header must be at most 64 characters")
	}
	for _, r := range s.UserAgent + s.TLSCert + s.TLSKey {
		if r == '"' || r == '\n' || r == '\r' {
			return fmt.Errorf("text settings may not contain quotes or newlines")
		}
	}
	if s.UpdateURL != "" {
		u, err := url.Parse(s.UpdateURL)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
			return fmt.Errorf("update address must be an http(s) URL")
		}
	}
	return nil
}

// DetectIP returns the address the host would use to reach the internet.
func DetectIP() string {
	c, err := net.Dial("udp", "192.0.2.1:9") // TEST-NET; no packet is sent for UDP dial
	if err != nil {
		return "127.0.0.1"
	}
	defer c.Close()
	return c.LocalAddr().(*net.UDPAddr).IP.String()
}

// EffectiveSipIP is the bind address actually used.
func (s Settings) EffectiveSipIP() string {
	if s.SipIP != "" {
		return s.SipIP
	}
	return DetectIP()
}
