package ui

import (
	"fmt"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sin6626/koku/internal/model"
)

// CalendarCell represents one day slot in a Monday-first calendar month grid.
type CalendarCell struct {
	Date     time.Time
	Day      int
	DayKey   string
	InMonth  bool
	IsToday  bool
	IsFuture bool
}

// BuildCalendarMonthGrid generates all Monday-to-Sunday weeks covering (year, month),
// flagging out-of-month, today, and future dates relative to today.
func BuildCalendarMonthGrid(year int, month time.Month, today time.Time) []CalendarCell {
	loc := today.Location()
	if loc == nil {
		loc = time.Local
	}
	todayStart := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, loc)
	firstOfMonth := time.Date(year, month, 1, 0, 0, 0, 0, loc)
	lastOfMonth := firstOfMonth.AddDate(0, 1, -1)

	gridStart := mondayOfLocal(firstOfMonth)
	lastSunday := mondayOfLocal(lastOfMonth).AddDate(0, 0, 6)

	var cells []CalendarCell
	for d := gridStart; !d.After(lastSunday); d = d.AddDate(0, 0, 1) {
		cells = append(cells, CalendarCell{
			Date:     d,
			Day:      d.Day(),
			DayKey:   d.Format("2006-01-02"),
			InMonth:  d.Year() == year && d.Month() == month,
			IsToday:  d.Equal(todayStart),
			IsFuture: d.After(todayStart),
		})
	}
	return cells
}

// CanNavigateNextMonth reports whether the calendar popover can advance one month
// without entering a future month beyond today's calendar month.
func CanNavigateNextMonth(year int, month time.Month, today time.Time) bool {
	if year < today.Year() {
		return true
	}
	return year == today.Year() && month < today.Month()
}

// PeriodOffsetForDate computes the non-positive period offset (day, calendar week,
// or calendar month) from today to target.
func PeriodOffsetForDate(r model.TimeRange, target, today time.Time) int {
	loc := today.Location()
	if loc == nil {
		loc = time.Local
	}
	todayStart := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, loc)
	targetStart := time.Date(target.Year(), target.Month(), target.Day(), 0, 0, 0, 0, loc)

	switch r {
	case model.RangeToday:
		days := calendarDaysBetween(todayStart, targetStart)
		if days > 0 {
			return 0
		}
		return days
	case model.RangeWeek:
		curMon := mondayOfLocal(todayStart)
		tgtMon := mondayOfLocal(targetStart)
		weeks := calendarDaysBetween(curMon, tgtMon) / 7
		if weeks > 0 {
			return 0
		}
		return weeks
	case model.RangeMonth:
		months := (targetStart.Year()-todayStart.Year())*12 + int(targetStart.Month()-todayStart.Month())
		if months > 0 {
			return 0
		}
		return months
	default:
		return 0
	}
}

// calendarDaysBetween returns exact signed calendar day difference (to - from),
// immune to DST 23h/25h transitions.
func calendarDaysBetween(from, to time.Time) int {
	fUTC := time.Date(from.Year(), from.Month(), from.Day(), 0, 0, 0, 0, time.UTC)
	tUTC := time.Date(to.Year(), to.Month(), to.Day(), 0, 0, 0, 0, time.UTC)
	return int(tUTC.Sub(fUTC) / (24 * time.Hour))
}

// ActivePeriodMonth returns the calendar (year, month) that best anchors the
// currently viewed period when opening the calendar popover.
func ActivePeriodMonth(r model.TimeRange, offset int, today time.Time) (int, time.Month) {
	if offset > 0 {
		offset = 0
	}
	loc := today.Location()
	if loc == nil {
		loc = time.Local
	}
	todayStart := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, loc)
	switch r {
	case model.RangeToday:
		d := todayStart.AddDate(0, 0, offset)
		return d.Year(), d.Month()
	case model.RangeWeek:
		mon := mondayOfLocal(todayStart).AddDate(0, 0, offset*7)
		// If the selected week spans two months and includes today, anchor on today's month.
		sun := mon.AddDate(0, 0, 6)
		if !todayStart.Before(mon) && !todayStart.After(sun) {
			return todayStart.Year(), todayStart.Month()
		}
		return mon.Year(), mon.Month()
	case model.RangeMonth:
		m := time.Date(todayStart.Year(), todayStart.Month(), 1, 0, 0, 0, 0, loc).AddDate(0, offset, 0)
		return m.Year(), m.Month()
	default:
		return todayStart.Year(), todayStart.Month()
	}
}

