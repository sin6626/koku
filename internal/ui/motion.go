package ui

import (
	"fmt"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sin6626/koku/internal/model"
)

// Koku's three restrained Apple-native spring animation presets.
// All presets strictly use Duration + Bounce (never mixed with Stiffness/Damping).
var (
	// SpringSnappy drives responsive control indicators, filter pills, and hover overlays.
	SpringSnappy = ui.Animation{
		Spring: ui.SpringOptions{
			Duration: 220 * time.Millisecond,
			Bounce:   0.08,
		},
	}

	// SpringSnappyColor drives snappy color and opacity transitions while respecting ReduceMotion.
	SpringSnappyColor = ui.Animation{
		Spring: ui.SpringOptions{
			Duration: 220 * time.Millisecond,
			Bounce:   0.08,
		},
		Oklab:     true,
		NonMotion: true,
	}

	// SpringSmooth drives critically damped bar heights, progress bars, and Oklab theme transitions.
	SpringSmooth = ui.Animation{
		Spring: ui.SpringOptions{
			Duration: 380 * time.Millisecond,
			Bounce:   0.0,
		},
		Oklab: true,
	}

	// SpringSmoothColor keeps Oklab theme and surface color transitions gentle under ReduceMotion.
	SpringSmoothColor = ui.Animation{
		Spring: ui.SpringOptions{
			Duration: 380 * time.Millisecond,
			Bounce:   0.0,
		},
		Oklab:     true,
		NonMotion: true,
	}

	// SpringGentle drives buoyant detail panel and filter chip reveal/collapse transitions.
	SpringGentle = ui.Animation{
		Spring: ui.SpringOptions{
			Duration: 320 * time.Millisecond,
			Bounce:   0.14,
		},
	}
)

type segmentIndicatorMatch struct {
	group string
}

type trendBarAnimKey struct {
	granularity string
	idx         int
	prov        model.Provider
}

func snappyIndicatorTransition(group string) ui.ElementTransition {
	anim := SpringSnappy
	anim.Oklab = true
	return ui.ElementTransition{
		Animation: &anim,
		Position:  true,
		Size:      true,
		Colors:    true,
		Match:     segmentIndicatorMatch{group: group},
	}
}

func gentleHeightRevealTransition() ui.ElementTransition {
	anim := SpringGentle
	return ui.ElementTransition{
		Animation: &anim,
		Height:    true,
		Enter:     &ui.Motion{Collapse: true, Opacity: 0},
		Exit:      &ui.Motion{Collapse: true, Opacity: 0},
	}
}

func gentleRowPositionTransition() ui.ElementTransition {
	anim := SpringGentle
	return ui.ElementTransition{
		Animation: &anim,
		Position:  true,
	}
}

func gentleChipRevealTransition() ui.ElementTransition {
	anim := SpringGentle
	return ui.ElementTransition{
		Animation: &anim,
		Width:     true,
		Position:  true,
		Enter:     &ui.Motion{Collapse: true, Scale: 0.94, Opacity: 0},
		Exit:      &ui.Motion{Collapse: true, Scale: 0.94, Opacity: 0},
	}
}

func gentlePopoverTransition() ui.ElementTransition {
	anim := SpringGentle
	return ui.ElementTransition{
		Animation: &anim,
		Enter:     &ui.Motion{Y: -6, Scale: 0.96, Opacity: 0},
		Exit:      &ui.Motion{Y: -4, Scale: 0.97, Opacity: 0},
	}
}

