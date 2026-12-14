package alarms

import (
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	goglyph "github.com/go-gui-org/go-glyph"
	gogui "github.com/go-gui-org/go-gui/gui"

	"github.com/ygelfand/libcountertop/pkg/assistant/alarm"
	"github.com/ygelfand/libcountertop/pkg/display/clockview"
	"github.com/ygelfand/libcountertop/pkg/display/icons"
	"github.com/ygelfand/libcountertop/pkg/display/navigation"
	"github.com/ygelfand/libcountertop/pkg/display/shell"
	"github.com/ygelfand/libcountertop/pkg/display/style"
	"github.com/ygelfand/libcountertop/pkg/display/turndial"
	"github.com/ygelfand/libcountertop/pkg/display/widgets"
	"github.com/ygelfand/libcountertop/pkg/say"
)

// Home is the graphical alarms screen: a card per alarm and a dial to add one.
type Home struct{}

func (*Home) Covers() bool { return true }

func (*Home) Timeout() time.Duration { return shell.AppTimeout }

// adding is a new alarm being set on the home screen.
type adding struct {
	mu   sync.Mutex
	open bool
	days alarm.Weekdays
	// turn is the time of day in minutes; it goes round midnight.
	turn *turndial.Dial
}

func newAdding() *adding {
	return &adding{turn: &turndial.Dial{Least: 0, Most: 24*60 - 1, PerTurn: 60, Wrap: true}}
}

// Screen draws the graphical home, for products that give the app their UI.
func (a *Alarms) Screen(v shell.View) *navigation.Screen {
	if a.o.UI == nil || v != a.home {
		return nil
	}
	return &navigation.Screen{View: v, Build: a.homeView, Fixed: true}
}

// draft is the alarm the add panel would save.
func (a *Alarms) draft() alarm.Alarm {
	al := alarm.Default()
	minutes := a.adding.turn.Get()
	al.Hour, al.Minute = minutes/60, minutes%60
	a.adding.mu.Lock()
	al.Days = slices.Clone(a.adding.days)
	a.adding.mu.Unlock()
	al.On = true
	return al
}

func (a *Alarms) openAdd() {
	start := alarm.Default()
	a.adding.turn.Set(start.Hour*60 + start.Minute)
	a.adding.mu.Lock()
	a.adding.open, a.adding.days = true, slices.Clone(start.Days)
	a.adding.mu.Unlock()
	a.o.Shell.Redraw()
}

func (a *Alarms) closeAdd() {
	a.adding.mu.Lock()
	a.adding.open = false
	a.adding.mu.Unlock()
	a.o.Shell.Redraw()
}

func (a *Alarms) toggleDay(day time.Weekday) {
	a.adding.mu.Lock()
	if slices.Contains(a.adding.days, day) {
		a.adding.days = slices.DeleteFunc(
			slices.Clone(a.adding.days),
			func(d time.Weekday) bool { return d == day },
		)
	} else {
		a.adding.days = append(slices.Clone(a.adding.days), day)
	}
	slices.Sort(a.adding.days)
	a.adding.mu.Unlock()
	a.o.Shell.Redraw()
}

func (a *Alarms) saveAdd() {
	if _, err := a.o.Alarms.Set(a.draft()); err != nil {
		slog.Error("saving an alarm failed", "err", err)
		return
	}
	a.closeAdd()
}

// cardsPerRow is how many alarm cards sit side by side.
func cardsPerRow(n int, portrait bool) int {
	most := 3
	if portrait {
		most = 2
	}
	return max(min(n, most), 1)
}

func (a *Alarms) homeView(w *gogui.Window) gogui.View {
	vw, vh := w.WindowSize()
	width, height := float32(vw), float32(vh)
	list := a.o.Alarms.List()

	a.adding.mu.Lock()
	open := a.adding.open
	a.adding.mu.Unlock()

	content := []gogui.View{a.title(say.T("alarm.app"))}
	if len(list) > 0 {
		content = append(content, a.cards(list, width, height))
	}
	if open {
		content = append(content, a.addPanel(w, width, height))
	} else {
		content = append(content, a.addKey(width, height))
	}
	valign := gogui.VAlignMiddle
	if len(list) > 0 {
		valign = gogui.VAlignTop
	}
	content = append(content, widgets.LeaveCorner(
		a.o.UI.Presses.Pressable, "alarm-close", widgets.CornerFloating, 1,
		func() { a.o.Shell.Remove(a.home) },
	))
	return gogui.Column(gogui.ContainerCfg{
		ID:      "alarm-home",
		Sizing:  gogui.FillFill,
		HAlign:  gogui.HAlignCenter,
		VAlign:  valign,
		Padding: gogui.PaddingLarge,
		Spacing: gogui.SpacingLarge,
		Content: content,
	})
}

