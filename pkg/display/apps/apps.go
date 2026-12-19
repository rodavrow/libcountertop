package apps

import (
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	esphome "github.com/ygelfand/go-esphome-device"

	"github.com/ygelfand/libcountertop/pkg/display/drawer"
	"github.com/ygelfand/libcountertop/pkg/display/shell"
	"github.com/ygelfand/libcountertop/pkg/display/widgets"
	"github.com/ygelfand/libcountertop/pkg/say"
	setting "github.com/ygelfand/libcountertop/pkg/settings"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
	"github.com/ygelfand/libcountertop/pkg/settings/storage"
)

type App struct {
	ID   string
	Name func() string
	Icon string
	SVG  string
	Open func()
	// Section sorts the app on the Apps screen; empty takes the section its ID belongs to.
	Section Section
}

func (a App) Label() string {
	if a.Name == nil {
		return a.ID
	}
	return a.Name()
}

type Options struct {
	Settings storage.Section[schema.Apps]
	Screen   storage.Section[schema.Screen]
	DeviceID uint32
	Shell    *shell.Shell
	Wake     func()
}

type View struct{ apps *Apps }

func (*View) Covers() bool { return true }

func (*View) Timeout() time.Duration { return shell.AppTimeout }

type Apps struct {
	options Options
	knobs   *setting.Controls[schema.Apps]
	view    *View

	mu   sync.Mutex
	list []App
	drag drag
	held widgets.Drag
}

type drag struct {
	// section is where the held app sits; from is its place within it.
	section Section
	from    int
	dx, dy  float32
	dropped time.Time
}

func New(options Options) *Apps {
	a := &Apps{options: options, drag: drag{from: -1}}
	a.view = &View{apps: a}
	a.knobs = &setting.Controls[schema.Apps]{
		Table:  NewTable(),
		Device: options.DeviceID,
		Read:   options.Settings.Read,
		Save:   a.save,
	}
	return a
}

func (a *Apps) Name() string { return "apps" }

func (a *Apps) Actions() []*esphome.Action {
	return []*esphome.Action{{
		Name:        "open_app",
		Description: "Open an app on the screen.",
		Args: []esphome.Arg{{
			Name:        "app",
			Type:        esphome.ArgString,
			Description: "The app's id or name.",
			Example:     "player",
		}},
		Run: func(c esphome.Call) (any, error) { return nil, a.OpenNamed(c.String("app")) },
	}}
}

func (a *Apps) OpenNamed(name string) error {
	list := a.all()
	at := slices.IndexFunc(list, func(app App) bool {
		return strings.EqualFold(app.ID, name) || strings.EqualFold(app.Label(), name)
	})
	if at < 0 {
		ids := make([]string, len(list))
		for i, app := range list {
			ids[i] = app.ID
		}
		return fmt.Errorf("no app %q; apps: %s", name, strings.Join(ids, ", "))
	}
	if a.options.Wake != nil {
		a.options.Wake()
	}
	list[at].Open()
	return nil
}

func (a *Apps) Add(app App) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.list = append(a.list, app)
}

func (a *Apps) Remove(id string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.list = slices.DeleteFunc(a.list, func(app App) bool { return app.ID == id })
}

func (a *Apps) List() []App {
	return slices.DeleteFunc(a.all(), func(app App) bool { return a.Hidden(app.ID) })
}

func (a *Apps) all() []App {
	a.mu.Lock()
	list := slices.Clone(a.list)
	a.mu.Unlock()
	return ordered(list, a.options.Settings.Read().Order)
}

func ordered(list []App, order []string) []App {
	out := make([]App, 0, len(list))
	for _, id := range order {
		at := slices.IndexFunc(list, func(app App) bool { return app.ID == id })
		if at >= 0 {
			out = append(out, list[at])
			list = slices.Delete(list, at, at+1)
		}
	}
	return append(out, list...)
}

func (a *Apps) Hidden(id string) bool {
	return slices.Contains(a.options.Settings.Read().Hidden, id)
}

func (a *Apps) Docked(id string) bool {
	return slices.Contains(a.options.Settings.Read().Dock, id)
}

func (a *Apps) SetDocked(id string, on bool) {
	a.set("dock", func(c *schema.Apps) {
		dock := slices.DeleteFunc(
			slices.Clone(c.Dock),
			func(have string) bool { return have == id },
		)
		if on {
			dock = append(dock, id)
		}
		c.Dock = dock
	})
}

// MoveIn moves an app within its section on the Apps screen.
func (a *Apps) MoveIn(group []App, from, to int) {
	if order := moveWithin(a.List(), group, from, to, a.sectionOf); order != nil {
		a.set("order", func(c *schema.Apps) { c.Order = order })
	}
}

func (a *Apps) Move(from, to int) {
	list := a.List()
	if from == to || from < 0 || to < 0 || from >= len(list) || to >= len(list) {
		return
	}
	moved := list[from]
	list = slices.Insert(slices.Delete(list, from, from+1), to, moved)
	order := make([]string, len(list))
	for n, app := range list {
		order[n] = app.ID
	}
	a.set("order", func(c *schema.Apps) { c.Order = order })
}

func (a *Apps) Rail() drawer.Entry {
	return drawer.Entry{
		Name:  func() string { return say.T("apps.title") },
		Order: drawer.OrderApps,
		Icon:  "mdi:apps",
		Open:  a.open,
	}
}

func (a *Apps) open() {
	a.mu.Lock()
	a.drag = drag{from: -1}
	a.mu.Unlock()
	a.options.Shell.Push(a.view)
}

// Dock is the starred apps, in the order the dock list gives them.
func (a *Apps) Dock() []drawer.Entry {
	list := a.List()
	var out []drawer.Entry
	for _, id := range a.options.Settings.Read().Dock {
		at := slices.IndexFunc(list, func(app App) bool { return app.ID == id })
		if at < 0 {
			continue
		}
		app := list[at]
		out = append(out, drawer.Entry{
			Name:  app.Label,
			Order: drawer.OrderFavorites + len(out),
			Icon:  app.Icon,
			SVG:   app.SVG,
			Open:  app.Open,
		})
	}
	return out
}

func (a *Apps) Entities() []esphome.Entity { return a.knobs.Entities() }

func (a *Apps) Settings() *setting.Controls[schema.Apps] { return a.knobs }

func (a *Apps) Restore(c schema.Apps) { a.knobs.PublishFrom(c) }

func (a *Apps) save(s Setting, v string) error {
	if err := setting.Store(a.options.Settings, s, v); err != nil {
		return err
	}
	a.options.Shell.Redraw()
	return nil
}

func (a *Apps) set(what string, change func(*schema.Apps)) {
	if err := a.options.Settings.Update(change); err != nil {
		slog.Error("saving a setting failed", "setting", what, "err", err)
	}
	a.knobs.Publish()
	a.options.Shell.Redraw()
}
