package ui

import (
	"fmt"
	"math"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sin6626/koku/internal/model"
)

type heatmapLayout struct {
	weeks     int
	cell      float32
	gap       float32
	gridX     float32
	gridY     float32
	gridW     float32
	gridH     float32
	canvasH   float32
	labelX    float32
	topPad    float32
	bottomPad float32
}

// computeHeatmapLayout computes responsive cell size, gap, and centered grid origin
// for a 7-row × N-week GitHub-style heatmap without horizontal clipping or crowding.
func computeHeatmapLayout(canvasW float32, weeks int) heatmapLayout {
	if weeks <= 0 {
		weeks = 26
	}
	const (
		leftGutter float32 = 22
		rightPad   float32 = 4
		topPad     float32 = 18
		bottomPad  float32 = 4
	)

	var (
		gap     float32 = 4.5
		maxCell float32 = 17.5
		minCell float32 = 8.0
	)
	if weeks > 30 {
		gap = 2.5
		maxCell = 14.5
		minCell = 6.0
	}

	availW := canvasW - leftGutter - rightPad
	if availW < 100 {
		availW = 100
	}

	cell := (availW - gap*float32(weeks-1)) / float32(weeks)
	if cell > maxCell {
		cell = maxCell
	}
	if cell < minCell {
		// Narrow window fallback: tighten gap slightly so cells stay clean and never overflow.
		gap = max(1.5, gap*0.7)
		cell = (availW - gap*float32(weeks-1)) / float32(weeks)
		if cell < 4 {
			cell = 4
		}
	}

	gridW := float32(weeks)*cell + float32(weeks-1)*gap
	gridH := 7*cell + 6*gap

	extraX := availW - gridW
	if extraX < 0 {
		extraX = 0
	}
	gridX := leftGutter + extraX/2
	labelX := gridX - leftGutter

	return heatmapLayout{
		weeks:     weeks,
		cell:      cell,
		gap:       gap,
		gridX:     gridX,
		gridY:     topPad,
		gridW:     gridW,
		gridH:     gridH,
		canvasH:   topPad + gridH + bottomPad,
		labelX:    labelX,
		topPad:    topPad,
		bottomPad: bottomPad,
	}
}

func (l heatmapLayout) cellRect(originX, originY float32, idx int) ui.Rect {
	col := idx / 7
	row := idx % 7
	return ui.Rect{
		X: originX + l.gridX + float32(col)*(l.cell+l.gap),
		Y: originY + l.gridY + float32(row)*(l.cell+l.gap),
		W: l.cell,
		H: l.cell,
	}
}

func (l heatmapLayout) hitTest(px, py float32, totalDays int) int {
	if totalDays <= 0 || px < l.gridX || py < l.gridY || px > l.gridX+l.gridW || py > l.gridY+l.gridH {
		return -1
	}
	pitch := l.cell + l.gap
	if pitch <= 0 {
		return -1
	}
	col := int((px - l.gridX) / pitch)
	row := int((py - l.gridY) / pitch)
	if col < 0 || col >= l.weeks || row < 0 || row >= 7 {
		return -1
	}
	// Require pointer to be inside the square (with 1px forgiving margin), not far inside a gap
	remX := (px - l.gridX) - float32(col)*pitch
	remY := (py - l.gridY) - float32(row)*pitch
	if remX > l.cell+1.5 || remY > l.cell+1.5 {
		return -1
	}
	idx := col*7 + row
	if idx < 0 || idx >= totalDays {
		return -1
	}
	return idx
}

type heatmapHoverVisual struct {
	activeIdx int
	dayIdx    int
	alpha     float32
	cellCX    float32
	cellCY    float32
}

