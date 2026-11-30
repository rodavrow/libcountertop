package timerapp

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/go-gui-org/go-glyph"
	gogui "github.com/go-gui-org/go-gui/gui"

	"github.com/ygelfand/libcountertop/pkg/assistant/timer"
	"github.com/ygelfand/libcountertop/pkg/display/apps"
	"github.com/ygelfand/libcountertop/pkg/display/clockview"
	"github.com/ygelfand/libcountertop/pkg/display/icons"
	"github.com/ygelfand/libcountertop/pkg/display/menu"
	"github.com/ygelfand/libcountertop/pkg/display/navigation"
	"github.com/ygelfand/libcountertop/pkg/display/shell"
	"github.com/ygelfand/libcountertop/pkg/display/style"
	"github.com/ygelfand/libcountertop/pkg/display/widgets"
	"github.com/ygelfand/libcountertop/pkg/runtime/safe"
	"github.com/ygelfand/libcountertop/pkg/say"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

const (
	callFor     = 10 * time.Second
	failShown   = 5 * time.Second
	secondsStep = 5
)

var presets = []time.Duration{
	time.Minute,
	3 * time.Minute,
	5 * time.Minute,
	10 * time.Minute,
	15 * time.Minute,
	30 * time.Minute,
}

type Timers interface {
	Now() timer.Card
	Start(ctx context.Context, name string, d time.Duration) error
	Pause(id string)
	Resume(id string)
	Cancel(id string)
}

type Options struct {
	UI     *widgets.UI
	Shell  *shell.Shell
	Timers Timers
}

type Adder struct{}

func (*Adder) Covers() bool { return true }

func (*Adder) Timeout() time.Duration { return shell.AppTimeout }

type App struct {
	o     Options
	adder *Adder

	mu     sync.Mutex
	failed time.Time
	draft  draft
}

func New(o Options) *App { return &App{o: o, adder: &Adder{}} }

func (a *App) App() apps.App {
	return apps.App{
		ID:   schema.AppTimers,
		Name: func() string { return say.T("timer.app") },
		Icon: "mdi:timer-outline",
		Open: func() { a.o.Shell.Push(a.List()) },
	}
}

func (a *App) List() *shell.Page {
	return &shell.Page{Title: say.T("timer.app"), Build: func() ([]menu.Row, []func(int)) {
		var rows []menu.Row
		var taps []func(int)
		if a.failing() {
			rows = append(
				rows,
				menu.Row{Glyph: "mdi:alert-circle-outline", Label: say.T("timer.failed")},
			)
			taps = append(taps, nil)
		}
		for _, e := range running(a.o.Timers.Now()) {
			rows = append(rows, entryRow(e, menu.Chevron))
			taps = append(taps, func(int) { a.o.Shell.Push(a.Timer(e.ID)) })
		}
		rows = append(
			rows,
			menu.Row{Glyph: "mdi:plus", Label: say.T("timer.new"), Kind: menu.Chevron},
		)
		taps = append(taps, func(int) { a.add() })
		return rows, taps
	}}
}

func (a *App) Timer(id string) *shell.Page {
	return &shell.Page{Title: say.T("timer.app"), Build: func() ([]menu.Row, []func(int)) {
		e, ok := find(a.o.Timers.Now(), id)
		if !ok {
			return []menu.Row{
				{Glyph: "mdi:bell-outline", Label: say.T("timer.up")},
			}, []func(int){
				nil,
			}
		}
		toggle := menu.Row{Glyph: "mdi:pause", Label: say.T("timer.pause")}
		if e.Paused {
			toggle = menu.Row{Glyph: "mdi:play", Label: say.T("timer.resume")}
		}
		rows := []menu.Row{
			entryRow(e, menu.Plain),
			toggle,
			{Glyph: "mdi:close", Label: say.T("timer.cancel")},
		}
		taps := []func(int){
			nil,
			func(int) {
				if e.Paused {
					a.o.Timers.Resume(e.ID)
					return
				}
				a.o.Timers.Pause(e.ID)
			},
			func(int) {
				a.o.Timers.Cancel(e.ID)
				a.o.Shell.Pop()
			},
		}
		return rows, taps
	}}
}

