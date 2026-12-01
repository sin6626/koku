package ui

import (
	"context"
	"fmt"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/sin6626/koku/internal/config"
	"github.com/sin6626/koku/internal/model"
	"github.com/sin6626/koku/internal/store"
)

type sortMode string

const (
	sortTokens sortMode = "tokens"
	sortCost   sortMode = "cost"
)

// Dashboard owns UI state and renders the full Koku native interface on the main thread.
type Dashboard struct {
	store       *store.Store
	win         *mygo.Window
	prefsPath   string
	persistPref bool

	// User controls (four-dimensional filter: time x provider x model x project)
	themeMode           config.ThemeMode
	rangeMode           model.TimeRange
	periodOffset        int
	providerFilter      model.Provider
	modelFilter         string
	modelFilterProvider model.Provider
	projectFilter       string
	modelsSort          sortMode
	projectsSort        sortMode

	// Transient UI interactions
	hoverBucket     int
	lastHoverBucket int
	hoverVisible    bool
	expandedModel   string
	copiedUntil     time.Time
	copyTimer       *time.Timer

	// Calendar popover state
	calendarOpen     bool
	calendarYear     int
	calendarMonth    time.Month
	calendarActivity map[string]model.HeatmapDay

	// GitHub-style daily token heatmap state
	heatmapWeeks        int
	heatmap             model.HeatmapData
	hoverHeatmapIdx     int
	lastHoverHeatmapIdx int
	heatmapHoverVisible bool
	lastHeatmapCanvasW  float32

	// Sync state & query snapshot
	scanning            bool
	scanErr             string
	lastMeta            model.ScanMeta
	data                model.DashboardData
	hasData             bool
	initialRangePending bool
	userPickedRange     bool
}

// NewDashboard initializes the dashboard with cached SQLite data immediately
// so the first rendered frame is populated with zero blocking delay.
func NewDashboard(st *store.Store, prefsPath string, themeMode config.ThemeMode, persistPref bool) *Dashboard {
	d := &Dashboard{
		store:               st,
		prefsPath:           prefsPath,
		persistPref:         persistPref,
		themeMode:           config.NormalizeThemeMode(string(themeMode)),
		rangeMode:           model.RangeWeek,
		modelsSort:          sortTokens,
		projectsSort:        sortTokens,
		hoverBucket:         -1,
		lastHoverBucket:     -1,
		heatmapWeeks:        26,
		hoverHeatmapIdx:     -1,
		lastHoverHeatmapIdx: -1,
	}
	d.reloadFromCache()
	if d.hasTodayData() {
		d.rangeMode = model.RangeToday
		d.reloadFromCache()
	} else if d.data.Summary.TotalTokens == 0 {
		// Cache is empty (cold start or schema rebuild): auto-land on Today once
		// the initial background scan completes, unless the user picks a range first.
		d.initialRangePending = true
	}
	return d
}

// AttachWindow connects the MyGo window handle so background scans can safely
// schedule UI updates on the main thread via Window.Update.
func (d *Dashboard) AttachWindow(w *mygo.Window) {
	d.win = w
}

// ApplyInitialThemeSource configures MyGo's native window appearance before showing.
func (d *Dashboard) ApplyInitialThemeSource() {
	applyMyGoThemeSource(d.themeMode)
}

// TriggerScan runs an incremental or full scan off the main thread and updates UI safely.
func (d *Dashboard) TriggerScan(forceFull bool) {
	if d.scanning || d.store == nil {
		return
	}
	d.scanning = true
	d.scanErr = ""
	if d.win != nil {
		d.win.Invalidate()
	}

	go func() {
		ctx := context.Background()
		var (
			meta model.ScanMeta
			err  error
		)
		if forceFull {
			meta, err = d.store.ForceFullRescan(ctx)
		} else {
			meta, err = d.store.ScanIncremental(ctx)
		}

		updateUI := func() {
			d.scanning = false
			if err != nil {
				d.scanErr = err.Error()
				return
			}
			d.lastMeta = meta
			if d.initialRangePending && !d.userPickedRange {
				d.initialRangePending = false
				if d.hasTodayData() {
					d.rangeMode = model.RangeToday
					d.periodOffset = 0
				}
			}
			fresh, qerr := d.store.Query(context.Background(), d.currentFilter())
			if qerr != nil {
				d.scanErr = qerr.Error()
				return
			}
			d.data = fresh
			d.hasData = true
			d.scanErr = ""
			d.reloadHeatmap()
			if d.calendarOpen {
				d.reloadCalendarMonth()
			}
		}

		if d.win != nil {
			d.win.Update(updateUI)
		} else {
			updateUI()
		}
	}()
}

func (d *Dashboard) hasTodayData() bool {
	if d.store == nil {
		return false
	}
	today, err := d.store.Query(context.Background(), model.QueryFilter{Range: model.RangeToday})
	return err == nil && today.Summary.TotalTokens > 0
}

func (d *Dashboard) currentFilter() model.QueryFilter {
	return model.QueryFilter{
		Range:       d.rangeMode,
		Offset:      d.periodOffset,
		Provider:    d.providerFilter,
		Model:       d.modelFilter,
		ProjectName: d.projectFilter,
		Now:         time.Now(),
	}
}

func (d *Dashboard) resetHover() {
	d.hoverBucket = -1
	d.lastHoverBucket = -1
	d.hoverVisible = false
	d.hoverHeatmapIdx = -1
	d.lastHoverHeatmapIdx = -1
	d.heatmapHoverVisible = false
}

func (d *Dashboard) reloadFromCache() {
	if d.store == nil {
		return
	}
	data, err := d.store.Query(context.Background(), d.currentFilter())
	if err != nil {
		d.scanErr = err.Error()
		return
	}
	d.data = data
	d.hasData = true
	if d.lastMeta.LastScanMS == 0 && data.Meta.LastScanMS > 0 {
		d.lastMeta = data.Meta
	}
	d.reloadHeatmap()
	if d.calendarOpen {
		d.reloadCalendarMonth()
	}
}

func (d *Dashboard) reloadHeatmap() {
	if d.store == nil {
		return
	}
	weeks := d.heatmapWeeks
	if weeks <= 0 {
		weeks = 26
		d.heatmapWeeks = weeks
	}
	hm, err := d.store.QueryHeatmap(context.Background(), d.currentFilter(), weeks)
	if err == nil {
		d.heatmap = hm
	}
}

func (d *Dashboard) reloadCalendarMonth() {
	if d.store == nil || d.calendarYear == 0 || d.calendarMonth == 0 {
		return
	}
	act, err := d.store.QueryMonthActivity(context.Background(), d.currentFilter(), d.calendarYear, d.calendarMonth)
	if err == nil {
		d.calendarActivity = act
	}
}

func (d *Dashboard) stepPeriod(delta int) {
	if d.rangeMode == model.RangeAll || delta == 0 {
		return
	}
	next := d.periodOffset + delta
	if next > 0 {
		next = 0
	}
	if next == d.periodOffset {
		return
	}
	d.periodOffset = next
	d.calendarOpen = false
	d.resetHover()
	d.reloadFromCache()
}

