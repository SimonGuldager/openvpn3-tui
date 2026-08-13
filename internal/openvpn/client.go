package openvpn

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os/exec"
	"strconv"
	"strings"
)

// Session represents an active OpenVPN3 session
type Session struct {
	Path        string
	ConfigName  string // display name, basename without .ovpn
	ConfigPath  string // full config path as reported by openvpn3
	Created     string
	Owner       string
	Status      string
	Device      string
	ConnectedTo string
}

// SessionStats holds statistics for a session
type SessionStats struct {
	BytesIn    string
	BytesOut   string
	PacketsIn  string
	PacketsOut string
}

// Client wraps the openvpn3 CLI commands
type Client struct{}

// NewClient creates a new OpenVPN3 client wrapper
func NewClient() *Client {
	return &Client{}
}

// run executes an openvpn3 command and returns stdout. On failure, stderr is
// folded into the returned error so callers get a usable diagnostic.
func run(args ...string) ([]byte, error) {
	return runCtx(context.Background(), args...)
}

// runCtx is run bound to a context — use it for operations that may block on
// interactive input (session-start on auth-user-pass profiles).
func runCtx(ctx context.Context, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "openvpn3", args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return nil, fmt.Errorf("timed out (openvpn3 may be waiting for interactive auth — this profile likely needs credentials the TUI can't yet supply)")
		}
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = strings.TrimSpace(stdout.String())
		}
		if msg != "" {
			return nil, fmt.Errorf("%w: %s", err, msg)
		}
		return nil, err
	}
	return stdout.Bytes(), nil
}

// Config describes an openvpn3-managed configuration profile.
type Config struct {
	Name string
	Path string // D-Bus path
}

// ListConfigs returns the configurations known to openvpn3 (those previously
// imported with `openvpn3 config-import`). Uses --json (supported since v1).
func (c *Client) ListConfigs() ([]Config, error) {
	output, err := run("configs-list", "--json")
	if err != nil {
		return nil, err
	}
	return parseConfigsList(output)
}

func parseConfigsList(output []byte) ([]Config, error) {
	trimmed := bytes.TrimSpace(output)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("{}")) {
		return nil, nil
	}
	var raw map[string]struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(trimmed, &raw); err != nil {
		return nil, fmt.Errorf("parsing configs-list json: %w", err)
	}
	out := make([]Config, 0, len(raw))
	for path, entry := range raw {
		if entry.Name == "" {
			continue
		}
		out = append(out, Config{Name: entry.Name, Path: path})
	}
	return out, nil
}

// ListSessions returns all active VPN sessions
func (c *Client) ListSessions() ([]Session, error) {
	output, err := run("sessions-list")
	if err != nil {
		return nil, err
	}
	return parseSessionsList(output), nil
}

// parseSessionsList parses the output of 'openvpn3 sessions-list'
func parseSessionsList(output []byte) []Session {
	var sessions []Session
	var current *Session

	scanner := bufio.NewScanner(bytes.NewReader(output))
	for scanner.Scan() {
		line := scanner.Text()

		if strings.HasPrefix(strings.TrimSpace(line), "---") {
			continue
		}

		if strings.Contains(line, "Path:") {
			if current != nil {
				sessions = append(sessions, *current)
			}
			current = &Session{}
			current.Path = extractValue(line, "Path:")
			continue
		}
		if current == nil {
			continue
		}

		if strings.Contains(line, "Created:") {
			current.Created = extractValue(line, "Created:")
		}
		if strings.Contains(line, "Owner:") {
			current.Owner = extractValue(line, "Owner:")
		}
		if strings.Contains(line, "Device:") {
			current.Device = extractValue(line, "Device:")
		}
		if strings.Contains(line, "Config name:") {
			raw := extractValue(line, "Config name:")
			if idx := strings.Index(raw, "(Config not available)"); idx != -1 {
				raw = strings.TrimSpace(raw[:idx])
			}
			current.ConfigPath = raw
			display := raw
			if lastSlash := strings.LastIndex(display, "/"); lastSlash != -1 {
				display = display[lastSlash+1:]
			}
			current.ConfigName = strings.TrimSuffix(display, ".ovpn")
		}
		if strings.Contains(line, "Connected to:") {
			current.ConnectedTo = extractValue(line, "Connected to:")
		}
		if strings.Contains(line, "Status:") {
			current.Status = extractValue(line, "Status:")
		}
	}

	if current != nil {
		sessions = append(sessions, *current)
	}

	return sessions
}

// extractValue extracts the value after a key from a line. The openvpn3 output
// packs multiple "Key: Value" pairs on the same line separated by whitespace,
// so we stop the value at the next "Capital...:" token.
func extractValue(line, key string) string {
	idx := strings.Index(line, key)
	if idx == -1 {
		return ""
	}
	rest := line[idx+len(key):]

	for i := 0; i < len(rest); i++ {
		if rest[i] != ' ' || i == 0 {
			continue
		}
		trimmed := strings.TrimLeft(rest[i:], " ")
		if len(trimmed) == 0 || trimmed[0] < 'A' || trimmed[0] > 'Z' {
			continue
		}
		if colonIdx := strings.Index(trimmed, ":"); colonIdx > 0 && colonIdx < 20 {
			return strings.TrimSpace(rest[:i])
		}
	}
	return strings.TrimSpace(rest)
}

