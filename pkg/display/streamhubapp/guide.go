package streamhubapp

import (
	"slices"
	"time"

	gogui "github.com/go-gui-org/go-gui/gui"

	"github.com/ygelfand/libcountertop/pkg/display/icons"
	"github.com/ygelfand/libcountertop/pkg/display/style"
	"github.com/ygelfand/libcountertop/pkg/display/widgets"
	"github.com/ygelfand/libcountertop/pkg/media/streamhub"
	"github.com/ygelfand/libcountertop/pkg/say"
)

const (
	guideTab   = "guide"
	guideID    = "streamhub-guide"
	guideSpan  = 150 * time.Minute
	guideSlot  = 30 * time.Minute
	guideStep  = 2 * time.Hour
	guideAhead = 7 * 24 * time.Hour
	nameUnits  = 4.2
	nameShare  = 0.32
	blockGap   = 2
)

type window struct {
	from  time.Time
	width float32
}

func windowAt(now time.Time, width float32) window {
	from := time.Date(now.Year(), now.Month(), now.Day(), now.Hour(),
		now.Minute()/30*30, 0, 0, now.Location())
	return window{from: from, width: width}
}

func (g window) to() time.Time { return g.from.Add(guideSpan) }

func (g window) x(t time.Time) float32 {
	switch {
	case !t.After(g.from):
		return 0
	case !t.Before(g.to()):
		return g.width
	}
	return float32(t.Sub(g.from).Seconds()/guideSpan.Seconds()) * g.width
}

type block struct {
	event      streamhub.Event
	gap, width float32
	now        bool
}

func (g window) blocks(events []streamhub.Event, now time.Time) []block {
	var in []streamhub.Event
	for _, e := range events {
		if e.End.After(g.from) && e.Start.Before(g.to()) {
			in = append(in, e)
		}
	}
	slices.SortFunc(in, func(x, y streamhub.Event) int { return x.Start.Compare(y.Start) })
	var (
		out    []block
		cursor float32
	)
	for _, e := range in {
		left, right := max(g.x(e.Start), cursor), g.x(e.End)
		if right <= left {
			continue
		}
		out = append(out, block{
			event: e,
			gap:   left - cursor,
			width: right - left,
			now:   !e.Start.After(now) && e.End.After(now),
		})
		cursor = right
	}
	return out
}

func shifted(shift time.Duration, steps int) time.Duration {
	return min(max(shift+time.Duration(steps)*guideStep, 0), guideAhead)
}

func (a *App) move(steps int) {
	a.mu.Lock()
	a.shift = shifted(a.shift, steps)
	a.mu.Unlock()
}

func (a *App) guide(w *gogui.Window) gogui.View {
	b, all, wait := a.listed()
	if wait != nil {
		return wait
	}
	channels := streamhub.Tunable(all)
	a.mu.Lock()
	shift := a.shift
	a.mu.Unlock()
	reach := style.Reach()
	gap := gogui.CurrentTheme().Cfg.SpacingSmall
	pitch := reach * rowUnits
	width := a.bodyWidth(w)
	name := min(reach*nameUnits, width*nameShare)
	lead := name + gap
	now := time.Now()
	g := windowAt(now.Add(shift), width-lead)
	_, vh := w.WindowSize()
	first, last := gogui.ListVisibleRange(len(channels), pitch, float32(vh), scrolled(w, guideID),
		overscan)
	var rows []gogui.View
	if first > 0 {
		rows = append(rows, spacer(width, float32(first)*pitch))
	}
	for i := first; i <= last && i < len(channels); i++ {
		rows = append(rows, a.guideRow(w, i, b, channels[i], g, name, pitch, now))
	}
	if rest := len(channels) - 1 - last; last >= 0 && rest > 0 {
		rows = append(rows, spacer(width, float32(rest)*pitch))
	}
	return gogui.Column(gogui.ContainerCfg{
		Sizing: gogui.FillFill, Padding: gogui.NoPadding, Spacing: gogui.SpacingSmall,
		Content: []gogui.View{
			a.times(g, shift, lead, float32(vh), now),
			gogui.Column(gogui.ContainerCfg{
				ID:         guideID,
				Sizing:     gogui.FillFill,
				Padding:    gogui.NoPadding,
				Spacing:    gogui.NoSpacing,
				Scrollable: true,
				ScrollMode: gogui.ScrollVerticalOnly,
				Clip:       true,
				OnGesture:  a.o.UI.HoldStill,
				Content:    rows,
			}),
		},
	})
}