func (d *Dashboard) setPeriodOffset(offset int) {
	if d.rangeMode == model.RangeAll {
		return
	}
	if offset > 0 {
		offset = 0
	}
	if d.periodOffset == offset {
		return
	}
	d.periodOffset = offset
	d.calendarOpen = false
	d.resetHover()
	d.reloadFromCache()
}

func (d *Dashboard) jumpToday() {
	d.calendarOpen = false
	if d.rangeMode == model.RangeAll {
		d.rangeMode = model.RangeToday
		d.periodOffset = 0
		d.resetHover()
		d.reloadFromCache()
		return
	}
	d.setPeriodOffset(0)
}

func (d *Dashboard) drillIntoBucket(b model.TrendBucket, todayStart time.Time) {
	loc := todayStart.Location()
	bStart := time.Date(b.Start.Year(), b.Start.Month(), b.Start.Day(), 0, 0, 0, 0, loc)
	switch b.Granularity {
	case "day":
		days := int(bStart.Sub(todayStart).Hours() / 24)
		if days > 0 {
			days = 0
		}
		d.rangeMode = model.RangeToday
		d.periodOffset = days
	case "week":
		curMon := mondayOfLocal(todayStart)
		targetMon := mondayOfLocal(bStart)
		weeks := int(targetMon.Sub(curMon).Hours() / (24 * 7))
		if weeks > 0 {
			weeks = 0
		}
		d.rangeMode = model.RangeWeek
		d.periodOffset = weeks
	case "month":
		months := (bStart.Year()-todayStart.Year())*12 + int(bStart.Month()-todayStart.Month())
		if months > 0 {
			months = 0
		}
		d.rangeMode = model.RangeMonth
		d.periodOffset = months
	default:
		return
	}
	d.resetHover()
	d.reloadFromCache()
}

func mondayOfLocal(d time.Time) time.Time {
	wd := int(d.Weekday())
	if wd == 0 {
		wd = 7
	}
	return d.AddDate(0, 0, -(wd - 1))
}

func (d *Dashboard) copyCurrentSummary() {
	label := FormatPeriodLabel(d.rangeMode, d.periodOffset, time.Now())
	snapshot := d.data
	snapshot.Models = sortedModels(d.data.Models, d.modelsSort)
	snapshot.Projects = sortedProjects(d.data.Projects, d.projectsSort)
	summary := BuildSummaryText(snapshot, label)
	mygo.Clipboard.WriteText(summary)
	d.copiedUntil = time.Now().Add(2200 * time.Millisecond)
	if d.copyTimer != nil {
		d.copyTimer.Stop()
	}
	win := d.win
	if win != nil {
		d.copyTimer = time.AfterFunc(2250*time.Millisecond, func() {
			win.Update(func() {
				// Re-render once so status label returns cleanly with 0% idle CPU.
			})
		})
	}
}

func (d *Dashboard) setThemeMode(mode config.ThemeMode) {
	mode = config.NormalizeThemeMode(string(mode))
	if d.themeMode == mode {
		return
	}
	d.themeMode = mode
	if d.win != nil {
		applyMyGoThemeSource(mode)
	}
	if d.persistPref && d.prefsPath != "" {
		go func(p string, m config.ThemeMode) {
			_ = config.Save(p, config.Preferences{ThemeMode: m})
		}(d.prefsPath, mode)
	}
}

func (d *Dashboard) isDark() bool {
	switch d.themeMode {
	case config.ThemeLight:
		return false
	case config.ThemeDark:
		return true
	default:
		return mygo.Theme.IsDark()
	}
}

func applyMyGoThemeSource(mode config.ThemeMode) {
	switch mode {
	case config.ThemeLight:
		mygo.Theme.SetSource(mygo.ThemeLight)
	case config.ThemeDark:
		mygo.Theme.SetSource(mygo.ThemeDark)
	default:
		mygo.Theme.SetSource(mygo.ThemeSystem)
	}
}

func (d *Dashboard) closeWindow() {
	if d.win != nil {
		d.win.Close()
	}
}

func shortcutLabel(goos, key string, shift bool) string {
	if goos == "darwin" {
		if shift {
			return "⇧⌘" + key
		}
		return "⌘" + key
	}
	if shift {
		return "Ctrl+Shift+" + key
	}
	return "Ctrl+" + key
}

func systemAppearanceTooltip(goos string) string {
	switch goos {
	case "darwin":
		return "跟随 macOS 系统外观"
	case "windows":
		return "跟随 Windows 系统外观"
	default:
		return "跟随系统外观"
	}
}

// View builds the complete native UI frame on the main thread.
func (d *Dashboard) View(c *ui.Context) {
	// Keyboard shortcuts:
	// Cmd/Ctrl+R refresh, Cmd/Ctrl+Shift+R full rescan, Cmd/Ctrl+C copy summary,
	// Cmd/Ctrl+W (and Alt+F4 on Windows/Linux) close window and quit,
	// [ / ] step period backward/forward, T jump to today/current period.
	if c.Shortcut(ui.Cmd|ui.Shift, ui.KeyR) {
		d.TriggerScan(true)
	} else if c.Shortcut(ui.Cmd, ui.KeyR) {
		d.TriggerScan(false)
	} else if c.Shortcut(ui.Cmd, ui.KeyC) {
		d.copyCurrentSummary()
	} else if c.Shortcut(ui.Cmd, ui.KeyW) || (runtime.GOOS != "darwin" && c.Shortcut(ui.Alt, ui.KeyF4)) {
		d.closeWindow()
	} else if c.Shortcut(0, ui.KeyBracketLeft) {
		d.stepPeriod(-1)
	} else if c.Shortcut(0, ui.KeyBracketRight) {
		d.stepPeriod(1)
	} else if c.Shortcut(0, ui.KeyT) {
		d.jumpToday()
	}

	theme, targetPal := BuildTheme(d.isDark())
	c.SetTheme(theme)

	root := ui.Column(c.Key("koku-root")).Fill().Padding(14, 18, 12, 18).Gap(10)
	pal := animatePalette(root, targetPal)
	root.Background(pal.Canvas).Children(func() {
		d.renderTopBar(c, pal)
		d.renderFilterBar(c, pal)
		if d.scanErr != "" {
			d.renderErrorBanner(c, pal)
		}
		ui.Scroll(c.Key("main-scroll")).FillWidth().Grow(1).Children(func() {
			ui.Column(c).FillWidth().Gap(10).Padding(0, 6, 8, 0).Children(func() {
				d.renderKPIRow(c, pal)
				d.renderTrendCard(c, pal)
				d.renderBottomGrid(c, pal)
				d.renderHeatmapCard(c, pal)
			})
		})
	})
}

