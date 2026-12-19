package xtream

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func server(t *testing.T, answers map[string]string) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/player_api.php" || q.Get("username") != "me" ||
			q.Get("password") != "s3cret" {
			http.Error(w, "no", http.StatusForbidden)
			return
		}
		key := q.Get("action")
		if c := q.Get("category_id"); c != "" {
			key += ":" + c
		}
		answer, ok := answers[key]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(answer))
	}))
	t.Cleanup(srv.Close)
	c, err := NewClient(srv.URL+"/", "me", "s3cret", srv.Client())
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestSignInReadsLooselyTypedFields(t *testing.T) {
	c := server(t, map[string]string{"": `{
		"user_info": {"auth": 1, "username": "me", "status": "Active", "exp_date": "1893456000",
			"max_connections": "2", "active_cons": 0, "allowed_output_formats": ["m3u8", "ts"]},
		"server_info": {"url": "tv.example", "port": "8080", "server_protocol": "http"}}`})
	a, err := c.SignIn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if a.Username != "me" || a.MaxConnections != 2 || a.Active != 0 ||
		!a.Expires.Equal(time.Unix(1893456000, 0)) || len(a.Formats) != 2 {
		t.Errorf("account %+v", a)
	}
}

func TestSignInRefusals(t *testing.T) {
	for _, tc := range []struct {
		name, answer string
		want         error
	}{
		{"not authorised", `{"user_info": {"auth": 0}}`, ErrSignIn},
		{"expired", `{"user_info": {"auth": "1", "status": "Expired"}}`, ErrExpired},
	} {
		c := server(t, map[string]string{"": tc.answer})
		if _, err := c.SignIn(context.Background()); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v, want %v", tc.name, err, tc.want)
		}
	}
	bad, err := NewClient(
		strings.TrimSuffix(server(t, nil).base, "/"),
		"me",
		"wrong",
		http.DefaultClient,
	)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := bad.SignIn(context.Background()); !errors.Is(err, ErrSignIn) {
		t.Errorf("a wrong password: %v, want %v", err, ErrSignIn)
	}
}

func TestChannelsTakeNumbersAndStringsAlike(t *testing.T) {
	c := server(t, map[string]string{
		"get_live_categories": `[{"category_id": "3", "category_name": " News "},
			{"category_id": 7, "category_name": "Sport"}]`,
		"get_live_streams:3": `[
			{"stream_id": 101, "num": "1", "name": " World News ", "stream_icon": "http://logo/1.png",
				"category_id": "3", "epg_channel_id": "world.news", "tv_archive": "1"},
			{"stream_id": "102", "num": 2, "name": "Local", "category_id": 3, "tv_archive": 0},
			{"stream_id": null, "name": "broken"}]`,
	})
	cats, err := c.LiveCategories(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(cats) != 2 || cats[0] != (Category{ID: "3", Name: "News"}) || cats[1].ID != "7" {
		t.Errorf("categories %+v", cats)
	}
	chans, err := c.LiveChannels(context.Background(), "3")
	if err != nil {
		t.Fatal(err)
	}
	if len(chans) != 2 {
		t.Fatalf("channels %+v, want the two with an ID", chans)
	}
	first := Channel{ID: 101, Number: 1, Name: "World News", Logo: "http://logo/1.png",
		Category: "3", Guide: "world.news", Archive: true}
	if chans[0] != first || chans[1].ID != 102 || chans[1].Category != "3" || chans[1].Archive {
		t.Errorf("channels %+v", chans)
	}
}

func TestTheGuideDecodesItsTitles(t *testing.T) {
	b64 := func(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }
	c := server(t, map[string]string{"get_short_epg": `{"epg_listings": [
		{"title": "` + b64("Evening News") + `", "description": "` + b64("Today's stories") + `",
			"start_timestamp": "1765900800", "stop_timestamp": 1765902600},
		{"title": "plain title", "start_timestamp": "1765902600", "stop_timestamp": "1765902600"}]}`})
	got, err := c.Guide(context.Background(), 101, 4)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("programmes %+v, want the one that has a length", got)
	}
	p := got[0]
	if p.Title != "Evening News" || p.Description != "Today's stories" ||
		!p.Start.Equal(time.Unix(1765900800, 0)) || p.End.Sub(p.Start) != 30*time.Minute {
		t.Errorf("programme %+v", p)
	}
}

func TestServerAddresses(t *testing.T) {
	for in, want := range map[string]string{
		"tv.example:8080":                        "http://tv.example:8080",
		"https://tv.example/":                    "https://tv.example",
		"http://tv.example/player_api.php?x=1":   "http://tv.example",
		"http://tv.example/panel/player_api.php": "http://tv.example/panel",
	} {
		c, err := NewClient(in, "a b", "p/w", http.DefaultClient)
		if err != nil {
			t.Errorf("%q: %v", in, err)
			continue
		}
		if c.base != want {
			t.Errorf("%q became %q, want %q", in, c.base, want)
		}
		if got := c.LiveURL(5); got != want+"/live/a%20b/p%2Fw/5.m3u8" {
			t.Errorf("%q live URL %q", in, got)
		}
	}
	for _, bad := range []string{"", "ftp://tv.example", "http://"} {
		if _, err := NewClient(bad, "a", "b", http.DefaultClient); err == nil {
			t.Errorf("%q was taken", bad)
		}
	}
}
