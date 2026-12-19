package xtream

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

type Movie struct {
	ID        int64
	Name      string
	Poster    string
	Rating    float64
	Category  string
	Container string
}

type MovieDetails struct {
	Movie
	Plot     string
	Cast     string
	Director string
	Genre    string
	Released string
	Length   time.Duration
	Backdrop string
}

type Show struct {
	ID       int64
	Name     string
	Cover    string
	Plot     string
	Genre    string
	Released string
	Rating   float64
	Category string
}

type Season struct {
	Number   int
	Episodes []Episode
}

type Episode struct {
	ID        string
	Season    int
	Number    int
	Title     string
	Plot      string
	Picture   string
	Length    time.Duration
	Container string
}

type ShowDetails struct {
	Show
	Cast     string
	Backdrop string
	Seasons  []Season
}

type decimal float64

func (d *decimal) UnmarshalJSON(b []byte) error {
	s := strings.TrimSpace(string(bytes.Trim(b, `"`)))
	if s == "" || s == "null" {
		*d = 0
		return nil
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		*d = 0
		return nil
	}
	*d = decimal(v)
	return nil
}

type text string

func (t *text) UnmarshalJSON(b []byte) error {
	var s string
	if json.Unmarshal(b, &s) == nil {
		*t = text(strings.TrimSpace(s))
		return nil
	}
	var list []string
	if json.Unmarshal(b, &list) == nil {
		for _, l := range list {
			if l = strings.TrimSpace(l); l != "" {
				*t = text(l)
				return nil
			}
		}
	}
	*t = ""
	return nil
}

type movie struct {
	ID        number          `json:"stream_id"`
	Name      string          `json:"name"`
	Poster    string          `json:"stream_icon"`
	Rating    decimal         `json:"rating"`
	Category  json.RawMessage `json:"category_id"`
	Container string          `json:"container_extension"`
}

type movieInfo struct {
	Info  json.RawMessage `json:"info"`
	Movie struct {
		ID        number `json:"stream_id"`
		Name      string `json:"name"`
		Container string `json:"container_extension"`
	} `json:"movie_data"`
}

type details struct {
	Poster   text    `json:"movie_image"`
	Cover    text    `json:"cover_big"`
	Plot     text    `json:"plot"`
	Story    text    `json:"description"`
	Cast     text    `json:"cast"`
	Actors   text    `json:"actors"`
	Director text    `json:"director"`
	Genre    text    `json:"genre"`
	Released text    `json:"releasedate"`
	Seconds  number  `json:"duration_secs"`
	Duration text    `json:"duration"`
	Rating   decimal `json:"rating"`
	Backdrop text    `json:"backdrop_path"`
	Name     text    `json:"name"`
}

type show struct {
	ID       number          `json:"series_id"`
	Name     string          `json:"name"`
	Cover    string          `json:"cover"`
	Plot     text            `json:"plot"`
	Genre    text            `json:"genre"`
	Released text            `json:"releaseDate"`
	Rating   decimal         `json:"rating"`
	Category json.RawMessage `json:"category_id"`
	Cast     text            `json:"cast"`
	Backdrop text            `json:"backdrop_path"`
}

type episode struct {
	ID        json.RawMessage `json:"id"`
	Number    number          `json:"episode_num"`
	Title     string          `json:"title"`
	Season    number          `json:"season"`
	Container string          `json:"container_extension"`
	Info      json.RawMessage `json:"info"`
}

type showInfo struct {
	Info     show            `json:"info"`
	Episodes json.RawMessage `json:"episodes"`
}

func (c *Client) categories(ctx context.Context, action string) ([]Category, error) {
	var got []category
	if err := c.ask(ctx, action, nil, &got); err != nil {
		return nil, err
	}
	out := make([]Category, 0, len(got))
	for _, g := range got {
		out = append(out, Category{ID: id(g.ID), Name: strings.TrimSpace(g.Name)})
	}
	return out, nil
}

func (c *Client) MovieCategories(ctx context.Context) ([]Category, error) {
	return c.categories(ctx, "get_vod_categories")
}

func (c *Client) ShowCategories(ctx context.Context) ([]Category, error) {
	return c.categories(ctx, "get_series_categories")
}

func inCategory(category string) url.Values {
	if category == "" {
		return nil
	}
	return url.Values{"category_id": {category}}
}

func (c *Client) Movies(ctx context.Context, category string) ([]Movie, error) {
	var got []movie
	if err := c.ask(ctx, "get_vod_streams", inCategory(category), &got); err != nil {
		return nil, err
	}
	out := make([]Movie, 0, len(got))
	for _, g := range got {
		if g.ID == 0 {
			continue
		}
		out = append(out, Movie{
			ID:        int64(g.ID),
			Name:      strings.TrimSpace(g.Name),
			Poster:    g.Poster,
			Rating:    float64(g.Rating),
			Category:  id(g.Category),
			Container: strings.TrimSpace(g.Container),
		})
	}
	return out, nil
}

