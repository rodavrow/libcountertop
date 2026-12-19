// Package iptvapp is the IPTV app: live channels, movies and series from an Xtream Codes server.
package iptvapp

import (
	"log/slog"
	"sync"
	"time"

	gogui "github.com/go-gui-org/go-gui/gui"

	"github.com/ygelfand/libcountertop/pkg/display/apps"
	"github.com/ygelfand/libcountertop/pkg/display/covers"
	"github.com/ygelfand/libcountertop/pkg/display/navigation"
	"github.com/ygelfand/libcountertop/pkg/display/shell"
	"github.com/ygelfand/libcountertop/pkg/display/widgets"
	"github.com/ygelfand/libcountertop/pkg/media/xtream"
	"github.com/ygelfand/libcountertop/pkg/runtime/safe"
	"github.com/ygelfand/libcountertop/pkg/say"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

const (
	pictures    = 200
	spinnerPart = 7
)

type Options struct {
	UI      *widgets.UI
	Shell   *shell.Shell
	IPTV    *xtream.Service
	Clock24 func() bool
	Redraw  func()
}

type Page struct{ name string }

func (*Page) Covers() bool { return true }

func (*Page) Timeout() time.Duration { return shell.AppTimeout }

type App struct {
	o        Options
	home     *Page
	live     *Page
	movies   *Page
	series   *Page
	film     *Page
	program  *Page
	pictures *covers.Covers

	mu       sync.Mutex
	category map[*Page]string
	filter   map[*Page]string
	movie    xtream.Movie
	show     xtream.Show
	season   int
	starting string
}

func New(o Options) *App {
	a := &App{
		o:        o,
		home:     &Page{"home"},
		live:     &Page{"live"},
		movies:   &Page{"movies"},
		series:   &Page{"series"},
		film:     &Page{"movie"},
		program:  &Page{"show"},
		category: map[*Page]string{},
		filter:   map[*Page]string{},
	}
	a.pictures = covers.New(covers.Options{
		Prefix: "iptv",
		Shape:  covers.Wide,
		Get:    o.IPTV.Fetch,
		Redraw: a.redraw,
		Keep:   pictures,
	})
	return a
}

func (a *App) App() apps.App {
	return apps.App{
		ID:   schema.AppIPTV,
		Name: func() string { return say.T("iptv.app") },
		Icon: "mdi:television-play",
		Open: a.open,
	}
}

func (a *App) open() {
	a.o.IPTV.Open()
	a.o.Shell.Push(a.home)
}

func (a *App) Screen(v shell.View) *navigation.Screen {
	settings := func() { a.o.Shell.OpenSettings(a.Page()) }
	page := func(title string, build func(*gogui.Window) gogui.View) *navigation.Screen {
		return &navigation.Screen{
			Title: title, View: v, Build: a.gated(build), Fixed: true, Settings: settings,
		}
	}
	switch v {
	case a.home:
		return page(say.T("iptv.app"), a.choices)
	case a.live:
		return page(say.T("iptv.live"), a.guide)
	case a.movies:
		return page(say.T("iptv.movies"), a.movieShelf)
	case a.series:
		return page(say.T("iptv.series"), a.showShelf)
	case a.film:
		s := page(say.T("iptv.movies"), a.moviePage)
		s.Head = func(w *gogui.Window) gogui.View { return a.heading(w, a.currentMovie().Name) }
		return s
	case a.program:
		s := page(say.T("iptv.series"), a.showPage)
		s.Head = func(w *gogui.Window) gogui.View { return a.heading(w, a.currentShow().Name) }
		return s
	}
	return nil
}

func (a *App) gated(build func(*gogui.Window) gogui.View) func(*gogui.Window) gogui.View {
	return func(w *gogui.Window) gogui.View {
		switch a.o.IPTV.Status() {
		case xtream.NoAccount:
			return a.noAccount()
		case xtream.Connecting:
			return note(say.T("iptv.connecting"))
		case xtream.Refused:
			return a.trouble(say.T("iptv.refused"))
		case xtream.Unreachable:
			return a.trouble(say.T("iptv.unreachable"))
		}
		return build(w)
	}
}

func (a *App) start(key string, play func() error) {
	a.mu.Lock()
	a.starting = key
	a.mu.Unlock()
	a.redraw()
	safe.Go("iptv play", func() {
		if err := play(); err != nil {
			slog.Warn("iptv play", "item", key, "err", err)
		}
		a.mu.Lock()
		a.starting = ""
		a.mu.Unlock()
		a.redraw()
	})
}

func (a *App) isStarting(key string) bool {
	a.mu.Lock()
	asked := a.starting
	a.mu.Unlock()
	if asked != "" {
		return key == "" || asked == key
	}
	now, ok := a.o.IPTV.Player().Starting()
	return ok && (key == "" || now == key)
}

func (a *App) redraw() {
	if a.o.Redraw != nil {
		a.o.Redraw()
	}
}
