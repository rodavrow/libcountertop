// Package customdashboards opens Home Assistant dashboards and Tessera pages as apps, one per slot.
package customdashboards

import (
	"log/slog"
	"slices"
	"sync"
	"time"

	gogui "github.com/go-gui-org/go-gui/gui"

	"github.com/ygelfand/libcountertop/pkg/display/apps"
	"github.com/ygelfand/libcountertop/pkg/display/navigation"
	"github.com/ygelfand/libcountertop/pkg/display/shell"
	"github.com/ygelfand/libcountertop/pkg/display/ui"
	"github.com/ygelfand/libcountertop/pkg/display/widgets"
	"github.com/ygelfand/libcountertop/pkg/homeassistant/lovelaceview"
	"github.com/ygelfand/libcountertop/pkg/hook"
	"github.com/ygelfand/libcountertop/pkg/runtime/product"
	"github.com/ygelfand/libcountertop/pkg/say"
	setting "github.com/ygelfand/libcountertop/pkg/settings"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
	"github.com/ygelfand/libcountertop/pkg/settings/storage"
	"github.com/ygelfand/libcountertop/pkg/tessera/firmwareview"
)

// Lovelace is the home dashboard's feature: its lists of dashboards and views, and its sign-in.
type Lovelace interface {
	Dashboards() []setting.Option
	Views(dashboard string) []setting.Option
	View(name string, path func() string) *lovelaceview.View
}

// Tessera is the embedded Tessera firmware's view.
type Tessera interface {
	On() bool
	Runs() bool
	Keep(on bool)
	Hide()
	Pages() []firmwareview.Page
	ShowPage(id string) error
	Draw(at ui.Rect) gogui.View
}

type Options struct {
	Settings storage.Section[schema.Dashboards]
	Lovelace Lovelace
	Listed   *hook.Hook[struct{}]
	Tessera  Tessera
	Running  *hook.Hook[bool]
	Shell    *shell.Shell
	Apps     *apps.Apps
}

// A Dashboard is one slot's app: a Home Assistant page, or a Tessera page when page is nil.
type Dashboard struct {
	slot int
	id   string
	icon string
	page *lovelaceview.View
}

func (*Dashboard) Covers() bool { return true }

func (*Dashboard) Timeout() time.Duration { return shell.AppTimeout }

const (
	pagesAgain = 5 * time.Second
	firstPage  = "1"
)

type Dashboards struct {
	o     Options
	knobs *setting.Controls[schema.Dashboards]

	mu     sync.Mutex
	list   [schema.DashboardSlots]*Dashboard
	titles map[string]string
	asked  time.Time
}

func New(o Options) *Dashboards {
	d := &Dashboards{o: o}
	d.knobs = &setting.Controls[schema.Dashboards]{
		Table: d.table(),
		Read:  o.Settings.Read,
		Save: func(s Setting, v string) error {
			if err := setting.Store(o.Settings, s, v); err != nil {
				return err
			}
			d.follow()
			return nil
		},
	}
	d.follow()
	o.Listed.Listen(func(struct{}) { d.knobs.Refresh() })
	if o.Running != nil {
		o.Running.Listen(func(bool) { d.follow() })
	}
	o.Shell.Changed.Listen(func(c shell.Change) {
		if gone, ok := c.From.(*Dashboard); ok && c.To != c.From {
			d.close(gone)
		}
	})
	return d
}

func Build(
	p product.Context,
	settings storage.Section[schema.Dashboards],
	lovelace *lovelaceview.Feature,
	tessera *firmwareview.View,
	sh *shell.Shell,
	launcher *apps.Apps,
) *Dashboards {
	d := New(Options{
		Settings: settings,
		Lovelace: lovelace,
		Listed:   &lovelace.Listed,
		Tessera:  tessera,
		Running:  &tessera.Running,
		Shell:    sh,
		Apps:     launcher,
	})
	p.Settings.Add(d.Controls())
	return d
}

func (d *Dashboards) Name() string { return "dashboards" }

func (d *Dashboards) Controls() *setting.Controls[schema.Dashboards] { return d.knobs }

func (d *Dashboards) Restore() { d.knobs.Publish() }

