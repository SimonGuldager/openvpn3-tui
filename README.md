# OpenVPN3 TUI

A terminal user interface for managing OpenVPN3 connections on Linux.

![OpenVPN3 TUI](https://img.shields.io/badge/TUI-Bubbletea-blue)
![License](https://img.shields.io/badge/license-MIT-green)
![Platform](https://img.shields.io/badge/platform-Linux-lightgrey)

## Features

- **Profile Management** - Save, edit, filter, and organize `.ovpn` configuration files with friendly names
- **Import from openvpn3** - One-keystroke import of configs already known to `openvpn3 configs-list`
- **Session Control** - Connect, disconnect, pause, resume, reconnect, and monitor active VPN sessions
- **Live Statistics** - Auto-refreshing connection stats with real tunnel IP (v4/v6), device, remote, bytes/packets
- **Live Logs** - Stream `openvpn3 log` events for the selected session inside the TUI
- **Path Autocomplete** - Tab-completion when adding new profiles, with selection retained across keystrokes
- **Duplicate Prevention** - Prevents connecting to the same VPN twice
- **Theme Support** - Integrates with [Omarchy](https://omarchy.org/) themes *and* reacts to direct edits of `theme.toml`, with hot-reload
- **Headless CLI** - `status --json`, `connect`, `disconnect`, `toggle` for scripts and bars
- **Omarchy Bar Widget** - Native Quickshell plugin for [Omarchy](https://omarchy.org/) Quattro (see [`quickshell/`](quickshell/))
- **Waybar Integration** - Optional status indicator for your bar

## Screenshots

```
OpenVPN3 TUI
Profiles  Sessions

> Work VPN [connected]
  Home Server
  Client VPN (managed)

tab: switch • j/k: nav • enter: connect • a: add • e: edit • i: import • /: filter • d: delete • r: refresh • q: quit
```

## Installation

### Prerequisites

- [OpenVPN3 Linux](https://openvpn.net/cloud-docs/openvpn-3-client-for-linux/) installed and configured
- Go 1.25+ (for building from source)

### Build from source

```bash
git clone https://github.com/SimonGuldager/openvpn3-tui.git
cd openvpn3-tui
go build -o openvpn3-tui .
```

### Install

```bash
# User-local installation (recommended)
cp openvpn3-tui ~/.local/bin/

# Or system-wide
sudo cp openvpn3-tui /usr/local/bin/
```

## Usage

```bash
openvpn3-tui
```

### Keybindings

Global:

| Key | Action |
|-----|--------|
| `Tab` | Switch between Profiles and Sessions |
| `j` / `k` or `↓` / `↑` | Navigate list |
| `r` | Refresh sessions |
| `q` / `Ctrl+C` | Quit |

Profiles view:

| Key | Action |
|-----|--------|
| `Enter` | Connect to selected profile |
| `a` | Add new profile (path + friendly name) |
| `e` | Edit selected profile (pre-filled) |
| `i` | Import configs known to `openvpn3 configs-list` |
| `/` | Filter profiles by name (Esc clears) |
| `d` | Delete profile (with confirmation) |

Sessions view:

| Key | Action |
|-----|--------|
| `Enter` / `s` | Show statistics for selected session |
| `p` | Pause session |
| `P` | Resume paused session |
| `R` | Reconnect (disconnect + reconnect) |
| `l` | Open live log stream (Esc / `l` to close, `c` to clear) |
| `d` | Disconnect session (with confirmation) |

Profile lists auto-scroll to keep the selection in view on short terminals, and status/error messages self-expire after a few seconds.

### Headless commands

Arguments turn the binary into a one-shot CLI instead of the TUI. This is what
the [Omarchy bar widget](quickshell/) is built on, and it works just as well in
a script or a bar of your own.

```bash
openvpn3-tui status              # one line per session, or "disconnected"
openvpn3-tui status --json       # sessions + profiles + live stats as JSON
openvpn3-tui add ~/vpn/work.ovpn "Work VPN"
openvpn3-tui connect "Work VPN"  # start a session for a saved profile
openvpn3-tui disconnect          # stop every session
openvpn3-tui disconnect "Work VPN"
openvpn3-tui toggle              # disconnect if connected, else connect
```

Targets match a profile name, a config path, a config basename, or a session
path; matching is case-insensitive and accepts any unambiguous prefix.
`connect` takes `--timeout <seconds>` (default 30).

`add` verifies the file, expands `~/`, and stores an absolute path. The name
is optional; when omitted it defaults to the config filename without its
extension. Existing names and config paths are rejected to keep targets
unambiguous.

`status --json` always exits 0 — a missing `openvpn3` or a failed listing is
reported as `"available": false` with an `"error"` string, so a polling caller
can render the problem instead of guessing from an exit code.

### Adding Profiles

1. Press `a` in the TUI, or use the + button in the Quickshell panel
2. Type the path to your `.ovpn` file (supports `~` and tab-completion)
3. Provide a friendly name (Quickshell defaults it from the filename)
4. The profile is saved and ready to use

Profiles are stored in `~/.config/openvpn3-tui/config.json`.

### Editing Profiles

Press `e` on a profile to edit its path and/or name. The add flow is pre-filled with the current values.

### Importing from openvpn3

If you've already used `openvpn3 config-import …` outside the TUI, press `i` on the Profiles view. Every known config that isn't already a profile is added as a *managed* profile (rendered with a `(managed)` suffix). Managed profiles reference openvpn3's own storage by name rather than a filesystem path, so they remain valid even after you remove the original `.ovpn` file.

### Filtering

Press `/` to filter profiles by name. Typing updates the list live; `Enter` keeps the filter applied, `Esc` clears it.

### Session actions

From the Sessions view, you can `p` pause, `P` resume, `R` reconnect (disconnect+reconnect), or `l` open a live log stream that tails `openvpn3 log` events for the selected session.

### Auth-gated profiles

This TUI cannot supply interactive credentials (username/password, MFA, web auth). Connect attempts time out after 30 seconds with a clear error if openvpn3 is waiting for input. For profiles that require interactive auth, start the session via a browser login or run `openvpn3 session-start` directly; once the session is established the TUI can manage it normally.

## Theme Support

OpenVPN3 TUI supports theming via a simple TOML configuration file.

### Theme File Location

```
~/.config/openvpn3-tui/theme.toml
```

### Theme Format

```toml
accent = "#89b4fa"
foreground = "#cdd6f4"
background = "#1e1e2e"
selection_foreground = "#1e1e2e"
selection_background = "#89b4fa"

success = "#a6e3a1"
warning = "#f9e2af"
error = "#f38ba8"
muted = "#585b70"
```

Direct edits to `~/.config/openvpn3-tui/theme.toml` are picked up live — no restart needed.

### Omarchy Integration

For [Omarchy](https://omarchy.org/) users, theme integration is automatic. Run
[`scripts/setup-omarchy.sh`](scripts/setup-omarchy.sh) to automate this section
along with building/installing the binary and registering the
[bar widget](#omarchy-bar-widget) below — it's idempotent, so re-running it
after an update is safe. Otherwise, do it by hand:

1. Create the template file `~/.config/omarchy/themed/openvpn3-tui.toml.tpl`:

```toml
accent = "{{ accent }}"
foreground = "{{ foreground }}"
background = "{{ background }}"
selection_foreground = "{{ selection_foreground }}"
selection_background = "{{ accent }}"

success = "{{ color2 }}"
warning = "{{ color3 }}"
error = "{{ color1 }}"
muted = "{{ color8 }}"
```

2. Create a symlink:

```bash
mkdir -p ~/.config/openvpn3-tui
ln -sf ~/.config/omarchy/current/theme/openvpn3-tui.toml ~/.config/openvpn3-tui/theme.toml
```

3. Apply your current theme to generate the file:

```bash
omarchy-theme-set "$(omarchy-theme-current)"
```

The TUI will hot-reload colors when the theme changes.

## Omarchy Bar Widget

On [Omarchy](https://omarchy.org/) Quattro, [`quickshell/`](quickshell/) is a
native shell plugin: a shield in the bar, a click-to-connect panel, and live
tunnel stats — all themed by whatever Omarchy theme is active.

```bash
ln -sfn "$PWD/quickshell" ~/.config/omarchy/plugins/simonguldager.openvpn3
omarchy-shell shell rescanPlugins
omarchy plugin enable simonguldager.openvpn3
```

It uses `openvpn3-tui status --json` as its backend, so the panel and the TUI
share one profile list. See [`quickshell/README.md`](quickshell/README.md) for
settings, keyboard shortcuts, and IPC.

## Waybar Integration

If you are not on Omarchy Quattro, add a VPN status indicator to your Waybar:

### Status Script

Create `~/.local/bin/openvpn3-waybar-status`:

```bash
#!/bin/bash
sessions=$(openvpn3 sessions-list 2>/dev/null)
count=$(echo "$sessions" | grep -c "Path:" || true)

if [[ $count -gt 0 ]]; then
    configs=$(echo "$sessions" | grep "Config name:" | sed 's/.*Config name:[[:space:]]*//' | \
        sed 's/(Config not available)//' | while read -r line; do
        basename "$line" .ovpn 2>/dev/null
    done | paste -sd ',' | sed 's/,/, /g')

    tooltip="VPN Connected: $configs"
    echo "{\"text\": \"󰌆\", \"tooltip\": \"$tooltip\", \"class\": \"connected\"}"
else
    echo "{\"text\": \"󰌊\", \"tooltip\": \"VPN Disconnected\", \"class\": \"disconnected\"}"
fi
```

```bash
chmod +x ~/.local/bin/openvpn3-waybar-status
```

### Waybar Config

Add to `~/.config/waybar/config.jsonc`:

```jsonc
"custom/openvpn": {
    "exec": "/path/to/openvpn3-waybar-status",
    "return-type": "json",
    "format": "{}",
    "interval": 5,
    "on-click": "openvpn3-tui",  // or your preferred launcher
    "tooltip": true
}
```

Add to `~/.config/waybar/style.css`:

```css
#custom-openvpn {
    min-width: 12px;
    margin: 0 7.5px;
}

#custom-openvpn.connected {
    color: #a6e3a1;
}

#custom-openvpn.disconnected {
    opacity: 0.5;
}
```

## Project Structure

```
openvpn3-tui/
├── main.go                 # Entry point
├── go.mod / go.sum         # Dependencies
└── internal/
    ├── config/
    │   └── config.go       # Profile persistence
    ├── openvpn/
    │   └── client.go       # OpenVPN3 CLI wrapper
    └── ui/
        ├── model.go        # TUI model and logic
        ├── styles.go       # Lipgloss styling
        ├── theme.go        # Theme loading and hot-reload
        └── completer.go    # Path autocomplete
```

## Dependencies

- [Bubbletea](https://github.com/charmbracelet/bubbletea) - TUI framework
- [Lipgloss](https://github.com/charmbracelet/lipgloss) - Styling
- [Bubbles](https://github.com/charmbracelet/bubbles) - TUI components
- [fsnotify](https://github.com/fsnotify/fsnotify) - File watching for theme hot-reload
- [BurntSushi/toml](https://github.com/BurntSushi/toml) - Theme parsing

## License

MIT License - see [LICENSE](LICENSE) for details.

## Contributing

Contributions are welcome! Please feel free to submit a Pull Request.

## Acknowledgments

- Built for use with [OpenVPN3 Linux](https://github.com/OpenVPN/openvpn3-linux)
- Theme system designed for [Omarchy](https://omarchy.org/) integration
- TUI powered by the excellent [Charm](https://charm.sh/) libraries
