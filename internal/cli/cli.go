// Package cli implements the headless commands used by front-ends that are
// not the TUI — chiefly the Quickshell bar plugin, which polls `status --json`
// and drives connections through `connect` / `disconnect` / `toggle`.
//
// Profiles come from the same ~/.config/openvpn3-tui/config.json the TUI
// writes, so both front-ends always agree on what is available.
package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"openvpn3-tui/internal/config"
	"openvpn3-tui/internal/openvpn"
)

// connectTimeout bounds session-start so a profile that wants interactive
// credentials fails with a diagnostic instead of hanging the caller forever.
const connectTimeout = 30 * time.Second

const usage = `openvpn3-tui — OpenVPN3 profile manager

Usage:
  openvpn3-tui                        Launch the terminal UI
  openvpn3-tui status [--json]        Print connection status
  openvpn3-tui add <path> [name]      Save an OpenVPN profile
  openvpn3-tui connect <profile>      Start a session for a saved profile
  openvpn3-tui disconnect [target]    Stop a session (profile name or session path)
  openvpn3-tui toggle [profile]       Disconnect if connected, otherwise connect

Targets match a profile name, a config path, or a session path. Matching is
case-insensitive and accepts any unambiguous prefix.
`

// Run executes a headless subcommand and returns the process exit code.
// main() calls it only when arguments are present; a bare invocation still
// starts the TUI.
func Run(args []string) int {
	if len(args) == 0 {
		fmt.Fprint(os.Stdout, usage)
		return 0
	}

	switch args[0] {
	case "status":
		return runStatus(os.Stdout, os.Stderr, args[1:])
	case "add":
		return runAdd(os.Stdout, os.Stderr, args[1:])
	case "connect":
		return runConnect(os.Stdout, os.Stderr, args[1:])
	case "disconnect":
		return runDisconnect(os.Stdout, os.Stderr, args[1:])
	case "toggle":
		return runToggle(os.Stdout, os.Stderr, args[1:])
	case "help", "-h", "--help":
		fmt.Fprint(os.Stdout, usage)
		return 0
	case "version", "-v", "--version":
		fmt.Fprintln(os.Stdout, "openvpn3-tui")
		return 0
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n%s", args[0], usage)
		return 2
	}
}

// ---------------------------------------------------------------- JSON model

// Status is the whole world as one document: whether openvpn3 is usable, what
// is running, and what could be started. The bar plugin renders straight from
// this and never shells out to openvpn3 itself.
type Status struct {
	Available bool      `json:"available"`
	Error     string    `json:"error,omitempty"`
	Connected bool      `json:"connected"`
	Sessions  []Session `json:"sessions"`
	Profiles  []Profile `json:"profiles"`
}

// Session is one active openvpn3 session, already merged with its stats and
// the tunnel addresses the kernel assigned to its device.
type Session struct {
	Path       string `json:"path"`
	Name       string `json:"name"`
	Profile    string `json:"profile,omitempty"`
	ConfigPath string `json:"configPath,omitempty"`
	Status     string `json:"status"`
	State      string `json:"state"`
	Device     string `json:"device,omitempty"`
	Remote     string `json:"remote,omitempty"`
	Created    string `json:"created,omitempty"`
	IPv4       string `json:"ipv4,omitempty"`
	IPv6       string `json:"ipv6,omitempty"`
	BytesIn    string `json:"bytesIn,omitempty"`
	BytesOut   string `json:"bytesOut,omitempty"`
	PacketsIn  string `json:"packetsIn,omitempty"`
	PacketsOut string `json:"packetsOut,omitempty"`
}

// Profile is a saved profile plus the live session that is using it, if any.
type Profile struct {
	Name        string `json:"name"`
	Path        string `json:"path"`
	Managed     bool   `json:"managed"`
	Valid       bool   `json:"valid"`
	Connected   bool   `json:"connected"`
	SessionPath string `json:"sessionPath,omitempty"`
	State       string `json:"state,omitempty"`
}

// sessionState collapses openvpn3's free-form status line into the handful of
// values a UI actually branches on.
func sessionState(status string) string {
	s := strings.ToLower(status)
	switch {
	case status == "":
		return "unknown"
	// "Client disconnected" contains "connected", so the negative case has to
	// be tested before the positive one.
	case strings.Contains(s, "disconnect"):
		return "other"
	case strings.Contains(s, "connected"):
		return "connected"
	case strings.Contains(s, "paused"):
		return "paused"
	case strings.Contains(s, "connecting"), strings.Contains(s, "resolv"), strings.Contains(s, "wait"):
		return "connecting"
	default:
		return "other"
	}
}

// ---------------------------------------------------------------- status