// IsDateInSelectedPeriod reports whether date belongs to the active (rangeMode, offset) period.
func IsDateInSelectedPeriod(r model.TimeRange, offset int, date, today time.Time) bool {
	if offset > 0 {
		offset = 0
	}
	loc := today.Location()
	if loc == nil {
		loc = time.Local
	}
	todayStart := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, loc)
	d := time.Date(date.Year(), date.Month(), date.Day(), 0, 0, 0, 0, loc)

	switch r {
	case model.RangeToday:
		return d.Equal(todayStart.AddDate(0, 0, offset))
	case model.RangeWeek:
		mon := mondayOfLocal(todayStart).AddDate(0, 0, offset*7)
		sun := mon.AddDate(0, 0, 6)
		return !d.Before(mon) && !d.After(sun)
	case model.RangeMonth:
		m := time.Date(todayStart.Year(), todayStart.Month(), 1, 0, 0, 0, 0, loc).AddDate(0, offset, 0)
		return d.Year() == m.Year() && d.Month() == m.Month()
	default:
		return false
	}
}

// attachKokuTooltip attaches a restrained, light/dark-coordinated floating tooltip
// via TooltipBase, avoiding MyGo's default high-contrast inverted white box in dark mode.
func attachKokuTooltip(c *ui.Context, anchor ui.Element, text string, pal Palette) {
	if text == "" {
		return
	}
	shadowCol := ui.Hex("#000000").Alpha(0.12)
	if pal.Dark {
		shadowCol = ui.Hex("#000000").Alpha(0.45)
	}
	ui.TooltipBase(c, anchor, func(tip ui.Element) {
		tip.AttachTo(anchor, ui.AnchorTop, ui.AnchorBottom).Margin(0, 0, 6, 0).
			MaxWidth(300).Padding(5, 8).Radius(6).
			Background(pal.TooltipBg).Border(1, pal.TooltipBorder).
			Shadow(0, 3, 10, 0, shadowCol).
			Children(func() {
				ui.Text(c, text).FontSize(11).TextColor(pal.TextPrimary).FontFeatures("tnum")
			})
	})
}

// drawCalendarIcon renders a crisp vector calendar glyph via ui.Painter.
func drawCalendarIcon(p *ui.Painter, r ui.Rect, col ui.Color) {
	s := min(r.W, r.H)
	ox := r.X + (r.W-s)/2
	oy := r.Y + (r.H-s)/2

	body := ui.Rect{X: ox + 1, Y: oy + 2.5, W: s - 2, H: s - 3.5}
	p.Stroke(body, col, 2, 1.1)
	// Header separator
	p.Line(body.X+0.5, body.Y+3.2, body.X+body.W-0.5, body.Y+3.2, 1.0, col)
	// Two top rings
	p.Line(ox+3.5, oy+1.2, ox+3.5, oy+3.4, 1.1, col)
	p.Line(ox+s-3.5, oy+1.2, ox+s-3.5, oy+3.4, 1.1, col)
}

func (d *Dashboard) openCalendar(now time.Time) {
	y, m := ActivePeriodMonth(d.rangeMode, d.periodOffset, now)
	d.calendarYear = y
	d.calendarMonth = m
	d.calendarOpen = true
	d.reloadCalendarMonth()
}

func (d *Dashboard) stepCalendarMonth(delta int, now time.Time) {
	if d.calendarYear == 0 || d.calendarMonth == 0 {
		d.calendarYear, d.calendarMonth = ActivePeriodMonth(d.rangeMode, d.periodOffset, now)
	}
	if delta > 0 && !CanNavigateNextMonth(d.calendarYear, d.calendarMonth, now) {
		return
	}
	cur := time.Date(d.calendarYear, d.calendarMonth, 1, 0, 0, 0, 0, now.Location())
	next := cur.AddDate(0, delta, 0)
	// Never advance past current calendar month
	if next.Year() > now.Year() || (next.Year() == now.Year() && next.Month() > now.Month()) {
		next = time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
	}
	d.calendarYear = next.Year()
	d.calendarMonth = next.Month()
	d.reloadCalendarMonth()
}