// renderHeatmapCard renders the full-width GitHub-style daily token consumption
// contribution wall with 26-week / 52-week switching, rich theme-adapted tooltip,
// and click-to-jump-to-day interactivity.
func (d *Dashboard) renderHeatmapCard(c *ui.Context, pal Palette) {
	hm := d.heatmap
	weeks := d.heatmapWeeks
	if weeks <= 0 {
		weeks = 26
	}
	if hm.Weeks > 0 {
		weeks = hm.Weeks
	}
	now := time.Now()
	todayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())

	var selectedDayKey string
	if d.rangeMode == model.RangeToday {
		selectedDayKey = todayStart.AddDate(0, 0, d.periodOffset).Format("2006-01-02")
	}

	ui.Column(c.Key("heatmap-card")).FillWidth().Padding(14, 16, 12, 16).Radius(10).
		Background(pal.Card).Border(1, pal.Border).Gap(8).Children(func() {
		// Header row: title on left; summary stats + 半年/全年 segmented switcher on right
		ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(10).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
				ui.Text(c, "每日消耗热力图").FontSize(13).FontWeight(600).TextColor(pal.TextPrimary).NoWrap()
				spanTag := "近 26 周"
				if weeks >= 52 {
					spanTag = "近 52 周"
				}
				ui.Text(c, spanTag).FontSize(11).TextColor(pal.TextTertiary).NoWrap()
			})

			ui.Row(c).AlignItems(ui.Center).Gap(10).Children(func() {
				statsText := formatHeatmapHeaderStats(hm)
				ui.Text(c, statsText).FontSize(11).FontFeatures("tnum").TextColor(pal.TextSecondary).NoWrap()

				// Compact 半年 / 全年 switcher
				ui.Row(c.Key("seg-heatmap")).Background(pal.SegmentBg).Padding(2).Radius(6).Gap(1).Children(func() {
					opts := []struct {
						weeks int
						label string
					}{
						{26, "半年"},
						{52, "全年"},
					}
					for _, opt := range opts {
						active := d.heatmapWeeks == opt.weeks
						el := ui.Box(c.Key(fmt.Sprintf("hm-span-%d", opt.weeks))).
							Padding(2.5, 8).Radius(4.5).Cursor(ui.CursorPointer)
						txtTarget := pal.TextTertiary
						if active {
							txtTarget = pal.TextPrimary
						} else if el.Hovered() {
							txtTarget = pal.TextSecondary
						}
						txtCol := el.AnimateColor("txt", txtTarget, SpringSnappyColor)
						el.Children(func() {
							if active {
								ui.Box(c.Key(fmt.Sprintf("hm-pill-%d", opt.weeks))).
									Absolute().Top(0).Right(0).Bottom(0).Left(0).
									Radius(4.5).Background(pal.SegmentActive).Border(1, pal.ActiveBorder).
									ZIndex(-1).
									Transition(snappyIndicatorTransition("heatmap-span"))
							}
							t := ui.Text(c, opt.label).FontSize(10.5).TextColor(txtCol).NoWrap()
							if active {
								t.FontWeight(600)
							}
						})
						if el.Clicked() && !active {
							d.heatmapWeeks = opt.weeks
							d.hoverHeatmapIdx = -1
							d.lastHoverHeatmapIdx = -1
							d.heatmapHoverVisible = false
							d.reloadHeatmap()
						}
					}
				})
			})
		})

		// Estimate clean height matching current span so first frame never jumps
		estW := float32(900)
		if d.lastHeatmapCanvasW > 200 {
			estW = d.lastHeatmapCanvasW
		}
		estLayout := computeHeatmapLayout(estW, weeks)
		canvas := ui.Box(c.Key("heatmap-canvas")).FillWidth().Height(estLayout.canvasH)

		bounds := canvas.Bounds()
		if bounds.W > 100 {
			d.lastHeatmapCanvasW = bounds.W
		}
		lay := computeHeatmapLayout(max(bounds.W, estW), weeks)

		// Pointer hit-testing
		d.hoverHeatmapIdx = -1
		if len(hm.Days) > 0 {
			if px, py, over := canvas.PointerPosition(); over && bounds.W > 10 {
				actualLay := computeHeatmapLayout(bounds.W, weeks)
				d.hoverHeatmapIdx = actualLay.hitTest(px, py, len(hm.Days))
				lay = actualLay
			}
		}

		// Click-to-jump into Day view for the clicked square
		if d.hoverHeatmapIdx >= 0 && d.hoverHeatmapIdx < len(hm.Days) {
			canvas = canvas.Cursor(ui.CursorPointer)
			if canvas.Clicked() {
				clickedDay := hm.Days[d.hoverHeatmapIdx]
				d.selectExactDay(clickedDay.Date, now)
				return
			}
		}

		// Snappy spring hover tooltip animation state
		if d.hoverHeatmapIdx >= 0 && d.hoverHeatmapIdx < len(hm.Days) {
			d.lastHoverHeatmapIdx = d.hoverHeatmapIdx
		} else if d.lastHoverHeatmapIdx >= len(hm.Days) {
			d.lastHoverHeatmapIdx = -1
		}
		activeHover := d.hoverHeatmapIdx >= 0 && d.hoverHeatmapIdx < len(hm.Days)
		displayIdx := d.lastHoverHeatmapIdx
		var targetCX, targetCY, targetAlpha float32
		if displayIdx >= 0 && displayIdx < len(hm.Days) {
			cr := lay.cellRect(0, 0, displayIdx)
			targetCX = cr.X + cr.W/2
			targetCY = cr.Y + cr.H/2
		}
		if activeHover {
			targetAlpha = 1
		}

		var animCX, animCY float32
		if activeHover && !d.heatmapHoverVisible {
			animCX = canvas.Jump("hm-hover-cx", targetCX)
			animCY = canvas.Jump("hm-hover-cy", targetCY)
		} else {
			animCX = canvas.AnimateTo("hm-hover-cx", targetCX, SpringSnappy)
			animCY = canvas.AnimateTo("hm-hover-cy", targetCY, SpringSnappy)
		}
		hoverAlpha := clampUnit(canvas.AnimateTo("hm-hover-alpha", targetAlpha, SpringSnappyColor))
		d.heatmapHoverVisible = activeHover

		hoverVis := heatmapHoverVisual{
			activeIdx: d.hoverHeatmapIdx,
			dayIdx:    displayIdx,
			alpha:     hoverAlpha,
			cellCX:    animCX,
			cellCY:    animCY,
		}

		canvas.Draw(func(p *ui.Painter, r ui.Rect) {
			drawHeatmapCanvas(p, r, hm, weeks, selectedDayKey, pal, hoverVis)
		})

		// Footer row: subtle interaction hint on left, GitHub-style 少 [L0..L4] 多 legend on right
		ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(8).Children(func() {
			ui.Text(c, "点击任意日期查看当天明细").FontSize(10.5).TextColor(pal.TextTertiary).NoWrap()

			ui.Row(c).AlignItems(ui.Center).Gap(4).Children(func() {
				ui.Text(c, "少").FontSize(10.5).TextColor(pal.TextTertiary).NoWrap()
				ui.Row(c).AlignItems(ui.Center).Gap(3).Children(func() {
					for lvl := 0; lvl < 5; lvl++ {
						sq := ui.Box(c).Size(10, 10).Radius(2.5).Background(pal.HeatmapLevels[lvl])
						if lvl == 0 {
							sq.Border(1, pal.Border.Alpha(0.75))
						}
					}
				})
				ui.Text(c, "多").FontSize(10.5).TextColor(pal.TextTertiary).NoWrap()
			})
		})
	})
}

