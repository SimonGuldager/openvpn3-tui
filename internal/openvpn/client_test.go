package openvpn

import (
	"net"
	"strings"
	"testing"
)

func TestExtractValue(t *testing.T) {
	cases := []struct {
		name string
		line string
		key  string
		want string
	}{
		{
			name: "single pair",
			line: "      Status: Connection, Client connected",
			key:  "Status:",
			want: "Connection, Client connected",
		},
		{
			name: "two pairs, first",
			line: "     Created: 2026-04-19 21:29:34                       PID: 3207604",
			key:  "Created:",
			want: "2026-04-19 21:29:34",
		},
		{
			name: "two pairs, second",
			line: "     Created: 2026-04-19 21:29:34                       PID: 3207604",
			key:  "PID:",
			want: "3207604",
		},
		{
			name: "Owner / Device",
			line: "       Owner: simon                                  Device: tun0",
			key:  "Device:",
			want: "tun0",
		},
		{
			name: "missing key",
			line: "      Status: running",
			key:  "Device:",
			want: "",
		},
		{
			name: "lowercase token after value is not a new key",
			line: " Config name: my-vpn.ovpn  (Config not available)",
			key:  "Config name:",
			want: "my-vpn.ovpn  (Config not available)",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := extractValue(tc.line, tc.key)
			if got != tc.want {
				t.Fatalf("extractValue(%q, %q) = %q; want %q", tc.line, tc.key, got, tc.want)
			}
		})
	}
}

func TestParseSessionsList(t *testing.T) {
	output := strings.Join([]string{
		"-----------------------------------------------------------------------------",
		"        Path: /net/openvpn/v3/sessions/abc",
		"     Created: 2026-04-19 21:29:34                       PID: 3207604",
		"       Owner: simon                                  Device: tun0",
		" Config name: /home/simon/.config/openvpn3-tui/work.ovpn  (Config not available)",
		"Connected to: tcp:1.2.3.4:443",
		"      Status: Connection, Client connected",
		"-----------------------------------------------------------------------------",
		"        Path: /net/openvpn/v3/sessions/def",
		"     Created: 2026-04-19 22:00:00                       PID: 3207700",
		"       Owner: simon                                  Device: tun1",
		" Config name: /home/simon/.config/openvpn3-tui/home.ovpn",
		"      Status: Connection, Client paused",
		"-----------------------------------------------------------------------------",
	}, "\n")

	sessions := parseSessionsList([]byte(output))
	if len(sessions) != 2 {
		t.Fatalf("got %d sessions, want 2", len(sessions))
	}

	s := sessions[0]
	if s.Path != "/net/openvpn/v3/sessions/abc" {
		t.Errorf("session[0].Path = %q", s.Path)
	}
	if s.Device != "tun0" {
		t.Errorf("session[0].Device = %q", s.Device)
	}
	if s.ConfigPath != "/home/simon/.config/openvpn3-tui/work.ovpn" {
		t.Errorf("session[0].ConfigPath = %q", s.ConfigPath)
	}
	if s.ConfigName != "work" {
		t.Errorf("session[0].ConfigName = %q", s.ConfigName)
	}
	if s.Status != "Connection, Client connected" {
		t.Errorf("session[0].Status = %q", s.Status)
	}
	if s.ConnectedTo != "tcp:1.2.3.4:443" {
		t.Errorf("session[0].ConnectedTo = %q", s.ConnectedTo)
	}

	s = sessions[1]
	if s.ConfigName != "home" {
		t.Errorf("session[1].ConfigName = %q", s.ConfigName)
	}
	if s.Status != "Connection, Client paused" {
		t.Errorf("session[1].Status = %q", s.Status)
	}
}

func TestParseSessionsListEmpty(t *testing.T) {
	sessions := parseSessionsList([]byte(""))
	if len(sessions) != 0 {
		t.Fatalf("want empty, got %d", len(sessions))
	}
}

func TestParseSessionStats(t *testing.T) {
	raw := `{
		"BYTES_IN": 483342,
		"BYTES_OUT": 265028,
		"PACKETS_IN": 1287,
		"PACKETS_OUT": 1591,
		"TUN_BYTES_IN": 219185,
		"TUN_BYTES_OUT": 440608
	}`

	stats, err := parseSessionStats([]byte(raw))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if stats.BytesIn == "" || !strings.Contains(stats.BytesIn, "KB") {
		t.Errorf("BytesIn = %q; want something in KB", stats.BytesIn)
	}
	if stats.PacketsIn != "1287" {
		t.Errorf("PacketsIn = %q; want 1287", stats.PacketsIn)
	}
	if stats.PacketsOut != "1591" {
		t.Errorf("PacketsOut = %q; want 1591", stats.PacketsOut)
	}
}

