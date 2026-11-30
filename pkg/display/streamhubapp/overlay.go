package streamhubapp

import (
	"errors"
	"net/url"
	"time"

	gogui "github.com/go-gui-org/go-gui/gui"

	"github.com/ygelfand/libcountertop/pkg/display/icons"
	"github.com/ygelfand/libcountertop/pkg/display/style"
	"github.com/ygelfand/libcountertop/pkg/display/widgets"
	"github.com/ygelfand/libcountertop/pkg/media/streamhub"
	"github.com/ygelfand/libcountertop/pkg/say"
)

const (
	bannerFor  = 5 * time.Second
	panelShare = 0.38
	panelTall  = 0.7
)

var (
	glass = gogui.RGBA(0x10, 0x12, 0x16, 0xd8)
	white = gogui.RGB(0xf2, 0xf2, 0xf4)
	faint = gogui.RGB(0xb4, 0xb6, 0xbe)
)

type bannerText struct {
	channel, now, next string
	progress           float64
}

func describe(
	watching streamhub.Playing,
	events []streamhub.Event,
	fallback streamhub.Event,
	at time.Time,
	clock func(time.Time) string,
) bannerText {
	c := watching.Channel
	out := bannerText{channel: itoa(c.Number) + "  " + c.Name}
	on, next := streamhub.Around(events, at)
	if on.Title == "" && !fallback.Start.After(at) && fallback.End.After(at) {
		on = fallback
	}
	if on.Title != "" {
		out.now, out.progress = clock(on.Start)+"  "+on.Title, on.Progress(at)
	}
	if next.Title != "" {
		out.next = clock(next.Start) + "  " + next.Title
	}
	return out
}

func failureKey(err error) string {
	switch {
	case errors.Is(err, streamhub.ErrBusy):
		return "streamhub.busy"
	case errors.Is(err, streamhub.ErrReceiver):
		return "streamhub.receiver"
	case errors.Is(err, streamhub.ErrLogin):
		return "streamhub.status.refused"
	}
	if _, network := errors.AsType[*url.Error](err); network {
		return "streamhub.status.unreachable"
	}
	return "streamhub.broken"
}

func trouble(broke streamhub.Playing, err error) string {
	return broke.Channel.Name + " · " + say.T(failureKey(err))
}

func (a *App) lingering(now time.Time) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return !a.zapped.IsZero() && now.Sub(a.zapped) < bannerFor
}

func (a *App) linger() {
	a.mu.Lock()
	a.zapped = time.Now()
	if a.fade != nil {
		a.fade.Stop()
	}
	a.fade = time.AfterFunc(bannerFor+100*time.Millisecond, a.redraw)
	a.mu.Unlock()
	a.redraw()
}

func (a *App) zap(by int) {
	if _, ok := a.o.StreamHub.Step(by); ok {
		a.linger()
	}
}

func (a *App) VideoLayer(w *gogui.Window, vw, vh int, shown bool) gogui.View {
	s := a.o.StreamHub
	watching, ok := s.Watching()
	_, starting := s.Player().Starting()
	broke, why, failed := s.Player().Failed()
	if !ok && !failed {
		return nil
	}
	if !ok {
		watching = broke
	}
	a.mu.Lock()
	listing := a.listing
	a.mu.Unlock()
	if !shown && !listing && !starting && !failed && !a.lingering(time.Now()) {
		return nil
	}
	text := a.bannerText(watching)
	switch {
	case failed:
		text.now, text.next, text.progress = say.T(failureKey(why)), "", 0
	case starting:
		text.now, text.next, text.progress = say.T("streamhub.starting"), "", 0
	}
	layers := []gogui.View{a.banner(w, vw, watching, text, listing)}
	if listing {
		layers = append(layers, a.panel(w, vw, vh, watching))
	}
	return gogui.Column(gogui.ContainerCfg{
		Float: true, FloatAnchor: gogui.FloatTopLeft, FloatTieOff: gogui.FloatTopLeft,
		Width: float32(vw), Height: float32(vh), Sizing: gogui.FixedFixed,
		Padding: gogui.NoPadding, Content: []gogui.View{gogui.Stack(gogui.ContainerCfg{
			Sizing: gogui.FillFill, Padding: gogui.NoPadding, Content: layers,
		})},
	})
}

func (a *App) bannerText(watching streamhub.Playing) bannerText {
	s := a.o.StreamHub
	events, _ := s.Schedule(watching.Channel.Ref)
	fallback := s.Now(watching.Bouquet).For(watching.Channel.Ref)
	return describe(watching, events, fallback, time.Now(), a.clock)
}

