# OpenVPN3 Omarchy widget

Native [Omarchy](https://omarchy.org/) (Quattro) bar widget for OpenVPN3 —
a shield in the bar, one click to connect, live tunnel stats in the panel.

![kind](https://img.shields.io/badge/kind-bar--widget-blue)
![shell](https://img.shields.io/badge/omarchy-quickshell-lightgrey)

## Features

- Shield icon in the bar: locked when the tunnel is up, crossed when it is not,
  pulsing while a session negotiates
- Left click opens a keyboard-friendly panel; right click connects or
  disconnects straight away
- Hero row with the profile name, live status, tunnel IPv4 pill, and a session
  power switch that can stop failed, reconnecting, or web-auth-wait sessions
- `CONNECTION` section with status, device, IPv4/IPv6, remote, uptime, and
  bytes transferred, refreshed every two seconds while the panel is open
- `PROFILES` section listing everything saved in `openvpn3-tui`, with
  click-to-connect and a clear marker for a profile whose `.ovpn` has gone missing
- Add-profile form with an `.ovpn` file picker, path entry, and an optional
  friendly name that defaults from the filename

## Keyboard shortcuts

Inside the panel:

- `j` / `k` or arrows: move cursor
- `enter` / `space`: activate the current row
- `c`: connect or disconnect
- `d`: disconnect everything
- `r`: refresh now
- `a`: add a profile
- `esc`: close

## Requirements

- `openvpn3` — the OpenVPN 3 Linux client
- `openvpn3-tui` on `PATH` — this repo's binary, which the widget uses as its
  backend (`openvpn3-tui status --json`). Profiles can be saved from either
  the panel or the terminal UI, and both front-ends always agree.

## Install

The widget lives in this repo rather than in its own, so the backend and the UI
version together. Symlink it into the Omarchy plugin directory:

```bash
ln -sfn "$PWD/quickshell" ~/.config/omarchy/plugins/simonguldager.openvpn3
omarchy-shell shell rescanPlugins
omarchy plugin enable simonguldager.openvpn3
```

Then place it wherever you like with `omarchy bar move simonguldager.openvpn3`.

> The shell's live-reload watcher does not follow a symlinked plugin directory.
> After editing the QML, run `omarchy-restart-shell` (or copy the directory in
> instead of symlinking it).

## Settings

Configurable from Setup → Bar, or inline on the widget's entry in
`~/.config/omarchy/shell.json`:

| Key                  | Default         | Meaning                                              |
|----------------------|-----------------|------------------------------------------------------|
| `binary`             | `openvpn3-tui`  | Backend binary, if it is not on `PATH` under that name |
| `refreshIntervalSec` | `20`            | Poll interval while the panel is closed (5–3600)      |
| `connectTimeoutSec`  | `30`            | How long to wait for `session-start` before failing   |

While the panel is open the poll drops to two seconds regardless, so the byte
counters visibly move.

## IPC

The widget registers the `openvpn3` target, so connections can be driven from a
keybinding or a script without opening the panel:

```bash
omarchy-shell openvpn3 toggle                 # open/close the panel
omarchy-shell openvpn3 toggleVpn              # connect or disconnect
omarchy-shell openvpn3 connect "Nobly ConHub" # connect a named profile
omarchy-shell openvpn3 disconnect ""          # disconnect everything
omarchy-shell openvpn3 addProfile ~/vpn/work.ovpn "Work VPN"
omarchy-shell openvpn3 status                 # "Connected" / "No tunnel" / ...
```

## How it works

```
bar widget (Panel.qml)
  └── Service.qml ──> openvpn3-tui status --json      poll
                 ──> openvpn3-tui add <path> [name]   save profile
                 ──> openvpn3-tui connect <profile>   actions
                 ──> openvpn3-tui disconnect [target]
                          └── internal/openvpn ──> openvpn3 CLI
```

`openvpn3 sessions-list` has no `--json`, and its text format packs several
`Key: Value` pairs onto one line. Rather than reimplement that parser in QML,
the widget delegates to the Go binary, which already parses it and merges in
`session-stats --json` and the kernel's tunnel addresses. `Model.js` holds the
pure presentation helpers so the QML stays declarative.
