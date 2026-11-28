package ui

import (
	"context"
	"fmt"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/sin6626/koku/internal/config"
	"github.com/sin6626/koku/internal/model"
	"github.com/sin6626/koku/internal/store"
)

// Dashboard owns UI state and renders the full Koku native interface on the main thread.
type Dashboard struct {
	store       *store.Store
	win         *mygo.Window
	prefsPath   string
	persistPref bool

	// User controls
	themeMode      config.ThemeMode
	rangeMode      model.TimeRange
	providerFilter model.Provider
	projectFilter  string

	// Transient UI interactions
	hoverBucket     int
	lastHoverBucket int
	hoverVisible    bool
	expandedModel   string

	// Sync state & query snapshot
	scanning bool
	scanErr  string
	lastMeta model.ScanMeta
	data     model.DashboardData
	hasData  bool
}

// NewDashboard initializes the dashboard with cached SQLite data immediately
// so the first rendered frame is populated with zero blocking delay.
func NewDashboard(st *store.Store, prefsPath string, themeMode config.ThemeMode, persistPref bool) *Dashboard {
	d := &Dashboard{
		store:           st,
		prefsPath:       prefsPath,
		persistPref:     persistPref,
		themeMode:       config.NormalizeThemeMode(string(themeMode)),
		rangeMode:       model.RangeWeek, // Week gives an immediate rich overview; Today/Month/All one click away
		hoverBucket:     -1,
		lastHoverBucket: -1,
	}
	d.reloadFromCache()
	// If today already has usage, default to Today as specified in the design doc.
	if d.hasTodayData() {
		d.rangeMode = model.RangeToday
		d.reloadFromCache()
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

		var (
			fresh model.DashboardData
			qerr  error
		)
		if err == nil {
			// Snapshot current filter on main thread via Update after query, or query on main thread.
			// Query takes < 3ms against indexed SQLite, so run it inside Update for filter consistency.
		}

		updateUI := func() {
			d.scanning = false
			if err != nil {
				d.scanErr = err.Error()
				return
			}
			d.lastMeta = meta
			fresh, qerr = d.store.Query(context.Background(), d.currentFilter())
			if qerr != nil {
				d.scanErr = qerr.Error()
				return
			}
			d.data = fresh
			d.hasData = true
			d.scanErr = ""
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
		Provider:    d.providerFilter,
		ProjectName: d.projectFilter,
		Now:         time.Now(),
	}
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

// View builds the complete native UI frame on the main thread.
func (d *Dashboard) View(c *ui.Context) {
	// Keyboard shortcuts: Cmd+R incremental refresh, Cmd+Shift+R force full rescan
	if c.Shortcut(ui.Super|ui.Shift, ui.KeyR) {
		d.TriggerScan(true)
	} else if c.Shortcut(ui.Super, ui.KeyR) {
		d.TriggerScan(false)
	}

	theme, targetPal := BuildTheme(d.isDark())
	c.SetTheme(theme)

	root := ui.Column(c.Key("koku-root")).Fill().Padding(14, 18, 16, 18).Gap(10)
	pal := animatePalette(root, targetPal)
	root.Background(pal.Canvas).Children(func() {
		d.renderTopBar(c, pal)
		d.renderFilterBar(c, pal)
		if d.scanErr != "" {
			d.renderErrorBanner(c, pal)
		}
		d.renderKPIRow(c, pal)
		d.renderTrendCard(c, pal)
		d.renderBottomGrid(c, pal)
	})
}

func (d *Dashboard) renderTopBar(c *ui.Context, pal Palette) {
	ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(12).Children(func() {
		// Left: time range segmented control with Snappy sliding indicator
		ui.Row(c.Key("seg-range")).Background(pal.SegmentBg).Padding(3).Radius(8).Gap(2).Children(func() {
			ranges := []struct {
				mode  model.TimeRange
				label string
			}{
				{model.RangeToday, "今日"},
				{model.RangeWeek, "本周"},
				{model.RangeMonth, "本月"},
				{model.RangeAll, "全部"},
			}
			for _, item := range ranges {
				active := d.rangeMode == item.mode
				btn := ui.Box(c.Key("rng-"+string(item.mode))).
					Padding(5, 13).Radius(6).Cursor(ui.CursorPointer)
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
					txt := ui.Text(c, item.label).FontSize(12.5).TextColor(textCol).NoWrap()
					if active {
						txt.FontWeight(600)
					}
				})
				if btn.Clicked() && !active {
					d.rangeMode = item.mode
					d.hoverBucket = -1
					d.lastHoverBucket = -1
					d.hoverVisible = false
					d.reloadFromCache()
				}
			}
		})

		// Right: sync status + refresh + full rescan + theme switcher
		ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
			// Sync status indicator
			ui.Row(c).AlignItems(ui.Center).Gap(5).Padding(0, 4).Children(func() {
				dotColor := pal.Success
				statusText := "就绪"
				if d.scanning {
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
				ui.Text(c, statusText).FontSize(11.5).FontFeatures("tnum").TextColor(pal.TextSecondary).NoWrap()
			})

			// Incremental refresh button
			if d.renderSubtleButton(c, "btn-refresh", "刷新", "增量同步 (⌘R)", d.scanning, pal) {
				d.TriggerScan(false)
			}

			// Full rescan secondary button
			if d.renderSubtleButton(c, "btn-rescan", "全量重扫", "清空缓存并从头全量扫描 (⇧⌘R)", d.scanning, pal) {
				d.TriggerScan(true)
			}

			// Theme three-state switcher: 自动 / 浅色 / 深色 with Snappy sliding indicator
			ui.Row(c.Key("seg-theme")).Background(pal.SegmentBg).Padding(2.5).Radius(7).Gap(2).Children(func() {
				modes := []struct {
					mode  config.ThemeMode
					label string
					tip   string
				}{
					{config.ThemeSystem, "自动", "跟随 macOS 系统外观"},
					{config.ThemeLight, "浅色", "固定浅色外观"},
					{config.ThemeDark, "深色", "固定深色外观"},
				}
				for _, m := range modes {
					active := d.themeMode == m.mode
					el := ui.Box(c.Key("theme-"+string(m.mode))).
						Padding(4, 8).Radius(5).Cursor(ui.CursorPointer).Tooltip(m.tip)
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
						txt := ui.Text(c, m.label).FontSize(11.5).TextColor(textCol).NoWrap()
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

func (d *Dashboard) renderSubtleButton(c *ui.Context, key, label, tooltip string, disabled bool, pal Palette) bool {
	el := ui.Box(c.Key(key)).Padding(5, 10).Radius(7).
		Tooltip(tooltip).Disabled(disabled)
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
		ui.Text(c, label).FontSize(11.5).FontWeight(500).TextColor(col).NoWrap()
	})
	return !disabled && el.Clicked()
}

func (d *Dashboard) renderFilterBar(c *ui.Context, pal Palette) {
	ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(10).Children(func() {
		// Left: provider filter pills (Snappy) + active project filter chip (Gentle)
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
					d.hoverBucket = -1
					d.lastHoverBucket = -1
					d.hoverVisible = false
					d.reloadFromCache()
				}
			}

			// Active project filter removable chip with Gentle spring expand/collapse
			if d.projectFilter != "" {
				chip := ui.Row(c.Key("clear-proj")).AlignItems(ui.Center).Gap(5).
					Padding(4, 9, 4, 10).Radius(999).
					Clip().Cursor(ui.CursorPointer).Tooltip("点击清除项目筛选").
					Transition(gentleChipRevealTransition())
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
					ui.Text(c, "项目: "+d.projectFilter).FontSize(11.5).FontWeight(500).TextColor(pal.TextPrimary).NoWrap()
					ui.Text(c, "×").FontSize(12).FontWeight(500).TextColor(closeCol).NoWrap()
				})
				if chip.Clicked() {
					d.projectFilter = ""
					d.hoverBucket = -1
					d.lastHoverBucket = -1
					d.hoverVisible = false
					d.reloadFromCache()
				}
			}
		})

		// Right: compact summary stats
		sum := d.data.Summary
		metaText := fmt.Sprintf("%s 次请求 · %s 个会话", FormatCount(sum.EventCount), FormatCount(sum.SessionCount))
		ui.Text(c, metaText).FontSize(11.5).FontFeatures("tnum").TextColor(pal.TextTertiary).NoWrap()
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
	days := d.activeWindowDays()

	ui.Row(c).FillWidth().Gap(10).Children(func() {
		// Card 1: Total Tokens
		ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Padding(14, 16).Radius(10).
			Background(pal.Card).Border(1, pal.Border).Gap(6).Children(func() {
			ui.Text(c, "总 Token 消耗").FontSize(12).TextColor(pal.TextSecondary).NoWrap()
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
			ui.Text(c, breakdown).FontSize(10.5).FontFeatures("tnum").
				TextColor(pal.TextSecondary).NoWrap().Ellipsis("…").Tooltip(fullTip)
		})

		// Card 2: Equivalent API Cost
		ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Padding(14, 16).Radius(10).
			Background(pal.Card).Border(1, pal.Border).Gap(6).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
				ui.Text(c, "等价 API 账单").FontSize(12).TextColor(pal.TextSecondary).NoWrap()
				ui.Text(c, "参考估算").FontSize(10.5).TextColor(pal.TextTertiary).NoWrap()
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
		ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Padding(14, 16).Radius(10).
			Background(pal.Card).Border(1, pal.Border).Gap(6).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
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
	ui.Row(c).FillWidth().Grow(1).MinHeight(150).Gap(10).Children(func() {
		d.renderModelsCard(c, pal)
		d.renderProjectsCard(c, pal)
	})
}

func (d *Dashboard) renderModelsCard(c *ui.Context, pal Palette) {
	models := d.data.Models
	ui.Column(c).Grow(1).Shrink(1).MinWidth(0).FillHeight().
		Padding(13, 15, 10, 15).Radius(10).Background(pal.Card).Border(1, pal.Border).Gap(8).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
			ui.Text(c, "工具与模型拆解").FontSize(13).FontWeight(600).TextColor(pal.TextPrimary).NoWrap()
			ui.Text(c, fmt.Sprintf("%d 个模型", len(models))).FontSize(11).FontFeatures("tnum").TextColor(pal.TextTertiary).NoWrap()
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
					provColor := pal.ProviderColor(m.Provider)

					row := ui.Column(c.Key("m-"+rowKey)).FillWidth().Padding(5, 8).Radius(7).Gap(4).
						Cursor(ui.CursorPointer).
						Transition(gentleRowPositionTransition())
					bgTarget := pal.CardHover.Alpha(0)
					bdTarget := pal.ActiveBorder.Alpha(0)
					if expanded {
						bgTarget = pal.CardActive
						bdTarget = pal.ActiveBorder
					} else if row.Hovered() {
						bgTarget = pal.CardHover
					}
					row = row.
						Background(row.AnimateColor("bg", bgTarget, SpringSnappyColor)).
						Border(1, row.AnimateColor("bd", bdTarget, SpringSnappyColor))

					// Smooth spring progress bar width
					sharePct := float32(m.Share * 100)
					if sharePct < 1.5 && m.TotalTokens > 0 {
						sharePct = 1.5
					}
					animShare := clampPercent(row.AnimateTo("bar-share", sharePct, SpringSmooth))

					row.Children(func() {
						// Top line: dot + model name | tokens + cost
						ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(8).Children(func() {
							ui.Row(c).Grow(1).Shrink(1).MinWidth(0).AlignItems(ui.Center).Gap(6).Children(func() {
								ui.Box(c).Size(6, 6).Radius(3).Background(provColor)
								ui.Text(c, m.Model).FontSize(12).FontWeight(500).
									TextColor(pal.TextPrimary).NoWrap().Ellipsis("…").
									Tooltip(fmt.Sprintf("%s · %s", m.Provider.DisplayName(), m.Model))
							})
							ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
								ui.Text(c, FormatTokens(m.TotalTokens)).FontSize(12).FontWeight(600).
									FontFeatures("tnum").TextColor(pal.TextPrimary).NoWrap()
								ui.Text(c, FormatUSD(m.CostUSD)).FontSize(11.5).
									FontFeatures("tnum").TextColor(pal.TextSecondary).NoWrap().MinWidth(56).TextAlign(ui.End)
							})
						})

						// Share progress bar
						ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
							ui.Box(c).Grow(1).Height(4).Radius(2).Background(pal.TrackBg).Clip().Children(func() {
								ui.Box(c).WidthPercent(animShare).FillHeight().Radius(2).Background(provColor)
							})
							ui.Text(c, FormatPercent(m.Share)).FontSize(10.5).FontFeatures("tnum").
								TextColor(pal.TextTertiary).NoWrap().MinWidth(38).TextAlign(ui.End)
						})

						// Expanded token breakdown panel with Gentle spring expand/collapse (aligned 2x3 grid)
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
									ui.Box(c).FillWidth().Height(1).Background(pal.Divider).Margin(2, 0, 5, 0)
									ui.Column(c).FillWidth().Gap(4).Padding(0, 2, 2, 2).Children(func() {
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
									})
								})
						}
					})

					if row.Clicked() {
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
	projects := d.data.Projects
	ui.Column(c).Grow(1).Shrink(1).MinWidth(0).FillHeight().
		Padding(13, 15, 10, 15).Radius(10).Background(pal.Card).Border(1, pal.Border).Gap(8).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
			ui.Text(c, "项目 / 仓库排行").FontSize(13).FontWeight(600).TextColor(pal.TextPrimary).NoWrap()
			hint := fmt.Sprintf("%d 个项目 · 点击可筛选", len(projects))
			if d.projectFilter != "" {
				hint = "已筛选 1 个项目"
			}
			ui.Text(c, hint).FontSize(11).FontFeatures("tnum").TextColor(pal.TextTertiary).NoWrap()
		})

		if len(projects) == 0 {
			ui.Column(c).Fill().Center().Children(func() {
				ui.Text(c, "当前筛选范围内暂无项目记录").FontSize(12).TextColor(pal.TextTertiary)
			})
			return
		}

		ui.Scroll(c.Key("scroll-projects")).FillWidth().Grow(1).Children(func() {
			ui.Column(c).FillWidth().Gap(3).Padding(0, 6, 4, 0).Children(func() {
				for _, p := range projects {
					selected := d.projectFilter == p.ProjectName
					row := ui.Column(c.Key("p-"+p.ProjectName)).FillWidth().
						Padding(5, 8).Radius(7).Gap(4).Cursor(ui.CursorPointer)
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
					nameColor := pal.TextPrimary

					// Smooth spring progress bar width + per-provider segment widths
					sharePct := float32(p.Share * 100)
					if sharePct < 1.5 && p.TotalTokens > 0 {
						sharePct = 1.5
					}
					animShare := clampPercent(row.AnimateTo("bar-share", sharePct, SpringSmooth))
					providers := model.AllProviders()
					animSegs := make([]float32, len(providers))
					for i, prov := range providers {
						var targetSeg float32
						if pv := p.ByProvider[prov]; pv > 0 && p.TotalTokens > 0 {
							targetSeg = float32(float64(pv) / float64(p.TotalTokens) * 100)
						}
						animSegs[i] = clampPercent(row.AnimateTo(providerBarAnimKey{prov: prov}, targetSeg, SpringSmooth))
					}

					row.Children(func() {
						ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(8).Children(func() {
							nameEl := ui.Text(c, p.ProjectName).Grow(1).Shrink(1).MinWidth(0).
								FontSize(12).FontWeight(500).TextColor(nameColor).NoWrap().Ellipsis("…").Tooltip(p.ProjectName)
							if selected {
								nameEl.FontWeight(600)
							}
							ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
								ui.Text(c, FormatTokens(p.TotalTokens)).FontSize(12).FontWeight(600).
									FontFeatures("tnum").TextColor(pal.TextPrimary).NoWrap()
								ui.Text(c, FormatUSD(p.CostUSD)).FontSize(11.5).
									FontFeatures("tnum").TextColor(pal.TextSecondary).NoWrap().MinWidth(56).TextAlign(ui.End)
							})
						})

						// Stacked provider share bar inside the project track
						ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
							ui.Box(c).Grow(1).Height(4).Radius(2).Background(pal.TrackBg).Clip().Children(func() {
								ui.Row(c).WidthPercent(animShare).FillHeight().Children(func() {
									for i, prov := range providers {
										if animSegs[i] <= 0.05 {
											continue
										}
										ui.Box(c).WidthPercent(animSegs[i]).FillHeight().Background(pal.ProviderColor(prov))
									}
								})
							})
							ui.Text(c, FormatPercent(p.Share)).FontSize(10.5).FontFeatures("tnum").
								TextColor(pal.TextTertiary).NoWrap().MinWidth(38).TextAlign(ui.End)
						})
					})

					if row.Clicked() {
						if selected {
							d.projectFilter = ""
						} else {
							d.projectFilter = p.ProjectName
						}
						d.hoverBucket = -1
						d.lastHoverBucket = -1
						d.hoverVisible = false
						d.reloadFromCache()
					}
				}
			})
		})
	})
}
