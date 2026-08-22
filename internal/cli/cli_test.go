package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"openvpn3-tui/internal/config"
	"openvpn3-tui/internal/openvpn"
)

func TestRunAdd(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	configPath := filepath.Join(home, "work vpn.ovpn")
	if err := os.WriteFile(configPath, []byte("client\n"), 0600); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	if code := runAdd(&stdout, &stderr, []string{configPath, "Work", "VPN"}); code != 0 {
		t.Fatalf("runAdd returned %d: %s", code, stderr.String())
	}
	if got := stdout.String(); !strings.Contains(got, "added profile Work VPN") {
		t.Fatalf("unexpected stdout: %q", got)
	}

	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Profiles) != 1 {
		t.Fatalf("got %d profiles, want 1", len(cfg.Profiles))
	}
	if cfg.Profiles[0].Name != "Work VPN" || cfg.Profiles[0].Path != configPath {
		t.Fatalf("unexpected profile: %+v", cfg.Profiles[0])
	}

	stdout.Reset()
	stderr.Reset()
	if code := runAdd(&stdout, &stderr, []string{configPath, "Another"}); code != 1 {
		t.Fatalf("duplicate runAdd returned %d, want 1", code)
	}
	if !strings.Contains(stderr.String(), "already saved") {
		t.Fatalf("unexpected duplicate error: %q", stderr.String())
	}
}

func TestRunAddDefaultsNameAndExpandsHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	configPath := filepath.Join(home, "personal.ovpn")
	if err := os.WriteFile(configPath, nil, 0600); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	if code := runAdd(&stdout, &stderr, []string{"~/personal.ovpn"}); code != 0 {
		t.Fatalf("runAdd returned %d: %s", code, stderr.String())
	}

	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Profiles) != 1 || cfg.Profiles[0].Name != "personal" || cfg.Profiles[0].Path != configPath {
		t.Fatalf("unexpected profiles: %+v", cfg.Profiles)
	}
}

func TestRunAddRejectsUnreadablePath(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	var stdout, stderr bytes.Buffer
	if code := runAdd(&stdout, &stderr, []string{"~/missing.ovpn", "Missing"}); code != 1 {
		t.Fatalf("runAdd returned %d, want 1", code)
	}
	if !strings.Contains(stderr.String(), "not readable") {
		t.Fatalf("unexpected error: %q", stderr.String())
	}
}

func TestSessionState(t *testing.T) {
	tests := []struct {
		status string
		want   string
	}{
		{"Connection, Client connected", "connected"},
		{"Connection, Connection paused", "paused"},
		{"Connection, Client connecting", "connecting"},
		{"Connection, Resolving remote", "connecting"},
		{"Connection, Client disconnected", "other"},
		{"", "unknown"},
	}
	for _, tt := range tests {
		if got := sessionState(tt.status); got != tt.want {
			t.Errorf("sessionState(%q) = %q, want %q", tt.status, got, tt.want)
		}
	}
}

func TestSessionForProfile(t *testing.T) {
	sessions := []openvpn.Session{
		{Path: "/s/1", ConfigPath: "/home/u/work.ovpn", ConfigName: "work"},
		{Path: "/s/2", ConfigPath: "", ConfigName: "home"},
		{Path: "/s/3", ConfigPath: "", ConfigName: "Client VPN"},
	}

	tests := []struct {
		name     string
		profile  config.Profile
		wantPath string
	}{
		{"full path wins", config.Profile{Name: "Work", Path: "/home/u/work.ovpn"}, "/s/1"},
		{"basename fallback for orphaned session", config.Profile{Name: "Home", Path: "/elsewhere/home.ovpn"}, "/s/2"},
		{"managed profile matches by name", config.Profile{Name: "Client VPN", Path: "Client VPN", Managed: true}, "/s/3"},
		{"no match", config.Profile{Name: "Other", Path: "/home/u/other.ovpn"}, ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := sessionForProfile(sessions, tt.profile)
			if tt.wantPath == "" {
				if got != nil {
					t.Fatalf("expected no session, got %s", got.Path)
				}
				return
			}
			if got == nil {
				t.Fatalf("expected session %s, got none", tt.wantPath)
			}
			if got.Path != tt.wantPath {
				t.Errorf("got session %s, want %s", got.Path, tt.wantPath)
			}
		})
	}
}