// The shared video page keeps its own controls along the bottom and its back key in the top
// left corner, so the banner sits along the top, clear of both.
func (a *App) banner(
	w *gogui.Window,
	vw int,
	watching streamhub.Playing,
	text bannerText,
	listing bool,
) gogui.View {
	reach := style.Reach()
	left := cornerBand()
	width := float32(vw) - left - reach*0.4
	big := gogui.CurrentTheme().Cfg.TextStyleDef
	big.Size *= 1.15
	big.Color = white
	body := gogui.CurrentTheme().Cfg.TextStyleDef
	body.Color = white
	small := widgets.Secondary()
	small.Color = faint
	logoH := reach * 0.9
	logoW := logoH * 5 / 3
	keys := reach*0.9*3 + 2*gogui.CurrentTheme().Cfg.SpacingSmall
	room := max(width-logoW-keys-4*gogui.PadMedium, 1)
	lines := []gogui.View{gogui.Label(widgets.Ellipsize(w, text.channel, big, room), big)}
	if text.now != "" {
		lines = append(lines, gogui.Label(widgets.Ellipsize(w, text.now, body, room), body))
	}
	if text.progress > 0 {
		lines = append(lines, bar(room, room*float32(text.progress)))
	}
	if text.next != "" {
		next := say.T("streamhub.next") + "  " + text.next
		lines = append(lines, gogui.Label(widgets.Ellipsize(w, next, small, room), small))
	}
	return gogui.Row(gogui.ContainerCfg{
		Float: true, FloatAnchor: gogui.FloatTopLeft, FloatTieOff: gogui.FloatTopLeft,
		FloatOffsetX: left, FloatOffsetY: reach * 0.3,
		Width: width, Sizing: gogui.FixedFit, Padding: gogui.PaddingMedium,
		Spacing: gogui.SpacingMedium, VAlign: gogui.VAlignMiddle,
		Radius: gogui.RadiusLarge, Color: glass,
		Content: []gogui.View{
			a.picon(watching.Channel.Ref, logoW, logoH),
			gogui.Column(gogui.ContainerCfg{
				Width: room, Sizing: gogui.FixedFit, Padding: gogui.NoPadding,
				Spacing: gogui.SpacingSmall, Content: lines,
			}),
			gogui.Row(gogui.ContainerCfg{
				Sizing: gogui.FitFit, Padding: gogui.NoPadding, Spacing: gogui.SpacingSmall,
				Content: []gogui.View{
					a.key("streamhub-down", "mdi:chevron-down", false, func() { a.zap(-1) }),
					a.key("streamhub-up", "mdi:chevron-up", false, func() { a.zap(1) }),
					a.key("streamhub-list", "mdi:format-list-bulleted", listing, func() {
						a.mu.Lock()
						a.listing = !a.listing
						a.mu.Unlock()
						a.linger()
					}),
				},
			}),
		},
	})
}

func (a *App) key(id, icon string, on bool, do func()) gogui.View {
	side := style.Reach() * 0.9
	glyph := widgets.IconStyle(white)
	glyph.Family, glyph.Size = icons.Family, side*0.6
	fill := gogui.RGBA(0xff, 0xff, 0xff, 0x24)
	if on {
		fill = gogui.CurrentTheme().Cfg.ColorAccent
	}
	return a.o.UI.Toolkit.Pressable(gogui.Column, gogui.ContainerCfg{
		ID: id, Width: side, Height: side, Sizing: gogui.FixedFixed, Padding: gogui.NoPadding,
		HAlign: gogui.HAlignCenter, VAlign: gogui.VAlignMiddle,
		Radius: gogui.RadiusPx(side / 2), Color: fill,
		Content: []gogui.View{gogui.Label(icons.Glyph(icons.Named(icon)), glyph)},
	}, func(e gogui.EventCtx) {
		do()
		e.Consume()
	})
}

func (a *App) panel(w *gogui.Window, vw, vh int, watching streamhub.Playing) gogui.View {
	s := a.o.StreamHub
	reach := style.Reach()
	width := float32(vw) * panelShare
	inner := width - 2*gogui.PadMedium
	all, _, _ := s.Channels(watching.Bouquet)
	on := s.Now(watching.Bouquet)
	body := gogui.CurrentTheme().Cfg.TextStyleDef
	body.Color = white
	small := widgets.Secondary()
	small.Color = faint
	number := reach * 1.1
	room := max(inner-number-2*gogui.PadSmall-gogui.CurrentTheme().Cfg.SpacingSmall, 1)
	var rows []gogui.View
	for i, c := range all {
		if c.Heading {
			rows = append(rows, gogui.Label(c.Name, small))
			continue
		}
		fill := gogui.Color{}
		if c.Ref == watching.Channel.Ref {
			fill = gogui.RGBA(0xff, 0xff, 0xff, 0x24)
		}
		text := []gogui.View{gogui.Label(widgets.Ellipsize(w, c.Name, body, room), body)}
		if title := on.For(c.Ref).Title; title != "" {
			text = append(text, gogui.Label(widgets.Ellipsize(w, title, small, room), small))
		}
		rows = append(rows, a.o.UI.Toolkit.Pressable(gogui.Row, gogui.ContainerCfg{
			ID: "streamhub-panel-" + itoa(i), Width: inner, Sizing: gogui.FixedFit,
			Padding: gogui.PaddingSmall, Spacing: gogui.SpacingSmall, VAlign: gogui.VAlignMiddle,
			Radius: gogui.RadiusMedium, Color: fill,
			Content: []gogui.View{
				gogui.Row(gogui.ContainerCfg{
					Width: number, Sizing: gogui.FixedFit, Padding: gogui.NoPadding,
					Content: []gogui.View{gogui.Label(itoa(c.Number), small)},
				}),
				gogui.Column(gogui.ContainerCfg{
					Width: room, Sizing: gogui.FixedFit, Padding: gogui.NoPadding,
					Spacing: gogui.NoSpacing, Content: text,
				}),
			},
		}, func(e gogui.EventCtx) {
			a.mu.Lock()
			a.listing = false
			a.mu.Unlock()
			a.watch(watching.Bouquet, c)
			e.Consume()
		}))
	}
	return gogui.Column(gogui.ContainerCfg{
		ID:    "streamhub-panel",
		Float: true, FloatAnchor: gogui.FloatTopRight, FloatTieOff: gogui.FloatTopRight,
		FloatOffsetX: -reach * 0.4, FloatOffsetY: reach * 2.4,
		Width: width, Height: float32(vh) * panelTall, Sizing: gogui.FixedFixed,
		Padding: gogui.PaddingMedium, Spacing: gogui.SpacingSmall, Radius: gogui.RadiusLarge,
		Color: glass, Scrollable: true, ScrollMode: gogui.ScrollVerticalOnly, Clip: true,
		OnGesture: a.o.UI.HoldStill, Content: rows,
	})
}
