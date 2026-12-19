package iptvapp

import (
	"strconv"
	"strings"
	"time"

	gogui "github.com/go-gui-org/go-gui/gui"

	"github.com/ygelfand/libcountertop/pkg/display/style"
	"github.com/ygelfand/libcountertop/pkg/display/widgets"
	"github.com/ygelfand/libcountertop/pkg/media/xtream"
	"github.com/ygelfand/libcountertop/pkg/say"
)

func (a *App) moviePage(w *gogui.Window) gogui.View {
	m := a.currentMovie()
	d, loaded, _ := a.o.IPTV.MovieDetails(m)
	if !loaded {
		d = xtream.MovieDetails{Movie: m}
	}
	body := gogui.CurrentTheme().Cfg.TextStyleDef
	quiet := widgets.Secondary()
	views := []gogui.View{}
	if facts := joined(year(d.Released), length(d.Length), d.Genre); facts != "" {
		views = append(views, gogui.Label(facts, quiet))
	}
	if d.Plot != "" {
		views = append(views, wrap(d.Plot, body))
	}
	if d.Director != "" {
		views = append(
			views,
			wrap(say.F("iptv.director", map[string]any{"Name": d.Director}), quiet),
		)
	}
	if d.Cast != "" {
		views = append(views, wrap(say.F("iptv.cast", map[string]any{"Names": d.Cast}), quiet))
	}
	views = append(views, a.chip("iptv-play-movie", "mdi:play", say.T("iptv.play"), true, func() {
		a.start(xtream.MovieKey(m), func() error { return a.o.IPTV.PlayMovie(d.Movie, d.Length) })
	}))
	return a.spinning(w, a.scroll("iptv-movie-"+strconv.FormatInt(m.ID, 10), []gogui.View{
		a.top(w, d.Poster, "mdi:movie-open", views),
	}))
}

func (a *App) showPage(w *gogui.Window) gogui.View {
	s := a.currentShow()
	d, loaded, err := a.o.IPTV.ShowDetails(s)
	if !loaded {
		d = xtream.ShowDetails{Show: s}
	}
	body := gogui.CurrentTheme().Cfg.TextStyleDef
	quiet := widgets.Secondary()
	about := []gogui.View{}
	if facts := joined(year(d.Released), d.Genre); facts != "" {
		about = append(about, gogui.Label(facts, quiet))
	}
	if d.Plot != "" {
		about = append(about, wrap(d.Plot, body))
	}
	if d.Cast != "" {
		about = append(about, wrap(say.F("iptv.cast", map[string]any{"Names": d.Cast}), quiet))
	}
	views := []gogui.View{a.top(w, d.Cover, "mdi:filmstrip-box-multiple", about)}
	switch {
	case !loaded:
		views = append(views, widgets.Spinner(int(widgets.PageWidth(w)), int(style.Reach()*2)))
	case err != nil:
		views = append(views, note(say.T("iptv.unreachable")))
	case len(d.Seasons) == 0:
		views = append(views, note(say.T("iptv.none")))
	default:
		season := a.chosenSeason(d.Seasons)
		if len(d.Seasons) > 1 {
			views = append(views, a.seasons(d.Seasons, season.Number))
		}
		for _, e := range season.Episodes {
			views = append(views, a.episode(w, d.Show, e))
		}
	}
	return a.spinning(w, a.scroll("iptv-show-"+strconv.FormatInt(s.ID, 10), views))
}

func (a *App) chosenSeason(seasons []xtream.Season) xtream.Season {
	a.mu.Lock()
	want := a.season
	a.mu.Unlock()
	for _, s := range seasons {
		if s.Number == want {
			return s
		}
	}
	return seasons[0]
}

