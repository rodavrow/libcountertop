package screens

import (
	gogui "github.com/go-gui-org/go-gui/gui"

	"github.com/ygelfand/libcountertop/pkg/display/idleview"
	"github.com/ygelfand/libcountertop/pkg/display/timerview"
	"github.com/ygelfand/libcountertop/pkg/display/videopage"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

func (a *App) timer(w *gogui.Window) gogui.View {
	c := a.o.Timers.Now()
	style := a.o.Settings().Screen.Timer
	if !c.Showing && !a.timers.Covers(c, style, a.overVideo()) {
		return nil
	}
	return a.timers.Build(w, c, style, a.timerScene(w))
}

func (a *App) timerCovers() bool {
	video := a.overVideo()
	return a.timers.Covers(a.o.Timers.Now(), a.o.Settings().Screen.Timer, video) && !video
}

func (a *App) overVideo() bool {
	covering, _ := a.nav.Showing(a.o.Shell.Views())
	if covering == nil {
		return false
	}
	_, video := covering.View.(*videopage.Page)
	return video
}

func (a *App) timerScene(w *gogui.Window) timerview.Scene {
	cfg := a.o.Settings()
	vw, vh := w.WindowSize()
	clear := markSize(vw, vh) * 1.3
	marks := a.o.Marks()
	scene := timerview.Scene{Clock: cfg.Clock, WeatherTopRight: a.weatherTopRight()}
	if marks.Mic {
		scene.ClearLeft = clear
	}
	if marks.Camera {
		scene.ClearRight = clear
	}
	return scene
}

func (a *App) weatherTopRight() bool {
	cfg := a.o.Settings().Weather
	at, shown := cfg.Placement, a.weatherDrawn
	if covering, _ := a.nav.Showing(a.o.Shell.Views()); covering != nil {
		at, shown = schema.Placement{}, false
		if _, idle := covering.View.(*idleview.View); idle {
			at, shown = cfg.SaverLayout().Placement, cfg.Idle
		}
	}
	return shown && at.TopRight()
}
