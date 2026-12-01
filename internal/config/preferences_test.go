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

func TestDefaultPreferencesPathForOS(t *testing.T) {
	darwinPath := defaultPreferencesPathForOS("darwin", "/Users/sin", "/Users/sin/Library/Application Support")
	wantDarwin := filepath.Join("/Users/sin", "Library", "Application Support", "com.sin6626.koku", "preferences.json")
	if darwinPath != wantDarwin {
		t.Fatalf("darwin path = %q, want %q", darwinPath, wantDarwin)
	}

	winPath := defaultPreferencesPathForOS("windows", `C:\Users\sin`, `C:\Users\sin\AppData\Roaming`)
	wantWin := filepath.Join(`C:\Users\sin\AppData\Roaming`, "Koku", "preferences.json")
	if winPath != wantWin {
		t.Fatalf("windows path = %q, want %q", winPath, wantWin)
	}

	fallback := defaultPreferencesPathForOS("linux", "/home/sin", "")
	wantFallback := filepath.Join("/home/sin", ".config", "koku", "preferences.json")
	if fallback != wantFallback {
		t.Fatalf("fallback path = %q, want %q", fallback, wantFallback)
	}
}
