// Package guide draws a TV guide: one row per channel against a timeline of what airs.
package guide

import (
	"fmt"
	"slices"
	"time"

	gogui "github.com/go-gui-org/go-gui/gui"

	"github.com/ygelfand/libcountertop/pkg/display/icons"
	"github.com/ygelfand/libcountertop/pkg/display/style"
	"github.com/ygelfand/libcountertop/pkg/display/widgets"
)

const (
	span      = 150 * time.Minute
	slot      = 30 * time.Minute
	rowUnits  = 1.3
	nameUnits = 3.4
	nameShare = 0.3
	overscan  = 8
	blockGap  = 2
)

type Programme struct {
	Title, Subtitle string
	Start, End      time.Time
}

func (p Programme) Progress(now time.Time) (float64, bool) {
	if !p.End.After(p.Start) || now.Before(p.Start) || !now.Before(p.End) {
		return 0, false
	}
	return now.Sub(p.Start).Seconds() / p.End.Sub(p.Start).Seconds(), true
}

func On(programmes []Programme, now time.Time) (Programme, bool) {
	for _, p := range programmes {
		if _, ok := p.Progress(now); ok {
			return p, true
		}
	}
	return Programme{}, false
}

type Lanes struct {
	Name, Frame, Gap, Height float32
}

func (l Lanes) Lead() float32 {
	if l.Frame == 0 {
		return l.Name + l.Gap
	}
	return l.Name + l.Gap + l.Frame + l.Gap
}

type Row struct {
	Key        string
	Lead       []gogui.View
	Programmes []Programme
	Empty      string
	Play       func(gogui.EventCtx)
}

type Grid struct {
	ID    string
	UI    *widgets.UI
	Clock func(time.Time) string
	Frame bool
}

func (g Grid) View(
	w *gogui.Window,
	count int,
	width float32,
	row func(i int, l Lanes) Row,
) gogui.View {
	reach := style.Reach()
	gap := gogui.CurrentTheme().Cfg.SpacingSmall
	pitch := reach * rowUnits
	l := Lanes{Name: min(reach*nameUnits, width*nameShare), Gap: gap, Height: pitch - gap}
	frame := (l.Height - 2*gogui.PadSmall) * 16 / 9
	if g.Frame {
		l.Frame = frame
	} else {
		l.Name += frame + gap
	}
	now := time.Now()
	win := windowAt(now, width-l.Lead())
	_, vh := w.WindowSize()
	first, last := gogui.ListVisibleRange(count, pitch, float32(vh), g.scrolled(w), overscan)
	var rows []gogui.View
	if first > 0 {
		rows = append(rows, spacer(width, float32(first)*pitch))
	}
	for i := first; i <= last && i < count; i++ {
		r := row(i, l)
		rows = append(rows, gogui.Row(gogui.ContainerCfg{
			Sizing:  gogui.FillFixed,
			Height:  pitch,
			Padding: gogui.NoPadding,
			Spacing: gogui.SpacingSmall,
			Content: append(r.Lead, g.timeline(w, r, win, l.Height, now)),
		}))
	}
	if rest := count - 1 - last; last >= 0 && rest > 0 {
		rows = append(rows, spacer(width, float32(rest)*pitch))
	}
	return gogui.Column(gogui.ContainerCfg{
		Sizing: gogui.FillFill, Padding: gogui.NoPadding, Spacing: gogui.SpacingSmall,
		Content: []gogui.View{
			g.times(win, l.Lead(), float32(vh), now),
			gogui.Column(gogui.ContainerCfg{
				ID:         g.ID,
				Sizing:     gogui.FillFill,
				Padding:    gogui.NoPadding,
				Spacing:    gogui.NoSpacing,
				Scrollable: true,
				ScrollMode: gogui.ScrollVerticalOnly,
				Clip:       true,
				Content:    rows,
			}),
		},
	})
}

type window struct {
	from  time.Time
	width float32
}

func windowAt(now time.Time, width float32) window {
	from := time.Date(now.Year(), now.Month(), now.Day(), now.Hour(),
		now.Minute()/30*30, 0, 0, now.Location())
	return window{from: from, width: width}
}

func (g window) to() time.Time { return g.from.Add(span) }

func (g window) x(t time.Time) float32 {
	switch {
	case !t.After(g.from):
		return 0
	case !t.Before(g.to()):
		return g.width
	}
	return float32(t.Sub(g.from).Seconds()/span.Seconds()) * g.width
}

type block struct {
	programme  Programme
	gap, width float32
	now        bool
}

func (g window) blocks(programmes []Programme, now time.Time) []block {
	var shown []Programme
	for _, p := range programmes {
		if p.End.After(p.Start) && p.End.After(g.from) && p.Start.Before(g.to()) {
			shown = append(shown, p)
		}
	}
	slices.SortFunc(shown, func(x, y Programme) int { return x.Start.Compare(y.Start) })
	var (
		out    []block
		cursor float32
	)
	for _, p := range shown {
		left, right := max(g.x(p.Start), cursor), g.x(p.End)
		if right <= left {
			continue
		}
		out = append(out, block{
			programme: p,
			gap:       left - cursor,
			width:     right - left,
			now:       !p.Start.After(now) && p.End.After(now),
		})
		cursor = right
	}
	return out
}

func (g Grid) scrolled(w *gogui.Window) float32 {
	for _, id := range w.ResolveID(g.ID) {
		return w.ScrollVerticalOffset(id)
	}
	return 0
}