func (d *Dashboard) renderTopBar(c *ui.Context, pal Palette) {
	now := time.Now()
	ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(10).Children(func() {
		// Left: granularity segmented control + Apple-native date stepper + quick jump
		ui.Row(c).AlignItems(ui.Center).Gap(7).Children(func() {
			ui.Row(c.Key("seg-range")).Background(pal.SegmentBg).Padding(2.5).Radius(8).Gap(2).Children(func() {
				ranges := []struct {
					mode  model.TimeRange
					label string
				}{
					{model.RangeToday, "日"},
					{model.RangeWeek, "周"},
					{model.RangeMonth, "月"},
					{model.RangeAll, "全部"},
				}
				for _, item := range ranges {
					active := d.rangeMode == item.mode
					btn := ui.Box(c.Key("rng-"+string(item.mode))).
						Padding(4.5, 11).Radius(6).Cursor(ui.CursorPointer)
					hoverTarget := pal.CardHover.Alpha(0)
					if !active && btn.Hovered() {
						hoverTarget = pal.CardHover
					}
					btn = btn.Background(btn.AnimateColor("bg", hoverTarget, SpringSnappyColor))
					textTarget := pal.TextSecondary
					if active {
						textTarget = pal.TextPrimary
					}
					textCol := btn.AnimateColor("txt", textTarget, SpringSnappyColor)

					btn.Children(func() {
						if active {
							ui.Box(c.Key("rng-pill-"+string(item.mode))).
								Absolute().Top(0).Right(0).Bottom(0).Left(0).
								Radius(6).Background(pal.SegmentActive).Border(1, pal.ActiveBorder).
								ZIndex(-1).
								Transition(snappyIndicatorTransition("range"))
						}
						txt := ui.Text(c, item.label).FontSize(12).TextColor(textCol).NoWrap()
						if active {
							txt.FontWeight(600)
						}
					})
					if btn.Clicked() && !active {
						d.userPickedRange = true
						d.rangeMode = item.mode
						d.periodOffset = 0
						d.calendarOpen = false
						d.resetHover()
						d.reloadFromCache()
					}
				}
			})

			// Date stepper for Day / Week / Month
			if d.rangeMode != model.RangeAll {
				d.renderDateStepper(c, pal, now)
			}
		})

		// Right: sync/copy status + copy + refresh + full rescan + theme switcher
		ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
			// Sync / clipboard status indicator
			ui.Row(c).AlignItems(ui.Center).Gap(5).Padding(0, 4).Children(func() {
				dotColor := pal.Success
				statusText := "就绪"
				if time.Now().Before(d.copiedUntil) {
					dotColor = pal.Success
					statusText = "已复制摘要"
				} else if d.scanning {
					dotColor = pal.TextSecondary
					statusText = "扫描中…"
				} else if d.lastMeta.LastScanMS > 0 || d.data.Meta.TotalEvents > 0 {
					ms := d.lastMeta.LastScanMS
					if ms == 0 {
						ms = d.data.Meta.LastScanMS
					}
					statusText = fmt.Sprintf("已同步 · %dms", ms)
				}
				ui.Box(c).Size(6, 6).Radius(3).Background(dotColor)
				ui.Text(c, statusText).FontSize(11).FontFeatures("tnum").TextColor(pal.TextSecondary).NoWrap()
			})

			if d.renderSubtleButton(c, "btn-copy", "复制", fmt.Sprintf("复制当前视图摘要到剪贴板 (%s)", shortcutLabel(runtime.GOOS, "C", false)), false, pal) {
				d.copyCurrentSummary()
			}
			if d.renderSubtleButton(c, "btn-refresh", "刷新", fmt.Sprintf("增量同步 (%s)", shortcutLabel(runtime.GOOS, "R", false)), d.scanning, pal) {
				d.TriggerScan(false)
			}
			if d.renderSubtleButton(c, "btn-rescan", "全量重扫", fmt.Sprintf("重新扫描现存日志，保留已删源文件历史记录 (%s)", shortcutLabel(runtime.GOOS, "R", true)), d.scanning, pal) {
				d.TriggerScan(true)
			}

			// Theme three-state switcher: 自动 / 浅色 / 深色
			ui.Row(c.Key("seg-theme")).Background(pal.SegmentBg).Padding(2.5).Radius(7).Gap(2).Children(func() {
				modes := []struct {
					mode  config.ThemeMode
					label string
					tip   string
				}{
					{config.ThemeSystem, "自动", systemAppearanceTooltip(runtime.GOOS)},
					{config.ThemeLight, "浅色", "固定浅色外观"},
					{config.ThemeDark, "深色", "固定深色外观"},
				}
				for _, m := range modes {
					active := d.themeMode == m.mode
					el := ui.Box(c.Key("theme-"+string(m.mode))).
						Padding(4, 7.5).Radius(5).Cursor(ui.CursorPointer)
					attachKokuTooltip(c, el, m.tip, pal)
					hoverTarget := pal.CardHover.Alpha(0)
					if !active && el.Hovered() {
						hoverTarget = pal.CardHover
					}
					el = el.Background(el.AnimateColor("bg", hoverTarget, SpringSnappyColor))
					textTarget := pal.TextSecondary
					if active {
						textTarget = pal.TextPrimary
					}
					textCol := el.AnimateColor("txt", textTarget, SpringSnappyColor)

					el.Children(func() {
						if active {
							ui.Box(c.Key("theme-pill-"+string(m.mode))).
								Absolute().Top(0).Right(0).Bottom(0).Left(0).
								Radius(5).Background(pal.SegmentActive).Border(1, pal.ActiveBorder).
								ZIndex(-1).
								Transition(snappyIndicatorTransition("theme"))
						}
						txt := ui.Text(c, m.label).FontSize(11).TextColor(textCol).NoWrap()
						if active {
							txt.FontWeight(600)
						}
					})
					if el.Clicked() {
						d.setThemeMode(m.mode)
					}
				}
			})
		})
	})
}

