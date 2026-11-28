package pricing

import (
	"math"
	"os"
	"path/filepath"
	"testing"
)

func TestDefaultTableCoversRealModels(t *testing.T) {
	tbl := DefaultTable()
	models := []string{
		"claude-opus-5-5",
		"claude-opus-5-5-high",
		"claude-sonnet-5-5",
		"claude-sonnet-5-5-high",
		"claude-haiku-5-5",
		"claude-fable-5-1",
		"gpt-6.2-astra",
		"gpt-6.2-sol",
		" gpt-6-astra ",
		"gpt-6.1-sol",
		"gpt-5-codex",
		"gemini-4-neon-high",
		"gemini-4-neon-medium",
		"gemini-4-hydrogen-tiered-high",
		"gemini-3.8-flash",
		"gemini-2.5-pro",
		"anthropic/claude-opus-4-1",
	}
	for _, m := range models {
		r, ok := tbl.Lookup(m)
		if !ok {
			t.Errorf("Lookup(%q) not found", m)
			continue
		}
		if r.InputPerM <= 0 || r.OutputPerM <= 0 {
			t.Errorf("Lookup(%q) returned invalid rate: %+v", m, r)
		}
	}

	if _, ok := tbl.Lookup("<synthetic>"); ok {
		t.Errorf("expected <synthetic> to have no rate")
	}
}

func TestCostAndCacheSaved(t *testing.T) {
	tbl := DefaultTable()
	// claude-opus-5-5: Input $15, Output $75, CacheRead $1.50, CacheWrite $18.75 per 1M
	cost := tbl.CostUSD("claude-opus-5-5", 1_000_000, 100_000, 2_000_000, 500_000)
	want := 15.0 + 7.5 + 3.0 + 9.375
	if math.Abs(cost-want) > 1e-9 {
		t.Fatalf("CostUSD = %.6f, want %.6f", cost, want)
	}

	saved := tbl.CacheSavedUSD("claude-opus-5-5", 2_000_000)
	wantSaved := 2.0 * (15.0 - 1.50)
	if math.Abs(saved-wantSaved) > 1e-9 {
		t.Fatalf("CacheSavedUSD = %.6f, want %.6f", saved, wantSaved)
	}
}

func TestLoadWithOverride(t *testing.T) {
	// Missing file should fall back cleanly without error
	tbl, err := LoadWithOverride(filepath.Join(t.TempDir(), "nonexistent.json"))
	if err != nil {
		t.Fatalf("missing override returned error: %v", err)
	}
	if _, ok := tbl.Lookup("claude-opus-5-5"); !ok {
		t.Fatal("default rates missing after nonexistent override")
	}

	// Custom override file should replace matching prefix and add new prefixes
	p := filepath.Join(t.TempDir(), "pricing.json")
	raw := `{
		"claude-opus-5-5": {"input_per_m": 10, "output_per_m": 50, "cache_read_per_m": 1, "cache_write_per_m": 12.5},
		"custom-model-x": {"input_per_m": 2, "output_per_m": 8, "cache_read_per_m": 0.2, "cache_write_per_m": 2}
	}`
	if err := os.WriteFile(p, []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	tbl, err = LoadWithOverride(p)
	if err != nil {
		t.Fatalf("LoadWithOverride: %v", err)
	}
	r, ok := tbl.Lookup("claude-opus-5-5")
	if !ok || r.InputPerM != 10 || r.OutputPerM != 50 {
		t.Fatalf("override not applied: %+v", r)
	}
	r2, ok := tbl.Lookup("custom-model-x-turbo")
	if !ok || r2.InputPerM != 2 {
		t.Fatalf("custom prefix not applied: %+v", r2)
	}
}
