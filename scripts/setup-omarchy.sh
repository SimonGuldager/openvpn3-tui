#!/usr/bin/env bash
# Automates the Omarchy integration steps documented in README.md:
# build + install the binary, wire up theme hot-reload, and register the
# Quickshell bar widget. Safe to re-run — every step is idempotent.
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
BIN_DIR="${HOME}/.local/bin"
PLUGIN_ID="simonguldager.openvpn3"
PLUGIN_LINK="${HOME}/.config/omarchy/plugins/${PLUGIN_ID}"
TUI_CONFIG_DIR="${HOME}/.config/openvpn3-tui"
THEME_TEMPLATE="${HOME}/.config/omarchy/themed/openvpn3-tui.toml.tpl"

log() { printf '==> %s\n' "$1"; }
skip() { printf '    skip: %s\n' "$1"; }

# --- 1. Build + install the binary ------------------------------------------
log "Building openvpn3-tui"
( cd "${REPO_ROOT}" && go build -o openvpn3-tui . )

log "Installing to ${BIN_DIR}"
mkdir -p "${BIN_DIR}"
cp "${REPO_ROOT}/openvpn3-tui" "${BIN_DIR}/openvpn3-tui"

# --- 2. Theme hot-reload wiring ----------------------------------------------
log "Writing Omarchy theme template"
mkdir -p "$(dirname "${THEME_TEMPLATE}")"
cat > "${THEME_TEMPLATE}" <<'EOF'
accent = "{{ accent }}"
foreground = "{{ foreground }}"
background = "{{ background }}"
selection_foreground = "{{ selection_foreground }}"
selection_background = "{{ accent }}"

success = "{{ color2 }}"
warning = "{{ color3 }}"
error = "{{ color1 }}"
muted = "{{ color8 }}"
EOF

log "Linking theme.toml to the Omarchy-generated theme"
mkdir -p "${TUI_CONFIG_DIR}"
ln -sfn "${HOME}/.config/omarchy/current/theme/openvpn3-tui.toml" "${TUI_CONFIG_DIR}/theme.toml"

if command -v omarchy-theme-current >/dev/null 2>&1 && command -v omarchy-theme-set >/dev/null 2>&1; then
  log "Applying current theme to generate openvpn3-tui.toml"
  omarchy-theme-set "$(omarchy-theme-current)"
else
  skip "omarchy-theme-set/omarchy-theme-current not found; run them manually once Omarchy is available"
fi

# --- 3. Omarchy bar widget ----------------------------------------------------
if command -v omarchy-shell >/dev/null 2>&1 && command -v omarchy >/dev/null 2>&1; then
  log "Linking Quickshell plugin -> ${PLUGIN_LINK}"
  mkdir -p "$(dirname "${PLUGIN_LINK}")"
  ln -sfn "${REPO_ROOT}/quickshell" "${PLUGIN_LINK}"

  log "Rescanning Omarchy shell plugins"
  omarchy-shell shell rescanPlugins

  log "Enabling ${PLUGIN_ID}"
  omarchy plugin enable "${PLUGIN_ID}"
else
  skip "omarchy/omarchy-shell not found; this step only applies on Omarchy"
fi

log "Done. Make sure ${BIN_DIR} is on PATH."