// animatePalette interpolates theme surfaces, borders, text, and chart tokens in Oklab space.
func animatePalette(root ui.Element, target Palette) Palette {
	pal := Palette{
		Dark:             target.Dark,
		Canvas:           root.AnimateColor("pal-canvas", target.Canvas, SpringSmoothColor),
		Card:             root.AnimateColor("pal-card", target.Card, SpringSmoothColor),
		CardHover:        root.AnimateColor("pal-card-hover", target.CardHover, SpringSmoothColor),
		CardActive:       root.AnimateColor("pal-card-active", target.CardActive, SpringSmoothColor),
		Border:           root.AnimateColor("pal-border", target.Border, SpringSmoothColor),
		ActiveBorder:     root.AnimateColor("pal-active-border", target.ActiveBorder, SpringSmoothColor),
		Divider:          root.AnimateColor("pal-divider", target.Divider, SpringSmoothColor),
		TextPrimary:      root.AnimateColor("pal-text-primary", target.TextPrimary, SpringSmoothColor),
		TextSecondary:    root.AnimateColor("pal-text-secondary", target.TextSecondary, SpringSmoothColor),
		TextTertiary:     root.AnimateColor("pal-text-tertiary", target.TextTertiary, SpringSmoothColor),
		Accent:           root.AnimateColor("pal-accent", target.Accent, SpringSmoothColor),
		AccentSoft:       root.AnimateColor("pal-accent-soft", target.AccentSoft, SpringSmoothColor),
		PillBg:           root.AnimateColor("pal-pill-bg", target.PillBg, SpringSmoothColor),
		PillBorder:       root.AnimateColor("pal-pill-border", target.PillBorder, SpringSmoothColor),
		PillActiveBg:     root.AnimateColor("pal-pill-active-bg", target.PillActiveBg, SpringSmoothColor),
		PillActiveBorder: root.AnimateColor("pal-pill-active-border", target.PillActiveBorder, SpringSmoothColor),
		TooltipBg:        root.AnimateColor("pal-tooltip-bg", target.TooltipBg, SpringSmoothColor),
		TooltipBorder:    root.AnimateColor("pal-tooltip-border", target.TooltipBorder, SpringSmoothColor),
		PopoverBg:        root.AnimateColor("pal-popover-bg", target.PopoverBg, SpringSmoothColor),
		PopoverBorder:    root.AnimateColor("pal-popover-border", target.PopoverBorder, SpringSmoothColor),
		SelectedBg:       root.AnimateColor("pal-selected-bg", target.SelectedBg, SpringSmoothColor),
		SelectedText:     root.AnimateColor("pal-selected-text", target.SelectedText, SpringSmoothColor),
		TrackBg:          root.AnimateColor("pal-track-bg", target.TrackBg, SpringSmoothColor),
		GridLine:         root.AnimateColor("pal-grid-line", target.GridLine, SpringSmoothColor),
		SegmentBg:        root.AnimateColor("pal-segment-bg", target.SegmentBg, SpringSmoothColor),
		SegmentActive:    root.AnimateColor("pal-segment-active", target.SegmentActive, SpringSmoothColor),
		HoverColumn:      root.AnimateColor("pal-hover-col", target.HoverColumn, SpringSmoothColor),
		Danger:           root.AnimateColor("pal-danger", target.Danger, SpringSmoothColor),
		Success:          root.AnimateColor("pal-success", target.Success, SpringSmoothColor),
		Claude:           root.AnimateColor("pal-claude", target.Claude, SpringSmoothColor),
		Codex:            root.AnimateColor("pal-codex", target.Codex, SpringSmoothColor),
		Antigravity:      root.AnimateColor("pal-antigravity", target.Antigravity, SpringSmoothColor),
	}
	for i := range pal.ClaudeShades {
		pal.ClaudeShades[i] = root.AnimateColor(fmt.Sprintf("pal-cs-%d", i), target.ClaudeShades[i], SpringSmoothColor)
	}
	for i := range pal.CodexShades {
		pal.CodexShades[i] = root.AnimateColor(fmt.Sprintf("pal-xs-%d", i), target.CodexShades[i], SpringSmoothColor)
	}
	for i := range pal.AntigravityShades {
		pal.AntigravityShades[i] = root.AnimateColor(fmt.Sprintf("pal-as-%d", i), target.AntigravityShades[i], SpringSmoothColor)
	}
	for i := range pal.ProjectRamp {
		pal.ProjectRamp[i] = root.AnimateColor(fmt.Sprintf("pal-pr-%d", i), target.ProjectRamp[i], SpringSmoothColor)
	}
	for i := range pal.HeatmapLevels {
		pal.HeatmapLevels[i] = root.AnimateColor(fmt.Sprintf("pal-hm-%d", i), target.HeatmapLevels[i], SpringSmoothColor)
	}
	return pal
}

func clampPercent(v float32) float32 {
	if v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}

func clampUnit(v float32) float32 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}
