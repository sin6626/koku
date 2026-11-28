package ui

import (
	"fmt"
	"math"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/sin6626/koku/internal/model"
)

// renderTrendCard renders the full-width stacked bar trend card with hover inspection.
func (d *Dashboard) renderTrendCard(c *ui.Context, pal Palette) {
	buckets := d.data.Trend
	granularity := trendGranularityLabel(d.rangeMode)

	ui.Column(c).FillWidth().Padding(14, 16, 12, 16).Radius(10).
		Background(pal.Card).Border(1, pal.Border).Gap(8).Children(func() {
		// Header row: title + granularity + provider legend on left; hover readout on right
		ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(12).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Gap(12).Children(func() {
				ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
					ui.Text(c, "消耗趋势").FontSize(13).FontWeight(600).TextColor(pal.TextPrimary).NoWrap()
					ui.Text(c, granularity).FontSize(11).TextColor(pal.TextTertiary).NoWrap()
				})
				// Provider legend dots
				ui.Row(c).AlignItems(ui.Center).Gap(10).Children(func() {
					for _, prov := range model.AllProviders() {
						if d.providerFilter != model.ProviderAll && d.providerFilter != prov {
							continue
						}
						ui.Row(c).AlignItems(ui.Center).Gap(4).Children(func() {
							ui.Box(c).Size(7, 7).Radius(3.5).Background(pal.ProviderColor(prov))
							ui.Text(c, prov.DisplayName()).FontSize(11).TextColor(pal.TextSecondary).NoWrap()
						})
					}
				})
			})

			// Right side: active hover summary or subtle hint
			if d.hoverBucket >= 0 && d.hoverBucket < len(buckets) {
				b := buckets[d.hoverBucket]
				ui.Text(c, formatHoverSummary(b, d.rangeMode)).FontSize(11.5).
					FontFeatures("tnum").TextColor(pal.TextPrimary).NoWrap()
			} else {
				peak := maxBucketTokens(buckets)
				if peak > 0 {
					ui.Text(c, fmt.Sprintf("峰值 %s · 悬停柱体查看明细", FormatTokens(peak))).
						FontSize(11).FontFeatures("tnum").TextColor(pal.TextTertiary).NoWrap()
				} else {
					ui.Text(c, "当前范围暂无消耗记录").FontSize(11).TextColor(pal.TextTertiary).NoWrap()
				}
			}
		})

		// Interactive stacked bar canvas
		canvas := ui.Box(c.Key("trend-canvas")).FillWidth().Height(148)
		const (
			leftPad   float32 = 46
			rightPad  float32 = 8
			topPad    float32 = 10
			bottomPad float32 = 22
		)

		// Pointer hit-testing for hovered bucket
		d.hoverBucket = -1
		if len(buckets) > 0 {
			if px, py, over := canvas.PointerPosition(); over {
				bounds := canvas.Bounds()
				plotW := bounds.W - leftPad - rightPad
				plotH := bounds.H - topPad - bottomPad
				if plotW > 0 && plotH > 0 && px >= leftPad && px <= leftPad+plotW && py >= topPad && py <= topPad+plotH {
					idx := int(((px - leftPad) / plotW) * float32(len(buckets)))
					if idx < 0 {
						idx = 0
					}
					if idx >= len(buckets) {
						idx = len(buckets) - 1
					}
					d.hoverBucket = idx
				}
			}
		}

		hoverIdx := d.hoverBucket
		rangeMode := d.rangeMode
		canvas.Draw(func(p *ui.Painter, r ui.Rect) {
			drawStackedBarChart(p, r, buckets, pal, hoverIdx, rangeMode, leftPad, rightPad, topPad, bottomPad)
		})
	})
}