func TestParseSessionStatsInvalid(t *testing.T) {
	_, err := parseSessionStats([]byte("not json"))
	if err == nil {
		t.Fatal("expected error on invalid json")
	}
}

func TestParseConfigsList(t *testing.T) {
	out, err := parseConfigsList([]byte("{}"))
	if err != nil {
		t.Fatalf("empty: %v", err)
	}
	if len(out) != 0 {
		t.Errorf("empty: want 0, got %d", len(out))
	}

	out, err = parseConfigsList([]byte(""))
	if err != nil {
		t.Fatalf("blank: %v", err)
	}
	if len(out) != 0 {
		t.Errorf("blank: want 0, got %d", len(out))
	}

	raw := `{
		"/net/openvpn/v3/configuration/abc": {"name": "work", "use_count": 5, "valid": true},
		"/net/openvpn/v3/configuration/def": {"name": "home", "use_count": 0, "valid": true}
	}`
	out, err = parseConfigsList([]byte(raw))
	if err != nil {
		t.Fatalf("two: %v", err)
	}
	if len(out) != 2 {
		t.Fatalf("want 2, got %d", len(out))
	}
	names := map[string]bool{}
	for _, c := range out {
		names[c.Name] = true
	}
	if !names["work"] || !names["home"] {
		t.Errorf("unexpected names: %v", out)
	}
}

func TestFormatBytes(t *testing.T) {
	cases := []struct {
		n    int64
		want string
	}{
		{0, "0 B"},
		{512, "512 B"},
		{1024, "1.00 KB"},
		{1536, "1.50 KB"},
		{1024 * 1024, "1.00 MB"},
		{int64(1.5 * 1024 * 1024 * 1024), "1.50 GB"},
	}
	for _, tc := range cases {
		if got := formatBytes(tc.n); got != tc.want {
			t.Errorf("formatBytes(%d) = %q; want %q", tc.n, got, tc.want)
		}
	}
}

func TestPickTunnelIPs(t *testing.T) {
	addr := func(cidr string) net.Addr {
		ip, ipnet, err := net.ParseCIDR(cidr)
		if err != nil {
			t.Fatalf("bad test CIDR %q: %v", cidr, err)
		}
		return &net.IPNet{IP: ip, Mask: ipnet.Mask}
	}

	tests := []struct {
		name   string
		addrs  []net.Addr
		wantV4 string
		wantV6 string
	}{
		{
			name:   "no addresses",
			addrs:  nil,
			wantV4: "",
			wantV6: "",
		},
		{
			// The kernel gives every tun device one of these, so it must never
			// be reported as the tunnel's IPv6.
			name:   "link-local IPv6 is not a tunnel address",
			addrs:  []net.Addr{addr("10.8.0.6/24"), addr("fe80::c8d3:22bd:b046:569c/64")},
			wantV4: "10.8.0.6",
			wantV6: "",
		},
		{
			name:   "routable IPv6 is kept",
			addrs:  []net.Addr{addr("fe80::1/64"), addr("2001:db8::5/64"), addr("10.8.0.6/24")},
			wantV4: "10.8.0.6",
			wantV6: "2001:db8::5",
		},
		{
			name:   "IPv4 link-local is skipped too",
			addrs:  []net.Addr{addr("169.254.3.4/16"), addr("10.8.0.6/24")},
			wantV4: "10.8.0.6",
			wantV6: "",
		},
		{
			name:   "first of several IPv4 addresses wins",
			addrs:  []net.Addr{addr("10.8.0.6/24"), addr("10.9.0.7/24")},
			wantV4: "10.8.0.6",
			wantV6: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotV4, gotV6 := pickTunnelIPs(tt.addrs)
			if gotV4 != tt.wantV4 || gotV6 != tt.wantV6 {
				t.Errorf("pickTunnelIPs() = (%q, %q), want (%q, %q)", gotV4, gotV6, tt.wantV4, tt.wantV6)
			}
		})
	}
}
