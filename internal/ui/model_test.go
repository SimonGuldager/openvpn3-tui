package ui

import (
	"testing"

	"openvpn3-tui/internal/openvpn"
)

func TestBaseName(t *testing.T) {
	cases := map[string]string{
		"/foo/bar/baz.ovpn": "baz.ovpn",
		"baz.ovpn":          "baz.ovpn",
		"":                  "",
		"/":                 "",
	}
	for in, want := range cases {
		if got := baseName(in); got != want {
			t.Errorf("baseName(%q) = %q; want %q", in, got, want)
		}
	}
}

func TestVisibleWindow(t *testing.T) {
	cases := []struct {
		name                   string
		total, cursor, cap     int
		wantStart, wantEnd     int
	}{
		{"all visible", 3, 1, 10, 0, 3},
		{"cursor near top", 20, 2, 10, 0, 10},
		{"cursor in middle", 20, 10, 10, 5, 15},
		{"cursor near end", 20, 19, 10, 10, 20},
		{"exact fit", 10, 0, 10, 0, 10},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s, e := visibleWindow(tc.total, tc.cursor, tc.cap)
			if s != tc.wantStart || e != tc.wantEnd {
				t.Errorf("visibleWindow(%d,%d,%d) = (%d,%d); want (%d,%d)",
					tc.total, tc.cursor, tc.cap, s, e, tc.wantStart, tc.wantEnd)
			}
			if tc.cursor >= 0 && tc.cursor < tc.total {
				if tc.cursor < s || tc.cursor >= e {
					t.Errorf("cursor %d not in window [%d, %d)", tc.cursor, s, e)
				}
			}
		})
	}
}

func TestIsProfileConnected(t *testing.T) {
	m := Model{
		sessions: []openvpn.Session{
			{ConfigPath: "/home/u/vpn/work.ovpn", ConfigName: "work"},
			{ConfigPath: "", ConfigName: "orphan"},
		},
	}

	if !m.isProfileConnected("/home/u/vpn/work.ovpn") {
		t.Error("should match by full path")
	}
	if m.isProfileConnected("/somewhere/else/work.ovpn") {
		t.Error("basename collision must not match when ConfigPath is set")
	}
	if !m.isProfileConnected("/tmp/orphan.ovpn") {
		t.Error("should fall back to basename when ConfigPath empty")
	}
	if m.isProfileConnected("/tmp/other.ovpn") {
		t.Error("non-matching basename should not match")
	}
}
