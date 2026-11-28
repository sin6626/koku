package ui

import (
	"fmt"
	"math"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/sin6626/koku/internal/model"
)

type animatedBarSegment struct {
	prov   model.Provider
	frac   float32
	target int64
}

type trendHoverVisual struct {
	activeIdx int
	bucketIdx int
	alpha     float32
	normX     float32
	normW     float32
}

// renderTrendCard renders the full-width stacked bar trend card with Smooth bar
// height springs and a Snappy following hover overlay.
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
							ui.Box(c).Size(6, 6).Radius(3).Background(pal.ProviderColor(prov))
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

		// Compute Smooth spring animated bar heights in the build phase
		rawMax := float64(maxBucketTokens(buckets))
		yMax := niceCeiling(rawMax)
		if yMax <= 0 {
			yMax = 100
		}
		stackOrder := model.AllProviders()
		animBars := make([][]animatedBarSegment, len(buckets))
		for i, b := range buckets {
			segs := make([]animatedBarSegment, 0, len(stackOrder))
			for _, prov := range stackOrder {
				v := b.ByProvider[prov]
				targetFrac := float32(float64(v) / yMax)
				animFrac := clampUnit(canvas.AnimateTo(trendBarAnimKey{idx: i, prov: prov}, targetFrac, SpringSmooth))
				if v > 0 || animFrac > 0.0005 {
					segs = append(segs, animatedBarSegment{
						prov:   prov,
						frac:   animFrac,
						target: v,
					})
				}
			}
			animBars[i] = segs
		}

		// Compute Snappy spring hover column & floating tooltip animation state
		if d.hoverBucket >= 0 && d.hoverBucket < len(buckets) {
			d.lastHoverBucket = d.hoverBucket
		} else if d.lastHoverBucket >= len(buckets) {
			d.lastHoverBucket = -1
		}
		activeHover := d.hoverBucket >= 0 && d.hoverBucket < len(buckets)
		displayIdx := d.lastHoverBucket
		var targetNormX, targetNormW, targetAlpha float32
		if len(buckets) > 0 && displayIdx >= 0 && displayIdx < len(buckets) {
			targetNormW = 1.0 / float32(len(buckets))
			targetNormX = (float32(displayIdx) + 0.5) * targetNormW
		}
		if activeHover {
			targetAlpha = 1
		}

		var animNormX, animNormW float32
		if activeHover && !d.hoverVisible {
			// Entering hover from rest: snap horizontally to hovered bucket, fade in smoothly.
			animNormX = canvas.Jump("hover-norm-x", targetNormX)
			animNormW = canvas.Jump("hover-norm-w", targetNormW)
		} else {
			animNormX = canvas.AnimateTo("hover-norm-x", targetNormX, SpringSnappy)
			animNormW = canvas.AnimateTo("hover-norm-w", targetNormW, SpringSnappy)
		}
		hoverAlpha := clampUnit(canvas.AnimateTo("hover-alpha", targetAlpha, SpringSnappyColor))
		d.hoverVisible = activeHover

		hoverVis := trendHoverVisual{
			activeIdx: d.hoverBucket,
			bucketIdx: displayIdx,
			alpha:     hoverAlpha,
			normX:     animNormX,
			normW:     animNormW,
		}
		rangeMode := d.rangeMode
		canvas.Draw(func(p *ui.Painter, r ui.Rect) {
			drawStackedBarChart(p, r, buckets, animBars, yMax, pal, hoverVis, rangeMode, leftPad, rightPad, topPad, bottomPad)
		})
	})
}