func (a *App) times(g window, shift time.Duration, lead, height float32, now time.Time) gogui.View {
	small := widgets.Secondary()
	slot := g.width * float32(guideSlot.Seconds()/guideSpan.Seconds())
	day := ""
	if shift > 0 {
		day = g.from.Format("Mon 2")
	}
	labels := []gogui.View{gogui.Row(gogui.ContainerCfg{
		Width: lead, Sizing: gogui.FixedFit, Padding: gogui.NoPadding,
		Spacing: gogui.SpacingSmall, VAlign: gogui.VAlignMiddle,
		Content: []gogui.View{
			a.chip("streamhub-earlier", "mdi:chevron-left", "", false, func() { a.move(-1) }),
			a.chip("streamhub-later", "mdi:chevron-right", "", false, func() { a.move(1) }),
			gogui.Label(day, small),
		},
	})}
	for t := g.from; t.Before(g.to()); t = t.Add(guideSlot) {
		labels = append(labels, gogui.Row(gogui.ContainerCfg{
			Width: slot, Sizing: gogui.FixedFit, Padding: gogui.NoPadding,
			Content: []gogui.View{gogui.Label(a.clock(t), small)},
		}))
	}
	head := gogui.Row(gogui.ContainerCfg{
		Sizing: gogui.FillFit, Padding: gogui.NoPadding, Spacing: gogui.NoSpacing,
		VAlign: gogui.VAlignBottom, Content: labels,
	})
	if now.Before(g.from) || !now.Before(g.to()) {
		return head
	}
	color := widgets.Color(a.o.UI.Palette().Danger)
	arrow := widgets.IconStyle(color)
	arrow.Family, arrow.Size = icons.Family, style.Reach()*0.4
	line := max(style.Reach()*0.03, 2)
	at := lead + g.x(now)
	return gogui.Column(gogui.ContainerCfg{
		Sizing: gogui.FillFit, Padding: gogui.NoPadding, Spacing: gogui.NoSpacing,
		Content: []gogui.View{
			head,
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

func (a *App) clock(t time.Time) string {
	if a.o.Clock24 != nil && a.o.Clock24() {
		return t.Format("15:04")
	}
	return t.Format("3:04")
}

func (a *App) guideRow(
	w *gogui.Window,
	i int,
	b streamhub.Bouquet,
	c streamhub.Channel,
	g window,
	name, pitch float32,
	now time.Time,
) gogui.View {
	reach := style.Reach()
	height := pitch - gogui.CurrentTheme().Cfg.SpacingSmall
	body := gogui.CurrentTheme().Cfg.TextStyleDef
	small := widgets.Secondary()
	logoH := height - 2*gogui.PadSmall
	logoW := logoH * 5 / 3
	number := reach * 0.9
	text := max(name-number-logoW-reach*0.6, 1)
	label := a.o.UI.Toolkit.Pressable(gogui.Row, gogui.ContainerCfg{
		ID: "streamhub-guide-name-" + itoa(i), Width: name, Height: height,
		Sizing: gogui.FixedFixed, Padding: gogui.PaddingSmall, Spacing: gogui.SpacingSmall,
		VAlign: gogui.VAlignMiddle, Radius: gogui.RadiusMedium,
		Color: gogui.CurrentTheme().Cfg.ColorPanel,
		Content: []gogui.View{
			gogui.Row(gogui.ContainerCfg{
				Width: number, Sizing: gogui.FixedFit, Padding: gogui.NoPadding,
				Content: []gogui.View{gogui.Label(itoa(c.Number), small)},
			}),
			a.picon(c.Ref, logoW, logoH),
			gogui.Label(widgets.Ellipsize(w, c.Name, body, text), body),
		},
	}, func(e gogui.EventCtx) {
		a.watch(b.Ref, c)
		e.Consume()
	})
	events, loaded := a.o.StreamHub.Schedule(c.Ref)
	return gogui.Row(gogui.ContainerCfg{
		Sizing:  gogui.FillFixed,
		Height:  pitch,
		Padding: gogui.NoPadding,
		Spacing: gogui.SpacingSmall,
		Content: []gogui.View{label, a.timeline(w, i, b, c, g, events, loaded, height, now)},
	})
}

func (a *App) timeline(
	w *gogui.Window,
	i int,
	b streamhub.Bouquet,
	c streamhub.Channel,
	g window,
	events []streamhub.Event,
	loaded bool,
	height float32,
	now time.Time,
) gogui.View {
	blocks := g.blocks(events, now)
	small := widgets.Secondary()
	body := gogui.CurrentTheme().Cfg.TextStyleDef
	if len(blocks) == 0 {
		text := say.T("streamhub.nothing")
		if !loaded {
			text = say.T("home.loading")
		}
		return gogui.Row(gogui.ContainerCfg{
			Width: g.width, Height: height, Sizing: gogui.FixedFixed,
			Padding: gogui.PaddingSmall, VAlign: gogui.VAlignMiddle,
			Content: []gogui.View{gogui.Label(text, small)},
		})
	}
	var cells []gogui.View
	for n, bl := range blocks {
		if bl.gap > 0 {
			cells = append(cells, spacer(bl.gap, height))
		}
		inner := max(bl.width-blockGap, 1)
		room := inner - style.Reach()*0.3
		title := small
		if bl.now {
			title = body
		}
		var text []gogui.View
		if room > style.Reach()*0.5 {
			text = append(text,
				gogui.Label(widgets.Ellipsize(w, bl.event.Title, title, room), title),
				gogui.Label(a.clock(bl.event.Start), small))
		}
		cells = append(cells, a.o.UI.Toolkit.Pressable(gogui.Column, gogui.ContainerCfg{
			ID:    "streamhub-air-" + itoa(i) + "-" + itoa(n),
			Width: inner, Height: height, Sizing: gogui.FixedFixed,
			Padding: gogui.PaddingSmall, VAlign: gogui.VAlignMiddle, Clip: true,
			Radius: gogui.RadiusMedium, Color: gogui.CurrentTheme().Cfg.ColorPanel,
			Content: text,
		}, func(e gogui.EventCtx) {
			a.mu.Lock()
			a.shown = &programme{bouquet: b.Ref, channel: c, event: bl.event}
			a.mu.Unlock()
			a.redraw()
			e.Consume()
		}), spacer(bl.width-inner, height))
	}
	return gogui.Row(gogui.ContainerCfg{
		Width: g.width, Height: height, Sizing: gogui.FixedFixed, Padding: gogui.NoPadding,
		Spacing: gogui.NoSpacing, Clip: true, Content: cells,
	})
}