func (a *Alarms) cards(list []alarm.Alarm, width, height float32) gogui.View {
	cols := cardsPerRow(len(list), width < height)
	cardW := (width-style.Reach())/float32(cols) - style.Reach()*0.3
	var rows []gogui.View
	for start := 0; start < len(list); start += cols {
		var cells []gogui.View
		for i := start; i < min(start+cols, len(list)); i++ {
			cells = append(cells, a.card(i, list[i], cardW))
		}
		rows = append(rows, gogui.Row(gogui.ContainerCfg{
			Sizing:  gogui.FitFit,
			Padding: gogui.NoPadding,
			Spacing: gogui.SpacingMedium,
			Content: cells,
		}))
	}
	return gogui.Column(gogui.ContainerCfg{
		Sizing:  gogui.FitFit,
		HAlign:  gogui.HAlignCenter,
		Padding: gogui.NoPadding,
		Spacing: gogui.SpacingMedium,
		Content: rows,
	})
}

// card is one alarm: its time large, its name and days, and a switch.
func (a *Alarms) card(i int, al alarm.Alarm, width float32) gogui.View {
	pal := a.o.UI.Palette()
	id := fmt.Sprintf("alarm-card-%d", i)
	ink := pal.Text
	if !al.On {
		ink = pal.Muted
	}
	big := clockview.Lettering(goglyph.TypefaceBold, style.Reach()*1.1, ink)
	words := gogui.CurrentTheme().Cfg.TextStyleDef
	words.Color = widgets.Color(pal.Muted)

	lines := []gogui.View{gogui.Label(al.Clock(), big)}
	if al.Name != "" {
		st := gogui.CurrentTheme().TextStyleTitle
		st.Color = widgets.Color(ink)
		lines = append(lines, gogui.Label(al.Name, st))
	}
	lines = append(lines, a.dayDots(id, al.Days, nil))
	if until, ok := a.o.Alarms.Snoozed(al.ID); ok {
		snoozed := words
		snoozed.Color = widgets.Color(pal.Warning)
		lines = append(
			lines,
			gogui.Label(
				say.F("alarm.snoozed", map[string]any{"T": until.Format("15:04")}),
				snoozed,
			),
		)
	}

	toggle := a.o.UI.Toolkit.Pressable(gogui.Row, gogui.ContainerCfg{
		ID:      id + "-on",
		Sizing:  gogui.FitFit,
		Padding: gogui.NoPadding,
		Content: []gogui.View{a.o.UI.Kit().Toggle(id+"-switch", al.On)},
	}, func(e gogui.EventCtx) {
		if err := a.o.Alarms.Enable(al.ID, !al.On); err != nil {
			slog.Error("switching an alarm failed", "err", err)
		}
		a.o.Shell.Redraw()
		e.Consume()
	})

	body := gogui.Row(gogui.ContainerCfg{
		Sizing:  gogui.FillFit,
		VAlign:  gogui.VAlignMiddle,
		Padding: gogui.NoPadding,
		Content: []gogui.View{
			gogui.Column(gogui.ContainerCfg{
				Sizing:  gogui.FillFit,
				Padding: gogui.NoPadding,
				Spacing: gogui.SpacingSmall,
				Content: lines,
			}),
			toggle,
		},
	})
	cfg := a.o.UI.Toolkit.Panel(gogui.ContainerCfg{
		ID:      id,
		Width:   width,
		Sizing:  gogui.FixedFit,
		Padding: gogui.PaddingLarge,
		Content: []gogui.View{body},
	})
	return a.o.UI.Toolkit.Pressable(gogui.Column, cfg, func(e gogui.EventCtx) {
		a.o.Shell.Push(a.Edit(al))
		e.Consume()
	})
}

