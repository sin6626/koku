package ui

import (
	"hash/fnv"
	"strings"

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
	PopoverBg        ui.Color
	PopoverBorder    ui.Color
	SelectedBg       ui.Color
	SelectedText     ui.Color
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

	// Same-family shade ladders for distinguishing sibling models within one provider.
	// Ordered from flagship/deepest (index 0) to lightest/fastest (last index).
	ClaudeShades      [4]ui.Color
	CodexShades       [4]ui.Color
	AntigravityShades [5]ui.Color

	// Independent neutral graphite/slate ramp exclusively for project rankings.
	ProjectRamp [6]ui.Color

	// Low-saturation 5-level green scale exclusively for daily token heatmap & calendar activity dots.
	HeatmapLevels [5]ui.Color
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

// ModelColor returns a deterministic same-family shade for a (provider, model) pair
// so sibling models (e.g. gemini-4-neon-high vs gemini-4-hydrogen-tiered-high)
// are visually distinct while remaining inside their provider's restrained hue family.
func (p Palette) ModelColor(prov model.Provider, modelName string) ui.Color {
	idx := ModelShadeTier(prov, modelName)
	switch prov {
	case model.ProviderClaude:
		return p.ClaudeShades[idx%len(p.ClaudeShades)]
	case model.ProviderCodex:
		return p.CodexShades[idx%len(p.CodexShades)]
	case model.ProviderAntigravity:
		return p.AntigravityShades[idx%len(p.AntigravityShades)]
	default:
		return p.TextSecondary
	}
}

// ModelShadeTier deterministically maps a (provider, modelName) pair to a shade rung index.
// Lower indices represent flagship/heavier tiers; higher indices represent lighter/faster tiers.
func ModelShadeTier(prov model.Provider, modelName string) int {
	m := strings.ToLower(strings.TrimSpace(modelName))
	switch prov {
	case model.ProviderAntigravity:
		// 5 rungs:
		// 0: neon-high / pro flagship (richest pine green)
		// 1: neon-medium / neon-low / carbon (secondary pine green)
		// 2: hydrogen-high / hydrogen-orchestrator (soft mid-light pine)
		// 3: hydrogen-tiered / hydrogen-medium / hydrogen-low (gentle pale pine)
		// 4: flash (3.8-flash, 2.5-flash, etc.) / other lightweight (mist green)
		switch {
		case strings.Contains(m, "neon") && (strings.Contains(m, "-medium") || strings.Contains(m, "-low") || strings.Contains(m, "-mini")):
			return 1
		case strings.Contains(m, "neon") || strings.Contains(m, "-pro"):
			return 0
		case strings.Contains(m, "carbon") || strings.Contains(m, "opus"):
			return 1
		case strings.Contains(m, "hydrogen") && (strings.Contains(m, "tiered") || strings.Contains(m, "-medium") || strings.Contains(m, "-low") || strings.Contains(m, "-mini")):
			return 3
		case strings.Contains(m, "hydrogen") || strings.Contains(m, "sonnet"):
			return 2
		case strings.Contains(m, "flash") || strings.Contains(m, "haiku"):
			return 4
		default:
			return 1 + stableHashBucket(m, 4)
		}

	case model.ProviderClaude:
		// 4 rungs:
		// 0: opus (deep warm terracotta)
		// 1: sonnet (medium warm amber terracotta)
		// 2: fable / other mid-tier (soft warm clay)
		// 3: haiku (light apricot terracotta)
		switch {
		case strings.Contains(m, "opus"):
			return 0
		case strings.Contains(m, "sonnet"):
			return 1
		case strings.Contains(m, "fable"):
			return 2
		case strings.Contains(m, "haiku"):
			return 3
		default:
			return stableHashBucket(m, 4)
		}

	case model.ProviderCodex:
		// 4 rungs:
		// 0: gpt-6.2-* (deep slate blue)
		// 1: gpt-6-* (mid slate blue)
		// 2: gpt-6.1-* / o1 / o3 / o4 / gpt-5 (soft mist blue)
		// 3: mini / nano / codex-* / other (pale steel blue)
		switch {
		case strings.Contains(m, "mini") || strings.Contains(m, "nano"):
			return 3
		case strings.HasPrefix(m, "gpt-6.2"):
			return 0
		case strings.HasPrefix(m, "gpt-6.1") || strings.HasPrefix(m, "o1") || strings.HasPrefix(m, "o3") || strings.HasPrefix(m, "o4"):
			return 2
		case strings.HasPrefix(m, "gpt-6") || strings.HasPrefix(m, "gpt-4.1") || strings.HasPrefix(m, "gpt-4o"):
			return 1
		case strings.HasPrefix(m, "gpt-5"):
			return 2
		default:
			return 1 + stableHashBucket(m, 3)
		}

	default:
		return 0
	}
}

func stableHashBucket(s string, mod int) int {
	if mod <= 1 {
		return 0
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(s))
	return int(h.Sum32() % uint32(mod))
}

// ProjectRankColor returns an independent neutral graphite/slate shade by rank
// (0 = highest-volume project) so project bars never collide with provider colors.
func (p Palette) ProjectRankColor(rank, total int) ui.Color {
	n := len(p.ProjectRamp)
	if rank <= 0 || total <= 1 {
		return p.ProjectRamp[0]
	}
	if rank >= n {
		return p.ProjectRamp[n-1]
	}
	// Spread smoothly across the ramp when total <= n; saturate at tail for long lists.
	if total < n {
		idx := (rank * (n - 1)) / (total - 1)
		if idx >= n {
			idx = n - 1
		}
		return p.ProjectRamp[idx]
	}
	return p.ProjectRamp[rank]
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
			TooltipBg:        ui.Hex("#232730"),
			TooltipBorder:    ui.Hex("#3E4654"),
			PopoverBg:        ui.Hex("#1E2229"),
			PopoverBorder:    ui.Hex("#343A46"),
			SelectedBg:       ui.Hex("#E5E7EB"),
			SelectedText:     ui.Hex("#141619"),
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

			ClaudeShades: [4]ui.Color{
				ui.Hex("#BF6C43"), // opus: deep terracotta
				ui.Hex("#D88C62"), // sonnet: warm terracotta amber
				ui.Hex("#E8AC88"), // fable / mid: soft warm clay
				ui.Hex("#F3CAB0"), // haiku: light apricot
			},
			CodexShades: [4]ui.Color{
				ui.Hex("#4F74BF"), // gpt-6.2-*: deep slate blue
				ui.Hex("#6E92D8"), // gpt-6-*: mid slate blue
				ui.Hex("#94B2E6"), // gpt-6.1-* / o*: light mist blue
				ui.Hex("#B8CEF2"), // mini / nano: pale frost blue
			},
			AntigravityShades: [5]ui.Color{
				ui.Hex("#35967B"), // neon-high: deep rich pine
				ui.Hex("#52B196"), // neon-medium / carbon: mid pine
				ui.Hex("#76C7B0"), // hydrogen-high: soft sage pine
				ui.Hex("#9AD8C6"), // hydrogen-tiered / medium: light mint pine
				ui.Hex("#BCE6D9"), // flash / other: whisper frost pine
			},
			ProjectRamp: [6]ui.Color{
				ui.Hex("#D1D5DB"),
				ui.Hex("#BCC2CC"),
				ui.Hex("#A6AEBB"),
				ui.Hex("#919AA8"),
				ui.Hex("#7D8796"),
				ui.Hex("#6B7280"),
			},
			HeatmapLevels: [5]ui.Color{
				ui.Hex("#22262E"),
				ui.Hex("#1C3D33"),
				ui.Hex("#26614D"),
				ui.Hex("#358C6E"),
				ui.Hex("#4BB791"),
			},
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
		t.AccentText = ui.Hex("#141619")
		// Keep native tooltips & focus rings strictly dark-coordinated (never glaring white or blue).
		t.Inverse = pal.TooltipBg
		t.InverseText = pal.TextPrimary
		t.Focus = ui.Hex("#9CA3AF").Alpha(0.50)
		t.Selection = ui.Hex("#9CA3AF").Alpha(0.26)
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
		PopoverBg:        ui.Hex("#FFFFFF"),
		PopoverBorder:    ui.Hex("#D1D5DB"),
		SelectedBg:       ui.Hex("#1F242C"),
		SelectedText:     ui.Hex("#FFFFFF"),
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

		ClaudeShades: [4]ui.Color{
			ui.Hex("#A4552E"), // opus: deep terracotta
			ui.Hex("#C8764B"), // sonnet: warm terracotta amber
			ui.Hex("#DD9970"), // fable / mid: soft warm clay
			ui.Hex("#ECB999"), // haiku: light apricot
		},
		CodexShades: [4]ui.Color{
			ui.Hex("#33569C"), // gpt-6.2-*: deep slate blue
			ui.Hex("#5277C0"), // gpt-6-*: mid slate blue
			ui.Hex("#7C9ED6"), // gpt-6.1-* / o*: light mist blue
			ui.Hex("#A6BFE6"), // mini / nano: pale frost blue
		},
		AntigravityShades: [5]ui.Color{
			ui.Hex("#206956"), // neon-high: deep rich pine
			ui.Hex("#3B8E77"), // neon-medium / carbon: mid pine
			ui.Hex("#60A893"), // hydrogen-high: soft sage pine
			ui.Hex("#84C0AE"), // hydrogen-tiered / medium: light mint pine
			ui.Hex("#A8D5C7"), // flash / other: whisper mist green
		},
		ProjectRamp: [6]ui.Color{
			ui.Hex("#374151"),
			ui.Hex("#4B5563"),
			ui.Hex("#616B7A"),
			ui.Hex("#768090"),
			ui.Hex("#8A94A3"),
			ui.Hex("#9CA3AF"),
		},
		HeatmapLevels: [5]ui.Color{
			ui.Hex("#ECEEF2"),
			ui.Hex("#D4EBDF"),
			ui.Hex("#97D3B7"),
			ui.Hex("#58B28D"),
			ui.Hex("#2E8262"),
		},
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
	t.Inverse = ui.Hex("#1F242C")
	t.InverseText = ui.Hex("#F9FAFB")
	t.Focus = ui.Hex("#4B5563").Alpha(0.45)
	t.Selection = ui.Hex("#4B5563").Alpha(0.18)
	t.Radius = 8
	t.FontSize = 13
	return t, pal
}
