package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// ThemeMode selects the application appearance preference.
type ThemeMode string

const (
	ThemeSystem ThemeMode = "system"
	ThemeLight  ThemeMode = "light"
	ThemeDark   ThemeMode = "dark"
)

// NormalizeThemeMode validates and canonicalizes a theme string.
func NormalizeThemeMode(s string) ThemeMode {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "light":
		return ThemeLight
	case "dark":
		return ThemeDark
	default:
		return ThemeSystem
	}
}

// Preferences holds lightweight user preferences persisted locally.
type Preferences struct {
	ThemeMode ThemeMode `json:"theme_mode"`
}

// DefaultPreferences returns the out-of-the-box preference defaults.
func DefaultPreferences() Preferences {
	return Preferences{ThemeMode: ThemeSystem}
}

// DefaultPreferencesPath returns the platform-appropriate preferences path:
//   - macOS: ~/Library/Application Support/com.sin6626.koku/preferences.json (preserved for existing users)
//   - Windows / other OS: <os.UserConfigDir()>/Koku/preferences.json (e.g. %AppData%\Koku\preferences.json)
func DefaultPreferencesPath() string {
	home, _ := os.UserHomeDir()
	cfgDir, _ := os.UserConfigDir()
	return defaultPreferencesPathForOS(runtime.GOOS, home, cfgDir)
}

func defaultPreferencesPathForOS(goos, home, userConfigDir string) string {
	if goos == "darwin" {
		if home == "" {
			return ""
		}
		return filepath.Join(home, "Library", "Application Support", "com.sin6626.koku", "preferences.json")
	}
	if userConfigDir != "" {
		return filepath.Join(userConfigDir, "Koku", "preferences.json")
	}
	if home == "" {
		return ""
	}
	return filepath.Join(home, ".config", "koku", "preferences.json")
}

// Load reads preferences from path. Missing or corrupt files gracefully fall
// back to DefaultPreferences without failing app startup.
func Load(path string) Preferences {
	prefs := DefaultPreferences()
	if path == "" {
		return prefs
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return prefs
		}
		return prefs
	}
	var parsed Preferences
	if err := json.Unmarshal(data, &parsed); err != nil {
		return prefs
	}
	prefs.ThemeMode = NormalizeThemeMode(string(parsed.ThemeMode))
	return prefs
}

// Save atomically persists preferences to path.
func Save(path string, prefs Preferences) error {
	if path == "" {
		return nil
	}
	prefs.ThemeMode = NormalizeThemeMode(string(prefs.ThemeMode))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(prefs, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')

	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