func (d *Dashboard) renderDateStepper(c *ui.Context, pal Palette, now time.Time) {
	periodLabel := FormatPeriodLabel(d.rangeMode, d.periodOffset, now)
	atLatest := d.periodOffset >= 0

	// Compact bordered stepper: <  [📅 今天 (11/30) ▾]  >
	stepper := ui.Row(c.Key("date-stepper")).AlignItems(ui.Center).Background(pal.Card).
		Border(1, pal.Border).Radius(7).Padding(2, 3).Gap(2)
	stepper.Children(func() {
		// Previous period button (<)
		prevBtn := ui.Box(c.Key("step-prev")).Padding(3, 7).Radius(5).
			Cursor(ui.CursorPointer)
		attachKokuTooltip(c, prevBtn, "上一周期 ([)", pal)
		prevBg := pal.CardHover.Alpha(0)
		if prevBtn.Hovered() {
			prevBg = pal.CardHover
		}
		prevBtn = prevBtn.Background(prevBtn.AnimateColor("bg", prevBg, SpringSnappyColor))
		prevBtn.Children(func() {
			ui.Text(c, "‹").FontSize(13).FontWeight(600).TextColor(pal.TextSecondary).NoWrap()
		})
		if prevBtn.Clicked() {
			d.calendarOpen = false
			d.stepPeriod(-1)
		}

		// Center calendar trigger button
		lblBtn := ui.Row(c.Key("step-label")).AlignItems(ui.Center).Gap(5).
			Padding(3, 8).Radius(5).Cursor(ui.CursorPointer)
		if !d.calendarOpen {
			attachKokuTooltip(c, lblBtn, "点击打开日历选择日期 · 快捷键 [ / ] / T", pal)
		}
		lblBg := pal.CardHover.Alpha(0)
		if d.calendarOpen {
			lblBg = pal.CardActive
		} else if lblBtn.Hovered() {
			lblBg = pal.CardHover
		}
		lblBtn = lblBtn.Background(lblBtn.AnimateColor("bg", lblBg, SpringSnappyColor))
		iconCol := pal.TextSecondary
		if d.calendarOpen || lblBtn.Hovered() {
			iconCol = pal.TextPrimary
		}
		lblBtn.Children(func() {
			iconBox := ui.Box(c).Size(12, 12)
			iconBox.Draw(func(p *ui.Painter, r ui.Rect) {
				drawCalendarIcon(p, r, iconCol)
			})
			ui.Text(c, periodLabel).FontSize(11.5).FontWeight(500).
				FontFeatures("tnum").TextColor(pal.TextPrimary).NoWrap()
			caret := "▾"
			if d.calendarOpen {
				caret = "▴"
			}
			ui.Text(c, caret).FontSize(9.5).TextColor(pal.TextTertiary).NoWrap()
		})
		if lblBtn.Clicked() {
			if d.calendarOpen {
				d.calendarOpen = false
			} else {
				d.openCalendar(now)
			}
		}

		// Next period button (>)
		nextBtn := ui.Box(c.Key("step-next")).Padding(3, 7).Radius(5).
			Disabled(atLatest)
		if !atLatest {
			attachKokuTooltip(c, nextBtn, "下一周期 (])", pal)
		}
		nextBg := pal.CardHover.Alpha(0)
		if !atLatest {
			nextBtn = nextBtn.Cursor(ui.CursorPointer)
			if nextBtn.Hovered() {
				nextBg = pal.CardHover
			}
		}
		nextBtn = nextBtn.Background(nextBtn.AnimateColor("bg", nextBg, SpringSnappyColor))
		nextCol := pal.TextSecondary
		if atLatest {
			nextCol = pal.TextTertiary.Alpha(0.45)
		}
		nextBtn.Children(func() {
			ui.Text(c, "›").FontSize(13).FontWeight(600).TextColor(nextCol).NoWrap()
		})
		if !atLatest && nextBtn.Clicked() {
			d.calendarOpen = false
			d.stepPeriod(1)
		}
	})

	// Floating Apple-native Calendar Popover anchored below stepper
	d.renderCalendarPopover(c, stepper, pal, now)

	// Keep top bar ultra-clean: only show a single minimal return button when viewing past periods
	if d.periodOffset < 0 {
		label := "本期"
		tip := "一键回到当前周期 (T)"
		if d.rangeMode == model.RangeToday {
			label = "今天"
			tip = "一键回到今天 (T)"
		}
		if d.renderMiniPillButton(c, "jump-current", label, tip, pal) {
			d.calendarOpen = false
			d.setPeriodOffset(0)
		}
	}
}

func (d *Dashboard) renderMiniPillButton(c *ui.Context, key, label, tooltip string, pal Palette) bool {
	el := ui.Box(c.Key(key)).Padding(4.5, 8).Radius(6).
		Cursor(ui.CursorPointer)
	attachKokuTooltip(c, el, tooltip, pal)
	bgTarget := pal.PillBg
	bdTarget := pal.PillBorder
	txtTarget := pal.TextSecondary
	if el.Hovered() {
		bgTarget = pal.Card
		bdTarget = pal.ActiveBorder
		txtTarget = pal.TextPrimary
	}
	el = el.
		Background(el.AnimateColor("bg", bgTarget, SpringSnappyColor)).
		Border(1, el.AnimateColor("bd", bdTarget, SpringSnappyColor))
	txtCol := el.AnimateColor("txt", txtTarget, SpringSnappyColor)
	el.Children(func() {
		ui.Text(c, label).FontSize(11).FontWeight(500).TextColor(txtCol).NoWrap()
	})
	return el.Clicked()
}

func (d *Dashboard) renderSubtleButton(c *ui.Context, key, label, tooltip string, disabled bool, pal Palette) bool {
	el := ui.Box(c.Key(key)).Padding(4.5, 9).Radius(7).
		Disabled(disabled)
	if !disabled {
		attachKokuTooltip(c, el, tooltip, pal)
	}
	bgTarget := pal.Card
	bdTarget := pal.Border
	if !disabled {
		el = el.Cursor(ui.CursorPointer)
		if el.Hovered() {
			bgTarget = pal.CardHover
			bdTarget = pal.ActiveBorder
		}
	}
	el = el.
		Background(el.AnimateColor("bg", bgTarget, SpringSnappyColor)).
		Border(1, el.AnimateColor("bd", bdTarget, SpringSnappyColor))
	el.Children(func() {
		col := pal.TextPrimary
		if disabled {
			col = pal.TextTertiary
		}
		ui.Text(c, label).FontSize(11).FontWeight(500).TextColor(col).NoWrap()
	})
	return !disabled && el.Clicked()
}

