package streamhubapp

import (
	"time"

	gogui "github.com/go-gui-org/go-gui/gui"

	"github.com/ygelfand/libcountertop/pkg/display/style"
	"github.com/ygelfand/libcountertop/pkg/display/widgets"
	"github.com/ygelfand/libcountertop/pkg/media/streamhub"
	"github.com/ygelfand/libcountertop/pkg/say"
)

const (
	listID   = "streamhub-channels"
	rowUnits = 1.3
	overscan = 8
)

var tabs = []string{channelsTab, guideTab}

func (a *App) tabBody(w *gogui.Window, tab string) gogui.View {
	a.mu.Lock()
	shown := a.shown
	a.mu.Unlock()
	switch {
	case shown != nil:
		return a.sheet(*shown)
	case tab == guideTab:
		return a.guide(w)
	}
	return a.channels(w)
}

func (a *App) listed() (streamhub.Bouquet, []streamhub.Channel, gogui.View) {
	s := a.o.StreamHub
	b, ok := s.Bouquet()
	if !ok {
		return b, nil, note(say.T("streamhub.empty"))
	}
	all, loaded, err := s.Channels(b.Ref)
	switch {
	case !loaded:
		return b, nil, note(say.T("home.loading"))
	case err != nil && len(all) == 0:
		return b, nil, note(say.T("streamhub.status.unreachable"))
	case len(streamhub.Tunable(all)) == 0:
		return b, nil, note(say.T("streamhub.empty"))
	}
	return b, all, nil
}

func (a *App) bodyWidth(w *gogui.Window) float32 {
	vw, _ := w.WindowSize()
	return float32(vw) - 2*style.Reach()*pageSide
}

func (a *App) channels(w *gogui.Window) gogui.View {
	b, all, wait := a.listed()
	if wait != nil {
		return wait
	}
	on := a.o.StreamHub.Now(b.Ref)
	watching, _ := a.o.StreamHub.Watching()
	starting, _ := a.o.StreamHub.Player().Starting()
	now := time.Now()
	pitch := style.Reach() * rowUnits
	width := a.bodyWidth(w)
	_, vh := w.WindowSize()
	first, last := gogui.ListVisibleRange(
		len(all),
		pitch,
		float32(vh),
		scrolled(w, listID),
		overscan,
	)
	var rows []gogui.View
	if first > 0 {
		rows = append(rows, spacer(width, float32(first)*pitch))
	}
	for i := first; i <= last && i < len(all); i++ {
		c := all[i]
		if c.Heading {
			rows = append(rows, heading(c.Name, width, pitch))
			continue
		}
		rows = append(rows, a.channelRow(
			w,
			"streamhub-ch-"+itoa(i),
			c,
			on.For(c.Ref),
			now,
			watching.Channel.Ref == c.Ref,
			starting.Channel.Ref == c.Ref,
			width,
			pitch,
			func() { a.watch(b.Ref, c) },
		))
	}
	if rest := len(all) - 1 - last; last >= 0 && rest > 0 {
		rows = append(rows, spacer(width, float32(rest)*pitch))
	}
	list := gogui.Column(gogui.ContainerCfg{
		ID: listID, Sizing: gogui.FillFill, Padding: gogui.NoPadding, Spacing: gogui.NoSpacing,
		Scrollable: true, ScrollMode: gogui.ScrollVerticalOnly, Clip: true,
		OnGesture: a.o.UI.HoldStill, Content: rows,
	})
	broke, why, failed := a.o.StreamHub.Player().Failed()
	if !failed {
		return list
	}
	warn := gogui.CurrentTheme().Cfg.TextStyleDef
	warn.Color = widgets.Color(a.o.UI.Palette().Danger)
	return gogui.Column(gogui.ContainerCfg{
		Sizing: gogui.FillFill, Padding: gogui.NoPadding, Spacing: gogui.SpacingSmall,
		Content: []gogui.View{gogui.Label(trouble(broke, why), warn), list},
	})
}

func heading(name string, width, pitch float32) gogui.View {
	return gogui.Row(gogui.ContainerCfg{
		Width: width, Height: pitch, Sizing: gogui.FixedFixed, Padding: gogui.PaddingSmall,
		VAlign:  gogui.VAlignBottom,
		Content: []gogui.View{gogui.Label(name, widgets.Secondary())},
	})
}

func (a *App) channelRow(
	w *gogui.Window,
	id string,
	c streamhub.Channel,
	on streamhub.Event,
	now time.Time,
	chosen, starting bool,
	width, pitch float32,
	tap func(),
) gogui.View {
	reach := style.Reach()
	gap := gogui.CurrentTheme().Cfg.SpacingSmall
	height := pitch - gap
	body := gogui.CurrentTheme().Cfg.TextStyleDef
	small := widgets.Secondary()
	number := reach * 1.1
	logoH := height - 2*gogui.PadSmall
	logoW := logoH * 5 / 3
	name := min(reach*4.5, width*0.35)
	rest := max(width-number-logoW-name-4*reach*0.25-2*gogui.PadSmall, 1)
	programme := []gogui.View{}
	if starting {
		programme = append(programme, gogui.Label(say.T("streamhub.starting"), small))
	} else if on.Title != "" {
		programme = append(programme,
			gogui.Label(widgets.Ellipsize(w, on.Title, small, rest), small),
			bar(rest, rest*float32(on.Progress(now))))
	}
	fill := gogui.Color{}
	if chosen {
		fill = gogui.CurrentTheme().Cfg.ColorPanel
	}
	cell := func(width float32, v ...gogui.View) gogui.View {
		return gogui.Column(gogui.ContainerCfg{
			Width: width, Sizing: gogui.FixedFit, Padding: gogui.NoPadding,
			Spacing: gogui.SpacingSmall, Content: v,
		})
	}
	return gogui.Row(gogui.ContainerCfg{
		Width: width, Height: pitch, Sizing: gogui.FixedFixed, Padding: gogui.NoPadding,
		Content: []gogui.View{a.o.UI.Toolkit.Pressable(gogui.Row, gogui.ContainerCfg{
			ID: id, Width: width, Height: height, Sizing: gogui.FixedFixed,
			Padding: gogui.PaddingSmall, Spacing: gogui.SpacingMedium, VAlign: gogui.VAlignMiddle,
			Radius: gogui.RadiusMedium, Color: fill,
			Content: []gogui.View{
				cell(number, gogui.Label(itoa(c.Number), small)),
				a.picon(c.Ref, logoW, logoH),
				cell(name, gogui.Label(widgets.Ellipsize(w, c.Name, body, name), body)),
				cell(rest, programme...),
			},
		}, func(e gogui.EventCtx) {
			tap()
			e.Consume()
		})},
	})
}