func drawStackedBarChart(
	p *ui.Painter,
	r ui.Rect,
	buckets []model.TrendBucket,
	pal Palette,
	hoverIdx int,
	rangeMode model.TimeRange,
	leftPad, rightPad, topPad, bottomPad float32,
) {
	plotX := r.X + leftPad
	plotY := r.Y + topPad
	plotW := r.W - leftPad - rightPad
	plotH := r.H - topPad - bottomPad
	if plotW <= 10 || plotH <= 10 {
		return
	}

	rawMax := float64(maxBucketTokens(buckets))
	yMax := niceCeiling(rawMax)
	if yMax <= 0 {
		yMax = 100
	}

	// Horizontal grid lines & Y-axis labels (4 clean intervals: 0, 25%, 50%, 75%, 100%)
	const gridSteps = 4
	for i := 0; i <= gridSteps; i++ {
		frac := float32(i) / float32(gridSteps)
		y := plotY + plotH*(1-frac)
		lineColor := pal.GridLine
		if i == 0 {
			lineColor = pal.Border
		}
		p.Line(plotX, y, plotX+plotW, y, 1, lineColor)

		val := yMax * float64(frac)
		lbl := FormatAxisTokens(val)
		span := ui.Span{
			Text:     lbl,
			Size:     10,
			Color:    pal.TextTertiary,
			Features: "tnum",
		}
		tw, th := p.MeasureText(leftPad-6, span)
		lx := plotX - tw - 7
		if lx < r.X {
			lx = r.X
		}
		ly := y - th/2
		if ly < r.Y {
			ly = r.Y
		}
		p.RichText(lx, ly, leftPad-6, span)
	}

	n := len(buckets)
	if n == 0 {
		msg := ui.Span{Text: "暂无趋势数据", Size: 12, Color: pal.TextTertiary}
		tw, th := p.MeasureText(plotW, msg)
		p.RichText(plotX+(plotW-tw)/2, plotY+(plotH-th)/2, plotW, msg)
		return
	}

	slotW := plotW / float32(n)
	barW := slotW * 0.62
	if barW > 34 {
		barW = 34
	}
	if barW < 3 {
		barW = max(2, slotW-1)
	}

	// Stack order bottom -> top: Claude, Codex, Antigravity
	stackOrder := model.AllProviders()

	for i, b := range buckets {
		slotX := plotX + float32(i)*slotW
		barX := slotX + (slotW-barW)/2

		// Hover column backdrop
		if i == hoverIdx {
			p.Fill(ui.Rect{X: slotX + 1, Y: plotY, W: max(1, slotW-2), H: plotH}, pal.HoverColumn, 4)
		}

		// Collect non-zero provider segments for this bucket
		type seg struct {
			prov model.Provider
			val  int64
		}
		var segs []seg
		for _, prov := range stackOrder {
			if v := b.ByProvider[prov]; v > 0 {
				segs = append(segs, seg{prov: prov, val: v})
			}
		}

		var accVal int64
		for si, s := range segs {
			loFrac := float32(float64(accVal) / yMax)
			hiFrac := float32(float64(accVal+s.val) / yMax)
			accVal += s.val

			yBot := plotY + plotH*(1-loFrac)
			yTop := plotY + plotH*(1-hiFrac)
			h := yBot - yTop
			if h < 1.5 {
				h = 1.5
				yTop = yBot - h
			}
			// Keep a subtle 1px gap between stacked segments when tall enough
			if si > 0 && h > 3 {
				h -= 1
			}
			if yTop < plotY {
				yTop = plotY
				h = yBot - yTop
			}

			col := pal.ProviderColor(s.prov)
			if hoverIdx >= 0 && i != hoverIdx {
				col = col.Alpha(0.72)
			}

			var radii [4]float32
			if si == len(segs)-1 {
				rad := min(float32(3), barW/2)
				radii = [4]float32{rad, rad, 0, 0}
			}
			p.FillRadii(ui.Rect{X: barX, Y: yTop, W: barW, H: h}, radii, col)
		}
	}

	// Smart non-overlapping X-axis tick labels
	xIndices := pickXAxisIndices(n, rangeMode)
	labelY := plotY + plotH + 5
	for _, idx := range xIndices {
		if idx < 0 || idx >= n {
			continue
		}
		lbl := formatXTickLabel(buckets[idx], rangeMode)
		span := ui.Span{
			Text:     lbl,
			Size:     10,
			Color:    pal.TextTertiary,
			Features: "tnum",
		}
		if idx == hoverIdx {
			span.Color = pal.TextPrimary
			span.Weight = 600
		}
		tw, _ := p.MeasureText(60, span)
		cx := plotX + (float32(idx)+0.5)*slotW
		lx := cx - tw/2
		if lx < plotX {
			lx = plotX
		}
		if lx+tw > plotX+plotW {
			lx = plotX + plotW - tw
		}
		p.RichText(lx, labelY, tw+2, span)
	}
}

