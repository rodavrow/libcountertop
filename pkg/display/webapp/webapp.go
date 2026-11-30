// Package webapp opens one web page, such as a self-hosted service, full screen from the apps.
// The page runs in the cast engine like the Home Assistant dashboard, stays on the server it
// was set up for, and gets the on-screen keyboard when a text field has focus.
package webapp

import (
	"net/url"
	"strings"
	"time"

	gogui "github.com/go-gui-org/go-gui/gui"
	esphome "github.com/ygelfand/go-esphome-device"

	"github.com/ygelfand/libcountertop/pkg/display/apps"
	"github.com/ygelfand/libcountertop/pkg/display/navigation"
	"github.com/ygelfand/libcountertop/pkg/display/settings"
	"github.com/ygelfand/libcountertop/pkg/display/shell"
	"github.com/ygelfand/libcountertop/pkg/display/ui"
	"github.com/ygelfand/libcountertop/pkg/display/widgets"
	"github.com/ygelfand/libcountertop/pkg/media/cast/engine"
	"github.com/ygelfand/libcountertop/pkg/runtime/product"
	"github.com/ygelfand/libcountertop/pkg/say"
	setting "github.com/ygelfand/libcountertop/pkg/settings"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
	"github.com/ygelfand/libcountertop/pkg/settings/storage"
)

// A web app is often something watched, such as live TV, so it stays open until closed.
const forever = 100 * 365 * 24 * time.Hour

type Options struct {
	UI       *widgets.UI
	Shell    *shell.Shell
	Engine   *engine.Host
	Settings storage.Section[schema.WebApp]
	Device   uint32
	Redraw   func()
}

// View is the web app on the shell's stack. It opens the page when it comes to the top and
// closes it when it is no longer seen, so the engine holds no page while the app is shut.
type View struct{ page *page }

func (*View) Covers() bool { return true }

func (*View) Timeout() time.Duration { return forever }

// Opened starts the page; with no usable address there is nothing to load, and the app shows
// where to set one instead.
func (v *View) Opened() {
	if _, err := v.page.o.Home(); err == nil {
		v.page.Set(true)
	}
}

func (v *View) Close() { v.page.Set(false) }

func (v *View) Typing() bool { return v.page.Typing() }

func (v *View) Type(ch rune) { v.page.Type(ch) }

func (v *View) Press(code gogui.KeyCode) { v.page.Press(code) }

func (v *View) Hide() { v.page.Hide() }

type App struct {
	o     Options
	knobs *setting.Controls[schema.WebApp]
	view  *View
}

func New(o Options) *App {
	a := &App{o: o}
	a.view = &View{page: newPage(pageOptions{
		Engine: o.Engine,
		Home:   func() (*url.URL, error) { return home(o.Settings.Read().URL) },
		Scale:  func() int { return o.Settings.Read().Scale },
		Redraw: o.Redraw,
	})}
	a.knobs = &setting.Controls[schema.WebApp]{
		Table:  NewTable(),
		Device: o.Device,
		Read:   o.Settings.Read,
		Save:   a.save,
	}
	return a
}

// Build makes the web app and adds its settings to the product's.
func Build(
	p product.Context,
	settings storage.Section[schema.WebApp],
	host *engine.Host,
	ui *widgets.UI,
	sh *shell.Shell,
) *App {
	a := New(Options{
		UI:       ui,
		Shell:    sh,
		Engine:   host,
		Settings: settings,
		Device:   p.Screen,
		Redraw:   p.Redraw,
	})
	p.Settings.Add(a.Settings())
	return a
}

func (a *App) Name() string { return "webapp" }

func (a *App) Settings() *setting.Controls[schema.WebApp] { return a.knobs }

func (a *App) Restore(c schema.WebApp) { a.knobs.PublishFrom(c) }

// Entities are the web app's settings as Home Assistant entities; the component registry
// only publishes them from a component that has this method.
func (a *App) Entities() []esphome.Entity { return a.knobs.Entities() }

// Page is the web app's settings page for the on-device settings.
func (a *App) Page() *shell.Page { return settings.ServicePage(say.T("webapp.app"), a.knobs) }

func (a *App) save(s Setting, v string) error {
	if err := setting.Store(a.o.Settings, s, v); err != nil {
		return err
	}
	if a.o.Shell.Visible(a.view) {
		a.view.page.Set(false)
		a.view.Opened()
	}
	return nil
}

// App is the web app's entry in the apps. Its icon is read here, so a new icon shows after
// a restart; its name follows the setting at once.
func (a *App) App() apps.App {
	icon := strings.TrimSpace(a.o.Settings.Read().Icon)
	if icon == "" {
		icon = schema.WebAppIcon
	}
	return apps.App{ID: schema.AppWeb, Name: a.label, Icon: icon, Open: a.open}
}

func (a *App) label() string {
	if name := strings.TrimSpace(a.o.Settings.Read().Name); name != "" {
		return name
	}
	return say.T("webapp.app")
}

func (a *App) open() { a.o.Shell.Push(a.view) }

func (a *App) Screen(v shell.View) *navigation.Screen {
	if v != a.view {
		return nil
	}
	return &navigation.Screen{View: v, Fixed: true, Build: a.build}
}

func (a *App) build(w *gogui.Window) gogui.View {
	vw, vh := w.WindowSize()
	whole := ui.Rect{W: vw, H: vh}
	if top := int(a.o.UI.Editor.Top); a.view.Typing() && top > 0 && top < vh {
		whole.H = top
	}
	var body gogui.View
	if _, err := home(a.o.Settings.Read().URL); err != nil {
		body = note(gogui.ContainerCfg{
			ID:      "webapp-unset",
			Sizing:  gogui.FixedFixed,
			Width:   float32(whole.W),
			Height:  float32(whole.H),
			Padding: gogui.NoPadding,
		}, shell.Feed{Glyph: gogui.IconGlobe, Note: say.T("webapp.unset")})
	} else {
		body = a.view.page.Draw(whole)
	}
	return gogui.Column(gogui.ContainerCfg{
		ID:      "webapp",
		Sizing:  gogui.FillFill,
		Padding: gogui.NoPadding,
		Content: []gogui.View{
			widgets.Placed(whole, body),
			widgets.LeaveCorner(
				a.o.UI.Presses.Pressable, "webapp-close", widgets.CornerFloating, 1,
				func() { a.o.Shell.Remove(a.view) },
			),
		},
	})
}