// dayDots shows the week, the alarm's days lit; with tap, each day toggles.
func (a *Alarms) dayDots(id string, on alarm.Weekdays, tap func(time.Weekday)) gogui.View {
	pal := a.o.UI.Palette()
	side := style.Reach() * 0.62
	if tap != nil {
		side = touchTall()
	}
	dots := make([]gogui.View, 0, len(week))
	for _, day := range week {
		lit := slices.Contains(on, day)
		st := clockview.Lettering(goglyph.TypefaceBold, side*0.38, pal.Muted)
		fill := pal.Surface
		if lit {
			st = clockview.Lettering(goglyph.TypefaceBold, side*0.38, pal.Background)
			fill = pal.Accent
		}
		name := say.T("common.day." + strings.ToLower(day.String()[:3]))
		cfg := gogui.ContainerCfg{
			ID:      fmt.Sprintf("%s-day-%d", id, day),
			Width:   side,
			Height:  side,
			Sizing:  gogui.FixedFixed,
			Padding: gogui.NoPadding,
			HAlign:  gogui.HAlignCenter,
			VAlign:  gogui.VAlignMiddle,
			Radius:  gogui.RadiusPx(side / 2),
			Color:   widgets.Color(fill),
			Content: []gogui.View{gogui.Label(firstLetters(name), st)},
		}
		if tap == nil {
			dots = append(dots, gogui.Column(cfg))
			continue
		}
		dots = append(dots, a.o.UI.Presses.Inked(gogui.Column, cfg, widgets.Color(pal.Text),
			func(gogui.EventCtx) { tap(day) }))
	}
	return gogui.Row(gogui.ContainerCfg{
		Sizing:  gogui.FitFit,
		Padding: gogui.NoPadding,
		Spacing: gogui.SpacingSmall,
		Content: dots,
	})
}

// firstLetters keeps a day's name short enough for its dot.
func firstLetters(name string) string {
	r := []rune(name)
	return string(r[:min(len(r), 2)])
}

// addKey is the big round button that opens the add panel.
func (a *Alarms) addKey(width, height float32) gogui.View {
	return a.roundKey(
		"alarm-add",
		min(width/6, height*0.16),
		"",
		say.T("alarm.add"),
		"mdi:plus",
		false,
		a.openAdd,
	)
}

// roundKey is a round button like the timers' big ones: a large value or icon over a
// small word. on fills it, for the action it stands for.
func (a *Alarms) roundKey(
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
		top = gogui.Label(big, clockview.Lettering(goglyph.TypefaceBold, side*0.34, ink))
	}
	under := clockview.Lettering(goglyph.TypefaceRegular, side*0.13, word)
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

// addPanel sets a new alarm's time on the dial and its days, on the home screen.
func (a *Alarms) addPanel(w *gogui.Window, width, height float32) gogui.View {
	d := a.draft()
	side := min(width*0.42, height*0.34)
	key := min(width/6, height*0.16) * 0.7
	dial := a.adding.turn.View(turndial.Look{
		ID:      "alarm-add-dial",
		Side:    side,
		Palette: a.o.UI.Palette(),
		Label:   d.Clock(),
		Under:   days(d.Days),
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
	hour := func(by int) func() { return func() { a.adding.turn.Add(by); a.o.Shell.Redraw() } }
	return gogui.Column(gogui.ContainerCfg{
		ID:      "alarm-add-panel",
		Sizing:  gogui.FitFit,
		HAlign:  gogui.HAlignCenter,
		Padding: gogui.NoPadding,
		Spacing: gogui.SpacingMedium,
		Content: []gogui.View{
			dial,
			row(
				a.roundKey("alarm-hour-down", key, "−1", "h", "", false, hour(-60)),
				a.roundKey("alarm-hour-up", key, "+1", "h", "", false, hour(60)),
			),
			a.dayDots("alarm-add", d.Days, a.toggleDay),
			row(
				a.roundKey(
					"alarm-add-cancel",
					key,
					"",
					say.T("common.actions.cancel"),
					"mdi:close",
					false,
					a.closeAdd,
				),
				a.roundKey(
					"alarm-add-more",
					key,
					"",
					say.T("alarm.more"),
					"mdi:tune-variant",
					false,
					func() {
						draft := a.draft()
						a.closeAdd()
						a.o.Shell.Push(a.Edit(draft))
					},
				),
				a.roundKey(
					"alarm-add-save",
					key,
					"",
					say.T("common.actions.save"),
					"mdi:check",
					true,
					a.saveAdd,
				),
			),
		},
	})
}

// touchTall is how tall the panel's keys are: comfortably bigger than a fingertip.
func touchTall() float32 { return style.Reach() * 1.25 }

// touchKey is a full-size key for the add panel.

// title is the screen's name, large, at the top.
func (a *Alarms) title(text string) gogui.View {
	st := clockview.Lettering(goglyph.TypefaceBold, style.Reach()*0.95, a.o.UI.Palette().Text)
	return gogui.Label(text, st)
}
