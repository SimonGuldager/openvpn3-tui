package ui

import (
	"os"
	"path/filepath"

	"github.com/BurntSushi/toml"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/fsnotify/fsnotify"
)

// Theme holds the color scheme
type Theme struct {
	Accent              lipgloss.Color
	Foreground          lipgloss.Color
	Background          lipgloss.Color
	SelectionForeground lipgloss.Color
	SelectionBackground lipgloss.Color

	// Semantic colors
	Success lipgloss.Color
	Warning lipgloss.Color
	Error   lipgloss.Color
	Muted   lipgloss.Color
}

// DefaultTheme returns a sensible default color scheme
func DefaultTheme() *Theme {
	return &Theme{
		Accent:              lipgloss.Color("#7C3AED"),
		Foreground:          lipgloss.Color("#d8dee9"),
		Background:          lipgloss.Color("#2e3440"),
		SelectionForeground: lipgloss.Color("#FFFFFF"),
		SelectionBackground: lipgloss.Color("#7C3AED"),
		Success:             lipgloss.Color("#a3be8c"),
		Warning:             lipgloss.Color("#ebcb8b"),
		Error:               lipgloss.Color("#bf616a"),
		Muted:               lipgloss.Color("#6B7280"),
	}
}

// LoadTheme loads colors from ~/.config/openvpn3-tui/theme.toml or returns defaults
func LoadTheme() *Theme {
	home, err := os.UserHomeDir()
	if err != nil {
		return DefaultTheme()
	}

	themePath := filepath.Join(home, ".config", "openvpn3-tui", "theme.toml")
	return loadThemeFromFile(themePath)
}

// themeFile mirrors the theme.toml schema. Unknown keys are ignored, and
// missing keys fall back to DefaultTheme values.
type themeFile struct {
	Accent              string `toml:"accent"`
	Foreground          string `toml:"foreground"`
	Background          string `toml:"background"`
	SelectionForeground string `toml:"selection_foreground"`
	SelectionBackground string `toml:"selection_background"`
	Success             string `toml:"success"`
	Warning             string `toml:"warning"`
	Error               string `toml:"error"`
	Muted               string `toml:"muted"`
}

// loadThemeFromFile parses a theme.toml file. Missing or malformed files
// fall back to the default theme.
func loadThemeFromFile(path string) *Theme {
	theme := DefaultTheme()

	data, err := os.ReadFile(path)
	if err != nil {
		return theme
	}

	var parsed themeFile
	if _, err := toml.Decode(string(data), &parsed); err != nil {
		return theme
	}

	assign := func(dst *lipgloss.Color, v string) {
		if v != "" {
			*dst = lipgloss.Color(v)
		}
	}
	assign(&theme.Accent, parsed.Accent)
	assign(&theme.Foreground, parsed.Foreground)
	assign(&theme.Background, parsed.Background)
	assign(&theme.SelectionForeground, parsed.SelectionForeground)
	assign(&theme.SelectionBackground, parsed.SelectionBackground)
	assign(&theme.Success, parsed.Success)
	assign(&theme.Warning, parsed.Warning)
	assign(&theme.Error, parsed.Error)
	assign(&theme.Muted, parsed.Muted)

	return theme
}

// ThemeChangedMsg is sent when the theme file changes
type ThemeChangedMsg struct{}

// ThemePath returns the path to the theme file
func ThemePath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".config", "openvpn3-tui", "theme.toml")
}

// WatchTheme starts watching for theme changes. It watches both the omarchy
// "current" directory (which swaps atomically on theme change) and the user's
// theme.toml parent directory (for direct edits by non-omarchy users). The
// returned command blocks until the next relevant event, then emits
// ThemeChangedMsg — the model re-schedules it to keep watching.
func WatchTheme() tea.Cmd {
	return func() tea.Msg {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil
		}

		themeFile := filepath.Join(home, ".config", "openvpn3-tui", "theme.toml")
		themeParent := filepath.Dir(themeFile)
		omarchyDir := filepath.Join(home, ".config", "omarchy", "current")

		watcher, err := fsnotify.NewWatcher()
		if err != nil {
			return nil
		}
		defer watcher.Close()

		watched := 0
		if _, err := os.Stat(themeParent); err == nil {
			if watcher.Add(themeParent) == nil {
				watched++
			}
		}
		if _, err := os.Stat(omarchyDir); err == nil {
			if watcher.Add(omarchyDir) == nil {
				watched++
			}
		}
		if watched == 0 {
			return nil
		}

		relevant := fsnotify.Create | fsnotify.Write | fsnotify.Rename | fsnotify.Remove

		for {
			select {
			case event, ok := <-watcher.Events:
				if !ok {
					return nil
				}
				// omarchy signal: the "theme" dir gets recreated on theme-set.
				if filepath.Base(event.Name) == "theme" &&
					event.Op&(fsnotify.Create|fsnotify.Rename) != 0 {
					return ThemeChangedMsg{}
				}
				// Direct edit of theme.toml (editors often rename+create).
				if event.Name == themeFile && event.Op&relevant != 0 {
					return ThemeChangedMsg{}
				}
			case _, ok := <-watcher.Errors:
				if !ok {
					return nil
				}
			}
		}
	}
}
