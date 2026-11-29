package ui

import (
	"fmt"
	"math"
	"time"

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
	canDrill  bool
}

// renderTrendCard renders the full-width stacked bar trend card with Smooth bar
// height springs, Snappy bill-grade hover tooltip, and click-to-drill-down.
func (d *Dashboard) renderTrendCard(c *ui.Context, pal Palette) {
	buckets := d.data.Trend
	granularity := trendGranularityLabel(d.rangeMode, buckets)
	now := time.Now()
	todayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	anyDrillable := hasDrillableBuckets(buckets, d.rangeMode, todayStart)

	ui.Column(c).FillWidth().Padding(14, 16, 12, 16).Radius(10).
		Background(pal.Card).Border(1, pal.Border).Gap(8).Children(func() {
		// Header row: title + granularity + provider legend on left; hover readout on right
		ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(12).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Gap(12).Children(func() {
				ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
					ui.Text(c, "消耗趋势").FontSize(13).FontWeight(600).TextColor(pal.TextPrimary).NoWrap()
					ui.Text(c, granularity).FontSize(11).TextColor(pal.TextTertiary).NoWrap()
				})
				// Provider / active model legend dots
				ui.Row(c).AlignItems(ui.Center).Gap(10).Children(func() {
					if d.modelFilter != "" && d.modelFilterProvider != "" {
						ui.Row(c).AlignItems(ui.Center).Gap(4).Children(func() {
							ui.Box(c).Size(6, 6).Radius(3).Background(pal.ModelColor(d.modelFilterProvider, d.modelFilter))
							ui.Text(c, d.modelFilter).FontSize(11).TextColor(pal.TextSecondary).NoWrap()
						})
					} else {
						for _, prov := range model.AllProviders() {
							if d.providerFilter != model.ProviderAll && d.providerFilter != prov {
								continue
							}
							ui.Row(c).AlignItems(ui.Center).Gap(4).Children(func() {
								ui.Box(c).Size(6, 6).Radius(3).Background(pal.ProviderColor(prov))
								ui.Text(c, prov.DisplayName()).FontSize(11).TextColor(pal.TextSecondary).NoWrap()
							})
						}
					}
				})
			})

			// Right side: active hover summary or subtle hint
			if d.hoverBucket >= 0 && d.hoverBucket < len(buckets) {
				b := buckets[d.hoverBucket]
				drill := canDrillBucket(b, d.rangeMode, todayStart)
				ui.Text(c, formatHoverHeader(b, drill)).FontSize(11).
					FontFeatures("tnum").TextColor(pal.TextSecondary).NoWrap().Ellipsis("…")
			} else {
				peak := maxBucketTokens(buckets)
				if peak > 0 {
					hint := fmt.Sprintf("峰值 %s · 悬停查看明细", FormatTokens(peak))
					if anyDrillable {
						hint += " · 点击柱体下钻"
					}
					ui.Text(c, hint).FontSize(11).FontFeatures("tnum").TextColor(pal.TextTertiary).NoWrap()
				} else {
					ui.Text(c, "当前范围暂无消耗记录").FontSize(11).TextColor(pal.TextTertiary).NoWrap()
				}
			}
		})

		// Interactive stacked bar canvas (tall enough to house rich multi-line bill tooltips cleanly)
		canvas := ui.Box(c.Key("trend-canvas")).FillWidth().Height(176)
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

		// Click-to-drill-down when hovering a drillable bar
		hoveredDrillable := d.hoverBucket >= 0 && d.hoverBucket < len(buckets) &&
			canDrillBucket(buckets[d.hoverBucket], d.rangeMode, todayStart)
		if hoveredDrillable {
			canvas = canvas.Cursor(ui.CursorPointer)
			if canvas.Clicked() {
				d.drillIntoBucket(buckets[d.hoverBucket], todayStart)
				return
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
				animFrac := clampUnit(canvas.AnimateTo(trendBarAnimKey{granularity: b.Granularity, idx: i, prov: prov}, targetFrac, SpringSmooth))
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

		displayDrillable := displayIdx >= 0 && displayIdx < len(buckets) &&
			canDrillBucket(buckets[displayIdx], d.rangeMode, todayStart)

		hoverVis := trendHoverVisual{
			activeIdx: d.hoverBucket,
			bucketIdx: displayIdx,
			alpha:     hoverAlpha,
			normX:     animNormX,
			normW:     animNormW,
			canDrill:  displayDrillable,
		}
		rangeMode := d.rangeMode
		modelFilter := d.modelFilter
		modelFilterProv := d.modelFilterProvider
		canvas.Draw(func(p *ui.Painter, r ui.Rect) {
			drawStackedBarChart(p, r, buckets, animBars, yMax, pal, hoverVis, rangeMode, modelFilter, modelFilterProv, leftPad, rightPad, topPad, bottomPad)
		})
	})
}