func formatHeatmapHeaderStats(hm model.HeatmapData) string {
	if hm.ActiveDays == 0 {
		return "暂无活跃记录"
	}
	out := fmt.Sprintf("活跃 %d 天 · 连续 %d 天", hm.ActiveDays, hm.CurrentStreak)
	if hm.PeakTokens > 0 && len(hm.PeakDay) >= 10 {
		mmdd := hm.PeakDay[5:7] + "/" + hm.PeakDay[8:10]
		out += fmt.Sprintf(" · 峰值 %s (%s)", FormatTokens(hm.PeakTokens), mmdd)
	}
	return out
}

func drawHeatmapCanvas(
	p *ui.Painter,
	r ui.Rect,
	hm model.HeatmapData,
	weeks int,
	selectedDayKey string,
	pal Palette,
	hover heatmapHoverVisual,
) {
	if r.W < 60 || r.H < 40 {
		return
	}
	lay := computeHeatmapLayout(r.W, weeks)

	// 1. Weekday labels on left gutter: 一 (row 0), 三 (row 2), 五 (row 4)
	wdLabels := []struct {
		row   int
		label string
	}{
		{0, "一"},
		{2, "三"},
		{4, "五"},
	}
	for _, wl := range wdLabels {
		span := ui.Span{
			Text:  wl.label,
			Size:  9.5,
			Color: pal.TextTertiary,
		}
		tw, th := p.MeasureText(18, span)
		rowY := r.Y + lay.gridY + float32(wl.row)*(lay.cell+lay.gap)
		lx := r.X + lay.gridX - tw - 7
		if lx < r.X {
			lx = r.X
		}
		ly := rowY + (lay.cell-th)/2
		p.RichText(lx, ly, tw+2, span)
	}

	if len(hm.Days) == 0 {
		msg := ui.Span{Text: "暂无每日消耗记录", Size: 11.5, Color: pal.TextTertiary}
		tw, th := p.MeasureText(r.W, msg)
		p.RichText(r.X+(r.W-tw)/2, r.Y+lay.gridY+(lay.gridH-th)/2, tw+4, msg)
		return
	}

	// 2. Top month labels aligned to columns where each month starts
	var lastLabelX float32 = -1000
	var lastMonth time.Month
	var lastYear int
	for col := 0; col < lay.weeks; col++ {
		baseIdx := col * 7
		if baseIdx >= len(hm.Days) {
			break
		}
		// Pick the month start inside this column if present; otherwise column 0's month.
		var labelMonth time.Month
		var labelYear int
		foundStart := false
		for row := 0; row < 7; row++ {
			idx := baseIdx + row
			if idx >= len(hm.Days) {
				break
			}
			d := hm.Days[idx].Date
			if d.Day() == 1 {
				labelMonth = d.Month()
				labelYear = d.Year()
				foundStart = true
				break
			}
		}
		if col == 0 && !foundStart {
			d := hm.Days[0].Date
			labelMonth = d.Month()
			labelYear = d.Year()
			foundStart = true
		}
		if !foundStart || (labelMonth == lastMonth && labelYear == lastYear) {
			continue
		}
		cx := r.X + lay.gridX + float32(col)*(lay.cell+lay.gap)
		if cx-lastLabelX < 28 {
			continue
		}
		span := ui.Span{
			Text:     fmt.Sprintf("%d月", int(labelMonth)),
			Size:     9.5,
			Color:    pal.TextTertiary,
			Features: "tnum",
		}
		tw, _ := p.MeasureText(36, span)
		if cx+tw <= r.X+r.W {
			p.RichText(cx, r.Y+2, tw+2, span)
			lastLabelX = cx
			lastMonth = labelMonth
			lastYear = labelYear
		}
	}

	// 3. Draw every day cell (rounded square)
	rad := min(float32(3.0), lay.cell*0.24)
	if rad < 2.0 {
		rad = 2.0
	}
	l0Border := pal.Border.Alpha(0.55)
	if pal.Dark {
		l0Border = pal.Border.Alpha(0.45)
	}

	for i, day := range hm.Days {
		cr := lay.cellRect(r.X, r.Y, i)
		lvl := day.Level
		if lvl < 0 {
			lvl = 0
		}
		if lvl > 4 {
			lvl = 4
		}
		fill := pal.HeatmapLevels[lvl]
		p.Fill(cr, fill, rad)
		if lvl == 0 {
			p.Stroke(cr, l0Border, rad, 0.75)
		}

		// Highlight currently selected day from Day view with a crisp neutral outline
		if selectedDayKey != "" && day.Day == selectedDayKey {
			p.Stroke(cr, pal.SelectedBg, rad, 1.5)
		}

		// Subtle hover ring on hovered cell
		if i == hover.activeIdx {
			p.Stroke(cr, pal.TextPrimary.Alpha(0.75), rad, 1.25)
		}
	}

	// 4. Theme-coordinated floating tooltip with smart flip & strict canvas bounds clamp
	if hover.alpha > 0.01 && hover.dayIdx >= 0 && hover.dayIdx < len(hm.Days) {
		drawHeatmapTooltip(p, r, lay, hm.Days[hover.dayIdx], pal, hover)
	}
}