func (d *Dashboards) current(slot int) schema.CustomDashboard {
	return d.o.Settings.Read().Slot(slot)
}

// follow puts the saved slots in the Apps screen: an app whose ID or icon changed is put back new.
func (d *Dashboards) follow() {
	saved := d.o.Settings.Read()
	runs := false
	if t := d.o.Tessera; t != nil {
		t.Keep(saved.Tessera)
		runs = t.Runs()
	}
	var gone, made []*Dashboard
	d.mu.Lock()
	for slot, have := range d.list {
		want := saved.Slot(slot)
		tessera := want.Tessera()
		shown := want.Dashboard != "" && (!tessera || runs)
		if have != nil && shown && have.id == saved.AppID(slot) &&
			have.icon == want.Glyph() && (have.page == nil) == tessera {
			continue
		}
		if have != nil {
			gone = append(gone, have)
			d.list[slot] = nil
		}
		if shown {
			d.list[slot] = d.build(slot, saved.AppID(slot), want.Glyph(), tessera)
			made = append(made, d.list[slot])
		}
	}
	d.mu.Unlock()

	for _, b := range gone {
		d.o.Apps.Remove(b.id)
		if slices.Contains(d.o.Shell.Views(), shell.View(b)) {
			d.o.Shell.Remove(b)
		}
		d.close(b)
	}
	for _, b := range made {
		d.o.Apps.Add(d.app(b))
	}
	if len(gone) > 0 || len(made) > 0 {
		d.o.Shell.Redraw()
	}
}

func (d *Dashboards) build(slot int, id, icon string, tessera bool) *Dashboard {
	b := &Dashboard{slot: slot, id: id, icon: icon}
	if !tessera {
		b.page = d.o.Lovelace.View("custom-"+id, func() string { return d.current(slot).Path() })
	}
	return b
}

func (d *Dashboards) close(b *Dashboard) {
	if b.page != nil {
		b.page.Set(false)
	} else if d.o.Tessera != nil {
		d.o.Tessera.Hide()
	}
}

func (d *Dashboards) app(b *Dashboard) apps.App {
	return apps.App{
		ID:      b.id,
		Section: apps.SectionHome,
		Name: func() string {
			c := d.current(b.slot)
			switch {
			case c.Name != "":
				return c.Name
			case b.page != nil:
				return c.Dashboard
			case c.View == "":
				return say.T(domain + ".option.dashboard.tessera")
			default:
				return d.title(c.View)
			}
		},
		Icon: b.icon,
		Open: func() { d.open(b) },
	}
}

func (d *Dashboards) open(b *Dashboard) {
	if b.page != nil {
		d.o.Shell.Push(b)
		return
	}
	t := d.o.Tessera
	if t.On() {
		d.o.Shell.Close()
	} else {
		d.o.Shell.Push(b)
	}
	page := d.current(b.slot).View
	if page == "" {
		page = firstPage
	}
	go func() {
		if err := t.ShowPage(page); err != nil {
			slog.Warn("tessera page", "page", page, "err", err)
		}
	}()
}

func (d *Dashboards) Screens(look *widgets.UI) func(shell.View) *navigation.Screen {
	return func(v shell.View) *navigation.Screen {
		b, ok := v.(*Dashboard)
		if !ok {
			return nil
		}
		return &navigation.Screen{
			View:  v,
			Clear: true,
			Fixed: true,
			Build: func(w *gogui.Window) gogui.View {
				vw, vh := w.WindowSize()
				whole := ui.Rect{W: vw, H: vh}
				var page gogui.View
				if b.page != nil {
					b.page.Set(true)
					page = b.page.Draw(whole)
				} else {
					page = d.o.Tessera.Draw(whole)
				}
				return gogui.Column(gogui.ContainerCfg{
					ID:      "dashboard-" + b.id,
					Sizing:  gogui.FillFill,
					Padding: gogui.NoPadding,
					Content: []gogui.View{
						widgets.Placed(whole, page),
						widgets.LeaveCorner(
							look.Presses.Pressable,
							"dashboard-"+b.id+"-close",
							widgets.CornerFloating,
							1,
							func() { d.o.Shell.Remove(b) },
						),
					},
				})
			},
		}
	}
}
