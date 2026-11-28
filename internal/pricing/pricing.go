package pricing

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Rate defines token prices in USD per 1,000,000 tokens.
type Rate struct {
	InputPerM      float64 `json:"input_per_m"`
	OutputPerM     float64 `json:"output_per_m"`
	CacheReadPerM  float64 `json:"cache_read_per_m"`
	CacheWritePerM float64 `json:"cache_write_per_m"`
	Estimated      bool    `json:"estimated,omitempty"`
}

// Entry binds a normalized model prefix to a pricing Rate.
type Entry struct {
	Prefix string
	Rate   Rate
}

// Table resolves model identifiers to official/estimated API rates.
type Table struct {
	entries []Entry // sorted by descending len(Prefix) for longest-prefix match
}

// DefaultTable returns the built-in official USD / 1M tokens pricing table.
func DefaultTable() *Table {
	raw := map[string]Rate{
		// Claude family (official Anthropic pricing; 5.x mapped to current generation tier)
		"claude-opus-5":      {InputPerM: 5.0, OutputPerM: 25.0, CacheReadPerM: 0.50, CacheWritePerM: 6.25, Estimated: true},
		"claude-opus-4-6":    {InputPerM: 5.0, OutputPerM: 25.0, CacheReadPerM: 0.50, CacheWritePerM: 6.25},
		"claude-opus-4-5":    {InputPerM: 5.0, OutputPerM: 25.0, CacheReadPerM: 0.50, CacheWritePerM: 6.25},
		"claude-opus-4":      {InputPerM: 15.0, OutputPerM: 75.0, CacheReadPerM: 1.50, CacheWritePerM: 18.75},
		"claude-3-opus":      {InputPerM: 15.0, OutputPerM: 75.0, CacheReadPerM: 1.50, CacheWritePerM: 18.75},
		"claude-sonnet-5":    {InputPerM: 3.0, OutputPerM: 15.0, CacheReadPerM: 0.30, CacheWritePerM: 3.75, Estimated: true},
		"claude-sonnet-4":    {InputPerM: 3.0, OutputPerM: 15.0, CacheReadPerM: 0.30, CacheWritePerM: 3.75},
		"claude-3-7-sonnet":  {InputPerM: 3.0, OutputPerM: 15.0, CacheReadPerM: 0.30, CacheWritePerM: 3.75},
		"claude-3-5-sonnet":  {InputPerM: 3.0, OutputPerM: 15.0, CacheReadPerM: 0.30, CacheWritePerM: 3.75},
		"claude-fable-5":     {InputPerM: 3.0, OutputPerM: 15.0, CacheReadPerM: 0.30, CacheWritePerM: 3.75, Estimated: true},
		"claude-haiku-5":     {InputPerM: 1.0, OutputPerM: 5.0, CacheReadPerM: 0.10, CacheWritePerM: 1.25, Estimated: true},
		"claude-haiku-4-5":   {InputPerM: 1.0, OutputPerM: 5.0, CacheReadPerM: 0.10, CacheWritePerM: 1.25},
		"claude-haiku-4":     {InputPerM: 0.80, OutputPerM: 4.0, CacheReadPerM: 0.08, CacheWritePerM: 1.00},
		"claude-3-5-haiku":   {InputPerM: 0.80, OutputPerM: 4.0, CacheReadPerM: 0.08, CacheWritePerM: 1.00},
		"claude-3-haiku":     {InputPerM: 0.25, OutputPerM: 1.25, CacheReadPerM: 0.03, CacheWritePerM: 0.30},
		"claude-":            {InputPerM: 3.0, OutputPerM: 15.0, CacheReadPerM: 0.30, CacheWritePerM: 3.75, Estimated: true},

		// OpenAI / Codex family
		"gpt-6.2-astra": {InputPerM: 2.50, OutputPerM: 15.0, CacheReadPerM: 0.25, CacheWritePerM: 2.50, Estimated: true},
		"gpt-6-astra":   {InputPerM: 2.50, OutputPerM: 15.0, CacheReadPerM: 0.25, CacheWritePerM: 2.50, Estimated: true},
		"gpt-6.2-sol":   {InputPerM: 1.25, OutputPerM: 10.0, CacheReadPerM: 0.125, CacheWritePerM: 1.25, Estimated: true},
		"gpt-6.1-sol":   {InputPerM: 1.25, OutputPerM: 10.0, CacheReadPerM: 0.125, CacheWritePerM: 1.25, Estimated: true},
		"gpt-6":         {InputPerM: 2.00, OutputPerM: 12.0, CacheReadPerM: 0.20, CacheWritePerM: 2.00, Estimated: true},
		"gpt-5-mini":    {InputPerM: 0.25, OutputPerM: 2.00, CacheReadPerM: 0.025, CacheWritePerM: 0.25},
		"gpt-5-nano":    {InputPerM: 0.05, OutputPerM: 0.40, CacheReadPerM: 0.005, CacheWritePerM: 0.05},
		"gpt-5":         {InputPerM: 1.25, OutputPerM: 10.0, CacheReadPerM: 0.125, CacheWritePerM: 1.25},
		"gpt-4.1-mini":  {InputPerM: 0.40, OutputPerM: 1.60, CacheReadPerM: 0.10, CacheWritePerM: 0.40},
		"gpt-4.1-nano":  {InputPerM: 0.10, OutputPerM: 0.40, CacheReadPerM: 0.025, CacheWritePerM: 0.10},
		"gpt-4.1":       {InputPerM: 2.00, OutputPerM: 8.00, CacheReadPerM: 0.50, CacheWritePerM: 2.00},
		"gpt-4o-mini":   {InputPerM: 0.15, OutputPerM: 0.60, CacheReadPerM: 0.075, CacheWritePerM: 0.15},
		"gpt-4o":        {InputPerM: 2.50, OutputPerM: 10.0, CacheReadPerM: 1.25, CacheWritePerM: 2.50},
		"o4-mini":       {InputPerM: 1.10, OutputPerM: 4.40, CacheReadPerM: 0.275, CacheWritePerM: 1.10},
		"o3-mini":       {InputPerM: 1.10, OutputPerM: 4.40, CacheReadPerM: 0.55, CacheWritePerM: 1.10},
		"o3":            {InputPerM: 2.00, OutputPerM: 8.00, CacheReadPerM: 0.50, CacheWritePerM: 2.00},
		"o1":            {InputPerM: 15.0, OutputPerM: 60.0, CacheReadPerM: 7.50, CacheWritePerM: 15.0},
		"codex-":        {InputPerM: 1.50, OutputPerM: 6.00, CacheReadPerM: 0.375, CacheWritePerM: 1.50, Estimated: true},

		// Google Gemini / Antigravity family
		"gemini-4-neon":     {InputPerM: 2.00, OutputPerM: 12.0, CacheReadPerM: 0.20, CacheWritePerM: 2.00, Estimated: true},
		"gemini-4-hydrogen": {InputPerM: 0.50, OutputPerM: 3.00, CacheReadPerM: 0.05, CacheWritePerM: 0.50, Estimated: true},
		"gemini-3.8-flash":  {InputPerM: 0.30, OutputPerM: 2.50, CacheReadPerM: 0.03, CacheWritePerM: 0.30, Estimated: true},
		"gemini-3-pro":      {InputPerM: 1.25, OutputPerM: 10.0, CacheReadPerM: 0.125, CacheWritePerM: 1.25, Estimated: true},
		"gemini-3-flash":    {InputPerM: 0.30, OutputPerM: 2.50, CacheReadPerM: 0.03, CacheWritePerM: 0.30, Estimated: true},
		"gemini-2.5-pro":    {InputPerM: 1.25, OutputPerM: 10.0, CacheReadPerM: 0.3125, CacheWritePerM: 1.25},
		"gemini-2.5-flash":  {InputPerM: 0.30, OutputPerM: 2.50, CacheReadPerM: 0.075, CacheWritePerM: 0.30},
		"gemini-2.0-flash":  {InputPerM: 0.10, OutputPerM: 0.40, CacheReadPerM: 0.025, CacheWritePerM: 0.10},
		"gemini-":           {InputPerM: 1.25, OutputPerM: 10.0, CacheReadPerM: 0.125, CacheWritePerM: 1.25, Estimated: true},
	}
	return newTable(raw)
}