func runStatus(stdout, stderr io.Writer, args []string) int {
	asJSON := false
	for _, arg := range args {
		switch arg {
		case "--json", "-j":
			asJSON = true
		default:
			fmt.Fprintf(stderr, "status: unknown flag %q\n", arg)
			return 2
		}
	}

	status := collect()

	if asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(status); err != nil {
			fmt.Fprintf(stderr, "encoding status: %v\n", err)
			return 1
		}
		// A status report always succeeds; `available: false` carries the bad
		// news so a polling caller never has to distinguish exit codes.
		return 0
	}

	if !status.Available {
		fmt.Fprintln(stdout, status.Error)
		return 1
	}
	if len(status.Sessions) == 0 {
		fmt.Fprintln(stdout, "disconnected")
		return 0
	}
	for _, s := range status.Sessions {
		line := fmt.Sprintf("%s — %s", s.Name, s.Status)
		if s.IPv4 != "" {
			line += " (" + s.IPv4 + ")"
		}
		fmt.Fprintln(stdout, line)
	}
	return 0
}

// collect builds the full status document. It never returns an error: a
// missing CLI or a failed listing is reported inside the document so the
// caller can render the problem instead of a blank panel.
func collect() Status {
	status := Status{Sessions: []Session{}, Profiles: []Profile{}}

	cfg, err := config.Load()
	if err != nil {
		cfg = &config.Config{}
	}

	if _, err := exec.LookPath("openvpn3"); err != nil {
		status.Error = "openvpn3 is not installed or not on PATH"
		status.Profiles = describeProfiles(cfg, nil)
		return status
	}
	status.Available = true

	client := openvpn.NewClient()
	sessions, err := client.ListSessions()
	if err != nil {
		status.Available = false
		status.Error = strings.TrimSpace(err.Error())
		status.Profiles = describeProfiles(cfg, nil)
		return status
	}

	for _, s := range sessions {
		entry := Session{
			Path:       s.Path,
			Name:       s.ConfigName,
			ConfigPath: s.ConfigPath,
			Status:     s.Status,
			State:      sessionState(s.Status),
			Device:     s.Device,
			Remote:     s.ConnectedTo,
			Created:    s.Created,
		}
		entry.IPv4, entry.IPv6 = openvpn.TunnelIPs(s.Device)
		if stats, err := client.GetSessionStats(s.Path); err == nil && stats != nil {
			entry.BytesIn = stats.BytesIn
			entry.BytesOut = stats.BytesOut
			entry.PacketsIn = stats.PacketsIn
			entry.PacketsOut = stats.PacketsOut
		}
		if idx := profileForSession(cfg.Profiles, s); idx >= 0 {
			entry.Profile = cfg.Profiles[idx].Name
		}
		if entry.State == "connected" {
			status.Connected = true
		}
		status.Sessions = append(status.Sessions, entry)
	}

	status.Profiles = describeProfiles(cfg, sessions)
	return status
}

func describeProfiles(cfg *config.Config, sessions []openvpn.Session) []Profile {
	valid := cfg.ValidateProfiles()
	out := make([]Profile, 0, len(cfg.Profiles))
	for i, p := range cfg.Profiles {
		entry := Profile{
			Name:    p.Name,
			Path:    p.Path,
			Managed: p.Managed,
			Valid:   i < len(valid) && valid[i],
		}
		if s := sessionForProfile(sessions, p); s != nil {
			entry.Connected = true
			entry.SessionPath = s.Path
			entry.State = sessionState(s.Status)
		}
		out = append(out, entry)
	}
	return out
}

// ---------------------------------------------------------------- matching

// sessionForProfile mirrors the TUI's isProfileInUse rules: prefer the full
// config path, fall back to the basename when openvpn3 has lost track of the
// file, and finally match managed profiles by their reported config name.
func sessionForProfile(sessions []openvpn.Session, profile config.Profile) *openvpn.Session {
	base := strings.TrimSuffix(baseName(profile.Path), ".ovpn")
	for i := range sessions {
		s := &sessions[i]
		if s.ConfigPath != "" && s.ConfigPath == profile.Path {
			return s
		}
		if s.ConfigPath == "" && s.ConfigName == base {
			return s
		}
		if profile.Name != "" && s.ConfigName == profile.Name {
			return s
		}
	}
	return nil
}

func profileForSession(profiles []config.Profile, session openvpn.Session) int {
	for i, p := range profiles {
		if sessionForProfile([]openvpn.Session{session}, p) != nil {
			return i
		}
	}
	return -1
}

func baseName(path string) string {
	if idx := strings.LastIndex(path, "/"); idx != -1 {
		return path[idx+1:]
	}
	return path
}