func (d *Dashboard) renderFilterBar(c *ui.Context, pal Palette) {
	ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(10).Children(func() {
		// Left: provider filter pills + removable active model & project filter chips
		ui.Row(c.Key("filter-pills")).AlignItems(ui.Center).Gap(6).Children(func() {
			pills := []struct {
				prov  model.Provider
				label string
				dot   bool
			}{
				{model.ProviderAll, "全部源头", false},
				{model.ProviderClaude, "Claude Code", true},
				{model.ProviderCodex, "Codex", true},
				{model.ProviderAntigravity, "Antigravity", true},
			}
			for _, item := range pills {
				active := d.providerFilter == item.prov
				pill := ui.Row(c.Key("prov-"+string(item.prov))).
					AlignItems(ui.Center).Gap(5).Padding(4, 10).Radius(999).Cursor(ui.CursorPointer)

				bgTarget := pal.PillBg
				bdTarget := pal.PillBorder
				txtTarget := pal.TextSecondary
				if active {
					bgTarget = pal.PillBg.Alpha(0)
					bdTarget = pal.PillBorder.Alpha(0)
					txtTarget = pal.TextPrimary
				} else if pill.Hovered() {
					bgTarget = pal.CardHover
					bdTarget = pal.Border
				}
				pill = pill.
					Background(pill.AnimateColor("bg", bgTarget, SpringSnappyColor)).
					Border(1, pill.AnimateColor("bd", bdTarget, SpringSnappyColor))
				txtCol := pill.AnimateColor("txt", txtTarget, SpringSnappyColor)

				pill.Children(func() {
					if active {
						ui.Box(c.Key("prov-pill-"+string(item.prov))).
							Absolute().Top(0).Right(0).Bottom(0).Left(0).
							Radius(999).Background(pal.PillActiveBg).Border(1, pal.PillActiveBorder).
							ZIndex(-1).
							Transition(snappyIndicatorTransition("provider"))
					}
					if item.dot {
						ui.Box(c).Size(6, 6).Radius(3).Background(pal.ProviderColor(item.prov))
					}
					txt := ui.Text(c, item.label).FontSize(11.5).TextColor(txtCol).NoWrap()
					if active {
						txt.FontWeight(600)
					}
				})
				if pill.Clicked() && !active {
					d.providerFilter = item.prov
					// Clear model filter if switching to a different provider that doesn't own it.
					if d.modelFilter != "" && item.prov != model.ProviderAll && d.modelFilterProvider != "" && d.modelFilterProvider != item.prov {
						d.modelFilter = ""
						d.modelFilterProvider = ""
					}
					d.resetHover()
					d.reloadFromCache()
				}
			}

			// Active model filter removable chip
			if d.modelFilter != "" {
				chip := ui.Row(c.Key("clear-model")).AlignItems(ui.Center).Gap(5).
					Padding(4, 9, 4, 9).Radius(999).
					Clip().Cursor(ui.CursorPointer).
					Transition(gentleChipRevealTransition())
				attachKokuTooltip(c, chip, "点击清除模型筛选", pal)
				bgTarget := pal.CardActive
				bdTarget := pal.ActiveBorder
				closeTarget := pal.TextSecondary
				if chip.Hovered() {
					bgTarget = pal.PillActiveBg
					bdTarget = pal.PillActiveBorder
					closeTarget = pal.TextPrimary
				}
				chip = chip.
					Background(chip.AnimateColor("bg", bgTarget, SpringSnappyColor)).
					Border(1, chip.AnimateColor("bd", bdTarget, SpringSnappyColor))
				closeCol := chip.AnimateColor("close", closeTarget, SpringSnappyColor)
				chip.Children(func() {
					if d.modelFilterProvider != "" {
						ui.Box(c).Size(6, 6).Radius(3).Background(pal.ModelColor(d.modelFilterProvider, d.modelFilter))
					}
					ui.Text(c, "模型: "+d.modelFilter).FontSize(11).FontWeight(500).TextColor(pal.TextPrimary).NoWrap()
					ui.Text(c, "×").FontSize(12).FontWeight(500).TextColor(closeCol).NoWrap()
				})
				if chip.Clicked() {
					d.modelFilter = ""
					d.modelFilterProvider = ""
					d.resetHover()
					d.reloadFromCache()
				}
			}

			// Active project filter removable chip
			if d.projectFilter != "" {
				chip := ui.Row(c.Key("clear-proj")).AlignItems(ui.Center).Gap(5).
					Padding(4, 9, 4, 10).Radius(999).
					Clip().Cursor(ui.CursorPointer).
					Transition(gentleChipRevealTransition())
				attachKokuTooltip(c, chip, "点击清除项目筛选", pal)
				bgTarget := pal.CardActive
				bdTarget := pal.ActiveBorder
				closeTarget := pal.TextSecondary
				if chip.Hovered() {
					bgTarget = pal.PillActiveBg
					bdTarget = pal.PillActiveBorder
					closeTarget = pal.TextPrimary
				}
				chip = chip.
					Background(chip.AnimateColor("bg", bgTarget, SpringSnappyColor)).
					Border(1, chip.AnimateColor("bd", bdTarget, SpringSnappyColor))
				closeCol := chip.AnimateColor("close", closeTarget, SpringSnappyColor)
				chip.Children(func() {
					ui.Text(c, "项目: "+d.projectFilter).FontSize(11).FontWeight(500).TextColor(pal.TextPrimary).NoWrap()
					ui.Text(c, "×").FontSize(12).FontWeight(500).TextColor(closeCol).NoWrap()
				})
				if chip.Clicked() {
					d.projectFilter = ""
					d.resetHover()
					d.reloadFromCache()
				}
			}
		})

		// Right: compact summary stats
		sum := d.data.Summary
		metaText := fmt.Sprintf("%s 次请求 · %s 个会话", FormatCount(sum.EventCount), FormatCount(sum.SessionCount))
		ui.Text(c, metaText).FontSize(11).FontFeatures("tnum").TextColor(pal.TextTertiary).NoWrap()
	})
}

func (d *Dashboard) renderErrorBanner(c *ui.Context, pal Palette) {
	ui.Row(c).FillWidth().Padding(8, 12).Radius(8).
		Background(pal.Danger.Alpha(0.10)).Border(1, pal.Danger.Alpha(0.35)).
		AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
		ui.Text(c, "扫描异常："+d.scanErr).FontSize(12).TextColor(pal.Danger).NoWrap().Ellipsis("…")
	})
}

