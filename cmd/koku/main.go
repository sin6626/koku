package main

import (
	"log"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// appState holds the minimal Phase 0 native UI skeleton state.
// Phase 2 will replace this view with the full light/dark Koku dashboard.
type appState struct {
	themeMode int // 0: system, 1: light, 2: dark
}

func (s *appState) applyTheme(c *ui.Context) {
	dark := mygo.Theme.IsDark()
	if s.themeMode == 1 {
		dark = false
	} else if s.themeMode == 2 {
		dark = true
	}
	if dark {
		t := ui.DarkTheme()
		t.Background = ui.Hex("#141619")
		t.Surface = ui.Hex("#1C1F24")
		t.Border = ui.Hex("#2B3038")
		t.Text = ui.Hex("#F3F4F6")
		t.TextMuted = ui.Hex("#9CA3AF")
		t.Accent = ui.Hex("#5B8FF9")
		c.SetTheme(t)
		return
	}
	t := ui.LightTheme()
	t.Background = ui.Hex("#F5F6F8")
	t.Surface = ui.Hex("#FFFFFF")
	t.Border = ui.Hex("#E5E7EB")
	t.Text = ui.Hex("#111827")
	t.TextMuted = ui.Hex("#6B7280")
	t.Accent = ui.Hex("#2F6FED")
	c.SetTheme(t)
}

func (s *appState) view(c *ui.Context) {
	s.applyTheme(c)
	t := c.Theme()

	ui.Column(c).Fill().Center().Gap(12).Background(t.Background).Children(func() {
		ui.Text(c, "Koku").FontSize(28).Bold().TextColor(t.Text)
		ui.Text(c, "本地 AI Token 用量统计（Phase 0 原生 Metal 骨架）").FontSize(13).TextColor(t.TextMuted)
		prev := s.themeMode
		ui.Segmented(c, &s.themeMode, "跟随系统", "浅色", "深色")
		if s.themeMode != prev {
			switch s.themeMode {
			case 0:
				mygo.Theme.SetSource(mygo.ThemeSystem)
			case 1:
				mygo.Theme.SetSource(mygo.ThemeLight)
			case 2:
				mygo.Theme.SetSource(mygo.ThemeDark)
			}
		}
	})
}

func main() {
	mygo.App.SetName("Koku")
	if !mygo.App.RequestSingleInstanceLock() {
		return
	}
	// 严格遵守零后台常驻：关闭主窗口即彻底退出进程。
	mygo.App.OnWindowAllClosed(func() {
		mygo.App.Quit()
	})

	state := &appState{}
	mygo.App.WhenReady(func() {
		mygo.NewWindow(mygo.WindowOptions{
			Title:     "Koku",
			Width:     880,
			Height:    620,
			MinWidth:  720,
			MinHeight: 520,
			Content:   ui.View(state.view),
		})
	})

	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
