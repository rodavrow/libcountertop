package iptvapp

import (
	"strconv"
	"strings"
	"time"

	gogui "github.com/go-gui-org/go-gui/gui"

	"github.com/ygelfand/libcountertop/pkg/display/guide"
	"github.com/ygelfand/libcountertop/pkg/display/icons"
	"github.com/ygelfand/libcountertop/pkg/display/style"
	"github.com/ygelfand/libcountertop/pkg/display/widgets"
	"github.com/ygelfand/libcountertop/pkg/media/xtream"
	"github.com/ygelfand/libcountertop/pkg/say"
)

func (a *App) guide(w *gogui.Window) gogui.View {
	category, filter := a.choice(a.live)
	cats, _, _ := a.o.IPTV.Categories()
	head := a.header(a.live, cats, say.T("iptv.all"), say.T("iptv.find"))
	chans, loaded, err := a.o.IPTV.Channels(category)
	shared := sharedPrefix(chans)
	chans = matching(chans, filter, func(c xtream.Channel) string { return c.Name })
	var body gogui.View
	switch {
	case !loaded:
		body = note(say.T("home.loading"))
	case err != nil && len(chans) == 0:
		body = note(say.T("iptv.unreachable"))
	case len(chans) == 0 && filter != "":
		body = note(say.T("iptv.nothing"))
	case len(chans) == 0:
		body = note(say.T("iptv.empty"))
	default:
		grid := guide.Grid{ID: "iptv-guide", UI: a.o.UI, Clock: a.clock}
		now := time.Now()
		body = grid.View(w, len(chans), widgets.PageWidth(w), func(i int, l guide.Lanes) guide.Row {
			return a.row(w, chans[i], shared, l, now)
		})
	}
	return a.spinning(w, head, body)
}

func matching[T any](all []T, filter string, name func(T) string) []T {
	want := strings.ToLower(strings.TrimSpace(filter))
	if want == "" {
		return all
	}
	var out []T
	for _, c := range all {
		if strings.Contains(strings.ToLower(name(c)), want) {
			out = append(out, c)
		}
	}
	return out
}

func (a *App) clock(t time.Time) string {
	if a.o.Clock24 != nil && a.o.Clock24() {
		return t.Format("15:04")
	}
	return t.Format("3:04")
}

func sharedPrefix(chans []xtream.Channel) string {
	if len(chans) < 2 {
		return ""
	}
	first := chans[0].Name
	for i := len(first) - 1; i >= 0; i-- {
		if first[i] != '|' && first[i] != ':' {
			continue
		}
		prefix := first[:i+1]
		if all(chans, func(c xtream.Channel) bool {
			return strings.HasPrefix(c.Name, prefix) &&
				strings.TrimSpace(c.Name[len(prefix):]) != ""
		}) {
			return prefix
		}
	}
	return ""
}

func all(chans []xtream.Channel, ok func(xtream.Channel) bool) bool {
	for _, c := range chans {
		if !ok(c) {
			return false
		}
	}
	return true
}

func shown(name, shared string) string {
	return strings.TrimSpace(strings.TrimPrefix(name, shared))
}

func (a *App) row(
	w *gogui.Window,
	c xtream.Channel,
	shared string,
	l guide.Lanes,
	now time.Time,
) guide.Row {
	key := strconv.FormatInt(c.ID, 10)
	name := shown(c.Name, shared)
	body := gogui.CurrentTheme().Cfg.TextStyleDef
	quiet := widgets.Secondary()
	side := style.Reach() * 0.6
	room := l.Name - side - style.Reach()*0.4
	var lines []gogui.View
	if state := a.state(c); state != "" {
		lines = []gogui.View{
			gogui.Label(widgets.Ellipsize(w, name, body, room), body),
			gogui.Label(widgets.Ellipsize(w, state, quiet, room), quiet),
		}
	} else {
		lines = []gogui.View{gogui.Text(gogui.TextCfg{
			Text: name, TextStyle: body, Mode: gogui.TextModeWrap,
		})}
	}
	tap := func(e gogui.EventCtx) {
		a.start(xtream.ChannelKey(c), func() error { return a.o.IPTV.Play(c) })
		e.Consume()
	}
	lane := a.o.UI.Toolkit.Pressable(gogui.Row, gogui.ContainerCfg{
		ID: "iptv-name-" + key, Width: l.Name, Height: l.Height, Sizing: gogui.FixedFixed,
		Padding: gogui.PaddingSmall, Spacing: gogui.SpacingSmall, VAlign: gogui.VAlignMiddle,
		Radius: gogui.RadiusMedium, Color: gogui.CurrentTheme().Cfg.ColorPanel, Clip: true,
		Content: []gogui.View{
			a.logo(c, side),
			gogui.Column(gogui.ContainerCfg{
				Width: room, Sizing: gogui.FixedFit, Padding: gogui.NoPadding,
				Spacing: gogui.NoSpacing, Content: lines,
			}),
		},
	}, tap)
	r := guide.Row{Key: key, Lead: []gogui.View{lane}, Play: tap}
	if c.Guide == "" {
		r.Empty = say.T("iptv.noguide")
		return r
	}
	got, loaded, _ := a.o.IPTV.Guide(c.ID, now)
	for _, p := range got {
		r.Programmes = append(
			r.Programmes,
			guide.Programme{Title: p.Title, Start: p.Start, End: p.End},
		)
	}
	if loaded {
		r.Empty = say.T("iptv.noguide")
	}
	return r
}

func (a *App) state(c xtream.Channel) string {
	if a.isStarting(xtream.ChannelKey(c)) {
		return say.T("iptv.starting")
	}
	return ""
}

func (a *App) logo(c xtream.Channel, side float32) gogui.View {
	var layers []gogui.View
	if c.Logo != "" {
		if src := a.pictures.Src(c.Logo, int(side)); src != "" {
			layers = append(
				layers,
				gogui.Image(gogui.ImageCfg{Src: src, Width: side, Height: side}),
			)
		}
	}
	if len(layers) == 0 {
		st := gogui.CurrentTheme().TextStyleIconMedium
		st.Family, st.Size = icons.Family, side*0.6
		st.Color = widgets.Secondary().Color
		layers = append(layers, gogui.Column(gogui.ContainerCfg{
			Sizing:  gogui.FillFill,
			Padding: gogui.NoPadding,
			HAlign:  gogui.HAlignCenter,
			VAlign:  gogui.VAlignMiddle,
			Content: []gogui.View{
				gogui.Label(icons.Glyph(icons.Named("mdi:television-classic")), st),
			},
		}))
	}
	return gogui.Stack(gogui.ContainerCfg{
		Width: side, Height: side, Sizing: gogui.FixedFixed, Padding: gogui.NoPadding,
		Clip: true, Content: layers,
	})
}