func (d *Dashboard) renderKPIRow(c *ui.Context, pal Palette) {
	sum := d.data.Summary
	comp := d.data.Comparison
	days := d.activeWindowDays()

	ui.Row(c).FillWidth().Gap(10).Children(func() {
		// Card 1: Total Tokens + restrained period-over-period delta
		ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Padding(13, 16).Radius(10).
			Background(pal.Card).Border(1, pal.Border).Gap(5).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(6).Children(func() {
				ui.Text(c, "总 Token 消耗").FontSize(12).TextColor(pal.TextSecondary).NoWrap()
				if comp.HasPrev && comp.PrevTokens > 0 {
					deltaStr := fmt.Sprintf("%s %s", comp.Label, FormatDeltaPercent(comp.TokenDeltaPct))
					deltaEl := ui.Text(c, deltaStr).FontSize(10.5).FontFeatures("tnum").
						TextColor(pal.TextTertiary).NoWrap()
					attachKokuTooltip(c, deltaEl, fmt.Sprintf("%s消耗 %s tokens", comp.Label, FormatTokens(comp.PrevTokens)), pal)
				}
			})
			ui.Text(c, FormatTokens(sum.TotalTokens)).FontSize(26).FontWeight(700).
				FontFeatures("tnum").TextColor(pal.TextPrimary).NoWrap()
			breakdown := fmt.Sprintf("入 %s · 出 %s · 缓读 %s · 缓写 %s",
				FormatTokens(sum.InputTokens),
				FormatTokens(sum.OutputTokens),
				FormatTokens(sum.CacheReadTokens),
				FormatTokens(sum.CacheWriteTokens),
			)
			fullTip := fmt.Sprintf("输入 %s · 输出 %s · 缓存读 %s · 缓存写 %s",
				FormatTokens(sum.InputTokens),
				FormatTokens(sum.OutputTokens),
				FormatTokens(sum.CacheReadTokens),
				FormatTokens(sum.CacheWriteTokens),
			)
			bdEl := ui.Text(c, breakdown).FontSize(10.5).FontFeatures("tnum").
				TextColor(pal.TextSecondary).NoWrap().Ellipsis("…")
			attachKokuTooltip(c, bdEl, fullTip, pal)
		})

		// Card 2: Equivalent API Cost + restrained period-over-period delta
		ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Padding(13, 16).Radius(10).
			Background(pal.Card).Border(1, pal.Border).Gap(5).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(6).Children(func() {
				ui.Text(c, "等价 API 账单").FontSize(12).TextColor(pal.TextSecondary).NoWrap()
				if comp.HasPrev && comp.PrevCostUSD > 0.005 {
					deltaStr := fmt.Sprintf("%s %s", comp.Label, FormatDeltaPercent(comp.CostDeltaPct))
					costDeltaEl := ui.Text(c, deltaStr).FontSize(10.5).FontFeatures("tnum").
						TextColor(pal.TextTertiary).NoWrap()
					attachKokuTooltip(c, costDeltaEl, fmt.Sprintf("%s等价账单 %s", comp.Label, FormatUSD(comp.PrevCostUSD)), pal)
				} else {
					ui.Text(c, "参考估算").FontSize(10.5).TextColor(pal.TextTertiary).NoWrap()
				}
			})
			ui.Text(c, FormatUSD(sum.CostUSD)).FontSize(26).FontWeight(700).
				FontFeatures("tnum").TextColor(pal.TextPrimary).NoWrap()
			sub := "按官方 API 单价折算"
			if days > 1 && sum.CostUSD > 0 {
				sub = fmt.Sprintf("日均 %s · 按官方单价折算", FormatUSD(sum.CostUSD/float64(days)))
			} else if sum.EventCount > 0 {
				sub = fmt.Sprintf("单次均价 %s · 按官方单价折算", FormatUSD(sum.CostUSD/float64(sum.EventCount)))
			}
			ui.Text(c, sub).FontSize(11).FontFeatures("tnum").TextColor(pal.TextSecondary).NoWrap().Ellipsis("…")
		})

		// Card 3: Cache Hit Rate & Savings
		ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Padding(13, 16).Radius(10).
			Background(pal.Card).Border(1, pal.Border).Gap(5).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(6).Children(func() {
				ui.Text(c, "缓存命中率").FontSize(12).TextColor(pal.TextSecondary).NoWrap()
				if sum.ReasoningTokens > 0 {
					ui.Text(c, "含推理 "+FormatTokens(sum.ReasoningTokens)).
						FontSize(10.5).FontFeatures("tnum").TextColor(pal.TextTertiary).NoWrap()
				}
			})
			ui.Text(c, FormatPercent(sum.CacheHitRate)).FontSize(26).FontWeight(700).
				FontFeatures("tnum").TextColor(pal.TextPrimary).NoWrap()
			savedText := fmt.Sprintf("估算缓存节省 %s", FormatUSD(sum.CacheSavedUSD))
			ui.Text(c, savedText).FontSize(11).FontFeatures("tnum").TextColor(pal.TextSecondary).NoWrap().Ellipsis("…")
		})
	})
}

func (d *Dashboard) activeWindowDays() int {
	switch d.rangeMode {
	case model.RangeToday:
		return 1
	case model.RangeWeek:
		return 7
	case model.RangeMonth:
		if !d.data.WindowStart.IsZero() && !d.data.WindowEnd.IsZero() {
			days := int(d.data.WindowEnd.Sub(d.data.WindowStart).Hours() / 24)
			if days > 0 {
				return days
			}
		}
		return 30
	default:
		if len(d.data.Trend) >= 2 {
			first := d.data.Trend[0].Start
			last := d.data.Trend[len(d.data.Trend)-1].Start
			days := int(last.Sub(first).Hours()/24) + 1
			if days > 1 {
				return days
			}
		}
		return 1
	}
}

func (d *Dashboard) renderBottomGrid(c *ui.Context, pal Palette) {
	ui.Row(c).FillWidth().Height(238).Gap(10).Children(func() {
		d.renderModelsCard(c, pal)
		d.renderProjectsCard(c, pal)
	})
}

func (d *Dashboard) renderSortToggle(c *ui.Context, group string, current sortMode, pal Palette) sortMode {
	next := current
	ui.Row(c.Key("sort-"+group)).Background(pal.SegmentBg).Padding(2).Radius(6).Gap(1).Children(func() {
		opts := []struct {
			mode  sortMode
			label string
		}{
			{sortTokens, "Token"},
			{sortCost, "金额"},
		}
		for _, opt := range opts {
			active := current == opt.mode
			el := ui.Box(c.Key("sort-"+group+"-"+string(opt.mode))).
				Padding(2.5, 7).Radius(4.5).Cursor(ui.CursorPointer)
			textTarget := pal.TextTertiary
			if active {
				textTarget = pal.TextPrimary
			} else if el.Hovered() {
				textTarget = pal.TextSecondary
			}
			txtCol := el.AnimateColor("txt", textTarget, SpringSnappyColor)
			el.Children(func() {
				if active {
					ui.Box(c.Key("sort-pill-"+group+"-"+string(opt.mode))).
						Absolute().Top(0).Right(0).Bottom(0).Left(0).
						Radius(4.5).Background(pal.SegmentActive).Border(1, pal.ActiveBorder).
						ZIndex(-1).
						Transition(snappyIndicatorTransition("sort-" + group))
				}
				txt := ui.Text(c, opt.label).FontSize(10.5).TextColor(txtCol).NoWrap()
				if active {
					txt.FontWeight(600)
				}
			})
			if el.Clicked() && !active {
				next = opt.mode
			}
		}
	})
	return next
}

func sortedModels(src []model.ModelStat, by sortMode) []model.ModelStat {
	out := make([]model.ModelStat, len(src))
	copy(out, src)
	if by == sortCost {
		sort.SliceStable(out, func(i, j int) bool {
			if out[i].CostUSD != out[j].CostUSD {
				return out[i].CostUSD > out[j].CostUSD
			}
			return out[i].TotalTokens > out[j].TotalTokens
		})
	} else {
		sort.SliceStable(out, func(i, j int) bool {
			if out[i].TotalTokens != out[j].TotalTokens {
				return out[i].TotalTokens > out[j].TotalTokens
			}
			return out[i].CostUSD > out[j].CostUSD
		})
	}
	return out
}

func sortedProjects(src []model.ProjectStat, by sortMode) []model.ProjectStat {
	out := make([]model.ProjectStat, len(src))
	copy(out, src)
	if by == sortCost {
		sort.SliceStable(out, func(i, j int) bool {
			if out[i].CostUSD != out[j].CostUSD {
				return out[i].CostUSD > out[j].CostUSD
			}
			return out[i].TotalTokens > out[j].TotalTokens
		})
	} else {
		sort.SliceStable(out, func(i, j int) bool {
			if out[i].TotalTokens != out[j].TotalTokens {
				return out[i].TotalTokens > out[j].TotalTokens
			}
			return out[i].CostUSD > out[j].CostUSD
		})
	}
	return out
}

