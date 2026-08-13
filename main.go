package main

import (
	"fmt"
	"os"

	"openvpn3-tui/internal/cli"
	"openvpn3-tui/internal/config"
	"openvpn3-tui/internal/ui"

	tea "github.com/charmbracelet/bubbletea"
)

func main() {
	// Arguments mean a headless command (status/connect/disconnect/toggle),
	// which is how the Quickshell bar plugin drives us. A bare invocation is
	// still the TUI.
	if len(os.Args) > 1 {
		os.Exit(cli.Run(os.Args[1:]))
	}

	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error loading config: %v\n", err)
		os.Exit(1)
	}

	model := ui.NewModel(cfg)
	p := tea.NewProgram(model, tea.WithAltScreen())

	if _, err := p.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "Error running program: %v\n", err)
		os.Exit(1)
	}
}