func (d *Dashboard) selectCalendarDate(target time.Time, now time.Time) {
	d.userPickedRange = true
	d.periodOffset = PeriodOffsetForDate(d.rangeMode, target, now)
	d.calendarOpen = false
	d.resetHover()
	d.reloadFromCache()
}

func (d *Dashboard) selectExactDay(target time.Time, now time.Time) {
	d.userPickedRange = true
	d.rangeMode = model.RangeToday
	d.periodOffset = PeriodOffsetForDate(model.RangeToday, target, now)
	d.calendarOpen = false
	d.resetHover()
	d.reloadFromCache()
}

func (d *Dashboard) selectCalendarMonth(year int, month time.Month, now time.Time) {
	d.userPickedRange = true
	d.rangeMode = model.RangeMonth
	target := time.Date(year, month, 1, 0, 0, 0, 0, now.Location())
	d.periodOffset = PeriodOffsetForDate(model.RangeMonth, target, now)
	d.calendarOpen = false
	d.resetHover()
	d.reloadFromCache()
}

// renderCalendarPopover renders the floating Apple-native Calendar Popover
// anchored below the top-bar date stepper with Gentle spring open/close.
func (d *Dashboard) renderCalendarPopover(c *ui.Context, anchor ui.Element, pal Palette, now time.Time) {
	ui.Overlay(c, func() {
		if !d.calendarOpen {
			return
		}
		if d.calendarYear == 0 || d.calendarMonth == 0 {
			d.calendarYear, d.calendarMonth = ActivePeriodMonth(d.rangeMode, d.periodOffset, now)
			d.reloadCalendarMonth()
		}

		shadowCol := ui.Hex("#000000").Alpha(0.14)
		if pal.Dark {
			shadowCol = ui.Hex("#000000").Alpha(0.50)
		}

		panel := ui.Column(c.Key("calendar-popover")).
			AttachTo(anchor, ui.AnchorBottomStart, ui.AnchorTopStart).
			Margin(6, 0, 0, 0).
			Width(276).
			Padding(12, 12, 10, 12).
			Radius(12).
			Background(pal.PopoverBg).
			Border(1, pal.PopoverBorder).
			Shadow(0, 8, 24, 0, shadowCol).
			Gap(8).
			Transition(gentlePopoverTransition())

		// Absorb clicks on non-interactive popover whitespace.
		_ = panel.Clicked()

		panel.Children(func() {
			canNext := CanNavigateNextMonth(d.calendarYear, d.calendarMonth, now)

			// 1. Month navigation header: <  2026年 11月  >
			ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
				prevM := ui.Box(c.Key("cal-prev-month")).Size(26, 26).Center().Radius(6).Cursor(ui.CursorPointer)
				pBg := pal.CardHover.Alpha(0)
				if prevM.Hovered() {
					pBg = pal.CardHover
				}
				prevM = prevM.Background(prevM.AnimateColor("bg", pBg, SpringSnappyColor))
				prevM.Children(func() {
					ui.Text(c, "‹").FontSize(15).FontWeight(600).TextColor(pal.TextSecondary).NoWrap()
				})
				if prevM.Clicked() {
					d.stepCalendarMonth(-1, now)
				}

				monthTitle := fmt.Sprintf("%d年 %d月", d.calendarYear, int(d.calendarMonth))
				if d.rangeMode == model.RangeMonth {
					// In Month mode, clicking the month title picks that calendar month directly.
					mBtn := ui.Row(c.Key("cal-pick-month")).AlignItems(ui.Center).Gap(4).
						Padding(3, 8).Radius(6).Cursor(ui.CursorPointer)
					mBg := pal.CardHover.Alpha(0)
					if mBtn.Hovered() {
						mBg = pal.CardHover
					}
					mBtn = mBtn.Background(mBtn.AnimateColor("bg", mBg, SpringSnappyColor))
					mBtn.Children(func() {
						ui.Text(c, monthTitle).FontSize(13).FontWeight(600).FontFeatures("tnum").TextColor(pal.TextPrimary).NoWrap()
					})
					if mBtn.Clicked() {
						d.selectCalendarMonth(d.calendarYear, d.calendarMonth, now)
					}
				} else {
					ui.Text(c, monthTitle).FontSize(13).FontWeight(600).FontFeatures("tnum").TextColor(pal.TextPrimary).NoWrap()
				}

				nextM := ui.Box(c.Key("cal-next-month")).Size(26, 26).Center().Radius(6).Disabled(!canNext)
				nBg := pal.CardHover.Alpha(0)
				nCol := pal.TextTertiary.Alpha(0.35)
				if canNext {
					nextM = nextM.Cursor(ui.CursorPointer)
					nCol = pal.TextSecondary
					if nextM.Hovered() {
						nBg = pal.CardHover
					}
				}
				nextM = nextM.Background(nextM.AnimateColor("bg", nBg, SpringSnappyColor))
				nextM.Children(func() {
					ui.Text(c, "›").FontSize(15).FontWeight(600).TextColor(nCol).NoWrap()
				})
				if canNext && nextM.Clicked() {
					d.stepCalendarMonth(1, now)
				}
			})

			// 2. Weekday headers (Mon .. Sun)
			ui.Row(c).FillWidth().Gap(2).Children(func() {
				for _, wd := range []string{"一", "二", "三", "四", "五", "六", "日"} {
					ui.Box(c).Grow(1).Shrink(1).MinWidth(0).Height(18).Center().Children(func() {
						ui.Text(c, wd).FontSize(10.5).FontWeight(500).TextColor(pal.TextTertiary).NoWrap()
					})
				}
			})

			// 3. Date grid (5 or 6 Monday-to-Sunday rows)
			cells := BuildCalendarMonthGrid(d.calendarYear, d.calendarMonth, now)
			numWeeks := len(cells) / 7
			ui.Column(c).FillWidth().Gap(2).Children(func() {
				for w := 0; w < numWeeks; w++ {
					weekRow := cells[w*7 : (w+1)*7]
					weekSelected := d.rangeMode == model.RangeWeek && IsDateInSelectedPeriod(model.RangeWeek, d.periodOffset, weekRow[0].Date, now)

					rowEl := ui.Row(c.Key(fmt.Sprintf("cal-wk-%d-%d-%d", d.calendarYear, d.calendarMonth, w))).
						FillWidth().Gap(2).Radius(7)
					if weekSelected {
						rowEl = rowEl.Background(pal.CardActive).Border(1, pal.ActiveBorder)
					}
					rowEl.Children(func() {
						for _, cell := range weekRow {
							d.renderCalendarCell(c, cell, pal, now)
						}
					})
				}
			})

			// 4. Footer quick-jump strip: 今天 / 昨天 / 前天 (plus 选此月 in Month mode)
			ui.Box(c).FillWidth().Height(1).Background(pal.Divider)
			todayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(5).Children(func() {
				quickItems := []struct {
					key    string
					label  string
					offset int
				}{
					{"cal-q-today", "今天", 0},
					{"cal-q-yday", "昨天", -1},
					{"cal-q-daybefore", "前天", -2},
				}
				for _, q := range quickItems {
					active := d.rangeMode == model.RangeToday && d.periodOffset == q.offset
					btn := ui.Box(c.Key(q.key)).Grow(1).Shrink(1).MinWidth(0).
						Padding(5, 0).Center().Radius(6).Cursor(ui.CursorPointer)
					bg := pal.PillBg
					bd := pal.PillBorder
					txtCol := pal.TextSecondary
					if active {
						bg = pal.SelectedBg
						bd = pal.SelectedBg
						txtCol = pal.SelectedText
					} else if btn.Hovered() {
						bg = pal.CardHover
						bd = pal.ActiveBorder
						txtCol = pal.TextPrimary
					}
					btn = btn.
						Background(btn.AnimateColor("bg", bg, SpringSnappyColor)).
						Border(1, btn.AnimateColor("bd", bd, SpringSnappyColor))
					animTxt := btn.AnimateColor("txt", txtCol, SpringSnappyColor)
					btn.Children(func() {
						t := ui.Text(c, q.label).FontSize(11).TextColor(animTxt).NoWrap()
						if active {
							t.FontWeight(600)
						} else {
							t.FontWeight(500)
						}
					})
					if btn.Clicked() {
						d.selectExactDay(todayStart.AddDate(0, 0, q.offset), now)
					}
				}
			})
		})

		if panel.OverlayShortcut(0, ui.KeyEscape) || panel.PressedOutside() {
			d.calendarOpen = false
		}
	})
}