func (d *Dashboard) renderModelsCard(c *ui.Context, pal Palette) {
	models := sortedModels(d.data.Models, d.modelsSort)
	ui.Column(c).Grow(1).Shrink(1).MinWidth(0).FillHeight().
		Padding(13, 15, 10, 15).Radius(10).Background(pal.Card).Border(1, pal.Border).Gap(8).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(8).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
				ui.Text(c, "工具与模型拆解").FontSize(13).FontWeight(600).TextColor(pal.TextPrimary).NoWrap()
				ui.Text(c, fmt.Sprintf("%d 个", len(models))).FontSize(11).FontFeatures("tnum").TextColor(pal.TextTertiary).NoWrap()
			})
			d.modelsSort = d.renderSortToggle(c, "models", d.modelsSort, pal)
		})

		if len(models) == 0 {
			ui.Column(c).Fill().Center().Children(func() {
				ui.Text(c, "当前筛选范围内暂无模型用量").FontSize(12).TextColor(pal.TextTertiary)
			})
			return
		}

		ui.Scroll(c.Key("scroll-models")).FillWidth().Grow(1).Children(func() {
			ui.Column(c).FillWidth().Gap(3).Padding(0, 6, 4, 0).Children(func() {
				for _, m := range models {
					rowKey := string(m.Provider) + ":" + m.Model
					expanded := d.expandedModel == rowKey
					filtered := d.modelFilter == m.Model
					// Same-family deterministic shade differentiates sibling models at a glance.
					modelCol := pal.ModelColor(m.Provider, m.Model)

					row := ui.Column(c.Key("m-"+rowKey)).FillWidth().Padding(5, 8).Radius(7).Gap(4).
						Cursor(ui.CursorPointer).
						Transition(gentleRowPositionTransition())
					bgTarget := pal.CardHover.Alpha(0)
					bdTarget := pal.ActiveBorder.Alpha(0)
					if expanded || filtered {
						bgTarget = pal.CardActive
						bdTarget = pal.ActiveBorder
					} else if row.Hovered() {
						bgTarget = pal.CardHover
					}
					row = row.
						Background(row.AnimateColor("bg", bgTarget, SpringSnappyColor)).
						Border(1, row.AnimateColor("bd", bdTarget, SpringSnappyColor))

					activeShare := m.Share
					if d.modelsSort == sortCost {
						activeShare = m.CostShare
					}
					sharePct := float32(activeShare * 100)
					if sharePct < 1.5 && (m.TotalTokens > 0 || m.CostUSD > 0) {
						sharePct = 1.5
					}
					animShare := clampPercent(row.AnimateTo("bar-share", sharePct, SpringSmooth))

					actionClicked := false
					row.Children(func() {
						// Top line: same-family shade dot + model name | tokens + cost
						ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(8).Children(func() {
							ui.Row(c).Grow(1).Shrink(1).MinWidth(0).AlignItems(ui.Center).Gap(6).Children(func() {
								ui.Box(c).Size(7, 7).Radius(3.5).Background(modelCol)
								nameEl := ui.Text(c, m.Model).FontSize(12).FontWeight(500).
									TextColor(pal.TextPrimary).NoWrap().Ellipsis("…")
								attachKokuTooltip(c, nameEl, fmt.Sprintf("%s · %s", m.Provider.DisplayName(), m.Model), pal)
								if filtered {
									nameEl.FontWeight(600)
								}
							})
							ui.Row(c).AlignItems(ui.Center).Gap(10).Children(func() {
								tokWeight := 600
								tokColor := pal.TextPrimary
								usdWeight := 400
								usdColor := pal.TextSecondary
								if d.modelsSort == sortCost {
									tokWeight = 400
									tokColor = pal.TextSecondary
									usdWeight = 600
									usdColor = pal.TextPrimary
								}
								ui.Text(c, FormatTokens(m.TotalTokens)).FontSize(12).FontWeight(tokWeight).
									FontFeatures("tnum").TextColor(tokColor).NoWrap()
								ui.Text(c, FormatUSD(m.CostUSD)).FontSize(11.5).FontWeight(usdWeight).
									FontFeatures("tnum").TextColor(usdColor).NoWrap().MinWidth(68).TextAlign(ui.End)
							})
						})

						// Share progress bar colored by model's own same-family shade
						ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
							ui.Box(c).Grow(1).Height(4.5).Radius(2.25).Background(pal.TrackBg).Clip().Children(func() {
								ui.Box(c).WidthPercent(animShare).FillHeight().Radius(2.25).Background(modelCol)
							})
							ui.Text(c, FormatPercent(activeShare)).FontSize(10.5).FontFeatures("tnum").
								TextColor(pal.TextTertiary).NoWrap().MinWidth(38).TextAlign(ui.End)
						})

						// Expanded token breakdown panel + "仅看此模型" cross-filter action
						if expanded {
							row1 := []string{
								"输入 " + FormatTokens(m.InputTokens),
								"输出 " + FormatTokens(m.OutputTokens),
								"缓存读 " + FormatTokens(m.CacheReadTokens),
							}
							row2 := []string{
								"缓存写 " + FormatTokens(m.CacheWriteTokens),
							}
							if m.ReasoningTokens > 0 {
								row2 = append(row2, "推理 "+FormatTokens(m.ReasoningTokens))
								row2 = append(row2, fmt.Sprintf("%s 次请求", FormatCount(m.EventCount)))
							} else {
								row2 = append(row2, fmt.Sprintf("%s 次请求", FormatCount(m.EventCount)), "")
							}
							ui.Column(c.Key("m-detail-"+rowKey)).FillWidth().Clip().
								Transition(gentleHeightRevealTransition()).
								Children(func() {
									ui.Box(c).FillWidth().Height(1).Background(pal.Divider).Margin(1, 0, 4, 0)
									ui.Column(c).FillWidth().Gap(3).Padding(0, 2, 1, 2).Children(func() {
										for _, cells := range [][]string{row1, row2} {
											ui.Row(c).FillWidth().Gap(8).Children(func() {
												for _, cell := range cells {
													if cell == "" {
														ui.Box(c).Grow(1).Shrink(1).MinWidth(0)
														continue
													}
													ui.Text(c, cell).Grow(1).Shrink(1).MinWidth(0).
														FontSize(10.5).FontFeatures("tnum").
														TextColor(pal.TextSecondary).NoWrap().Ellipsis("…")
												}
											})
										}

										// Bottom action row: Provider tag on left, "仅看此模型" pill on right
										ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Padding(3, 0, 0, 0).Children(func() {
											ui.Text(c, "源头："+m.Provider.DisplayName()).FontSize(10).TextColor(pal.TextTertiary).NoWrap()
											btnLabel := "仅看此模型"
											if filtered {
												btnLabel = "取消仅看此模型"
											}
											filterBtn := ui.Box(c.Key("only-model-"+rowKey)).
												Padding(3, 8).Radius(5).Cursor(ui.CursorPointer)
											fbBg := pal.Card
											fbBd := pal.Border
											if filterBtn.Hovered() {
												fbBg = pal.SegmentActive
												fbBd = pal.ActiveBorder
											}
											filterBtn = filterBtn.
												Background(filterBtn.AnimateColor("bg", fbBg, SpringSnappyColor)).
												Border(1, filterBtn.AnimateColor("bd", fbBd, SpringSnappyColor))
											filterBtn.Children(func() {
												ui.Text(c, btnLabel).FontSize(10.5).FontWeight(500).TextColor(pal.TextPrimary).NoWrap()
											})
											if filterBtn.Clicked() {
												actionClicked = true
												if filtered {
													d.modelFilter = ""
													d.modelFilterProvider = ""
												} else {
													d.modelFilter = m.Model
													d.modelFilterProvider = m.Provider
												}
												d.resetHover()
												d.reloadFromCache()
											}
										})
									})
								})
						}
					})

					if row.Clicked() && !actionClicked {
						if expanded {
							d.expandedModel = ""
						} else {
							d.expandedModel = rowKey
						}
					}
				}
			})
		})
	})
}

