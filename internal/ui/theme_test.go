package ui

import (
	"math"
	"testing"

	mygoui "github.com/egoist/mygo/ui"
	"github.com/sin6626/koku/internal/model"
)

func maxChannelSpread(c mygoui.Color) int {
	r, g, b := int(c.R), int(c.G), int(c.B)
	hi := max(r, max(g, b))
	lo := min(r, min(g, b))
	return hi - lo
}

// perceivedLuma computes ITU-R BT.709 relative luma in [0..255].
func perceivedLuma(c mygoui.Color) float64 {
	return 0.2126*float64(c.R) + 0.7152*float64(c.G) + 0.0722*float64(c.B)
}

func rgbDistance(a, b mygoui.Color) float64 {
	dr := float64(int(a.R) - int(b.R))
	dg := float64(int(a.G) - int(b.G))
	db := float64(int(a.B) - int(b.B))
	return math.Sqrt(dr*dr + dg*dg + db*db)
}

func TestRestrainedMonochromeControls(t *testing.T) {
	for _, tc := range []struct {
		name string
		dark bool
	}{
		{"light", false},
		{"dark", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			theme, pal := BuildTheme(tc.dark)

			// Interactive chrome tokens must remain monochrome neutral (no saturated blue highlight).
			neutralTokens := map[string]mygoui.Color{
				"Theme.Accent":     theme.Accent,
				"Palette.Accent":   pal.Accent,
				"CardActive":       pal.CardActive,
				"ActiveBorder":     pal.ActiveBorder,
				"PillBg":           pal.PillBg,
				"PillBorder":       pal.PillBorder,
				"PillActiveBg":     pal.PillActiveBg,
				"PillActiveBorder": pal.PillActiveBorder,
				"TooltipBg":        pal.TooltipBg,
				"TooltipBorder":    pal.TooltipBorder,
				"PopoverBg":        pal.PopoverBg,
				"PopoverBorder":    pal.PopoverBorder,
				"SelectedBg":       pal.SelectedBg,
				"SelectedText":     pal.SelectedText,
				"Theme.Inverse":    theme.Inverse,
				"SegmentBg":        pal.SegmentBg,
				"SegmentActive":    pal.SegmentActive,
			}
			for name, col := range neutralTokens {
				if spread := maxChannelSpread(col); spread > 28 {
					t.Errorf("%s (%s) is too chromatic for restrained chrome: rgb=(%d,%d,%d) spread=%d",
						tc.name, name, col.R, col.G, col.B, spread)
				}
			}
			if tc.dark {
				// Dark mode popover & native tooltip background must remain dark (never glaring white).
				if luma := perceivedLuma(pal.PopoverBg); luma > 60 {
					t.Errorf("dark PopoverBg too bright: luma=%.1f", luma)
				}
				if luma := perceivedLuma(theme.Inverse); luma > 70 {
					t.Errorf("dark Theme.Inverse (tooltip) too bright: luma=%.1f", luma)
				}
			}
		})
	}
}

func TestHeatmapPaletteSpec(t *testing.T) {
	_, light := BuildTheme(false)
	_, dark := BuildTheme(true)

	wantLight := [5]mygoui.Color{
		mygoui.Hex("#ECEEF2"),
		mygoui.Hex("#D4EBDF"),
		mygoui.Hex("#97D3B7"),
		mygoui.Hex("#58B28D"),
		mygoui.Hex("#2E8262"),
	}
	wantDark := [5]mygoui.Color{
		mygoui.Hex("#22262E"),
		mygoui.Hex("#1C3D33"),
		mygoui.Hex("#26614D"),
		mygoui.Hex("#358C6E"),
		mygoui.Hex("#4BB791"),
	}
	if light.HeatmapLevels != wantLight {
		t.Errorf("light HeatmapLevels = %+v, want %+v", light.HeatmapLevels, wantLight)
	}
	if dark.HeatmapLevels != wantDark {
		t.Errorf("dark HeatmapLevels = %+v, want %+v", dark.HeatmapLevels, wantDark)
	}
}