// DefaultOverridePath returns ~/.config/koku/pricing.json.
func DefaultOverridePath() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, ".config", "koku", "pricing.json")
}

// LoadWithOverride loads DefaultTable and applies JSON overrides from path if it exists.
// Missing override files are not an error.
func LoadWithOverride(path string) (*Table, error) {
	t := DefaultTable()
	if path == "" {
		return t, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return t, nil
		}
		return t, err
	}
	var overrides map[string]Rate
	if err := json.Unmarshal(data, &overrides); err != nil {
		return t, err
	}
	merged := make(map[string]Rate, len(t.entries)+len(overrides))
	for _, e := range t.entries {
		merged[e.Prefix] = e.Rate
	}
	for k, v := range overrides {
		nk := normalizeModelKey(k)
		if nk != "" {
			merged[nk] = v
		}
	}
	return newTable(merged), nil
}

func newTable(raw map[string]Rate) *Table {
	entries := make([]Entry, 0, len(raw))
	for k, v := range raw {
		nk := normalizeModelKey(k)
		if nk == "" {
			continue
		}
		entries = append(entries, Entry{Prefix: nk, Rate: v})
	}
	sort.Slice(entries, func(i, j int) bool {
		if len(entries[i].Prefix) != len(entries[j].Prefix) {
			return len(entries[i].Prefix) > len(entries[j].Prefix)
		}
		return entries[i].Prefix < entries[j].Prefix
	})
	return &Table{entries: entries}
}

