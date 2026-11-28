package ui

import (
	"github.com/egoist/mygo/ui"
	"github.com/sin6626/koku/internal/model"
)

// Palette defines Koku's restrained Apple-native light and dark color tokens.
type Palette struct {
	Dark             bool
	Canvas           ui.Color
	Card             ui.Color
	CardHover        ui.Color
	CardActive       ui.Color
	Border           ui.Color
	ActiveBorder     ui.Color
	Divider          ui.Color
	TextPrimary      ui.Color
	TextSecondary    ui.Color
	TextTertiary     ui.Color
	Accent           ui.Color
	AccentSoft       ui.Color
	PillBg           ui.Color
	PillBorder       ui.Color
	PillActiveBg     ui.Color
	PillActiveBorder ui.Color
	TooltipBg        ui.Color
	TooltipBorder    ui.Color
	TrackBg          ui.Color
	GridLine         ui.Color
	SegmentBg        ui.Color
	SegmentActive    ui.Color
	HoverColumn      ui.Color
	Danger           ui.Color
	Success          ui.Color

	Claude      ui.Color
	Codex       ui.Color
	Antigravity ui.Color
}

// ProviderColor returns the low-saturation signature color for a provider.
func (p Palette) ProviderColor(prov model.Provider) ui.Color {
	switch prov {
	case model.ProviderClaude:
		return p.Claude
	case model.ProviderCodex:
		return p.Codex
	case model.ProviderAntigravity:
		return p.Antigravity
	default:
		return p.TextSecondary
	}
}

// BuildTheme constructs both the MyGo ui.Theme and Koku's semantic Palette.
func BuildTheme(dark bool) (*ui.Theme, Palette) {
	if dark {
		pal := Palette{
			Dark:             true,
			Canvas:           ui.Hex("#141619"),
			Card:             ui.Hex("#1C1F24"),
			CardHover:        ui.Hex("#23272E"),
			CardActive:       ui.Hex("#22262E"),
			Border:           ui.Hex("#2B3038"),
			ActiveBorder:     ui.Hex("#3A414E"),
			Divider:          ui.Hex("#262B34"),
			TextPrimary:      ui.Hex("#F3F4F6"),
			TextSecondary:    ui.Hex("#9CA3AF"),
			TextTertiary:     ui.Hex("#6B7280"),
			Accent:           ui.Hex("#D1D5DB"),
			AccentSoft:       ui.Hex("#FFFFFF").Alpha(0.08),
			PillBg:           ui.Hex("#181B20"),
			PillBorder:       ui.Hex("#262B34"),
			PillActiveBg:     ui.Hex("#2B303A"),
			PillActiveBorder: ui.Hex("#485060"),
			TooltipBg:        ui.Hex("#262B34"),
			TooltipBorder:    ui.Hex("#434B59"),
			TrackBg:          ui.Hex("#2A2F38"),
			GridLine:         ui.Hex("#252A33"),
			SegmentBg:        ui.Hex("#20242B"),
			SegmentActive:    ui.Hex("#2E343F"),
			HoverColumn:      ui.Hex("#FFFFFF").Alpha(0.05),
			Danger:           ui.Hex("#E07070"),
			Success:          ui.Hex("#5E9E8B"),

			Claude:      ui.Hex("#D4885F"),
			Codex:       ui.Hex("#6688CC"),
			Antigravity: ui.Hex("#50A38B"),
		}
		t := ui.DarkTheme()
		t.Background = pal.Canvas
		t.Surface = pal.Card
		t.SurfaceHover = pal.CardHover
		t.SurfacePressed = pal.SegmentActive
		t.Border = pal.Border
		t.Text = pal.TextPrimary
		t.TextMuted = pal.TextSecondary
		t.Accent = pal.Accent
		t.AccentHover = ui.Hex("#E5E7EB")
		t.AccentPressed = ui.Hex("#9CA3AF")
		t.Radius = 8
		t.FontSize = 13
		return t, pal
	}

	pal := Palette{
		Dark:             false,
		Canvas:           ui.Hex("#F5F6F8"),
		Card:             ui.Hex("#FFFFFF"),
		CardHover:        ui.Hex("#F8F9FB"),
		CardActive:       ui.Hex("#F0F2F5"),
		Border:           ui.Hex("#E5E7EB"),
		ActiveBorder:     ui.Hex("#D1D5DB"),
		Divider:          ui.Hex("#E8EBF0"),
		TextPrimary:      ui.Hex("#111827"),
		TextSecondary:    ui.Hex("#6B7280"),
		TextTertiary:     ui.Hex("#9CA3AF"),
		Accent:           ui.Hex("#374151"),
		AccentSoft:       ui.Hex("#111827").Alpha(0.06),
		PillBg:           ui.Hex("#ECEEF2"),
		PillBorder:       ui.Hex("#E2E5EB"),
		PillActiveBg:     ui.Hex("#FFFFFF"),
		PillActiveBorder: ui.Hex("#C5CCD6"),
		TooltipBg:        ui.Hex("#FFFFFF"),
		TooltipBorder:    ui.Hex("#D1D5DB"),
		TrackBg:          ui.Hex("#ECEEF2"),
		GridLine:         ui.Hex("#ECEEF2"),
		SegmentBg:        ui.Hex("#EAECEF"),
		SegmentActive:    ui.Hex("#FFFFFF"),
		HoverColumn:      ui.Hex("#111827").Alpha(0.045),
		Danger:           ui.Hex("#C53B3B"),
		Success:          ui.Hex("#4E8A78"),

		Claude:      ui.Hex("#C8764B"),
		Codex:       ui.Hex("#4B6FB8"),
		Antigravity: ui.Hex("#3D8F78"),
	}
	t := ui.LightTheme()
	t.Background = pal.Canvas
	t.Surface = pal.Card
	t.SurfaceHover = pal.CardHover
	t.SurfacePressed = pal.SegmentBg
	t.Border = pal.Border
	t.Text = pal.TextPrimary
	t.TextMuted = pal.TextSecondary
	t.Accent = pal.Accent
	t.AccentHover = ui.Hex("#1F2937")
	t.AccentPressed = ui.Hex("#111827")
	t.Radius = 8
	t.FontSize = 13
	return t, pal
}
