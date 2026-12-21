package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
)

// Config lives in %APPDATA%\CrewLink\config.json. The device token in it is what lets this PC report for you —
// unlink the PC from the Crew Link page (or here) if the file is ever shared.
type Config struct {
	Token      string      `json:"token,omitempty"`
	LinkedTo   string      `json:"linked_to,omitempty"`
	ShareOrg   string      `json:"share_org,omitempty"`
	DeviceName string      `json:"device_name,omitempty"`
	Share      ShareGroups `json:"share"`
	Alerts     *AlertRules `json:"alerts,omitempty"` // nil: defaults
	Paused     bool        `json:"paused"`
	GameDir    string      `json:"game_dir,omitempty"`
	Port       int         `json:"port,omitempty"` // 0 = read from Game.log, then try 2942 and 50051
	// Passphrase is the game's telemetry passphrase (5.0+). It only ever goes to the game on 127.0.0.1, never online.
	Passphrase string `json:"passphrase,omitempty"`
	// ElevenLabs (optional spoken alerts): the player's own API key and chosen voice. Only sent to api.elevenlabs.io.
	ElevenKey   string `json:"eleven_key,omitempty"`
	ElevenVoice string `json:"eleven_voice,omitempty"`
	// Favourites are game actions pinned to the top of the Ship controls panel.
	Favourites []string `json:"favourites,omitempty"`
	// Remote lets paired tablets/phones on the home network use the Ship controls page.
	Remote        bool           `json:"remote,omitempty"`
	RemoteDevices []RemoteDevice `json:"remote_devices,omitempty"`
}

type ConfigStore struct {
	mu   sync.Mutex
	path string
	c    Config
}

func configDir() string {
	if d, err := os.UserConfigDir(); err == nil {
		return filepath.Join(d, "CrewLink")
	}
	return "."
}

func loadConfig(dir string) *ConfigStore {
	s := &ConfigStore{path: filepath.Join(dir, "config.json"), c: Config{Share: defaultShare()}}
	if b, err := os.ReadFile(s.path); err == nil {
		_ = json.Unmarshal(b, &s.c)
	}
	if s.c.DeviceName == "" {
		s.c.DeviceName, _ = os.Hostname()
	}
	return s
}

func configDirFor(s *ConfigStore) string { return filepath.Dir(s.path) }

func (s *ConfigStore) Get() Config {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.c
}

func (s *ConfigStore) Update(fn func(c *Config)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	fn(&s.c)
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(s.c, "", "  ")
	return os.WriteFile(s.path, b, 0o600)
}