func drawHeatmapTooltip(
	p *ui.Painter,
	canvasRect ui.Rect,
	lay heatmapLayout,
	day model.HeatmapDay,
	pal Palette,
	hover heatmapHoverVisual,
) {
	a := hover.alpha
	const (
		padX float32 = 10
		padY float32 = 7
	)

	titleText := fmt.Sprintf("%s (%s)", day.Day, weekdayZH(day.Date.Weekday()))
	titleSpan := ui.Span{
		Text:     titleText,
		Size:     10.5,
		Weight:   600,
		Color:    pal.TextPrimary.Alpha(a),
		Features: "tnum",
	}

	var line2Span, line3Span ui.Span
	hasLine3 := false
	if day.TotalTokens <= 0 {
		line2Span = ui.Span{
			Text:  "无记录 · 点击查看当天明细",
			Size:  9.5,
			Color: pal.TextSecondary.Alpha(a),
		}
	} else {
		line2Span = ui.Span{
			Text: fmt.Sprintf("%s tokens · %s · %s 次请求",
				FormatTokens(day.TotalTokens),
				FormatUSD(day.CostUSD),
				FormatCount(day.Requests),
			),
			Size:     10,
			Weight:   500,
			Color:    pal.TextPrimary.Alpha(a),
			Features: "tnum",
		}
		line3Span = ui.Span{
			Text: fmt.Sprintf("入 %s · 出 %s · 缓读 %s · 点击查看明细",
				FormatTokens(day.InputTokens),
				FormatTokens(day.OutputTokens),
				FormatTokens(day.CacheReadTokens),
			),
			Size:     9,
			Color:    pal.TextTertiary.Alpha(a),
			Features: "tnum",
		}
		hasLine3 = true
	}

	w1, h1 := p.MeasureText(280, titleSpan)
	w2, h2 := p.MeasureText(300, line2Span)
	var w3, h3 float32
	if hasLine3 {
		w3, h3 = p.MeasureText(300, line3Span)
	}

	contentW := max(w1, max(w2, w3))
	boxW := contentW + padX*2
	boxH := padY*2 + h1 + 3 + h2
	if hasLine3 {
		boxH += 2.5 + h3
	}

	cx := canvasRect.X + hover.cellCX
	cy := canvasRect.Y + hover.cellCY
	halfCell := lay.cell / 2
	const gap float32 = 10

	// Prefer right side of hovered square; flip left if near right edge.
	minX := canvasRect.X + 4
	maxX := canvasRect.X + canvasRect.W - boxW - 4
	if maxX < minX {
		maxX = minX
	}
	rightX := cx + halfCell + gap
	leftX := cx - halfCell - gap - boxW
	var boxX float32
	switch {
	case rightX+boxW <= canvasRect.X+canvasRect.W-4:
		boxX = rightX
	case leftX >= minX:
		boxX = leftX
	default:
		boxX = float32(math.Max(float64(minX), math.Min(float64(maxX), float64(cx-boxW/2))))
	}

	// Vertically align centered on hovered cell, strictly clamped inside canvasRect.
	minY := canvasRect.Y + 2
	maxY := canvasRect.Y + canvasRect.H - boxH - 2
	if maxY < minY {
		maxY = minY
	}
	boxY := cy - boxH/2 + 2*(1-a)
	if boxY < minY {
		boxY = minY
	}
	if boxY > maxY {
		boxY = maxY
	}

	paintTooltipShell(p, ui.Rect{X: boxX, Y: boxY, W: boxW, H: boxH}, pal, a)
	curY := boxY + padY
	p.RichText(boxX+padX, curY, contentW+2, titleSpan)
	curY += h1 + 3
	p.RichText(boxX+padX, curY, contentW+2, line2Span)
	if hasLine3 {
		curY += h2 + 2.5
		p.RichText(boxX+padX, curY, contentW+2, line3Span)
	}
}