func pickXAxisIndices(n int, r model.TimeRange) []int {
	if n <= 0 {
		return nil
	}
	if n <= 8 {
		out := make([]int, n)
		for i := 0; i < n; i++ {
			out[i] = i
		}
		return out
	}
	if r == model.RangeToday && n == 24 {
		return []int{0, 4, 8, 12, 16, 20, 23}
	}
	step := max(1, (n-1)/6)
	var out []int
	for i := 0; i < n; i += step {
		out = append(out, i)
	}
	if out[len(out)-1] != n-1 {
		if n-1-out[len(out)-1] < step/2 && len(out) > 1 {
			out[len(out)-1] = n - 1
		} else {
			out = append(out, n-1)
		}
	}
	return out
}

func formatXTickLabel(b model.TrendBucket, r model.TimeRange) string {
	if r == model.RangeToday {
		return b.Label + ":00"
	}
	return b.Label
}

func formatHoverSummary(b model.TrendBucket, r model.TimeRange) string {
	label := b.Label
	if r == model.RangeToday {
		label = b.Label + ":00"
	}
	if b.TotalTokens == 0 {
		return fmt.Sprintf("%s · 0 tokens", label)
	}
	var parts []string
	parts = append(parts, fmt.Sprintf("%s · %s (%s)", label, FormatTokens(b.TotalTokens), FormatUSD(b.CostUSD)))
	for _, p := range model.AllProviders() {
		if v := b.ByProvider[p]; v > 0 {
			short := shortProviderName(p)
			parts = append(parts, fmt.Sprintf("%s %s", short, FormatTokens(v)))
		}
	}
	return strings.Join(parts, "  ·  ")
}

func shortProviderName(p model.Provider) string {
	switch p {
	case model.ProviderClaude:
		return "Claude"
	case model.ProviderCodex:
		return "Codex"
	case model.ProviderAntigravity:
		return "AG"
	default:
		return string(p)
	}
}

func trendGranularityLabel(r model.TimeRange) string {
	switch r {
	case model.RangeToday:
		return "按小时"
	case model.RangeWeek:
		return "近 7 天"
	case model.RangeMonth:
		return "近 30 天"
	default:
		return "全部时段"
	}
}

func maxBucketTokens(buckets []model.TrendBucket) int64 {
	var m int64
	for _, b := range buckets {
		if b.TotalTokens > m {
			m = b.TotalTokens
		}
	}
	return m
}

// niceCeiling rounds v up to a clean multiple divisible by 4 so 4 grid steps
// always yield crisp integer ticks (e.g. 0, 20M, 40M, 60M, 80M).
func niceCeiling(v float64) float64 {
	if v <= 0 {
		return 0
	}
	exp := math.Floor(math.Log10(v))
	base := math.Pow(10, exp)
	norm := v / base
	var mult float64
	switch {
	case norm <= 1.2:
		mult = 1.2
	case norm <= 1.6:
		mult = 1.6
	case norm <= 2:
		mult = 2
	case norm <= 2.4:
		mult = 2.4
	case norm <= 3.2:
		mult = 3.2
	case norm <= 4:
		mult = 4
	case norm <= 6:
		mult = 6
	case norm <= 8:
		mult = 8
	default:
		mult = 10
	}
	return mult * base
}