// GetSessionStats returns statistics for a given session path. Uses the
// --json output (supported by session-stats since 2018) so we don't have to
// parse the dot-padded plain-text format.
func (c *Client) GetSessionStats(sessionPath string) (*SessionStats, error) {
	output, err := run("session-stats", "--path", sessionPath, "--json")
	if err != nil {
		return nil, err
	}
	return parseSessionStats(output)
}

// parseSessionStats parses the JSON output of 'openvpn3 session-stats --json'.
func parseSessionStats(output []byte) (*SessionStats, error) {
	var raw struct {
		BytesIn    int64 `json:"BYTES_IN"`
		BytesOut   int64 `json:"BYTES_OUT"`
		PacketsIn  int64 `json:"PACKETS_IN"`
		PacketsOut int64 `json:"PACKETS_OUT"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(output), &raw); err != nil {
		return nil, fmt.Errorf("parsing session-stats json: %w", err)
	}
	return &SessionStats{
		BytesIn:    formatBytes(raw.BytesIn),
		BytesOut:   formatBytes(raw.BytesOut),
		PacketsIn:  strconv.FormatInt(raw.PacketsIn, 10),
		PacketsOut: strconv.FormatInt(raw.PacketsOut, 10),
	}, nil
}

// formatBytes converts a byte count to human readable form.
func formatBytes(n int64) string {
	const (
		KB = 1024
		MB = KB * 1024
		GB = MB * 1024
	)
	switch {
	case n >= GB:
		return fmt.Sprintf("%.2f GB", float64(n)/GB)
	case n >= MB:
		return fmt.Sprintf("%.2f MB", float64(n)/MB)
	case n >= KB:
		return fmt.Sprintf("%.2f KB", float64(n)/KB)
	default:
		return fmt.Sprintf("%d B", n)
	}
}

// TunnelIPs returns the IPv4 and IPv6 addresses assigned to the tun device.
// Either may be empty if not present.
func TunnelIPs(device string) (ipv4, ipv6 string) {
	if device == "" {
		return "", ""
	}
	iface, err := net.InterfaceByName(device)
	if err != nil {
		return "", ""
	}
	addrs, err := iface.Addrs()
	if err != nil {
		return "", ""
	}
	return pickTunnelIPs(addrs)
}

// pickTunnelIPs selects the addresses actually assigned by the VPN. The kernel
// gives every tun device a link-local IPv6 of its own, so reporting the first
// non-IPv4 address labels "fe80::…" as the tunnel's address on every
// IPv4-only VPN — which is both wrong and indistinguishable from a real one.
func pickTunnelIPs(addrs []net.Addr) (ipv4, ipv6 string) {
	for _, a := range addrs {
		ipnet, ok := a.(*net.IPNet)
		if !ok {
			continue
		}
		if ipnet.IP.IsLinkLocalUnicast() {
			continue
		}
		if v4 := ipnet.IP.To4(); v4 != nil {
			if ipv4 == "" {
				ipv4 = v4.String()
			}
		} else if ipv6 == "" {
			ipv6 = ipnet.IP.String()
		}
	}
	return ipv4, ipv6
}

// Connect starts a new VPN session with the given config file, bounded by ctx.
// If the session requires interactive credentials that the TUI can't supply,
// the command will block until ctx is canceled (typically by timeout).
func (c *Client) Connect(ctx context.Context, configPath string) error {
	_, err := runCtx(ctx, "session-start", "--config", configPath)
	return err
}

// Restart disconnects and reconnects an existing session.
func (c *Client) Restart(sessionPath string) error {
	_, err := run("session-manage", "--path", sessionPath, "--restart")
	return err
}

// Disconnect terminates a VPN session
func (c *Client) Disconnect(sessionPath string) error {
	_, err := run("session-manage", "--path", sessionPath, "--disconnect")
	return err
}

// Pause pauses a VPN session
func (c *Client) Pause(sessionPath string) error {
	_, err := run("session-manage", "--path", sessionPath, "--pause")
	return err
}

// Resume resumes a paused VPN session
func (c *Client) Resume(sessionPath string) error {
	_, err := run("session-manage", "--path", sessionPath, "--resume")
	return err
}

// StreamLog starts `openvpn3 log --session-path <path>` and returns a channel
// of log lines. The stream is terminated by canceling ctx.
func (c *Client) StreamLog(ctx context.Context, sessionPath string) (<-chan string, error) {
	cmd := exec.CommandContext(ctx, "openvpn3", "log", "--session-path", sessionPath)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	cmd.Stderr = cmd.Stdout
	if err := cmd.Start(); err != nil {
		return nil, err
	}

	ch := make(chan string, 64)
	go func() {
		defer close(ch)
		reader := bufio.NewReader(stdout)
		for {
			line, err := reader.ReadString('\n')
			if line != "" {
				select {
				case ch <- strings.TrimRight(line, "\r\n"):
				case <-ctx.Done():
					_ = cmd.Process.Kill()
					return
				}
			}
			if err != nil {
				if err != io.EOF {
					select {
					case ch <- fmt.Sprintf("log stream ended: %v", err):
					case <-ctx.Done():
					}
				}
				_ = cmd.Wait()
				return
			}
		}
	}()
	return ch, nil
}
