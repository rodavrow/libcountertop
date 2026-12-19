package iptvapp

import (
	"strconv"

	gogui "github.com/go-gui-org/go-gui/gui"

	"github.com/ygelfand/libcountertop/pkg/display/icons"
	"github.com/ygelfand/libcountertop/pkg/display/style"
	"github.com/ygelfand/libcountertop/pkg/display/widgets"
	"github.com/ygelfand/libcountertop/pkg/media/xtream"
	"github.com/ygelfand/libcountertop/pkg/say"
)

const (
	cardUnits = 3.2
	tall      = 1.5
	wide      = 0.5625
)

type card struct {
	key, name, picture, glyph string
	open                      func()
}

func (a *App) movieShelf(w *gogui.Window) gogui.View {
	category, filter := a.choice(a.movies)
	cats, _, _ := a.o.IPTV.MovieCategories()
	head := a.header(a.movies, cats, say.T("iptv.allmovies"), say.T("iptv.findmovies"))
	list, loaded, err := a.o.IPTV.Movies(category)
	list = matching(list, filter, func(m xtream.Movie) string { return m.Name })
	cards := make([]card, len(list))
	for i, m := range list {
		cards[i] = card{
			key: strconv.FormatInt(
				m.ID,
				10,
			),
			name:    m.Name,
			picture: m.Poster,
			glyph:   "mdi:movie-open",
			open:    func() { a.openMovie(m) },
		}
	}
	return a.shelf(w, "iptv-movies", head, cards, loaded, err, filter)
}

func (a *App) showShelf(w *gogui.Window) gogui.View {
	category, filter := a.choice(a.series)
	cats, _, _ := a.o.IPTV.ShowCategories()
	head := a.header(a.series, cats, say.T("iptv.allshows"), say.T("iptv.findshows"))
	list, loaded, err := a.o.IPTV.Shows(category)
	list = matching(list, filter, func(s xtream.Show) string { return s.Name })
	cards := make([]card, len(list))
	for i, s := range list {
		cards[i] = card{
			key: strconv.FormatInt(s.ID, 10), name: s.Name, picture: s.Cover,
			glyph: "mdi:filmstrip-box-multiple", open: func() { a.openShow(s) },
		}
	}
	return a.shelf(w, "iptv-shows", head, cards, loaded, err, filter)
}

func (a *App) openMovie(m xtream.Movie) {
	a.mu.Lock()
	a.movie = m
	a.mu.Unlock()
	a.o.Shell.Push(a.film)
}

func (a *App) openShow(s xtream.Show) {
	a.mu.Lock()
	a.show, a.season = s, -1
	a.mu.Unlock()
	a.o.Shell.Push(a.program)
}

func (a *App) currentMovie() xtream.Movie {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.movie
}

func (a *App) currentShow() xtream.Show {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.show
}

func (a *App) shelf(
	w *gogui.Window,
	id string,
	head gogui.View,
	cards []card,
	loaded bool,
	err error,
	filter string,
) gogui.View {
	var body gogui.View
	switch {
	case !loaded:
		body = widgets.Spinner(int(widgets.PageWidth(w)), int(style.Reach()*cardUnits*tall))
	case err != nil && len(cards) == 0:
		body = note(say.T("iptv.unreachable"))
	case len(cards) == 0 && filter != "":
		body = note(say.T("iptv.nothing"))
	case len(cards) == 0:
		body = note(say.T("iptv.none"))
	default:
		body = a.grid(w, id, cards)
	}
	return a.spinning(w, head, body)
}

func columns(width float32) (int, float32) {
	per := max(2, int(width/(style.Reach()*cardUnits)))
	gap := gogui.CurrentTheme().Cfg.SpacingMedium
	return per, (width - style.Reach()*0.4 - gap*float32(per-1)) / float32(per)
}

func (a *App) grid(w *gogui.Window, id string, cards []card) gogui.View {
	per, side := columns(widgets.PageWidth(w))
	gap := gogui.CurrentTheme().Cfg.SpacingLarge
	n := len(cards)
	return gogui.VirtualList(gogui.VirtualListCfg{
		ID:            id,
		ItemCount:     (n + per - 1) / per,
		Sizing:        gogui.FillFill,
		FocusDisabled: true,
		Padding:       gogui.NewPadding(0, style.Reach()*0.4, 0, 0),
		Color:         gogui.CurrentTheme().Cfg.ColorBackground,
		ItemView: func(row int, _ float32) gogui.View {
			line := make([]gogui.View, 0, per)
			for i := row * per; i < min((row+1)*per, n); i++ {
				line = append(line, a.cover(w, id, cards[i], side))
			}
			return gogui.Row(gogui.ContainerCfg{
				Sizing: gogui.FillFit, Padding: gogui.NewPadding(0, 0, gap, 0),
				Spacing: gogui.SpacingMedium, Content: line,
			})
		},
	})
}

func (a *App) cover(w *gogui.Window, id string, c card, side float32) gogui.View {
	body := gogui.CurrentTheme().Cfg.TextStyleDef
	return a.o.UI.Toolkit.Pressable(gogui.Column, gogui.ContainerCfg{
		ID: id + "-" + c.key, Width: side, Sizing: gogui.FixedFit, Padding: gogui.NoPadding,
		Spacing: gogui.SpacingSmall, Radius: gogui.RadiusMedium,
		Content: []gogui.View{
			a.poster(c.picture, c.glyph, side, side*tall),
			gogui.Label(widgets.Ellipsize(w, c.name, body, side), body),
		},
	}, func(e gogui.EventCtx) {
		c.open()
		e.Consume()
	})
}

func (a *App) poster(url, glyph string, w, h float32) gogui.View {
	var layers []gogui.View
	if url != "" {
		if src := a.pictures.Src(url, int(w)); src != "" {
			layers = append(layers, gogui.Image(gogui.ImageCfg{Src: src, Width: w, Height: h}))
		}
	}
	if len(layers) == 0 {
		st := gogui.CurrentTheme().TextStyleIconMedium
		st.Family, st.Size = icons.Family, min(w, h)*0.35
		st.Color = widgets.Secondary().Color
		layers = append(layers, gogui.Column(gogui.ContainerCfg{
			Sizing: gogui.FillFill, Padding: gogui.NoPadding,
			HAlign: gogui.HAlignCenter, VAlign: gogui.VAlignMiddle,
			Content: []gogui.View{gogui.Label(icons.Glyph(icons.Named(glyph)), st)},
		}))
	}
	return gogui.Stack(gogui.ContainerCfg{
		Width: w, Height: h, Sizing: gogui.FixedFixed, Padding: gogui.NoPadding,
		Radius: gogui.RadiusPx(min(w, h) * 0.05), Clip: true,
		Color:   gogui.CurrentTheme().Cfg.ColorPanel,
		Content: layers,
	})
}