func (d *Dashboard) renderProjectsCard(c *ui.Context, pal Palette) {
	projects := sortedProjects(d.data.Projects, d.projectsSort)
	ui.Column(c).Grow(1).Shrink(1).MinWidth(0).FillHeight().
		Padding(13, 15, 10, 15).Radius(10).Background(pal.Card).Border(1, pal.Border).Gap(8).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(8).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
				ui.Text(c, "项目 / 仓库排行").FontSize(13).FontWeight(600).TextColor(pal.TextPrimary).NoWrap()
				countText := fmt.Sprintf("%d 个", len(projects))
				if d.projectFilter != "" {
					countText = "已筛选 1 个"
				}
				ui.Text(c, countText).FontSize(11).FontFeatures("tnum").TextColor(pal.TextTertiary).NoWrap()
			})
			d.projectsSort = d.renderSortToggle(c, "projects", d.projectsSort, pal)
		})

		if len(projects) == 0 {
			ui.Column(c).Fill().Center().Children(func() {
				ui.Text(c, "当前筛选范围内暂无项目记录").FontSize(12).TextColor(pal.TextTertiary)
			})
			return
		}

		ui.Scroll(c.Key("scroll-projects")).FillWidth().Grow(1).Children(func() {
			ui.Column(c).FillWidth().Gap(3).Padding(0, 6, 4, 0).Children(func() {
				for idx, p := range projects {
					selected := d.projectFilter == p.ProjectName
					// Independent neutral graphite/slate shade ladder — never collides with provider colors.
					barColor := pal.ProjectRankColor(idx, len(projects))
					compText := formatProviderComposition(p.ByProvider)
					tipText := p.ProjectName
					if compText != "" {
						tipText += " · " + compText
					}

					row := ui.Column(c.Key("p-"+p.ProjectName)).FillWidth().
						Padding(5, 8).Radius(7).Gap(4).Cursor(ui.CursorPointer).
						Transition(gentleRowPositionTransition())
					bgTarget := pal.CardHover.Alpha(0)
					bdTarget := pal.ActiveBorder.Alpha(0)
					if selected {
						bgTarget = pal.CardActive
						bdTarget = pal.ActiveBorder
					} else if row.Hovered() {
						bgTarget = pal.CardHover
					}
					row = row.
						Background(row.AnimateColor("bg", bgTarget, SpringSnappyColor)).
						Border(1, row.AnimateColor("bd", bdTarget, SpringSnappyColor))

					activeShare := p.Share
					if d.projectsSort == sortCost {
						activeShare = p.CostShare
					}
					sharePct := float32(activeShare * 100)
					if sharePct < 1.5 && (p.TotalTokens > 0 || p.CostUSD > 0) {
						sharePct = 1.5
					}
					animShare := clampPercent(row.AnimateTo("bar-share", sharePct, SpringSmooth))

					row.Children(func() {
						ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(8).Children(func() {
							nameEl := ui.Text(c, p.ProjectName).Grow(1).Shrink(1).MinWidth(0).
								FontSize(12).FontWeight(500).TextColor(pal.TextPrimary).NoWrap().Ellipsis("…")
							attachKokuTooltip(c, nameEl, tipText, pal)
							if selected {
								nameEl.FontWeight(600)
							}
							ui.Row(c).AlignItems(ui.Center).Gap(10).Children(func() {
								tokWeight := 600
								tokColor := pal.TextPrimary
								usdWeight := 400
								usdColor := pal.TextSecondary
								if d.projectsSort == sortCost {
									tokWeight = 400
									tokColor = pal.TextSecondary
									usdWeight = 600
									usdColor = pal.TextPrimary
								}
								ui.Text(c, FormatTokens(p.TotalTokens)).FontSize(12).FontWeight(tokWeight).
									FontFeatures("tnum").TextColor(tokColor).NoWrap()
								ui.Text(c, FormatUSD(p.CostUSD)).FontSize(11.5).FontWeight(usdWeight).
									FontFeatures("tnum").TextColor(usdColor).NoWrap().MinWidth(68).TextAlign(ui.End)
							})
						})

						// Single monochrome graphite/slate rank bar (zero provider-color clutter)
						ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
							ui.Box(c).Grow(1).Height(4.5).Radius(2.25).Background(pal.TrackBg).Clip().Children(func() {
								ui.Box(c).WidthPercent(animShare).FillHeight().Radius(2.25).Background(barColor)
							})
							ui.Text(c, FormatPercent(activeShare)).FontSize(10.5).FontFeatures("tnum").
								TextColor(pal.TextTertiary).NoWrap().MinWidth(38).TextAlign(ui.End)
						})

						// Text-only source composition & token breakdown revealed when project is selected
						if selected {
							ui.Column(c.Key("p-detail-"+p.ProjectName)).FillWidth().Clip().
								Transition(gentleHeightRevealTransition()).
								Children(func() {
									ui.Box(c).FillWidth().Height(1).Background(pal.Divider).Margin(2, 0, 4, 0)
									if compText != "" {
										ui.Text(c, "来源构成："+compText).FontSize(10.5).FontFeatures("tnum").
											TextColor(pal.TextSecondary).NoWrap().Ellipsis("…")
									}
									splitLine := fmt.Sprintf("入 %s · 出 %s · 缓读 %s · 缓写 %s",
										FormatTokens(p.InputTokens),
										FormatTokens(p.OutputTokens),
										FormatTokens(p.CacheReadTokens),
										FormatTokens(p.CacheWriteTokens),
									)
									ui.Text(c, splitLine).FontSize(10).FontFeatures("tnum").
										TextColor(pal.TextTertiary).NoWrap().Ellipsis("…")
								})
						}
					})

					if row.Clicked() {
						if selected {
							d.projectFilter = ""
						} else {
							d.projectFilter = p.ProjectName
						}
						d.resetHover()
						d.reloadFromCache()
					}
				}
			})
		})
	})
}

func formatProviderComposition(byProv map[model.Provider]int64) string {
	var parts []string
	for _, prov := range model.AllProviders() {
		if v := byProv[prov]; v > 0 {
			parts = append(parts, fmt.Sprintf("%s %s", shortProviderName(prov), FormatTokens(v)))
		}
	}
	return strings.Join(parts, " · ")
}