func TestResolveProfile(t *testing.T) {
	profiles := []config.Profile{
		{Name: "Work VPN", Path: "/home/u/work.ovpn"},
		{Name: "Work Backup", Path: "/home/u/backup.ovpn"},
		{Name: "Home", Path: "/home/u/home-server.ovpn"},
	}

	tests := []struct {
		name    string
		ref     string
		want    int
		wantErr string
	}{
		{"exact name", "Work VPN", 0, ""},
		{"exact path", "/home/u/backup.ovpn", 1, ""},
		{"case insensitive", "home", 2, ""},
		{"config basename", "home-server", 2, ""},
		{"unique prefix", "Work V", 0, ""},
		// "Work" would be ambiguous by prefix, but it exactly names work.ovpn,
		// and an exact match always beats a prefix scan.
		{"exact basename beats ambiguous prefix", "Work", 0, ""},
		{"ambiguous prefix", "Wor", -1, "ambiguous"},
		{"unknown", "nope", -1, "no profile matches"},
		{"empty with several profiles", "", -1, "no profile given"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := resolveProfile(profiles, tt.ref)
			if tt.wantErr != "" {
				if err == nil {
					t.Fatalf("expected error containing %q, got index %d", tt.wantErr, got)
				}
				if !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("error %q does not contain %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tt.want {
				t.Errorf("got index %d, want %d", got, tt.want)
			}
		})
	}
}

func TestResolveProfileEmptyRefWithSingleProfile(t *testing.T) {
	profiles := []config.Profile{{Name: "Only", Path: "/home/u/only.ovpn"}}
	got, err := resolveProfile(profiles, "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != 0 {
		t.Errorf("got index %d, want 0", got)
	}
}

func TestResolveSessions(t *testing.T) {
	profiles := []config.Profile{
		{Name: "Work VPN", Path: "/home/u/work.ovpn"},
		{Name: "Home", Path: "/home/u/home.ovpn"},
	}
	sessions := []openvpn.Session{
		{Path: "/s/1", ConfigPath: "/home/u/work.ovpn", ConfigName: "work"},
	}

	t.Run("session path", func(t *testing.T) {
		got, err := resolveSessions(sessions, profiles, "/s/1")
		if err != nil || len(got) != 1 || got[0].Path != "/s/1" {
			t.Fatalf("got %v, err %v", got, err)
		}
	})

	t.Run("profile name", func(t *testing.T) {
		got, err := resolveSessions(sessions, profiles, "Work VPN")
		if err != nil || len(got) != 1 || got[0].Path != "/s/1" {
			t.Fatalf("got %v, err %v", got, err)
		}
	})

	t.Run("known profile that is not connected", func(t *testing.T) {
		_, err := resolveSessions(sessions, profiles, "Home")
		if err == nil || !strings.Contains(err.Error(), "not connected") {
			t.Fatalf("expected not-connected error, got %v", err)
		}
	})

	t.Run("openvpn3 config name", func(t *testing.T) {
		got, err := resolveSessions(sessions, nil, "work")
		if err != nil || len(got) != 1 {
			t.Fatalf("got %v, err %v", got, err)
		}
	})

	t.Run("empty ref returns every session", func(t *testing.T) {
		got, err := resolveSessions(sessions, profiles, "")
		if err != nil || len(got) != 1 {
			t.Fatalf("got %v, err %v", got, err)
		}
	})

	t.Run("empty ref with nothing running", func(t *testing.T) {
		_, err := resolveSessions(nil, profiles, "")
		if err == nil || !strings.Contains(err.Error(), "no active sessions") {
			t.Fatalf("expected no-sessions error, got %v", err)
		}
	})
}

func TestParseActionArgs(t *testing.T) {
	var sink strings.Builder

	t.Run("joins bare words into one reference", func(t *testing.T) {
		ref, timeout, code := parseActionArgs(&sink, "connect", []string{"Work", "VPN"})
		if code != 0 {
			t.Fatalf("unexpected exit code %d", code)
		}
		if ref != "Work VPN" {
			t.Errorf("got ref %q, want %q", ref, "Work VPN")
		}
		if timeout != connectTimeout {
			t.Errorf("got timeout %v, want default %v", timeout, connectTimeout)
		}
	})

	t.Run("timeout flag", func(t *testing.T) {
		ref, timeout, code := parseActionArgs(&sink, "connect", []string{"--timeout", "5", "Home"})
		if code != 0 || ref != "Home" || timeout != 5*time.Second {
			t.Fatalf("ref=%q timeout=%v code=%d", ref, timeout, code)
		}
	})

	t.Run("inline timeout flag", func(t *testing.T) {
		_, timeout, code := parseActionArgs(&sink, "connect", []string{"--timeout=90"})
		if code != 0 || timeout != 90*time.Second {
			t.Fatalf("timeout=%v code=%d", timeout, code)
		}
	})

	t.Run("rejects unknown flags", func(t *testing.T) {
		if _, _, code := parseActionArgs(&sink, "connect", []string{"--wat"}); code != 2 {
			t.Errorf("got exit code %d, want 2", code)
		}
	})

	t.Run("rejects a bad timeout", func(t *testing.T) {
		if _, _, code := parseActionArgs(&sink, "connect", []string{"--timeout", "soon"}); code != 2 {
			t.Errorf("got exit code %d, want 2", code)
		}
	})
}
