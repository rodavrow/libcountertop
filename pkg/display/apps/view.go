package apps

import (
	"time"

	goglyph "github.com/go-gui-org/go-glyph"
	gogui "github.com/go-gui-org/go-gui/gui"

	"github.com/ygelfand/libcountertop/pkg/display/clockview"
	"github.com/ygelfand/libcountertop/pkg/display/icons"
	"github.com/ygelfand/libcountertop/pkg/display/navigation"
	"github.com/ygelfand/libcountertop/pkg/display/shell"
	"github.com/ygelfand/libcountertop/pkg/display/style"
	"github.com/ygelfand/libcountertop/pkg/display/theme"
	"github.com/ygelfand/libcountertop/pkg/display/ui"
	"github.com/ygelfand/libcountertop/pkg/display/widgets"
	"github.com/ygelfand/libcountertop/pkg/say"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

const (
	settle = 400 * time.Millisecond
	lift   = 1.1
)

func (a *Apps) Screens(look *widgets.UI) func(shell.View) *navigation.Screen {
	return func(v shell.View) *navigation.Screen {
		if own, ok := v.(*View); !ok || own.apps != a {
			return nil
		}
		return &navigation.Screen{
			View:  v,
			Build: func(w *gogui.Window) gogui.View { return a.body(w, look) },
		}
	}
}

type grid struct {
	cols            int
	side, tall, gap float32
	icon, name      float32
}

const (
	tileWideInText = 6.5
	iconInText     = 1.6
	nameLines      = 2
	lineTall       = 1.3
)

func iconScale(icons schema.AppIcons) float32 {
	switch icons {
	case schema.AppIconsSmall:
		return 0.8
	case schema.AppIconsLarge:
		return 1.3
	}
	return 1
}

func gridFor(width float32, icons schema.AppIcons) grid {
	name := gogui.CurrentTheme().Cfg.TextStyleDef.Size
	scale := iconScale(icons)
	icon := name * iconInText * scale
	box := icon * 2
	gap := style.Reach() * 0.2
	want := max(box*1.4, name*tileWideInText*scale)
	cols := max(3, int((width+gap)/(want+gap)))
	side := (width - gap*float32(cols-1)) / float32(cols)
	tall := box + name*lineTall*nameLines + gap*2
	return grid{cols: cols, side: side, tall: tall, gap: gap, icon: icon, name: name}
}

func (g grid) cell(n int) ui.Rect {
	return ui.Rect{
		X: int(float32(n%g.cols) * (g.side + g.gap)),
		Y: int(float32(n/g.cols) * (g.tall + g.gap)),
		W: int(g.side),
		H: int(g.tall),
	}
}

func (g grid) at(x, y float32, count int) int {
	across, down := g.side+g.gap, g.tall+g.gap
	col, row := int(x/across), int(y/down)
	if x < 0 || y < 0 || col >= g.cols || x-float32(col)*across > g.side ||
		y-float32(row)*down > g.tall {
		return -1
	}
	if n := row*g.cols + col; n < count {
		return n
	}
	return -1
}

func (g grid) height(count int) float32 {
	rows := (count + g.cols - 1) / g.cols
	return max(0, float32(rows)*(g.tall+g.gap)-g.gap)
}

func (g grid) blank() gogui.View {
	return gogui.Column(gogui.ContainerCfg{
		Width:   g.side,
		Height:  g.tall,
		Sizing:  gogui.FixedFixed,
		Padding: gogui.NoPadding,
	})
}

func (g grid) rows(cells []gogui.View) []gogui.View {
	var out []gogui.View
	for start := 0; start < len(cells); start += g.cols {
		out = append(out, gogui.Row(gogui.ContainerCfg{
			Sizing:  gogui.FitFit,
			Padding: gogui.NoPadding,
			Spacing: gogui.SpacingPx(g.gap),
			Content: cells[start:min(start+g.cols, len(cells))],
		}))
	}
	return out
}

func (g grid) drop(from int, dx, dy float32, count int) int {
	at := g.cell(from)
	x := float32(at.X) + g.side/2 + dx
	y := float32(at.Y) + g.tall/2 + dy
	col := min(max(int(x/(g.side+g.gap)), 0), g.cols-1)
	row := max(int(y/(g.tall+g.gap)), 0)
	return min(row*g.cols+col, count-1)
}

func (a *Apps) body(w *gogui.Window, look *widgets.UI) gogui.View {
	width := widgets.PageWidth(w)
	list := a.List()
	c := a.options.Settings.Read()

	pal := look.Palette()
	title := clockview.Lettering(goglyph.TypefaceBold, style.Reach()*0.95, pal.Text)
	heading := gogui.CurrentTheme().TextStyleTitle
	heading.Color = widgets.Color(pal.Muted)

	type shown struct {
		grp schema.AppGroup
		at  int
		in  []App
	}
	var sections []shown
	for at, grp := range groups(c) {
		var in []App
		for _, app := range list {
			if a.sectionOf(app) == Section(grp.ID) {
				in = append(in, app)
			}
		}
		if len(in) > 0 {
			sections = append(sections, shown{grp, at, in})
		}
	}
	g := gridFor(width, c.Icons)

	content := []gogui.View{gogui.Label(say.T("apps.title"), title)}
	for _, sh := range sections {
		sec := Section(sh.grp.ID)
		content = append(
			content,
			gogui.Label(label(sh.grp), heading),
			a.section(look, g, width, sec, tint(pal, sh.grp, sh.at), sh.in),
		)
	}
	note := say.T("apps.hint")
	if len(list) == 0 {
		note = say.T("apps.empty")
	}
	content = append(content, gogui.Label(note, widgets.Secondary()))

	return gogui.Column(gogui.ContainerCfg{
		Sizing:  gogui.FillFill,
		Padding: gogui.NoPadding,
		Content: []gogui.View{
			gogui.Column(gogui.ContainerCfg{
				ID:         "apps-scroll",
				Sizing:     gogui.FillFill,
				Padding:    gogui.PaddingLarge,
				Spacing:    gogui.SpacingMedium,
				HAlign:     gogui.HAlignCenter,
				Scrollable: true,
				ScrollMode: gogui.ScrollVerticalOnly,
				Clip:       true,
				Content:    content,
			}),
			widgets.LeaveCorner(look.Presses.Pressable, "apps-close", widgets.CornerFloating, 1,
				func() { a.options.Shell.Remove(a.view) }),
		},
	})
}

// section is one group of apps, in a grid its own apps can be dragged about in.
func (a *Apps) section(
	look *widgets.UI,
	g grid,
	width float32,
	sec Section,
	colour theme.Color,
	in []App,
) gogui.View {
	a.mu.Lock()
	d := a.drag
	a.mu.Unlock()
	if d.section != sec {
		d.from = -1
	}
	target := -1
	if d.from >= 0 {
		target = g.drop(d.from, d.dx, d.dy, len(in))
	}
	cells := make([]gogui.View, 0, len(in))
	for n, app := range in {
		if n == d.from {
			continue
		}
		if len(cells) == target {
			cells = append(cells, g.blank())
		}
		cells = append(cells, a.tile(look, app, colour, g, 1))
	}
	if len(cells) == target {
		cells = append(cells, g.blank())
	}
	tiles := g.rows(cells)
	if d.from >= 0 {
		wide, high := g.side*lift, g.tall*lift
		at := g.cell(d.from)
		at.X += int(d.dx - (wide-g.side)/2)
		at.Y += int(d.dy - (high-g.tall)/2)
		at.W, at.H = int(wide), int(high)
		tiles = append(tiles, widgets.Placed(at, a.tile(look, in[d.from], colour, g, lift)))
	}
	return gogui.Column(gogui.ContainerCfg{
		ID:      "apps-" + string(sec),
		Width:   width,
		Height:  g.height(len(in)),
		Sizing:  gogui.FixedFixed,
		Padding: gogui.NoPadding,
		Spacing: gogui.SpacingPx(g.gap),
		Content: tiles,
		OnGesture: func(e gogui.EventCtx) {
			if e.Event.GestureType != gogui.GestureLongPress ||
				e.Event.GesturePhase != gogui.GesturePhaseBegan || !a.lift(e, g, sec, in) {
				return
			}
			e.Consume()
			e.Window.InvalidateLayout()
		},
	})
}

// tile is a launcher icon: a rounded square in its section's colour, the dock star on
// its corner, and the app's name under it.
func (a *Apps) tile(
	look *widgets.UI,
	app App,
	colour theme.Color,
	g grid,
	scale float32,
) gogui.View {
	pal := look.Palette()
	docked := a.Docked(app.ID)
	mark := gogui.IconStarO
	if docked {
		mark = gogui.IconStar
	}
	side, tall := g.side*scale, g.tall*scale

	icon := gogui.CurrentTheme().TextStyleIconLarge
	icon.Family = icons.Family
	icon.Color = widgets.Color(colour)
	icon.Size = g.icon * scale
	box := icon.Size * 2

	name := gogui.CurrentTheme().Cfg.TextStyleDef
	name.Size = g.name * scale
	name.Align = gogui.TextAlignCenter

	starStyle := gogui.CurrentTheme().TextStyleIconLarge
	starStyle.Color = widgets.Color(pal.Muted)
	if docked {
		starStyle.Color = widgets.Color(pal.Warning)
	}
	starStyle.Size = name.Size
	star := look.Presses.Pressable(gogui.Row, gogui.ContainerCfg{
		ID:          "app-star-" + app.ID,
		Float:       true,
		FloatAnchor: gogui.FloatTopRight,
		FloatTieOff: gogui.FloatTopRight,
		Padding:     gogui.PadAll(name.Size * 0.35),
		Content:     []gogui.View{gogui.Label(mark, starStyle)},
	}, func(e gogui.EventCtx) {
		a.SetDocked(app.ID, !docked)
		e.Consume()
	})

	square := gogui.Column(gogui.ContainerCfg{
		Width:   box,
		Height:  box,
		Sizing:  gogui.FixedFixed,
		Padding: gogui.NoPadding,
		HAlign:  gogui.HAlignCenter,
		VAlign:  gogui.VAlignMiddle,
		Radius:  gogui.RadiusPx(box * 0.26),
		Color:   widgets.Color(colour.Blend(pal.Surface, 0.78)),
		Content: []gogui.View{glyph(app, icon)},
	})
	label := gogui.Text(gogui.TextCfg{Text: app.Label(), TextStyle: name, Mode: gogui.TextModeWrap})

	return look.Presses.Inked(gogui.Column, gogui.ContainerCfg{
		ID:      "app-" + app.ID,
		Width:   side,
		Height:  tall,
		Sizing:  gogui.FixedFixed,
		Padding: gogui.PadAll(g.gap * scale),
		HAlign:  gogui.HAlignCenter,
		VAlign:  gogui.VAlignTop,
		Spacing: gogui.SpacingPx(g.gap * scale * 0.5),
		Radius:  gogui.RadiusPx(side * 0.1),
		Clip:    true,
		Content: []gogui.View{square, label, star},
	}, widgets.Color(pal.Text), func(gogui.EventCtx) {
		if !a.settling() {
			app.Open()
		}
	})
}

func glyph(app App, st gogui.TextStyle) gogui.View {
	if app.SVG != "" {
		return gogui.Svg(gogui.SvgCfg{
			ID: "app-svg-" + app.ID, SvgData: app.SVG, Width: st.Size, Height: st.Size,
			Color: st.Color,
		})
	}
	return gogui.Label(icons.Glyph(icons.Named(app.Icon)), st)
}

func (a *Apps) settling() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.drag.from >= 0 || time.Since(a.drag.dropped) < settle
}

func (a *Apps) lift(e gogui.EventCtx, g grid, sec Section, in []App) bool {
	s := e.Layout.Shape
	x, y := e.Event.CentroidX, e.Event.CentroidY
	from := g.at(x-s.X, y-s.Y, len(in))
	if from < 0 {
		return false
	}
	a.mu.Lock()
	a.drag = drag{section: sec, from: from}
	a.mu.Unlock()
	a.held.Track(e.Window, func(m gogui.EventCtx) {
		a.mu.Lock()
		if a.drag.from >= 0 {
			a.drag.dx, a.drag.dy = m.Event.MouseX-x, m.Event.MouseY-y
		}
		a.mu.Unlock()
		m.Window.InvalidateLayout()
	}, func(*gogui.Window, float32) { a.end(g, in) })
	return true
}

func (a *Apps) end(g grid, in []App) {
	a.mu.Lock()
	d := a.drag
	a.drag = drag{from: -1, dropped: time.Now()}
	a.mu.Unlock()
	if d.from >= 0 {
		a.MoveIn(in, d.from, g.drop(d.from, d.dx, d.dy, len(in)))
	}
}
