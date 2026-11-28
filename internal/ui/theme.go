package ui

import (
	"github.com/egoist/mygo/ui"
	"github.com/sin6626/koku/internal/model"
)

// Palette defines Koku's restrained Apple-native light and dark color tokens.
type Palette struct {
	Dark          bool
	Canvas        ui.Color
	Card          ui.Color
	CardHover     ui.Color
	CardActive    ui.Color
	Border        ui.Color
	Divider       ui.Color
	TextPrimary   ui.Color
	TextSecondary ui.Color
	TextTertiary  ui.Color
	Accent        ui.Color
	AccentSoft    ui.Color
	TrackBg       ui.Color
	GridLine      ui.Color
	SegmentBg     ui.Color
	SegmentActive ui.Color
	HoverColumn   ui.Color
	Danger        ui.Color
	Success       ui.Color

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
		return p.Accent
	}
}

// BuildTheme constructs both the MyGo ui.Theme and Koku's semantic Palette.
func BuildTheme(dark bool) (*ui.Theme, Palette) {
	if dark {
		pal := Palette{
			Dark:          true,
			Canvas:        ui.Hex("#141619"),
			Card:          ui.Hex("#1C1F24"),
			CardHover:     ui.Hex("#23272E"),
			CardActive:    ui.Hex("#1F2A3E"),
			Border:        ui.Hex("#2B3038"),
			Divider:       ui.Hex("#242932"),
			TextPrimary:   ui.Hex("#F3F4F6"),
			TextSecondary: ui.Hex("#9CA3AF"),
			TextTertiary:  ui.Hex("#6B7280"),
			Accent:        ui.Hex("#5B8FF9"),
			AccentSoft:    ui.Hex("#5B8FF9").Alpha(0.16),
			TrackBg:       ui.Hex("#2A2F38"),
			GridLine:      ui.Hex("#252A33"),
			SegmentBg:     ui.Hex("#20242B"),
			SegmentActive: ui.Hex("#2E343F"),
			HoverColumn:   ui.Hex("#FFFFFF").Alpha(0.05),
			Danger:        ui.Hex("#F87171"),
			Success:       ui.Hex("#46B896"),

			Claude:      ui.Hex("#E58D5C"),
			Codex:       ui.Hex("#5B8FF9"),
			Antigravity: ui.Hex("#46B896"),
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
		t.AccentHover = ui.Hex("#73A0FA")
		t.AccentPressed = ui.Hex("#4B7FE8")
		t.Radius = 8
		t.FontSize = 13
		return t, pal
	}

	pal := Palette{
		Dark:          false,
		Canvas:        ui.Hex("#F5F6F8"),
		Card:          ui.Hex("#FFFFFF"),
		CardHover:     ui.Hex("#F8F9FB"),
		CardActive:    ui.Hex("#EEF3FE"),
		Border:        ui.Hex("#E5E7EB"),
		Divider:       ui.Hex("#F0F2F5"),
		TextPrimary:   ui.Hex("#111827"),
		TextSecondary: ui.Hex("#6B7280"),
		TextTertiary:  ui.Hex("#9CA3AF"),
		Accent:        ui.Hex("#2F6FED"),
		AccentSoft:    ui.Hex("#2F6FED").Alpha(0.10),
		TrackBg:       ui.Hex("#ECEEF2"),
		GridLine:      ui.Hex("#ECEEF2"),
		SegmentBg:     ui.Hex("#EAECEF"),
		SegmentActive: ui.Hex("#FFFFFF"),
		HoverColumn:   ui.Hex("#111827").Alpha(0.045),
		Danger:        ui.Hex("#DC2626"),
		Success:       ui.Hex("#2F9E7E"),

		Claude:      ui.Hex("#D97742"),
		Codex:       ui.Hex("#2F6FED"),
		Antigravity: ui.Hex("#2F9E7E"),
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
	t.AccentHover = ui.Hex("#255ED9")
	t.AccentPressed = ui.Hex("#1E50BE")
	t.Radius = 8
	t.FontSize = 13
	return t, pal
}