func canDrillBucket(b model.TrendBucket, rangeMode model.TimeRange, todayStart time.Time) bool {
	if rangeMode == model.RangeToday {
		return false
	}
	if b.Start.IsZero() {
		return false
	}
	// Do not drill into future calendar days that haven't happened yet.
	bDay := time.Date(b.Start.Year(), b.Start.Month(), b.Start.Day(), 0, 0, 0, 0, todayStart.Location())
	if bDay.After(todayStart) {
		return false
	}
	return b.Granularity == "day" || b.Granularity == "week" || b.Granularity == "month"
}

func hasDrillableBuckets(buckets []model.TrendBucket, rangeMode model.TimeRange, todayStart time.Time) bool {
	for _, b := range buckets {
		if canDrillBucket(b, rangeMode, todayStart) {
			return true
		}
	}
	return false
}

func drillHintText(b model.TrendBucket) string {
	switch b.Granularity {
	case "day":
		return "点击柱体查看该日按小时明细"
	case "week":
		return "点击柱体钻入该周视图"
	case "month":
		return "点击柱体钻入该月视图"
	default:
		return ""
	}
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
	modelFilter string,
	modelFilterProv model.Provider,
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

	var hoveredBarTopY float32 = plotY + plotH
	for i := range buckets {
		slotX := plotX + float32(i)*slotW
		barX := slotX + (slotW-barW)/2

		segs := animBars[i]
		var accFrac float32
		barTop := plotY + plotH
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
			if si > 0 && h > 3 {
				h -= 1
			}
			if yTop < plotY {
				yTop = plotY
				h = yBot - yTop
			}
			if yTop < barTop {
				barTop = yTop
			}

			col := pal.ProviderColor(s.prov)
			if modelFilter != "" && modelFilterProv == s.prov {
				col = pal.ModelColor(modelFilterProv, modelFilter)
			}
			if hover.alpha > 0.01 && i != hover.bucketIdx {
				col = col.Alpha(1 - 0.30*hover.alpha)
			}

			var radii [4]float32
			if si == len(segs)-1 {
				rad := min(float32(3), barW/2)
				radii = [4]float32{rad, rad, 0, 0}
			}
			p.FillRadii(ui.Rect{X: barX, Y: yTop, W: barW, H: h}, radii, col)
		}
		if i == hover.bucketIdx {
			hoveredBarTopY = barTop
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

	// Bill-grade floating hover tooltip with smart left/right flip & bar-top avoidance
	if hover.alpha > 0.01 && hover.bucketIdx >= 0 && hover.bucketIdx < n {
		drawHoverTooltip(p, r, plotX, plotY, plotW, plotH, barW, hoveredBarTopY, buckets[hover.bucketIdx], pal, hover)
	}
}

func drawHoverTooltip(
	p *ui.Painter,
	canvasRect ui.Rect,
	plotX, plotY, plotW, plotH, barW, hoveredBarTopY float32,
	b model.TrendBucket,
	pal Palette,
	hover trendHoverVisual,
) {
	a := hover.alpha
	const (
		padX float32 = 10
		padY float32 = 8
	)

	titleText := FormatBucketDetailTitle(b)
	titleSpan := ui.Span{
		Text:     titleText,
		Size:     10.5,
		Weight:   600,
		Color:    pal.TextPrimary.Alpha(a),
		Features: "tnum",
	}

	// Compact card for zero-usage buckets
	if b.TotalTokens == 0 {
		emptyText := "该时段无消耗记录"
		if hover.canDrill {
			emptyText = "无消耗记录 · " + drillHintText(b)
		}
		emptySpan := ui.Span{
			Text:  emptyText,
			Size:  9.5,
			Color: pal.TextSecondary.Alpha(a),
		}
		tw1, th1 := p.MeasureText(240, titleSpan)
		tw2, th2 := p.MeasureText(240, emptySpan)
		boxW := max(tw1, tw2) + padX*2
		boxH := padY*2 + th1 + 3 + th2
		boxX, boxY := placeTooltipRect(canvasRect, plotX, plotY, plotW, plotH, barW, hoveredBarTopY, hover.normX, boxW, boxH, a)
		paintTooltipShell(p, ui.Rect{X: boxX, Y: boxY, W: boxW, H: boxH}, pal, a)
		p.RichText(boxX+padX, boxY+padY, boxW-padX*2, titleSpan)
		p.RichText(boxX+padX, boxY+padY+th1+3, boxW-padX*2, emptySpan)
		return
	}

	reqSpan := ui.Span{
		Text:     fmt.Sprintf("%s 次请求", FormatCount(b.EventCount)),
		Size:     9.5,
		Color:    pal.TextTertiary.Alpha(a),
		Features: "tnum",
	}
	totSpan := ui.Span{
		Text:     FormatTokens(b.TotalTokens) + " tokens",
		Size:     12,
		Weight:   700,
		Color:    pal.TextPrimary.Alpha(a),
		Features: "tnum",
	}
	costSpan := ui.Span{
		Text:     FormatUSD(b.CostUSD),
		Size:     11.5,
		Weight:   600,
		Color:    pal.TextSecondary.Alpha(a),
		Features: "tnum",
	}

	splitText := fmt.Sprintf("入 %s · 出 %s · 缓读 %s · 缓写 %s",
		FormatTokens(b.InputTokens),
		FormatTokens(b.OutputTokens),
		FormatTokens(b.CacheReadTokens),
		FormatTokens(b.CacheWriteTokens),
	)
	if b.ReasoningTokens > 0 {
		splitText += " · 推理 " + FormatTokens(b.ReasoningTokens)
	}
	splitSpan := ui.Span{
		Text:     splitText,
		Size:     9.2,
		Color:    pal.TextSecondary.Alpha(a),
		Features: "tnum",
	}

	// Build top-4 model rows + optional "+N 其他模型"
	type modelRowRender struct {
		hasDot  bool
		dotCol  ui.Color
		name    ui.Span
		tokSpan ui.Span
		usdSpan ui.Span
		tokW    float32
		usdW    float32
		rowH    float32
	}
	const maxModels = 4
	var modelRows []modelRowRender
	limit := min(maxModels, len(b.Models))
	for i := 0; i < limit; i++ {
		m := b.Models[i]
		ns := ui.Span{
			Text:  truncateModelLabel(m.Model, 30),
			Size:  9.5,
			Color: pal.TextPrimary.Alpha(a),
		}
		ts := ui.Span{
			Text:     FormatTokens(m.TotalTokens),
			Size:     9.5,
			Weight:   600,
			Color:    pal.TextPrimary.Alpha(a),
			Features: "tnum",
		}
		us := ui.Span{
			Text:     FormatUSD(m.CostUSD),
			Size:     9.5,
			Color:    pal.TextSecondary.Alpha(a),
			Features: "tnum",
		}
		_, nh := p.MeasureText(190, ns)
		tw, th := p.MeasureText(70, ts)
		uw, uh := p.MeasureText(70, us)
		modelRows = append(modelRows, modelRowRender{
			hasDot:  true,
			dotCol:  pal.ModelColor(m.Provider, m.Model).Alpha(a),
			name:    ns,
			tokSpan: ts,
			usdSpan: us,
			tokW:    tw,
			usdW:    uw,
			rowH:    max(nh, max(th, uh)),
		})
	}
	if len(b.Models) > maxModels {
		var restTok int64
		var restUSD float64
		for _, m := range b.Models[maxModels:] {
			restTok += m.TotalTokens
			restUSD += m.CostUSD
		}
		ns := ui.Span{
			Text:  fmt.Sprintf("+%d 其他模型", len(b.Models)-maxModels),
			Size:  9.2,
			Color: pal.TextTertiary.Alpha(a),
		}
		ts := ui.Span{
			Text:     FormatTokens(restTok),
			Size:     9.2,
			Color:    pal.TextTertiary.Alpha(a),
			Features: "tnum",
		}
		us := ui.Span{
			Text:     FormatUSD(restUSD),
			Size:     9.2,
			Color:    pal.TextTertiary.Alpha(a),
			Features: "tnum",
		}
		_, nh := p.MeasureText(150, ns)
		tw, th := p.MeasureText(70, ts)
		uw, uh := p.MeasureText(60, us)
		modelRows = append(modelRows, modelRowRender{
			hasDot:  false,
			name:    ns,
			tokSpan: ts,
			usdSpan: us,
			tokW:    tw,
			usdW:    uw,
			rowH:    max(nh, max(th, uh)),
		})
	}

	// Measure header / summary / split lines
	t1W, t1H := p.MeasureText(220, titleSpan)
	r1W, r1H := p.MeasureText(100, reqSpan)
	totW, totH := p.MeasureText(200, totSpan)
	cW, cH := p.MeasureText(100, costSpan)
	spW, spH := p.MeasureText(300, splitSpan)

	row1H := max(t1H, r1H)
	row2H := max(totH, cH)

	contentW := max(float32(288), max(t1W+r1W+14, max(totW+cW+14, spW)))
	maxAllowedW := max(float32(240), min(float32(348), plotW*0.50))
	if contentW > maxAllowedW {
		contentW = maxAllowedW
	}
	boxW := contentW + padX*2

	// Re-measure split line against actual contentW in case it wraps cleanly
	_, spH = p.MeasureText(contentW, splitSpan)

	boxH := padY*2 + row1H + 3 + row2H + 2 + spH
	if len(modelRows) > 0 {
		boxH += 6 + 1 + 5 // divider spacing
		for i, mr := range modelRows {
			boxH += mr.rowH
			if i < len(modelRows)-1 {
				boxH += 3
			}
		}
	}

	var hintSpan ui.Span
	var hintH float32
	if hover.canDrill {
		if ht := drillHintText(b); ht != "" {
			hintSpan = ui.Span{
				Text:  ht,
				Size:  8.8,
				Color: pal.TextTertiary.Alpha(a),
			}
			_, hintH = p.MeasureText(contentW, hintSpan)
			boxH += 5 + hintH
		}
	}

	boxX, boxY := placeTooltipRect(canvasRect, plotX, plotY, plotW, plotH, barW, hoveredBarTopY, hover.normX, boxW, boxH, a)
	paintTooltipShell(p, ui.Rect{X: boxX, Y: boxY, W: boxW, H: boxH}, pal, a)

	curY := boxY + padY
	leftX := boxX + padX
	rightEdge := boxX + boxW - padX

	// Row 1: exact period title + request count
	p.RichText(leftX, curY, max(20, contentW-r1W-8), titleSpan)
	p.RichText(rightEdge-r1W, curY+(row1H-r1H)/2, r1W+2, reqSpan)
	curY += row1H + 3

	// Row 2: total tokens + equivalent USD
	p.RichText(leftX, curY, max(20, contentW-cW-8), totSpan)
	p.RichText(rightEdge-cW, curY+(row2H-cH)/2, cW+2, costSpan)
	curY += row2H + 2

	// Row 3: token split
	p.RichText(leftX, curY, contentW+2, splitSpan)
	curY += spH

	// Model breakdown rows
	if len(modelRows) > 0 {
		curY += 5
		p.Line(leftX, curY, rightEdge, curY, 1, pal.Divider.Alpha(a))
		curY += 6

		var maxUSDW, maxTokW float32 = 46, 42
		for _, mr := range modelRows {
			if mr.usdW > maxUSDW {
				maxUSDW = mr.usdW
			}
			if mr.tokW > maxTokW {
				maxTokW = mr.tokW
			}
		}
		for i, mr := range modelRows {
			nameX := leftX
			if mr.hasDot {
				dotY := curY + (mr.rowH-6)/2
				p.Fill(ui.Rect{X: leftX, Y: dotY, W: 6, H: 6}, mr.dotCol, 3)
				nameX = leftX + 10
			}
			nameMaxW := max(40, contentW-(nameX-leftX)-maxTokW-maxUSDW-14)
			p.RichText(nameX, curY, nameMaxW, mr.name)

			usdX := rightEdge - mr.usdW
			tokRight := rightEdge - maxUSDW - 8
			tokX := tokRight - mr.tokW
			p.RichText(tokX, curY, mr.tokW+2, mr.tokSpan)
			p.RichText(usdX, curY, mr.usdW+2, mr.usdSpan)

			curY += mr.rowH
			if i < len(modelRows)-1 {
				curY += 3
			}
		}
	}

	if hintH > 0 {
		curY += 5
		p.RichText(leftX, curY, contentW+2, hintSpan)
	}
}

// placeTooltipRect positions the floating tooltip to the right or left of the
// hovered bar so it never obscures the bar's top and never clips out of bounds.
func placeTooltipRect(
	canvasRect ui.Rect,
	plotX, plotY, plotW, plotH, barW, hoveredBarTopY, normX, boxW, boxH, alpha float32,
) (float32, float32) {
	centerX := plotX + normX*plotW
	halfBar := max(float32(6), barW/2)
	const gap float32 = 12

	rightX := centerX + halfBar + gap
	leftX := centerX - halfBar - gap - boxW

	minX := canvasRect.X + 4
	maxX := canvasRect.X + canvasRect.W - boxW - 4
	if maxX < minX {
		maxX = minX
	}

	var boxX float32
	switch {
	case rightX+boxW <= canvasRect.X+canvasRect.W-4:
		boxX = rightX
	case leftX >= minX:
		boxX = leftX
	default:
		// Pick the roomier side and clamp cleanly.
		spaceRight := (canvasRect.X + canvasRect.W - 4) - (centerX + halfBar)
		spaceLeft := (centerX - halfBar) - minX
		if spaceRight >= spaceLeft {
			boxX = rightX
		} else {
			boxX = leftX
		}
		if boxX < minX {
			boxX = minX
		}
		if boxX > maxX {
			boxX = maxX
		}
	}

	// Vertically anchor gently near upper plot / bar top, clamped strictly inside canvasRect.
	minY := canvasRect.Y + 2
	maxY := canvasRect.Y + canvasRect.H - boxH - 2
	if maxY < minY {
		maxY = minY
	}
	targetY := plotY + 2
	if hoveredBarTopY > plotY+boxH*0.4 && hoveredBarTopY-boxH*0.35 > targetY {
		targetY = hoveredBarTopY - boxH*0.35
	}
	boxY := targetY + 3*(1-alpha)
	if boxY < minY {
		boxY = minY
	}
	if boxY > maxY {
		boxY = maxY
	}
	return boxX, boxY
}

func paintTooltipShell(p *ui.Painter, rect ui.Rect, pal Palette, alpha float32) {
	shadowAlpha := float32(0.10) * alpha
	if pal.Dark {
		shadowAlpha = float32(0.42) * alpha
	}
	p.Shadow(rect, 8, 0, 3, 12, 0, ui.Hex("#000000").Alpha(shadowAlpha))
	p.Fill(rect, pal.TooltipBg.Alpha(0.98*alpha), 8)
	p.Stroke(rect, pal.TooltipBorder.Alpha(alpha), 8, 1)
}

func truncateModelLabel(name string, maxRunes int) string {
	runes := []rune(name)
	if len(runes) <= maxRunes {
		return name
	}
	if maxRunes <= 2 {
		return string(runes[:maxRunes])
	}
	return string(runes[:maxRunes-1]) + "…"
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

func formatHoverHeader(b model.TrendBucket, canDrill bool) string {
	title := FormatBucketDetailTitle(b)
	if b.TotalTokens == 0 {
		return fmt.Sprintf("%s · 0 tokens", title)
	}
	s := fmt.Sprintf("%s · %s (%s)", title, FormatTokens(b.TotalTokens), FormatUSD(b.CostUSD))
	if canDrill {
		s += " · 点击下钻"
	}
	return s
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

func trendGranularityLabel(r model.TimeRange, buckets []model.TrendBucket) string {
	switch r {
	case model.RangeToday:
		return "按小时"
	case model.RangeWeek:
		return "按日（自然周）"
	case model.RangeMonth:
		return "按日（自然月）"
	default:
		if len(buckets) > 0 {
			switch buckets[0].Granularity {
			case "day":
				return "按日"
			case "week":
				return "按周"
			case "month":
				return "按月"
			}
		}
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
