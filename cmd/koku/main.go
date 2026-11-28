package main

import (
	"flag"
	"log"
	"os"

	"github.com/egoist/mygo"
	mygoui "github.com/egoist/mygo/ui"
	"github.com/sin6626/koku/internal/config"
	"github.com/sin6626/koku/internal/store"
	kokuui "github.com/sin6626/koku/internal/ui"
)

func main() {
	themeOverride := flag.String("theme", "", "optional session theme override: system, light, or dark")
	flag.Parse()

	mygo.App.SetName("Koku")
	if !mygo.App.RequestSingleInstanceLock() {
		return
	}

	// Zero-background guarantee: closing the last window immediately quits the app.
	mygo.App.OnWindowAllClosed(func() {
		mygo.App.Quit()
	})

	prefsPath := config.DefaultPreferencesPath()
	prefs := config.Load(prefsPath)
	themeMode := prefs.ThemeMode
	persistPref := true

	override := *themeOverride
	if override == "" {
		override = os.Getenv("KOKU_THEME")
	}
	if override != "" {
		themeMode = config.NormalizeThemeMode(override)
		persistPref = false
	}

	st, err := store.Open(store.Options{})
	if err != nil {
		log.Fatalf("koku: failed to open local cache: %v", err)
	}
	defer st.Close()

	dash := kokuui.NewDashboard(st, prefsPath, themeMode, persistPref)
	dash.ApplyInitialThemeSource()

	mygo.App.WhenReady(func() {
		win := mygo.NewWindow(mygo.WindowOptions{
			Title:     "Koku",
			Width:     920,
			Height:    680,
			MinWidth:  760,
			MinHeight: 540,
			Content:   mygoui.View(dash.View),
		})
		dash.AttachWindow(win)
		// Trigger non-blocking incremental scan immediately after first cached paint.
		dash.TriggerScan(false)
	})

	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