func (a *App) Screen(v shell.View) *navigation.Screen {
	if v != a.adder {
		return nil
	}
	return &navigation.Screen{Title: say.T("timer.new"), View: v, Build: a.adding, Fixed: true}
}

type draft struct {
	name    string
	h, m, s int
}

func (d draft) length() time.Duration {
	return time.Duration(d.h)*time.Hour + time.Duration(d.m)*time.Minute +
		time.Duration(d.s)*time.Second
}

func (d *draft) set(length time.Duration) {
	whole := int(length / time.Second)
	d.h, d.m, d.s = whole/3600, whole/60%60, whole%60
}

func (a *App) add() {
	a.mu.Lock()
	a.draft = draft{m: 5}
	a.mu.Unlock()
	a.o.Shell.Push(a.adder)
}

func (a *App) edit(change func(*draft)) {
	a.mu.Lock()
	change(&a.draft)
	a.mu.Unlock()
	a.o.Shell.Redraw()
}

func (a *App) adding(w *gogui.Window) gogui.View {
	a.mu.Lock()
	d := a.draft
	a.mu.Unlock()
	reach := style.Reach()

	readout := gogui.Row(gogui.ContainerCfg{
		Sizing:  gogui.FitFit,
		VAlign:  gogui.VAlignMiddle,
		Padding: gogui.NoPadding,
		Spacing: gogui.SpacingLarge,
		Content: []gogui.View{
			a.unit("timer-hours", d.h, func(d *draft, by int) { d.h = clamp(d.h+by, 0, 23) }, 1),
			a.colon(),
			a.unit("timer-minutes", d.m, func(d *draft, by int) { d.m = clamp(d.m+by, 0, 59) }, 1),
			a.colon(),
			a.unit(
				"timer-seconds",
				d.s,
				func(d *draft, by int) { d.s = clamp(d.s+by, 0, 59) },
				secondsStep,
			),
		},
	})

	chips := make([]gogui.View, len(presets))
	for i, p := range presets {
		chips[i] = a.chip(fmt.Sprintf("timer-preset-%d", i), presetLabel(p), d.length() == p,
			func() { a.edit(func(d *draft) { d.set(p) }) })
	}
	row := func(views []gogui.View) gogui.View {
		return gogui.Row(gogui.ContainerCfg{
			Sizing:  gogui.FitFit,
			Padding: gogui.NoPadding,
			Spacing: gogui.SpacingMedium,
			Content: views,
		})
	}

	name := a.o.UI.Editor.Field(a.o.UI.Kit(), gogui.InputCfg{
		ID:          "timer-name",
		Text:        d.name,
		Placeholder: say.T("timer.name"),
		Width:       reach * 7,
		Sizing:      gogui.FixedFit,
		OnTextChanged: func(text string, e gogui.EventCtx) {
			a.mu.Lock()
			a.draft.name = text
			a.mu.Unlock()
			e.Window.InvalidateLayout()
		},
	}, func() {})

	start := a.startKey(w, d)
	return gogui.Column(gogui.ContainerCfg{
		Sizing:  gogui.FillFill,
		HAlign:  gogui.HAlignCenter,
		VAlign:  gogui.VAlignMiddle,
		Padding: gogui.PaddingLarge,
		Spacing: gogui.SpacingLarge,
		Content: []gogui.View{readout, row(chips), row([]gogui.View{name, start})},
	})
}

func (a *App) unit(
	id string,
	value int,
	change func(*draft, int),
	step int,
) gogui.View {
	pal := a.o.UI.Palette()
	big := clockview.Lettering(glyph.TypefaceBold, 0, pal.Text)
	big.Size = style.Reach() * 1.4
	return gogui.Column(gogui.ContainerCfg{
		Sizing:  gogui.FitFit,
		HAlign:  gogui.HAlignCenter,
		Padding: gogui.NoPadding,
		Spacing: gogui.SpacingSmall,
		Content: []gogui.View{
			a.glyphKey(id+"-up", "mdi:plus", func() { a.edit(func(d *draft) { change(d, step) }) }),
			gogui.Label(fmt.Sprintf("%02d", value), big),
			a.glyphKey(
				id+"-down",
				"mdi:minus",
				func() { a.edit(func(d *draft) { change(d, -step) }) },
			),
		},
	})
}

