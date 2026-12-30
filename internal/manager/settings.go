package manager

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
)

// The themes of the interface.
const (
	SystemTheme = "system" // light or dark, what the system says
	LightTheme  = "light"
	DarkTheme   = "dark"
)

var themes = []string{SystemTheme, LightTheme, DarkTheme}

// settings are what the user has chosen, and lasts.
type settings struct {
	Theme string `json:"theme"`
}

func (s *Service) settingsFile() string { return filepath.Join(s.opts.Config, "settings.json") }

// Theme returns the theme that the user has chosen, or that of the system.
func (s *Service) Theme() string {
	s.state.Lock()
	defer s.state.Unlock()
	if !slices.Contains(themes, s.settings.Theme) {
		return SystemTheme
	}
	return s.settings.Theme
}

// SetTheme changes the theme, and saves it for the next time.
func (s *Service) SetTheme(theme string) error {
	if !slices.Contains(themes, theme) {
		return errors.New("unknown theme: " + theme)
	}
	if s.opts.ShowTheme != nil {
		s.opts.ShowTheme(theme)
	}
	s.state.Lock()
	defer s.state.Unlock()
	s.settings.Theme = theme
	return explain(s.saveSettings())
}

// readSettings leaves the usual ones if they cannot be read.
func (s *Service) readSettings() {
	if s.opts.Config == "" {
		return
	}
	var read settings
	if b, err := os.ReadFile(s.settingsFile()); err == nil && json.Unmarshal(b, &read) == nil {
		s.settings = read
	}
}

func (s *Service) saveSettings() error {
	if s.opts.Config == "" {
		return nil
	}
	b, err := json.MarshalIndent(s.settings, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.opts.Config, 0o700); err != nil {
		return err
	}
	return os.WriteFile(s.settingsFile(), b, 0o600)
}