func TestRestrainedProviderPalette(t *testing.T) {
	_, light := BuildTheme(false)
	_, dark := BuildTheme(true)

	checks := []struct {
		name string
		got  mygoui.Color
		want mygoui.Color
	}{
		{"light-claude", light.ProviderColor(model.ProviderClaude), mygoui.Hex("#C8764B")},
		{"light-codex", light.ProviderColor(model.ProviderCodex), mygoui.Hex("#4B6FB8")},
		{"light-antigravity", light.ProviderColor(model.ProviderAntigravity), mygoui.Hex("#3D8F78")},
		{"dark-claude", dark.ProviderColor(model.ProviderClaude), mygoui.Hex("#D4885F")},
		{"dark-codex", dark.ProviderColor(model.ProviderCodex), mygoui.Hex("#6688CC")},
		{"dark-antigravity", dark.ProviderColor(model.ProviderAntigravity), mygoui.Hex("#50A38B")},
	}
	for _, c := range checks {
		if c.got != c.want {
			t.Errorf("%s = %+v, want %+v", c.name, c.got, c.want)
		}
	}
}

func TestSameFamilyModelShadeLadders(t *testing.T) {
	for _, tc := range []struct {
		name string
		dark bool
	}{
		{"light", false},
		{"dark", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, pal := BuildTheme(tc.dark)

			families := []struct {
				prov   model.Provider
				models []string
			}{
				{
					prov: model.ProviderAntigravity,
					models: []string{
						"gemini-4-neon-high",
						"gemini-4-neon-medium",
						"gemini-4-hydrogen-high",
						"gemini-4-hydrogen-tiered-high",
						"gemini-3.8-flash",
					},
				},
				{
					prov: model.ProviderClaude,
					models: []string{
						"claude-opus-5-5",
						"claude-sonnet-5-5",
						"claude-fable-5-1",
						"claude-haiku-5-5",
					},
				},
				{
					prov: model.ProviderCodex,
					models: []string{
						"gpt-6.2-astra",
						"gpt-6-astra",
						"gpt-6.1-sol",
						"gpt-5-mini",
					},
				},
			}

			for _, fam := range families {
				var prev mygoui.Color
				for i, m := range fam.models {
					col := pal.ModelColor(fam.prov, m)
					// Determinism check
					if again := pal.ModelColor(fam.prov, m); again != col {
						t.Fatalf("%s %s not deterministic: %+v vs %+v", fam.prov, m, col, again)
					}
					if i > 0 {
						if col == prev {
							t.Errorf("%s (%s): %s and %s collided on identical RGB %+v",
								tc.name, fam.prov, fam.models[i-1], m, col)
						}
						if dist := rgbDistance(prev, col); dist < 24 {
							t.Errorf("%s (%s): adjacent models %s vs %s too close (dist=%.1f, want >=24)",
								tc.name, fam.prov, fam.models[i-1], m, dist)
						}
						if lumaDiff := perceivedLuma(col) - perceivedLuma(prev); lumaDiff < 12 {
							t.Errorf("%s (%s): adjacent models %s -> %s luma step=%.1f, want >=12",
								tc.name, fam.prov, fam.models[i-1], m, lumaDiff)
						}
					}
					prev = col
				}
			}
		})
	}
}

func TestIndependentProjectRankRamp(t *testing.T) {
	for _, tc := range []struct {
		name string
		dark bool
	}{
		{"light", false},
		{"dark", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, pal := BuildTheme(tc.dark)
			provColors := []mygoui.Color{pal.Claude, pal.Codex, pal.Antigravity}

			var prev mygoui.Color
			for rank := 0; rank < 6; rank++ {
				col := pal.ProjectRankColor(rank, 6)
				if spread := maxChannelSpread(col); spread > 28 {
					t.Errorf("%s rank %d not neutral graphite/slate: rgb=(%d,%d,%d) spread=%d",
						tc.name, rank, col.R, col.G, col.B, spread)
				}
				for _, pc := range provColors {
					if col == pc {
						t.Errorf("%s rank %d collided with provider color %+v", tc.name, rank, pc)
					}
				}
				if rank > 0 {
					if tc.dark {
						// Dark mode steps from bright silver (#D1D5DB) down to calm slate (#6B7280).
						if perceivedLuma(col) >= perceivedLuma(prev) {
							t.Errorf("dark rank %d luma %.1f should be darker than rank %d luma %.1f",
								rank, perceivedLuma(col), rank-1, perceivedLuma(prev))
						}
					} else {
						// Light mode steps from deep graphite (#374151) up to light slate (#9CA3AF).
						if perceivedLuma(col) <= perceivedLuma(prev) {
							t.Errorf("light rank %d luma %.1f should be lighter than rank %d luma %.1f",
								rank, perceivedLuma(col), rank-1, perceivedLuma(prev))
						}
					}
				}
				prev = col
			}
		})
	}
}