func (c *Client) MovieDetails(ctx context.Context, m Movie) (MovieDetails, error) {
	var got movieInfo
	extra := url.Values{"vod_id": {strconv.FormatInt(m.ID, 10)}}
	if err := c.ask(ctx, "get_vod_info", extra, &got); err != nil {
		return MovieDetails{}, err
	}
	d := detailsOf(got.Info)
	out := MovieDetails{
		Movie:    m,
		Plot:     first(d.Plot, d.Story),
		Cast:     first(d.Cast, d.Actors),
		Director: string(d.Director),
		Genre:    string(d.Genre),
		Released: string(d.Released),
		Length:   length(d.Seconds, d.Duration),
		Backdrop: string(d.Backdrop),
	}
	if c := strings.TrimSpace(got.Movie.Container); c != "" {
		out.Container = c
	}
	if out.Poster == "" {
		out.Poster = first(d.Poster, d.Cover)
	}
	if out.Rating == 0 {
		out.Rating = float64(d.Rating)
	}
	return out, nil
}

func (c *Client) Shows(ctx context.Context, category string) ([]Show, error) {
	var got []show
	if err := c.ask(ctx, "get_series", inCategory(category), &got); err != nil {
		return nil, err
	}
	out := make([]Show, 0, len(got))
	for _, g := range got {
		if g.ID == 0 {
			continue
		}
		out = append(out, g.show())
	}
	return out, nil
}

func (g show) show() Show {
	return Show{
		ID:       int64(g.ID),
		Name:     strings.TrimSpace(g.Name),
		Cover:    g.Cover,
		Plot:     string(g.Plot),
		Genre:    string(g.Genre),
		Released: string(g.Released),
		Rating:   float64(g.Rating),
		Category: id(g.Category),
	}
}

func (c *Client) ShowDetails(ctx context.Context, s Show) (ShowDetails, error) {
	var got showInfo
	extra := url.Values{"series_id": {strconv.FormatInt(s.ID, 10)}}
	if err := c.ask(ctx, "get_series_info", extra, &got); err != nil {
		return ShowDetails{}, err
	}
	out := ShowDetails{Show: s, Cast: string(got.Info.Cast), Backdrop: string(got.Info.Backdrop)}
	more := got.Info.show()
	if out.Plot == "" {
		out.Plot = more.Plot
	}
	if out.Genre == "" {
		out.Genre = more.Genre
	}
	if out.Released == "" {
		out.Released = more.Released
	}
	if out.Cover == "" {
		out.Cover = more.Cover
	}
	seasons, err := seasonsOf(got.Episodes)
	if err != nil {
		return ShowDetails{}, fmt.Errorf("xtream: get_series_info: %w", err)
	}
	out.Seasons = seasons
	return out, nil
}

func seasonsOf(b json.RawMessage) ([]Season, error) {
	var lists [][]episode
	var byKey map[string][]episode
	switch {
	case len(bytes.TrimSpace(b)) == 0 || string(bytes.TrimSpace(b)) == "null":
		return nil, nil
	case json.Unmarshal(b, &byKey) == nil:
		for _, l := range byKey {
			lists = append(lists, l)
		}
	default:
		if err := json.Unmarshal(b, &lists); err != nil {
			return nil, err
		}
	}
	bySeason := map[int][]Episode{}
	for _, l := range lists {
		for _, e := range l {
			ep := e.episode()
			if ep.ID == "" {
				continue
			}
			bySeason[ep.Season] = append(bySeason[ep.Season], ep)
		}
	}
	out := make([]Season, 0, len(bySeason))
	for n, eps := range bySeason {
		slices.SortStableFunc(eps, func(a, b Episode) int { return a.Number - b.Number })
		out = append(out, Season{Number: n, Episodes: eps})
	}
	slices.SortFunc(out, func(a, b Season) int { return a.Number - b.Number })
	return out, nil
}

func (e episode) episode() Episode {
	d := detailsOf(e.Info)
	title := strings.TrimSpace(e.Title)
	if title == "" {
		title = string(d.Name)
	}
	return Episode{
		ID:        id(e.ID),
		Season:    int(e.Season),
		Number:    int(e.Number),
		Title:     title,
		Plot:      first(d.Plot, d.Story),
		Picture:   first(d.Poster, d.Cover),
		Length:    length(d.Seconds, d.Duration),
		Container: strings.TrimSpace(e.Container),
	}
}

func detailsOf(b json.RawMessage) details {
	var d details
	if t := bytes.TrimSpace(b); len(t) > 0 && t[0] == '{' {
		_ = json.Unmarshal(t, &d)
	}
	return d
}

func first(options ...text) string {
	for _, o := range options {
		if o != "" {
			return string(o)
		}
	}
	return ""
}

func length(seconds number, clock text) time.Duration {
	if seconds > 0 {
		return time.Duration(seconds) * time.Second
	}
	parts := strings.Split(string(clock), ":")
	if len(parts) != 3 {
		return 0
	}
	var total time.Duration
	for i, unit := range []time.Duration{time.Hour, time.Minute, time.Second} {
		n, err := strconv.Atoi(parts[i])
		if err != nil {
			return 0
		}
		total += time.Duration(n) * unit
	}
	return total
}

func (c *Client) MovieURL(m Movie) string {
	return c.fileURL("movie", strconv.FormatInt(m.ID, 10), m.Container)
}

func (c *Client) EpisodeURL(e Episode) string {
	return c.fileURL("series", e.ID, e.Container)
}

func (c *Client) fileURL(kind, id, container string) string {
	name := url.PathEscape(id)
	if container != "" {
		name += "." + url.PathEscape(container)
	}
	return fmt.Sprintf("%s/%s/%s/%s/%s",
		c.base, kind, url.PathEscape(c.username), url.PathEscape(c.password), name)
}