// resolveProfile maps a user-supplied reference onto exactly one profile.
// Exact matches win outright; only when none exists do we fall back to prefix
// matching, and an ambiguous prefix is an error rather than a coin flip.
func resolveProfile(profiles []config.Profile, ref string) (int, error) {
	needle := strings.TrimSpace(ref)
	if needle == "" {
		if len(profiles) == 1 {
			return 0, nil
		}
		return -1, fmt.Errorf("no profile given (%d saved)", len(profiles))
	}
	lower := strings.ToLower(needle)

	for i, p := range profiles {
		if p.Name == needle || p.Path == needle {
			return i, nil
		}
	}
	for i, p := range profiles {
		if strings.EqualFold(p.Name, needle) {
			return i, nil
		}
		if strings.EqualFold(strings.TrimSuffix(baseName(p.Path), ".ovpn"), needle) {
			return i, nil
		}
	}

	matches := []int{}
	for i, p := range profiles {
		if strings.HasPrefix(strings.ToLower(p.Name), lower) {
			matches = append(matches, i)
		}
	}
	switch len(matches) {
	case 1:
		return matches[0], nil
	case 0:
		return -1, fmt.Errorf("no profile matches %q", ref)
	default:
		names := make([]string, 0, len(matches))
		for _, i := range matches {
			names = append(names, profiles[i].Name)
		}
		return -1, fmt.Errorf("%q is ambiguous: %s", ref, strings.Join(names, ", "))
	}
}

// resolveSessions maps a reference onto the running sessions it names. A
// session path matches itself; anything else is resolved as a profile first
// and then as openvpn3's own config name, so both `disconnect "Work VPN"` and
// `disconnect /net/openvpn/v3/sessions/...` do the obvious thing.
func resolveSessions(sessions []openvpn.Session, profiles []config.Profile, ref string) ([]openvpn.Session, error) {
	needle := strings.TrimSpace(ref)
	if needle == "" {
		if len(sessions) == 0 {
			return nil, fmt.Errorf("no active sessions")
		}
		return sessions, nil
	}

	for _, s := range sessions {
		if s.Path == needle {
			return []openvpn.Session{s}, nil
		}
	}

	if idx, err := resolveProfile(profiles, needle); err == nil {
		if s := sessionForProfile(sessions, profiles[idx]); s != nil {
			return []openvpn.Session{*s}, nil
		}
		return nil, fmt.Errorf("%q is not connected", profiles[idx].Name)
	}

	matched := []openvpn.Session{}
	for _, s := range sessions {
		if strings.EqualFold(s.ConfigName, needle) {
			matched = append(matched, s)
		}
	}
	if len(matched) > 0 {
		return matched, nil
	}
	return nil, fmt.Errorf("no session matches %q", ref)
}

// ---------------------------------------------------------------- actions

// runAdd makes profile creation available to non-terminal front-ends. The
// optional name defaults to the config filename, which keeps a simple picker
// or path-only form useful while still allowing friendly names.
func runAdd(stdout, stderr io.Writer, args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "add: path is required")
		return 2
	}

	profilePath, err := expandProfilePath(args[0])
	if err != nil {
		fmt.Fprintf(stderr, "add: %v\n", err)
		return 1
	}

	info, err := os.Stat(profilePath)
	if err != nil {
		fmt.Fprintf(stderr, "add: config file is not readable: %v\n", err)
		return 1
	}
	if info.IsDir() {
		fmt.Fprintf(stderr, "add: config path is a directory: %s\n", profilePath)
		return 1
	}

	name := strings.TrimSpace(strings.Join(args[1:], " "))
	if name == "" {
		name = strings.TrimSuffix(filepath.Base(profilePath), filepath.Ext(profilePath))
	}
	if name == "" {
		fmt.Fprintln(stderr, "add: profile name is required")
		return 2
	}

	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(stderr, "add: loading config: %v\n", err)
		return 1
	}
	for _, profile := range cfg.Profiles {
		if strings.EqualFold(profile.Name, name) {
			fmt.Fprintf(stderr, "add: a profile named %q already exists\n", profile.Name)
			return 1
		}
		if !profile.Managed && filepath.Clean(profile.Path) == profilePath {
			fmt.Fprintf(stderr, "add: config file is already saved as %q\n", profile.Name)
			return 1
		}
	}

	cfg.AddProfile(name, profilePath)
	if err := cfg.Save(); err != nil {
		fmt.Fprintf(stderr, "add: saving config: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "added profile %s\n", name)
	return 0
}

func expandProfilePath(value string) (string, error) {
	path := strings.TrimSpace(value)
	if path == "" {
		return "", fmt.Errorf("path is required")
	}
	if path == "~" || strings.HasPrefix(path, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("expanding home directory: %w", err)
		}
		if path == "~" {
			path = home
		} else {
			path = filepath.Join(home, strings.TrimPrefix(path, "~/"))
		}
	} else if strings.HasPrefix(path, "~") {
		return "", fmt.Errorf("only ~/ paths are supported")
	}

	abs, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("resolving path: %w", err)
	}
	return filepath.Clean(abs), nil
}