func drawStackedBarChart(
	p *ui.Painter,
	r ui.Rect,
	buckets []model.TrendBucket,
	animBars [][]animatedBarSegment,
	yMax float64,
	pal Palette,
	hover trendHoverVisual,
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

	// Snappy smoothly-following hover column backdrop
	if hover.alpha > 0.01 && hover.normW > 0 {
		hlW := max(1, hover.normW*plotW-2)
		hlX := plotX + hover.normX*plotW - hlW/2
		if hlX < plotX {
			hlX = plotX
		}
		if hlX+hlW > plotX+plotW {
			hlX = plotX + plotW - hlW
		}
		col := pal.HoverColumn.Alpha((float32(pal.HoverColumn.A) / 255.0) * hover.alpha)
		p.Fill(ui.Rect{X: hlX, Y: plotY, W: hlW, H: plotH}, col, 4)
	}

	for i := range buckets {
		slotX := plotX + float32(i)*slotW
		barX := slotX + (slotW-barW)/2

		segs := animBars[i]
		var accFrac float32
		for si, s := range segs {
			loFrac := accFrac
			hiFrac := accFrac + s.frac
			if hiFrac > 1 {
				hiFrac = 1
			}
			accFrac = hiFrac

			yBot := plotY + plotH*(1-loFrac)
			yTop := plotY + plotH*(1-hiFrac)
			h := yBot - yTop
			if s.target > 0 && h < 1.5 {
				h = 1.5
				yTop = yBot - h
			}
			if h <= 0.2 {
				continue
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
			if hover.alpha > 0.01 && i != hover.bucketIdx {
				col = col.Alpha(1 - 0.28*hover.alpha)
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
		if idx == hover.activeIdx {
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

	// Snappy floating hover tooltip that follows horizontally and fades smoothly
	if hover.alpha > 0.01 && hover.bucketIdx >= 0 && hover.bucketIdx < n {
		drawHoverTooltip(p, plotX, plotY, plotW, buckets[hover.bucketIdx], pal, hover, rangeMode)
	}
}

func drawHoverTooltip(
	p *ui.Painter,
	plotX, plotY, plotW float32,
	b model.TrendBucket,
	pal Palette,
	hover trendHoverVisual,
	rangeMode model.TimeRange,
) {
	a := hover.alpha
	title := b.Label
	if rangeMode == model.RangeToday {
		title = b.Label + ":00"
	}
	headline := fmt.Sprintf("%s · %s", title, FormatTokens(b.TotalTokens))
	if b.CostUSD > 0 {
		headline += fmt.Sprintf(" (%s)", FormatUSD(b.CostUSD))
	}

	headSpan := ui.Span{
		Text:     headline,
		Size:     10.5,
		Weight:   600,
		Color:    pal.TextPrimary.Alpha(a),
		Features: "tnum",
	}
	hw, hh := p.MeasureText(260, headSpan)

	var subParts []string
	for _, prov := range model.AllProviders() {
		if v := b.ByProvider[prov]; v > 0 {
			subParts = append(subParts, fmt.Sprintf("%s %s", shortProviderName(prov), FormatTokens(v)))
		}
	}
	var subSpan ui.Span
	var sw, sh float32
	if len(subParts) > 0 {
		subSpan = ui.Span{
			Text:     strings.Join(subParts, " · "),
			Size:     9.5,
			Color:    pal.TextSecondary.Alpha(a),
			Features: "tnum",
		}
		sw, sh = p.MeasureText(260, subSpan)
	}

	const (
		padX float32 = 8
		padY float32 = 5
		gapY float32 = 2
	)
	contentW := max(hw, sw)
	boxW := contentW + padX*2
	boxH := hh + padY*2
	if sh > 0 {
		boxH += gapY + sh
	}

	centerX := plotX + hover.normX*plotW
	boxX := centerX - boxW/2
	if boxX < plotX+4 {
		boxX = plotX + 4
	}
	if boxX+boxW > plotX+plotW-4 {
		boxX = plotX + plotW - 4 - boxW
	}
	// Subtle vertical rise as tooltip fades in
	boxY := plotY + 4 + 4*(1-a)
	boxRect := ui.Rect{X: boxX, Y: boxY, W: boxW, H: boxH}

	shadowAlpha := float32(0.08) * a
	if pal.Dark {
		shadowAlpha = float32(0.32) * a
	}
	p.Shadow(boxRect, 7, 0, 2, 8, 0, ui.Hex("#000000").Alpha(shadowAlpha))
	p.Fill(boxRect, pal.TooltipBg.Alpha(0.97*a), 7)
	p.Stroke(boxRect, pal.TooltipBorder.Alpha(a), 7, 1)

	p.RichText(boxX+padX, boxY+padY, contentW+2, headSpan)
	if sh > 0 {
		p.RichText(boxX+padX, boxY+padY+hh+gapY, contentW+2, subSpan)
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
