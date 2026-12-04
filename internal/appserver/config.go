package appserver

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
)

// Settings is what the settings page changes.
type Settings struct {
	Folders []string `json:"folders"`
	Tier    int      `json:"tier"`   // depth model (depth3d tier: Distill width, 0 = MiDaS, -1 = none)
	Height  int      `json:"height"` // default picture height (0 = the source's)
	TMDBOff bool     `json:"tmdbOff,omitempty"`
	TMDBKey string   `json:"tmdbKey,omitempty"` // the user's own; "" = through clownsec.com
	// Folders: before libraries (the first version listed folders); turned into libraries once
}

// Config holds the Settings, kept in <data>/config.json.
type Config struct {
	s    Settings
	mu   sync.Mutex
	path string
}

// DataDir: ~/Library/Application Support/2d-to-3d, %APPDATA%\2d-to-3d, ~/.config/2d-to-3d -- or override.
func DataDir(override string) (string, error) {
	dir := override
	if dir == "" {
		base, err := os.UserConfigDir()
		if err != nil {
			return "", err
		}
		dir = filepath.Join(base, "2d-to-3d")
	}
	return dir, os.MkdirAll(dir, 0o755)
}

// LoadConfig: the app side's own settings, in <data>/app.json (config.json is Big Top's); tier is
// the depth size to start with (Big Top's browser one) until an app picks one.
func LoadConfig(dir string, tier int) *Config {
	c := &Config{path: filepath.Join(dir, "app.json"), s: Settings{Tier: tier, Height: 1080}}
	if b, err := os.ReadFile(c.path); err == nil {
		json.Unmarshal(b, &c.s)
	}
	return c
}

func (c *Config) Snapshot() Settings {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := c.s
	s.Folders = append([]string(nil), s.Folders...)
	return s
}

func (c *Config) Update(f func(*Settings)) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	f(&c.s)
	b, _ := json.MarshalIndent(c.s, "", "  ")
	return os.WriteFile(c.path, b, 0o644)
}