func normalizeModelKey(model string) string {
	m := strings.ToLower(strings.TrimSpace(model))
	for _, prefix := range []string{"anthropic/", "openai/", "google/", "models/"} {
		m = strings.TrimPrefix(m, prefix)
	}
	return m
}

// Lookup finds the longest-matching prefix Rate for model.
func (t *Table) Lookup(model string) (Rate, bool) {
	if t == nil {
		return Rate{}, false
	}
	key := normalizeModelKey(model)
	if key == "" || key == "<synthetic>" {
		return Rate{}, false
	}
	for _, e := range t.entries {
		if strings.HasPrefix(key, e.Prefix) {
			return e.Rate, true
		}
	}
	return Rate{}, false
}

// CostUSD calculates the estimated USD cost for the given token counts.
func (t *Table) CostUSD(model string, input, output, cacheRead, cacheWrite int64) float64 {
	r, ok := t.Lookup(model)
	if !ok {
		return 0
	}
	const perM = 1_000_000.0
	cost := float64(max(0, input))*r.InputPerM/perM +
		float64(max(0, output))*r.OutputPerM/perM +
		float64(max(0, cacheRead))*r.CacheReadPerM/perM +
		float64(max(0, cacheWrite))*r.CacheWritePerM/perM
	return cost
}

// CacheSavedUSD estimates USD saved by reading from prompt cache instead of paying full input rate.
func (t *Table) CacheSavedUSD(model string, cacheRead int64) float64 {
	if cacheRead <= 0 {
		return 0
	}
	r, ok := t.Lookup(model)
	if !ok {
		return 0
	}
	diff := r.InputPerM - r.CacheReadPerM
	if diff <= 0 {
		return 0
	}
	return float64(cacheRead) * diff / 1_000_000.0
}
