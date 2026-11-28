package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPreferencesLoadSave(t *testing.T) {
	p := filepath.Join(t.TempDir(), "sub", "preferences.json")

	// Missing file returns default system theme
	got := Load(p)
	if got.ThemeMode != ThemeSystem {
		t.Fatalf("default ThemeMode = %q, want system", got.ThemeMode)
	}

	// Save and reload dark mode
	if err := Save(p, Preferences{ThemeMode: ThemeDark}); err != nil {
		t.Fatalf("Save dark: %v", err)
	}
	got = Load(p)
	if got.ThemeMode != ThemeDark {
		t.Fatalf("reloaded ThemeMode = %q, want dark", got.ThemeMode)
	}

	// Corrupt JSON falls back gracefully to system
	if err := os.WriteFile(p, []byte("{broken"), 0o644); err != nil {
		t.Fatal(err)
	}
	got = Load(p)
	if got.ThemeMode != ThemeSystem {
		t.Fatalf("corrupt fallback ThemeMode = %q, want system", got.ThemeMode)
	}
}
