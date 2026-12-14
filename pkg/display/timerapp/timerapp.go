package timerapp

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-gui-org/go-glyph"
	gogui "github.com/go-gui-org/go-gui/gui"

	"github.com/ygelfand/libcountertop/pkg/assistant/timer"
	"github.com/ygelfand/libcountertop/pkg/display/apps"
	"github.com/ygelfand/libcountertop/pkg/display/clockview"
	"github.com/ygelfand/libcountertop/pkg/display/icons"
	"github.com/ygelfand/libcountertop/pkg/display/navigation"
	"github.com/ygelfand/libcountertop/pkg/display/shell"
	"github.com/ygelfand/libcountertop/pkg/display/style"
	"github.com/ygelfand/libcountertop/pkg/display/timerview"
	"github.com/ygelfand/libcountertop/pkg/display/turndial"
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

// quick are the big buttons that start a timer with one tap.
var quick = []time.Duration{
	5 * time.Minute,
	10 * time.Minute,
	30 * time.Minute,
	time.Hour,
}

type Timers interface {
	Now() timer.Card
	Stop() bool
	Start(ctx context.Context, name string, d time.Duration) error
	Pause(id string)
	Resume(id string)
	Cancel(id string)
}

type Options struct {
	UI     *widgets.UI
	Shell  *shell.Shell
	Timers Timers
	// Again draws the window again after a while, to keep the dials moving.
	Again func(w *gogui.Window, after time.Duration)
}

// Home is the app's first screen: the running timers and the buttons that start one.
type Home struct{}

func (*Home) Covers() bool { return true }

func (*Home) Timeout() time.Duration { return shell.AppTimeout }

type App struct {
	o     Options
	home  *Home
	dials timerview.View
	// turn sets a custom timer's hours and minutes; one turn is an hour.
	turn *turndial.Dial

	ticking atomic.Bool

	mu     sync.Mutex
	failed time.Time
	draft  draft
	// custom is whether the custom timer panel is open.
	custom bool
}

func New(o Options) *App {
	a := &App{o: o, home: &Home{}, turn: &turndial.Dial{Least: 0, Most: 23*60 + 59, PerTurn: 60}}
	if a.o.Again == nil {
		a.o.Again = a.redrawAfter
	}
	a.dials = timerview.View{UI: o.UI, Timers: o.Timers, Again: a.o.Again}
	return a
}

func (a *App) App() apps.App {
	return apps.App{
		ID:   schema.AppTimers,
		Name: func() string { return say.T("timer.app") },
		Icon: "mdi:timer-outline",
		Open: func() { a.o.Shell.Push(a.home) },
	}
}

