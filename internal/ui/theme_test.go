package ui

import (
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
				"SegmentBg":        pal.SegmentBg,
				"SegmentActive":    pal.SegmentActive,
			}
			for name, col := range neutralTokens {
				if spread := maxChannelSpread(col); spread > 28 {
					t.Errorf("%s (%s) is too chromatic for restrained chrome: rgb=(%d,%d,%d) spread=%d",
						tc.name, name, col.R, col.G, col.B, spread)
				}
			}
		})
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
