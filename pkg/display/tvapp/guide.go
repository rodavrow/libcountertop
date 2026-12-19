package tvapp

import (
	"context"
	"slices"
	"time"

	gogui "github.com/go-gui-org/go-gui/gui"

	"github.com/ygelfand/libcountertop/pkg/display/guide"
	"github.com/ygelfand/libcountertop/pkg/display/icons"
	"github.com/ygelfand/libcountertop/pkg/display/style"
	"github.com/ygelfand/libcountertop/pkg/display/widgets"
	"github.com/ygelfand/libcountertop/pkg/homeassistant/yttv"
	"github.com/ygelfand/libcountertop/pkg/say"
)

func (a *App) guide(
	w *gogui.Window,
	tv yttv.TV,
	channels []yttv.Channel,
	width float32,
) gogui.View {
	grid := guide.Grid{
		ID: "tv-guide", UI: a.o.UI, Clock: a.clock, Frame: true,
	}
	now := time.Now()
	return grid.View(w, len(channels), width, func(i int, l guide.Lanes) guide.Row {
		return a.row(w, tv, channels[i], l, now)
	})
}

func (a *App) clock(t time.Time) string {
	if a.o.Clock24 != nil && a.o.Clock24() {
		return t.Format("15:04")
	}
	return t.Format("3:04")
}

func programmes(c yttv.Channel) []guide.Programme {
	var out []guide.Programme
	for _, a := range c.Airings() {
		if start, end, ok := a.Span(); ok {
			out = append(out, guide.Programme{
				Title: a.Title, Subtitle: a.Subtitle, Start: start, End: end,
			})
		}
	}
	return out
}

func (a *App) row(
	w *gogui.Window,
	tv yttv.TV,
	c yttv.Channel,
	l guide.Lanes,
	now time.Time,
) guide.Row {
	name, height := l.Name, l.Height
	body := gogui.CurrentTheme().Cfg.TextStyleDef
	fill := gogui.CurrentTheme().Cfg.ColorPanel
	if _, on := c.At(now); !on {
		body, fill = widgets.Secondary(), gogui.Color{}
	}
	logo := style.Reach() * 0.6
	text := name - logo - style.Reach()*0.4
	shown := []gogui.View{a.picture(a.logo, c.Icon, logo, logo, "mdi:television-classic")}
	if slices.Contains(a.o.Guide.Favorites(), c.Key()) {
		star := widgets.IconStyle(gogui.CurrentTheme().Cfg.ColorAccent)
		star.Family, star.Size = icons.Family, style.Reach()*0.32
		shown = append(shown, gogui.Label(icons.Glyph(icons.Named("mdi:star")), star))
		text -= star.Size + gogui.PadSmall
	}
	shown = append(shown, gogui.Label(widgets.Ellipsize(w, c.Name, body, text), body))
	label := gogui.ContainerCfg{
		ID: "tv-name-" + c.Key(), Width: name, Height: height, Sizing: gogui.FixedFixed,
		Padding: gogui.PaddingSmall, Spacing: gogui.SpacingSmall, VAlign: gogui.VAlignMiddle,
		Radius: gogui.RadiusMedium, Color: fill,
		Content: shown,
	}
	open := a.opener(c.Key())
	preview := gogui.Row(gogui.ContainerCfg{
		Width: l.Frame, Height: height, Sizing: gogui.FixedFixed, Padding: gogui.NoPadding,
	})
	if src := c.LiveFrame(now); src != "" {
		frameH := height - 2*gogui.PadSmall
		shown := []gogui.View{a.picture(a.thumb, src, l.Frame, frameH, "mdi:television")}
		if on, ok := c.At(now); ok {
			if done, ok := on.Progress(now); ok {
				shown = append(shown, guide.Bar(l.Frame, l.Frame*float32(done)))
			}
		}
		preview = a.o.UI.Toolkit.Pressable(gogui.Column, gogui.ContainerCfg{
			ID: "tv-frame-" + c.Key(), Width: l.Frame, Height: height, Sizing: gogui.FixedFixed,
			Padding: gogui.NoPadding, Spacing: gogui.NoSpacing, VAlign: gogui.VAlignMiddle,
			Content: shown,
		}, open)
	}
	return guide.Row{
		Key:        c.Key(),
		Lead:       []gogui.View{a.o.UI.Toolkit.Pressable(gogui.Row, label, open), preview},
		Programmes: programmes(c),
		Empty:      say.T("tv.empty"),
		Play:       a.caster(tv, c),
	}
}

func (a *App) caster(tv yttv.TV, channel yttv.Channel) func(gogui.EventCtx) {
	entity := tv.Entity
	return func(e gogui.EventCtx) {
		a.act(func(ctx context.Context) error { return a.o.Guide.Cast(ctx, entity, channel) })
		e.Consume()
	}
}

func (a *App) opener(channel string) func(gogui.EventCtx) {
	return func(e gogui.EventCtx) {
		a.mu.Lock()
		a.opened = channel
		a.mu.Unlock()
		a.o.Shell.Push(a.card)
		e.Consume()
	}
}

func (a *App) progress(on yttv.Airing, width float32, now time.Time) gogui.View {
	done, ok := on.Progress(now)
	if !ok {
		return gogui.Row(gogui.ContainerCfg{
			Width: 1, Height: 1, Sizing: gogui.FixedFixed, Padding: gogui.NoPadding,
		})
	}
	width = max(width-style.Reach()*0.3, 1)
	return guide.Bar(width, width*float32(done))
}