func (a *App) seasons(seasons []xtream.Season, chosen int) gogui.View {
	chips := make([]gogui.View, 0, len(seasons))
	for _, s := range seasons {
		n := s.Number
		chips = append(chips, a.chip("iptv-season-"+strconv.Itoa(n), "",
			say.F("iptv.season", map[string]any{"N": n}), n == chosen, func() {
				a.mu.Lock()
				a.season = n
				a.mu.Unlock()
				a.redraw()
			}))
	}
	return gogui.Wrap(gogui.ContainerCfg{
		Sizing: gogui.FillFit, Padding: gogui.NoPadding, Spacing: gogui.SpacingMedium,
		Content: chips,
	})
}

func (a *App) episode(w *gogui.Window, s xtream.Show, e xtream.Episode) gogui.View {
	reach := style.Reach()
	picture := reach * 3.2
	body := gogui.CurrentTheme().Cfg.TextStyleDef
	quiet := widgets.Secondary()
	room := widgets.PageWidth(w) - picture - reach*1.2
	title := e.Title
	if title == "" {
		title = say.F("iptv.episode", map[string]any{"N": e.Number})
	} else if e.Number > 0 {
		title = strconv.Itoa(e.Number) + ". " + title
	}
	lines := []gogui.View{gogui.Label(widgets.Ellipsize(w, title, body, room), body)}
	facts := length(e.Length)
	if a.isStarting(xtream.EpisodeKey(e)) {
		facts = say.T("iptv.starting")
	}
	if facts != "" {
		lines = append(lines, gogui.Label(facts, quiet))
	}
	if e.Plot != "" {
		lines = append(lines, gogui.Label(widgets.Ellipsize(w, e.Plot, quiet, room), quiet))
	}
	return a.o.UI.Toolkit.Pressable(gogui.Row, gogui.ContainerCfg{
		ID: "iptv-episode-" + e.ID, Sizing: gogui.FillFit, Padding: gogui.PaddingSmall,
		Spacing: gogui.SpacingMedium, VAlign: gogui.VAlignMiddle, Radius: gogui.RadiusMedium,
		Content: []gogui.View{
			a.poster(firstOf(e.Picture, s.Cover), "mdi:play", picture, picture*wide),
			gogui.Column(gogui.ContainerCfg{
				Sizing: gogui.FillFit, Padding: gogui.NoPadding, Spacing: gogui.SpacingSmall,
				Content: lines,
			}),
		},
	}, func(ev gogui.EventCtx) {
		a.start(xtream.EpisodeKey(e), func() error { return a.o.IPTV.PlayEpisode(s, e) })
		ev.Consume()
	})
}

func (a *App) top(w *gogui.Window, picture, glyph string, about []gogui.View) gogui.View {
	width := widgets.PageWidth(w)
	vw, vh := w.WindowSize()
	side := width * 0.28
	if vw < vh {
		side = width * 0.45
	}
	info := gogui.Column(gogui.ContainerCfg{
		Sizing: gogui.FillFit, Padding: gogui.NoPadding, Spacing: gogui.SpacingMedium,
		Content: about,
	})
	shape := gogui.Row
	if vw < vh {
		shape = gogui.Column
	}
	return shape(gogui.ContainerCfg{
		Sizing: gogui.FillFit, Padding: gogui.NoPadding, Spacing: gogui.SpacingLarge,
		Content: []gogui.View{a.poster(picture, glyph, side, side*tall), info},
	})
}

func year(released string) string {
	if len(released) >= 4 {
		if _, err := strconv.Atoi(released[:4]); err == nil {
			return released[:4]
		}
	}
	return ""
}

func length(d time.Duration) string {
	m := int(d.Round(time.Minute) / time.Minute)
	switch {
	case m <= 0:
		return ""
	case m < 60:
		return say.F("iptv.minutes", map[string]any{"N": m})
	case m%60 == 0:
		return say.F("iptv.hours", map[string]any{"N": m / 60})
	}
	return say.F("iptv.hours_minutes", map[string]any{"H": m / 60, "M": m % 60})
}

func joined(parts ...string) string {
	var out []string
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, " · ")
}

func firstOf(options ...string) string {
	for _, o := range options {
		if o != "" {
			return o
		}
	}
	return ""
}