func runConnect(stdout, stderr io.Writer, args []string) int {
	ref, timeout, code := parseActionArgs(stderr, "connect", args)
	if code != 0 {
		return code
	}

	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(stderr, "loading config: %v\n", err)
		return 1
	}
	if len(cfg.Profiles) == 0 {
		fmt.Fprintln(stderr, "no saved profiles — add one in the TUI first")
		return 1
	}

	idx, err := resolveProfile(cfg.Profiles, ref)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	profile := cfg.Profiles[idx]

	valid := cfg.ValidateProfiles()
	if idx < len(valid) && !valid[idx] {
		fmt.Fprintf(stderr, "config file not found: %s\n", profile.Path)
		return 1
	}

	client := openvpn.NewClient()
	if sessions, err := client.ListSessions(); err == nil {
		if s := sessionForProfile(sessions, profile); s != nil {
			fmt.Fprintf(stdout, "%s is already connected\n", profile.Name)
			return 0
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	if err := client.Connect(ctx, profile.Path); err != nil {
		fmt.Fprintf(stderr, "connecting to %s: %v\n", profile.Name, err)
		return 1
	}
	fmt.Fprintf(stdout, "connected to %s\n", profile.Name)
	return 0
}

func runDisconnect(stdout, stderr io.Writer, args []string) int {
	ref, _, code := parseActionArgs(stderr, "disconnect", args)
	if code != 0 {
		return code
	}

	cfg, err := config.Load()
	if err != nil {
		cfg = &config.Config{}
	}

	client := openvpn.NewClient()
	sessions, err := client.ListSessions()
	if err != nil {
		fmt.Fprintf(stderr, "listing sessions: %v\n", err)
		return 1
	}

	targets, err := resolveSessions(sessions, cfg.Profiles, ref)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}

	failed := false
	for _, s := range targets {
		if err := client.Disconnect(s.Path); err != nil {
			fmt.Fprintf(stderr, "disconnecting %s: %v\n", s.ConfigName, err)
			failed = true
			continue
		}
		fmt.Fprintf(stdout, "disconnected %s\n", s.ConfigName)
	}
	if failed {
		return 1
	}
	return 0
}

// runToggle is what the bar widget's switch and right-click call: one command
// whose meaning depends on the current state, so the caller never has to read
// status first and race with it.
func runToggle(stdout, stderr io.Writer, args []string) int {
	ref, _, code := parseActionArgs(stderr, "toggle", args)
	if code != 0 {
		return code
	}

	cfg, err := config.Load()
	if err != nil {
		cfg = &config.Config{}
	}

	client := openvpn.NewClient()
	sessions, err := client.ListSessions()
	if err != nil {
		fmt.Fprintf(stderr, "listing sessions: %v\n", err)
		return 1
	}

	// With a target named, toggle just that profile. Without one, any running
	// session means "turn it off"; nothing running means "turn the only (or
	// named) profile on".
	if ref != "" {
		if idx, err := resolveProfile(cfg.Profiles, ref); err == nil {
			if sessionForProfile(sessions, cfg.Profiles[idx]) != nil {
				return runDisconnect(stdout, stderr, []string{ref})
			}
			return runConnect(stdout, stderr, []string{ref})
		}
	}

	if len(sessions) > 0 {
		return runDisconnect(stdout, stderr, nil)
	}
	return runConnect(stdout, stderr, []string{ref})
}

// parseActionArgs pulls an optional --timeout out of the argument list and
// joins the rest into a single target reference, so profile names with spaces
// work quoted or bare.
func parseActionArgs(stderr io.Writer, command string, args []string) (ref string, timeout time.Duration, code int) {
	timeout = connectTimeout
	words := []string{}

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--timeout":
			if i+1 >= len(args) {
				fmt.Fprintf(stderr, "%s: --timeout needs a value in seconds\n", command)
				return "", 0, 2
			}
			i++
			seconds, err := time.ParseDuration(args[i] + "s")
			if err != nil || seconds <= 0 {
				fmt.Fprintf(stderr, "%s: invalid --timeout %q\n", command, args[i])
				return "", 0, 2
			}
			timeout = seconds
		case strings.HasPrefix(arg, "--timeout="):
			seconds, err := time.ParseDuration(strings.TrimPrefix(arg, "--timeout=") + "s")
			if err != nil || seconds <= 0 {
				fmt.Fprintf(stderr, "%s: invalid %q\n", command, arg)
				return "", 0, 2
			}
			timeout = seconds
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "%s: unknown flag %q\n", command, arg)
			return "", 0, 2
		default:
			words = append(words, arg)
		}
	}

	return strings.Join(words, " "), timeout, 0
}