func spacer(width, height float32) gogui.View {
	return gogui.Row(gogui.ContainerCfg{
		Width: width, Height: height, Sizing: gogui.FixedFixed, Padding: gogui.NoPadding,
	})
}

func (g Grid) times(win window, lead, height float32, now time.Time) gogui.View {
	small := widgets.Secondary()
	step := win.width * float32(slot.Seconds()/span.Seconds())
	labels := []gogui.View{spacer(lead, 1)}
	for t := win.from; t.Before(win.to()); t = t.Add(slot) {
		labels = append(labels, gogui.Row(gogui.ContainerCfg{
			Width: step, Sizing: gogui.FixedFit, Padding: gogui.NoPadding,
			Content: []gogui.View{gogui.Label(g.Clock(t), small)},
		}))
	}
	color := widgets.Color(g.UI.Palette().Danger)
	arrow := widgets.IconStyle(color)
	arrow.Family, arrow.Size = icons.Family, style.Reach()*0.4
	line := max(style.Reach()*0.03, 2)
	at := lead + win.x(now)
	return gogui.Column(gogui.ContainerCfg{
		Sizing: gogui.FillFit, Padding: gogui.NoPadding, Spacing: gogui.NoSpacing,
		Content: []gogui.View{
			gogui.Row(gogui.ContainerCfg{
				Sizing: gogui.FillFit, Padding: gogui.NoPadding, Spacing: gogui.NoSpacing,
				Content: labels,
			}),
			gogui.Row(gogui.ContainerCfg{
				Height: arrow.Size * 0.5, Sizing: gogui.FillFixed,
				Padding: gogui.NoPadding, Spacing: gogui.NoSpacing,
				Content: []gogui.View{
					gogui.Row(gogui.ContainerCfg{
						Float:        true,
						FloatOffsetX: at - arrow.Size/2,
						FloatOffsetY: -arrow.Size * 0.3,
						Padding:      gogui.NoPadding,
						Content: []gogui.View{
							gogui.Label(icons.Glyph(icons.Named("mdi:menu-down")), arrow),
						},
					}),
					gogui.Row(gogui.ContainerCfg{
						Float:        true,
						FloatOffsetX: at - line/2,
						FloatOffsetY: arrow.Size * 0.3,
						Width:        line,
						Height:       height,
						Sizing:       gogui.FixedFixed,
						Padding:      gogui.NoPadding,
						Color:        color,
					}),
				},
			}),
		},
	})
}

func (g Grid) timeline(
	w *gogui.Window,
	r Row,
	win window,
	height float32,
	now time.Time,
) gogui.View {
	blocks := win.blocks(r.Programmes, now)
	small := widgets.Secondary()
	body := gogui.CurrentTheme().Cfg.TextStyleDef
	if len(blocks) == 0 {
		return gogui.Row(gogui.ContainerCfg{
			Width: win.width, Height: height, Sizing: gogui.FixedFixed,
			Padding: gogui.PaddingSmall, VAlign: gogui.VAlignMiddle,
			Content: []gogui.View{gogui.Label(r.Empty, small)},
		})
	}
	var cells []gogui.View
	for i, b := range blocks {
		if b.gap > 0 {
			cells = append(cells, spacer(b.gap, height))
		}
		inner := max(b.width-blockGap, 1)
		room := inner - style.Reach()*0.3
		title := body
		if !b.now {
			title = small
		}
		var text []gogui.View
		if room > style.Reach()*0.5 {
			text = append(
				text,
				gogui.Label(widgets.Ellipsize(w, b.programme.Title, title, room), title),
			)
			if b.programme.Subtitle != "" {
				text = append(text,
					gogui.Label(widgets.Ellipsize(w, b.programme.Subtitle, small, room), small))
			}
		}
		cfg := gogui.ContainerCfg{
			ID:    fmt.Sprintf("%s-air-%s-%d", g.ID, r.Key, i),
			Width: inner, Height: height, Sizing: gogui.FixedFixed,
			Padding: gogui.PaddingSmall, VAlign: gogui.VAlignMiddle, Clip: true,
			Radius: gogui.RadiusMedium, Color: gogui.CurrentTheme().Cfg.ColorPanel,
			Content: text,
		}
		cell := gogui.Column(cfg)
		if b.now && r.Play != nil {
			cell = g.UI.Toolkit.Pressable(gogui.Column, cfg, r.Play)
		}
		cells = append(cells, cell, spacer(b.width-inner, height))
	}
	return gogui.Row(gogui.ContainerCfg{
		Width: win.width, Height: height, Sizing: gogui.FixedFixed, Padding: gogui.NoPadding,
		Spacing: gogui.NoSpacing, Clip: true, Content: cells,
	})
}

func Bar(width, filled float32) gogui.View {
	t := gogui.CurrentTheme().Cfg
	height := style.Reach() * 0.05
	return gogui.Row(gogui.ContainerCfg{
		Width: width, Height: height, Sizing: gogui.FixedFixed, Padding: gogui.NoPadding,
		Radius: gogui.RadiusPx(height / 2), Color: t.ColorBackground, Clip: true,
		Content: []gogui.View{gogui.Row(gogui.ContainerCfg{
			Width: filled, Height: height, Sizing: gogui.FixedFixed,
			Padding: gogui.NoPadding, Color: t.ColorAccent,
		})},
	})
}
