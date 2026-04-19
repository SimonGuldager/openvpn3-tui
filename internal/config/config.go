package config

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// Profile represents a saved VPN configuration. When Managed is true the
// Path holds an openvpn3-managed configuration name (or D-Bus path) rather
// than a filesystem .ovpn path — openvpn3 owns the actual config content.
type Profile struct {
	Name    string `json:"name"`
	Path    string `json:"path"`
	Managed bool   `json:"managed,omitempty"`
}

// Config holds the application configuration
type Config struct {
	Profiles []Profile `json:"profiles"`
}

// configDir returns the config directory path
func configDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", "openvpn3-tui"), nil
}

// configPath returns the full path to the config file
func configPath() (string, error) {
	dir, err := configDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "config.json"), nil
}

// Load reads the config from disk, returning empty config if not found
func Load() (*Config, error) {
	path, err := configPath()
	if err != nil {
		return nil, err
	}

	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return &Config{Profiles: []Profile{}}, nil
	}
	if err != nil {
		return nil, err
	}

	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, err
	}

	return &cfg, nil
}

// Save writes the config to disk
func (c *Config) Save() error {
	dir, err := configDir()
	if err != nil {
		return err
	}

	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}

	path, err := configPath()
	if err != nil {
		return err
	}

	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}

	return os.WriteFile(path, data, 0644)
}

// AddProfile adds a new profile to the config
func (c *Config) AddProfile(name, path string) {
	c.Profiles = append(c.Profiles, Profile{Name: name, Path: path})
}

// AddManagedProfile adds a profile that references an openvpn3-managed
// configuration (by name or D-Bus path) rather than a filesystem path.
func (c *Config) AddManagedProfile(name, configRef string) {
	c.Profiles = append(c.Profiles, Profile{Name: name, Path: configRef, Managed: true})
}

// RemoveProfile removes a profile by index
func (c *Config) RemoveProfile(index int) {
	if index >= 0 && index < len(c.Profiles) {
		c.Profiles = append(c.Profiles[:index], c.Profiles[index+1:]...)
	}
}

// ValidateProfiles checks if profile files exist and returns a slice parallel
// to Profiles indicating validity. Managed profiles reference openvpn3's own
// storage and are assumed valid (openvpn3 will error clearly if they aren't).
func (c *Config) ValidateProfiles() []bool {
	valid := make([]bool, len(c.Profiles))
	for i, p := range c.Profiles {
		if p.Managed {
			valid[i] = true
			continue
		}
		_, err := os.Stat(p.Path)
		valid[i] = err == nil
	}
	return valid
}