func (a *App) Screen(v shell.View) *navigation.Screen {
	switch v {
	case a.home:
		return &navigation.Screen{
			View:  v,
			Build: a.homeView,
			Fixed: true,
		}
	}
	return nil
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

// add opens the custom panel on a five minute timer.
func (a *App) add() {
	a.mu.Lock()
	a.draft = draft{m: 5}
	a.custom = true
	a.mu.Unlock()
	a.turn.Set(5)
	a.o.Shell.Redraw()
}

func (a *App) closeCustom() {
	a.mu.Lock()
	a.custom = false
	a.mu.Unlock()
	a.o.Shell.Redraw()
}

// current is the draft with the hours and minutes the dial is turned to.
func (a *App) current() draft {
	minutes := a.turn.Get()
	a.mu.Lock()
	defer a.mu.Unlock()
	a.draft.h, a.draft.m = minutes/60, minutes%60
	return a.draft
}

func (a *App) edit(change func(*draft)) {
	a.mu.Lock()
	change(&a.draft)
	a.mu.Unlock()
	a.o.Shell.Redraw()
}

// customPanel sets a timer of any length with the dial, without leaving the home screen.
// customPanel unfolds under the big buttons: the dial and its round buttons. Upright,
// the buttons go under the dial; on a wide screen, beside it.
func (a *App) customPanel(w *gogui.Window, width, height float32) gogui.View {
	d := a.current()
	wide := width > height
	dialSide := min(width*0.4, height*0.3)
	key := min(quickSide(width, height)*0.62, dialSide*0.3)
	if wide {
		dialSide = min(width*0.3, height*0.42)
	}

	dial := a.turn.View(turndial.Look{
		ID:      "timer-custom-dial",
		Side:    dialSide,
		Palette: a.o.UI.Palette(),
		Label:   timer.Remaining(d.length()),
		Under:   say.T("timer.custom"),
	})

	row := func(views ...gogui.View) gogui.View {
		return gogui.Row(gogui.ContainerCfg{
			Sizing:  gogui.FitFit,
			VAlign:  gogui.VAlignMiddle,
			Padding: gogui.NoPadding,
			Spacing: gogui.SpacingMedium,
			Content: views,
		})
	}
	hours := func(by int) func() { return func() { a.turn.Add(by); a.o.Shell.Redraw() } }
	seconds := func(by int) func() {
		return func() { a.edit(func(d *draft) { d.s = clamp(d.s+by, 0, 59) }) }
	}
	steps := row(
		a.quickKey("timer-hour-down", key, "−1", "h", "", false, hours(-60)),
		a.quickKey(
			"timer-seconds-down",
			key,
			fmt.Sprintf("−%d", secondsStep),
			"s",
			"",
			false,
			seconds(-secondsStep),
		),
		a.quickKey(
			"timer-seconds-up",
			key,
			fmt.Sprintf("+%d", secondsStep),
			"s",
			"",
			false,
			seconds(secondsStep),
		),
		a.quickKey("timer-hour-up", key, "+1", "h", "", false, hours(60)),
	)

	chips := make([]gogui.View, len(presets))
	for i, p := range presets {
		chips[i] = a.quickKey(fmt.Sprintf("timer-preset-%d", i), key,
			fmt.Sprint(int(p/time.Minute)), say.T("timer.minutes"), "", d.length() == p,
			func() {
				a.turn.Set(int(p / time.Minute))
				a.edit(func(d *draft) { d.s = 0 })
			})
	}
	room := width - style.Reach()
	if wide {
		room -= dialSide
	}
	presetRow := gogui.Row(gogui.ContainerCfg{
		Width:   room,
		Sizing:  gogui.FixedFit,
		HAlign:  gogui.HAlignCenter,
		Padding: gogui.NoPadding,
		Spacing: gogui.SpacingMedium,
		Wrap:    true,
		Content: chips,
	})

	name := a.o.UI.Editor.Field(a.o.UI.Kit(), gogui.InputCfg{
		ID:          "timer-name",
		Text:        d.name,
		Placeholder: say.T("timer.name"),
		Width:       style.Reach() * 6,
		Sizing:      gogui.FixedFit,
		OnTextChanged: func(text string, e gogui.EventCtx) {
			a.mu.Lock()
			a.draft.name = text
			a.mu.Unlock()
			e.Window.InvalidateLayout()
		},
	}, func() {})

	start := func() {
		if d.length() <= 0 {
			return
		}
		a.start(strings.TrimSpace(d.name), d.length())
		a.closeCustom()
	}
	actions := row(
		name,
		a.quickKey(
			"timer-custom-cancel",
			key,
			"",
			say.T("common.actions.cancel"),
			"mdi:close",
			false,
			a.closeCustom,
		),
		a.quickKey("timer-start", key, "", say.T("timer.start"), "mdi:play", d.length() > 0, start),
	)

	controls := gogui.Column(gogui.ContainerCfg{
		Sizing:  gogui.FitFit,
		HAlign:  gogui.HAlignCenter,
		Padding: gogui.NoPadding,
		Spacing: gogui.SpacingMedium,
		Content: []gogui.View{steps, presetRow, actions},
	})
	if wide {
		return row(dial, controls)
	}
	return gogui.Column(gogui.ContainerCfg{
		ID:      "timer-custom",
		Sizing:  gogui.FitFit,
		HAlign:  gogui.HAlignCenter,
		Padding: gogui.NoPadding,
		Spacing: gogui.SpacingMedium,
		Content: []gogui.View{dial, controls},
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

func presetLabel(d time.Duration) string {
	return say.F("timer.preset", map[string]any{"Minutes": int(d / time.Minute)})
}

// columns is how many timers sit side by side.
func columns(n int, portrait bool) int {
	most := 3
	if portrait {
		most = 2
	}
	return max(min(n, most), 1)
}

// dialSides sizes a timer's dial and its keys for a cell.
func dialSides(cellW, screenH float32) (dial, key float32) {
	dial = min(cellW*0.48, screenH*0.22)
	return dial, max(dial*0.28, 60)
}

// quickSide sizes the big start buttons so all of them fit on one row.
func quickSide(screenW, screenH float32) float32 {
	return min(screenW/float32(len(quick)+2), screenH*0.16)
}

func (a *App) homeView(w *gogui.Window) gogui.View {
	vw, vh := w.WindowSize()
	width, height := float32(vw), float32(vh)
	live := running(a.o.Timers.Now())

	content := []gogui.View{a.title(say.T("timer.app"))}
	if a.failing() {
		content = append(content, a.notice(say.T("timer.failed")))
	}
	if len(live) > 0 {
		content = append(
			content,
			a.heading(say.T("timer.running")),
			a.timers(w, live, width, height),
		)
		for _, e := range live {
			if !e.Paused {
				a.o.Again(w, time.Second)
				break
			}
		}
		content = append(content, a.heading(say.T("timer.new")))
	}
	a.mu.Lock()
	custom := a.custom
	a.mu.Unlock()
	content = append(content, a.quickRow(width, height, custom))
	if custom {
		content = append(content, a.customPanel(w, width, height))
	}

	valign := gogui.VAlignMiddle
	if len(live) > 0 {
		valign = gogui.VAlignTop
	}
	content = append(content, widgets.LeaveCorner(
		a.o.UI.Presses.Pressable, "timer-close", widgets.CornerFloating, 1,
		func() { a.o.Shell.Remove(a.home) },
	))
	return gogui.Column(gogui.ContainerCfg{
		ID:      "timer-home",
		Sizing:  gogui.FillFill,
		HAlign:  gogui.HAlignCenter,
		VAlign:  valign,
		Padding: gogui.PaddingLarge,
		Spacing: gogui.SpacingLarge,
		Content: content,
	})
}

func (a *App) heading(text string) gogui.View {
	st := gogui.CurrentTheme().TextStyleTitle
	st.Color = widgets.Color(a.o.UI.Palette().Muted)
	return gogui.Label(text, st)
}

func (a *App) notice(text string) gogui.View {
	pal := a.o.UI.Palette()
	st := widgets.IconStyle(widgets.Color(pal.Danger))
	st.Family = icons.Family
	words := gogui.CurrentTheme().Cfg.TextStyleDef
	words.Color = widgets.Color(pal.Danger)
	return gogui.Row(gogui.ContainerCfg{
		Sizing:  gogui.FitFit,
		VAlign:  gogui.VAlignMiddle,
		Padding: gogui.NoPadding,
		Spacing: gogui.SpacingSmall,
		Content: []gogui.View{
			gogui.Label(icons.Glyph(icons.Named("mdi:alert-circle-outline")), st),
			gogui.Label(text, words),
		},
	})
}

// timers lays the running timers out as dials, a few to a row.
func (a *App) timers(w *gogui.Window, live []timer.Entry, width, height float32) gogui.View {
	cols := columns(len(live), width < height)
	cellW := (width - style.Reach()) / float32(cols)
	dial, key := dialSides(cellW, height)
	var rows []gogui.View
	for start := 0; start < len(live); start += cols {
		var cells []gogui.View
		for i := start; i < min(start+cols, len(live)); i++ {
			cells = append(cells, a.timerCell(w, i, live[i], cellW, dial, key))
		}
		rows = append(rows, gogui.Row(gogui.ContainerCfg{
			Sizing:  gogui.FitFit,
			Padding: gogui.NoPadding,
			Content: cells,
		}))
	}
	return gogui.Column(gogui.ContainerCfg{
		Sizing:  gogui.FitFit,
		HAlign:  gogui.HAlignCenter,
		Padding: gogui.NoPadding,
		Spacing: gogui.SpacingLarge,
		Content: rows,
	})
}

func (a *App) timerCell(
	w *gogui.Window,
	i int,
	e timer.Entry,
	cellW, dial, key float32,
) gogui.View {
	id := fmt.Sprintf("timer-app-%d", i)
	content := []gogui.View{gogui.Row(gogui.ContainerCfg{
		Sizing:  gogui.FitFit,
		VAlign:  gogui.VAlignMiddle,
		Padding: gogui.NoPadding,
		Spacing: gogui.SpacingMedium,
		Content: []gogui.View{
			a.dials.Key(e, timerview.KeyCancel, id+"-cancel", key),
			a.dials.Dial(w, e, dial, id),
			a.dials.Key(e, timerview.KeyPause, id+"-pause", key),
		},
	})}
	if e.Name != "" {
		st := gogui.CurrentTheme().TextStyleTitle
		st.Align = gogui.TextAlignCenter
		content = append(content, gogui.Label(e.Name, st))
	}
	return gogui.Column(gogui.ContainerCfg{
		ID:      id + "-cell",
		Width:   cellW,
		Sizing:  gogui.FixedFit,
		HAlign:  gogui.HAlignCenter,
		Padding: gogui.NoPadding,
		Spacing: gogui.SpacingSmall,
		Content: content,
	})
}

// quickRow is the big round buttons: a timer in one tap, or a custom one.
func (a *App) quickRow(width, height float32, custom bool) gogui.View {
	side := quickSide(width, height)
	keys := make([]gogui.View, 0, len(quick)+1)
	for i, d := range quick {
		keys = append(keys, a.quickKey(fmt.Sprintf("timer-quick-%d", i), side,
			fmt.Sprint(int(d/time.Minute)), say.T("timer.minutes"), "", false,
			func() { a.start("", d) }))
	}
	toggle := a.add
	if custom {
		toggle = a.closeCustom
	}
	keys = append(
		keys,
		a.quickKey(
			"timer-quick-custom",
			side,
			"",
			say.T("timer.custom"),
			"mdi:plus",
			custom,
			toggle,
		),
	)
	return gogui.Row(gogui.ContainerCfg{
		Sizing:  gogui.FitFit,
		VAlign:  gogui.VAlignMiddle,
		Padding: gogui.NoPadding,
		Spacing: gogui.SpacingLarge,
		Content: keys,
	})
}

// quickKey is a round button: a large value or icon over a small word. on fills it,
// for the choice it stands for or the action it starts.
func (a *App) quickKey(
	id string,
	side float32,
	big, small, icon string,
	on bool,
	do func(),
) gogui.View {
	pal := a.o.UI.Palette()
	fill, ink, word := pal.Surface, pal.Accent, pal.Muted
	if on {
		fill, ink, word = pal.Accent, pal.Background, pal.Background
	}
	var top gogui.View
	if icon != "" {
		st := widgets.IconStyle(widgets.Color(ink))
		st.Family, st.Size = icons.Family, side*0.34
		top = gogui.Label(icons.Glyph(icons.Named(icon)), st)
	} else {
		top = gogui.Label(big, clockview.Lettering(glyph.TypefaceBold, side*0.34, ink))
	}
	under := clockview.Lettering(glyph.TypefaceRegular, side*0.13, word)
	return a.o.UI.Presses.Inked(gogui.Column, gogui.ContainerCfg{
		ID:      id,
		Width:   side,
		Height:  side,
		Sizing:  gogui.FixedFixed,
		Padding: gogui.NoPadding,
		HAlign:  gogui.HAlignCenter,
		VAlign:  gogui.VAlignMiddle,
		Radius:  gogui.RadiusPx(side / 2),
		Color:   widgets.Color(fill),
		Content: []gogui.View{top, gogui.Label(small, under)},
	}, widgets.Color(pal.Text), func(gogui.EventCtx) { do() })
}

// redrawAfter keeps the dials moving when the product gives no Again of its own,
// with one redraw waiting at most.
func (a *App) redrawAfter(w *gogui.Window, after time.Duration) {
	if a.ticking.Swap(true) {
		return
	}
	time.AfterFunc(after, func() {
		a.ticking.Store(false)
		w.QueueCommand(func(w *gogui.Window) { w.InvalidateLayout() })
	})
}

// touchKey is a full-size key; on marks the preset the panel is set to.

// title is the screen's name, large, at the top.
func (a *App) title(text string) gogui.View {
	st := clockview.Lettering(glyph.TypefaceBold, style.Reach()*0.95, a.o.UI.Palette().Text)
	return gogui.Label(text, st)
}
