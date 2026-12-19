package xtream

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestMoviesReadLooselyTypedFields(t *testing.T) {
	c := server(t, map[string]string{"get_vod_streams:7": `[
		{"num": 1, "name": " Heat (1995) ", "stream_type": "movie", "stream_id": "303099",
		 "stream_icon": "http://img/heat.jpg", "rating": "8.3", "rating_5based": 4.2,
		 "category_id": "7", "container_extension": "mkv"},
		{"num": 2, "name": "No id", "stream_id": 0},
		{"num": 3, "name": "Blank rating", "stream_id": 5, "rating": "", "category_id": null,
		 "container_extension": "mp4"}]`})
	got, err := c.Movies(context.Background(), "7")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("movies %+v", got)
	}
	if m := got[0]; m.ID != 303099 || m.Name != "Heat (1995)" || m.Rating != 8.3 ||
		m.Category != "7" || m.Container != "mkv" || m.Poster != "http://img/heat.jpg" {
		t.Errorf("movie %+v", m)
	}
	if m := got[1]; m.Rating != 0 || m.Category != "" {
		t.Errorf("movie %+v", m)
	}
}

func TestMovieDetailsFillTheGaps(t *testing.T) {
	c := server(t, map[string]string{"get_vod_info": `{
		"info": {"movie_image": "http://img/big.jpg", "plot": "A heist.", "cast": "Pacino, De Niro",
			"director": "Mann", "genre": "Crime", "releasedate": "1995-12-15", "duration": "02:50:00",
			"rating": "8.3", "backdrop_path": ["", "http://img/back.jpg"]},
		"movie_data": {"stream_id": 9, "name": "Heat", "container_extension": "mp4"}}`})
	d, err := c.MovieDetails(context.Background(), Movie{ID: 9, Name: "Heat", Container: "mkv"})
	if err != nil {
		t.Fatal(err)
	}
	if d.Plot != "A heist." || d.Director != "Mann" || d.Length != 170*time.Minute ||
		d.Container != "mp4" || d.Poster != "http://img/big.jpg" || d.Rating != 8.3 ||
		d.Backdrop != "http://img/back.jpg" {
		t.Errorf("details %+v", d)
	}
}

func TestMovieDetailsWithoutInfo(t *testing.T) {
	c := server(
		t,
		map[string]string{"get_vod_info": `{"info": [], "movie_data": {"stream_id": 9}}`},
	)
	d, err := c.MovieDetails(context.Background(), Movie{ID: 9, Name: "Heat", Container: "mkv"})
	if err != nil {
		t.Fatal(err)
	}
	if d.Name != "Heat" || d.Container != "mkv" || d.Plot != "" {
		t.Errorf("details %+v", d)
	}
}

func TestShowDetailsSortSeasonsAndEpisodes(t *testing.T) {
	c := server(t, map[string]string{"get_series_info": `{
		"seasons": [],
		"info": {"name": "Power", "plot": "Nightclubs.", "cast": "Hardwick", "backdrop_path": "http://img/b.jpg"},
		"episodes": {
			"2": [{"id": "21", "episode_num": 1, "title": "S2E1", "season": 2, "container_extension": "mkv",
				"info": {"duration_secs": 3000, "movie_image": "http://img/e.jpg", "plot": "Back."}}],
			"1": [{"id": 12, "episode_num": "2", "title": "S1E2", "season": "1", "container_extension": "mp4", "info": []},
				  {"id": "11", "episode_num": 1, "title": "", "season": 1, "container_extension": "mp4",
				   "info": {"name": "Pilot"}}]}}`})
	d, err := c.ShowDetails(context.Background(), Show{ID: 2, Name: "Power"})
	if err != nil {
		t.Fatal(err)
	}
	if d.Plot != "Nightclubs." || d.Cast != "Hardwick" || d.Backdrop != "http://img/b.jpg" {
		t.Errorf("show %+v", d.Show)
	}
	if len(d.Seasons) != 2 || d.Seasons[0].Number != 1 || d.Seasons[1].Number != 2 {
		t.Fatalf("seasons %+v", d.Seasons)
	}
	one := d.Seasons[0].Episodes
	if len(one) != 2 || one[0].ID != "11" || one[0].Title != "Pilot" || one[1].ID != "12" {
		t.Errorf("season 1 %+v", one)
	}
	if e := d.Seasons[1].Episodes[0]; e.Length != 50*time.Minute ||
		e.Picture != "http://img/e.jpg" ||
		e.Plot != "Back." {
		t.Errorf("season 2 %+v", e)
	}
}

func TestShowDetailsEpisodesAsList(t *testing.T) {
	c := server(t, map[string]string{"get_series_info": `{"info": {},
		"episodes": [[{"id": "5", "episode_num": 1, "season": 3, "container_extension": "mp4"}]]}`})
	d, err := c.ShowDetails(context.Background(), Show{ID: 2})
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Seasons) != 1 || d.Seasons[0].Number != 3 || d.Seasons[0].Episodes[0].ID != "5" {
		t.Errorf("seasons %+v", d.Seasons)
	}
}

func TestFileAddresses(t *testing.T) {
	c := server(t, map[string]string{})
	if u := c.MovieURL(
		Movie{ID: 9, Container: "mkv"},
	); !strings.HasSuffix(
		u,
		"/movie/me/s3cret/9.mkv",
	) {
		t.Errorf("movie url %s", u)
	}
	if u := c.EpisodeURL(
		Episode{ID: "21", Container: "mp4"},
	); !strings.HasSuffix(
		u,
		"/series/me/s3cret/21.mp4",
	) {
		t.Errorf("episode url %s", u)
	}
}