func (d *Dashboard) renderCalendarCell(c *ui.Context, cell CalendarCell, pal Palette, now time.Time) {
	act, hasData := d.calendarActivity[cell.DayKey]
	if !hasData || act.TotalTokens <= 0 {
		hasData = false
	}

	isDaySelected := d.rangeMode == model.RangeToday && IsDateInSelectedPeriod(model.RangeToday, d.periodOffset, cell.Date, now)
	isMonthSelected := d.rangeMode == model.RangeMonth && cell.InMonth && IsDateInSelectedPeriod(model.RangeMonth, d.periodOffset, cell.Date, now)
	isWeekSelected := d.rangeMode == model.RangeWeek && IsDateInSelectedPeriod(model.RangeWeek, d.periodOffset, cell.Date, now)
	solidSelected := isDaySelected || (isMonthSelected && cell.IsToday)

	el := ui.Column(c.Key("cal-d-"+cell.DayKey)).
		Grow(1).Shrink(1).MinWidth(0).Height(32).
		AlignItems(ui.Center).Justify(ui.Center).Gap(2).
		Radius(7).Disabled(cell.IsFuture)

	bg := pal.PopoverBg.Alpha(0)
	bd := pal.ActiveBorder.Alpha(0)
	txtCol := pal.TextPrimary
	weight := 400

	switch {
	case cell.IsFuture:
		txtCol = pal.TextTertiary.Alpha(0.32)
	case solidSelected:
		bg = pal.SelectedBg
		bd = pal.SelectedBg
		txtCol = pal.SelectedText
		weight = 600
	default:
		el = el.Cursor(ui.CursorPointer)
		if !cell.InMonth {
			txtCol = pal.TextTertiary.Alpha(0.50)
		} else if isWeekSelected || cell.IsToday {
			weight = 600
		}
		if cell.IsToday {
			bd = pal.ActiveBorder
		}
		if el.Hovered() {
			bg = pal.CardHover
			if !cell.IsToday {
				bd = pal.Border
			}
			if !cell.InMonth {
				txtCol = pal.TextSecondary
			}
		}
	}

	el = el.Background(bg).Border(1, bd)
	el.Children(func() {
		ui.Text(c, fmt.Sprintf("%d", cell.Day)).
			FontSize(11.5).FontWeight(weight).FontFeatures("tnum").
			TextColor(txtCol).NoWrap()

		// 3.5px low-saturation activity dot under dates with recorded token usage
		if hasData && !cell.IsFuture {
			lvl := act.Level
			if lvl < 1 {
				lvl = 1
			}
			if lvl > 4 {
				lvl = 4
			}
			dotCol := pal.HeatmapLevels[lvl]
			if solidSelected {
				// Keep crisp legibility inside the neutral selected capsule
				if pal.Dark {
					dotCol = ui.Hex("#2E8262")
				} else {
					dotCol = ui.Hex("#7ED4B2")
				}
			} else if !cell.InMonth {
				dotCol = dotCol.Alpha(0.55)
			}
			ui.Box(c).Size(3.5, 3.5).Radius(1.75).Background(dotCol)
		} else {
			// Reserve 3.5px so numbers align cleanly across active & inactive rows
			ui.Box(c).Size(3.5, 3.5)
		}
	})

	if !cell.IsFuture && el.Clicked() {
		d.selectCalendarDate(cell.Date, now)
	}
}