func (a *App) colon() gogui.View {
	big := clockview.Lettering(glyph.TypefaceBold, 0, a.o.UI.Palette().Muted)
	big.Size = style.Reach() * 1.4
	return gogui.Label(":", big)
}

func (a *App) glyphKey(id, icon string, do func()) gogui.View {
	side := style.Reach()
	st := gogui.CurrentTheme().TextStyleIconMedium
	st.Family, st.Size = icons.Family, side*0.5
	return a.o.UI.Toolkit.Keyed(gogui.ContainerCfg{
		ID:     id,
		Width:  side,
		Height: side,
		Sizing: gogui.FixedFixed,
		Radius: gogui.RadiusLarge,
		Color:  widgets.KeyFill(a.o.UI.Palette()),
	}, icons.Glyph(icons.Named(icon)), st, style.Rest, func(e gogui.EventCtx) {
		do()
		e.Consume()
	})
}

func (a *App) chip(id, label string, on bool, do func()) gogui.View {
	reach := style.Reach()
	cfg := gogui.ContainerCfg{
		ID:      id,
		Sizing:  gogui.FitFit,
		Padding: gogui.NewPadding(reach*0.18, reach*0.32, reach*0.18, reach*0.32),
		VAlign:  gogui.VAlignMiddle,
	}
	st := gogui.CurrentTheme().Cfg.TextStyleDef
	a.o.UI.Toolkit.Tab(&cfg, &st, widgets.Chosen(on))
	cfg.Content = []gogui.View{gogui.Label(label, st)}
	return a.o.UI.Toolkit.Pressable(gogui.Row, cfg, func(e gogui.EventCtx) {
		do()
		e.Consume()
	})
}

func (a *App) startKey(w *gogui.Window, d draft) gogui.View {
	text := say.T("timer.start")
	st := gogui.CurrentTheme().Cfg.TextStyleDef
	state := style.Chosen
	if d.length() <= 0 {
		state = style.Rest
	}
	return a.o.UI.Toolkit.Keyed(gogui.ContainerCfg{
		ID:     "timer-start",
		Width:  widgets.KeyWidth(w, text, st, style.Reach()),
		Height: style.Reach(),
		Sizing: gogui.FixedFixed,
		Radius: gogui.RadiusLarge,
	}, text, st, state, func(e gogui.EventCtx) {
		e.Consume()
		if d.length() <= 0 {
			return
		}
		a.start(strings.TrimSpace(d.name), d.length())
		a.o.Shell.Pop()
	})
}

func clamp(v, least, most int) int { return min(max(v, least), most) }

func (a *App) start(name string, d time.Duration) {
	safe.Go("timer app start", func() {
		ctx, cancel := context.WithTimeout(context.Background(), callFor)
		defer cancel()
		if err := a.o.Timers.Start(ctx, name, d); err != nil {
			slog.Warn("timer start failed", "name", name, "err", err)
			a.mu.Lock()
			a.failed = time.Now()
			a.mu.Unlock()
			a.o.Shell.Redraw()
			time.AfterFunc(failShown, a.o.Shell.Redraw)
		}
	})
}

func (a *App) failing() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return !a.failed.IsZero() && time.Since(a.failed) < failShown
}

func running(c timer.Card) []timer.Entry {
	var out []timer.Entry
	for _, e := range c.All {
		if !e.Done {
			out = append(out, e)
		}
	}
	return out
}

func find(c timer.Card, id string) (timer.Entry, bool) {
	for _, e := range running(c) {
		if e.ID == id {
			return e, true
		}
	}
	return timer.Entry{}, false
}

func entryRow(e timer.Entry, kind menu.Kind) menu.Row {
	row := menu.Row{
		Glyph: "mdi:timer-outline",
		Label: e.Name,
		Value: timer.Remaining(e.Left),
		Kind:  kind,
	}
	switch {
	case e.Failed:
		row.Hint = say.T("timer.failed")
	case e.Paused:
		row.Glyph, row.Hint = "mdi:timer-pause-outline", say.T("timer.paused")
	}
	return row
}

func presetLabel(d time.Duration) string {
	return say.F("timer.preset", map[string]any{"Minutes": int(d / time.Minute)})
}
