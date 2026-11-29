package jellyfin

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

// fake is a small Jellyfin server: it answers the calls the app makes and records them.
type fake struct {
	t *testing.T

	mu       sync.Mutex
	polls    int
	approve  int
	quick    bool
	calls    []string
	auth     []string
	bodies   map[string]json.RawMessage
	playback string
}

func newFake(t *testing.T) (*fake, *httptest.Server) {
	f := &fake{t: t, quick: true, approve: 2, bodies: map[string]json.RawMessage{}}
	srv := httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(srv.Close)
	return f, srv
}

func (f *fake) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.calls = append(f.calls, r.Method+" "+r.URL.Path)
	f.auth = append(f.auth, r.Header.Get("Authorization"))
	if r.Body != nil && r.Method == http.MethodPost {
		var raw json.RawMessage
		_ = json.NewDecoder(r.Body).Decode(&raw)
		f.bodies[r.URL.Path] = raw
	}
	f.mu.Unlock()
	reply := func(v any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(v)
	}
	signedIn := strings.Contains(r.Header.Get("Authorization"), `Token="tok"`)
	switch {
	case r.URL.Path == "/QuickConnect/Enabled":
		reply(f.quick)
	case r.URL.Path == "/QuickConnect/Initiate":
		reply(map[string]any{"Secret": "sec", "Code": "123456", "Authenticated": false})
	case r.URL.Path == "/QuickConnect/Connect":
		if r.URL.Query().Get("secret") != "sec" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		f.mu.Lock()
		f.polls++
		done := f.polls >= f.approve
		f.mu.Unlock()
		reply(map[string]any{"Secret": "sec", "Code": "123456", "Authenticated": done})
	case r.URL.Path == "/Users/AuthenticateWithQuickConnect":
		reply(
			map[string]any{
				"AccessToken": "tok",
				"User":        map[string]any{"Id": "u1", "Name": "Alex"},
			},
		)
	case !signedIn:
		w.WriteHeader(http.StatusUnauthorized)
	case r.URL.Path == "/Users/Me":
		reply(map[string]any{"Name": "Alex"})
	case r.URL.Path == "/UserViews":
		reply(map[string]any{"Items": []map[string]any{
			{"Id": "m", "Name": "Movies", "CollectionType": "movies"},
			{"Id": "s", "Name": "Shows", "CollectionType": "tvshows"},
			{"Id": "b", "Name": "Books", "CollectionType": "books"},
		}})
	case r.URL.Path == "/Items" && r.URL.Query().Get("parentId") == "m":
		reply(map[string]any{"TotalRecordCount": 2, "Items": []map[string]any{
			{
				"Id":             "1",
				"Name":           "Arrival",
				"Type":           "Movie",
				"ProductionYear": 2016,
				"RunTimeTicks":   int64(2 * time.Hour / tick),
				"ImageTags":      map[string]string{"Primary": "p1"},
				"UserData": map[string]any{
					"PlaybackPositionTicks": int64(30 * time.Minute / tick),
				},
			},
			{"Id": "2", "Name": "Dune", "Type": "Movie"},
		}})
	case r.URL.Path == "/Items/ep":
		reply(map[string]any{
			"Id": "ep", "Name": "Pilot", "Type": "Episode", "SeriesName": "Show",
			"SeriesId": "sh", "SeasonName": "Season 1", "ParentIndexNumber": 1, "IndexNumber": 2,
			"SeriesPrimaryImageTag": "sp",
			"MediaSources": []map[string]any{{
				"Id": "src", "Container": "mkv", "DefaultSubtitleStreamIndex": 3,
				"MediaStreams": []map[string]any{
					{"Index": 0, "Type": "Video", "Codec": "hevc", "Width": 3840, "Height": 2160},
					{"Index": 1, "Type": "Audio", "Codec": "eac3"},
					{"Index": 3, "Type": "Subtitle", "Codec": "subrip", "DisplayTitle": "English"},
				},
			}},
		})
	case r.URL.Path == "/Items/se":
		reply(map[string]any{"Id": "se", "Name": "Season 1", "Type": "Season", "SeriesId": "sh"})
	case r.URL.Path == "/Shows/sh/Episodes":
		if r.URL.Query().Get("seasonId") != "se" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		reply(
			map[string]any{
				"Items": []map[string]any{{"Id": "ep", "Name": "Pilot", "Type": "Episode"}},
			},
		)
	case strings.HasSuffix(r.URL.Path, "/PlaybackInfo"):
		f.mu.Lock()
		mode := f.playback
		f.mu.Unlock()
		src := map[string]any{"Id": "src", "Container": "mkv", "SupportsDirectPlay": true}
		if mode == "transcode" {
			src = map[string]any{
				"Id": "src", "Container": "mkv", "SupportsTranscoding": true,
				"TranscodingUrl": "/videos/ep/master.m3u8?MediaSourceId=src&ApiKey=tok",
			}
		}
		reply(map[string]any{"PlaySessionId": "ps", "MediaSources": []any{src}})
	case r.URL.Path == "/videos/ep/master.m3u8":
		w.Header().Set("Content-Type", HLSType)
		_, _ = w.Write([]byte("#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=4000000,RESOLUTION=1280x720\n" +
			"main.m3u8?MediaSourceId=src&ApiKey=tok\n"))
	case strings.HasPrefix(r.URL.Path, "/Sessions/Playing"), strings.HasPrefix(r.URL.Path,
		"/UserPlayedItems/"):
		w.WriteHeader(http.StatusNoContent)
	default:
		f.t.Logf("fake jellyfin: unexpected %s %s", r.Method, r.URL)
		w.WriteHeader(http.StatusNotFound)
	}
}

func (f *fake) called(prefix string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.calls {
		if strings.HasPrefix(c, prefix) {
			return true
		}
	}
	return false
}

func server(base, token string) Server {
	return Server{
		ID:   Identity{Client: "EchoLocal", Version: "test", Device: "dev1", Name: "kitchen"},
		HTTP: http.DefaultClient, Base: base, Token: token,
	}
}

func TestBaseAddsTheSchemeAndDropsTheSlash(t *testing.T) {
	for in, want := range map[string]string{
		"192.168.1.10:8096":          "http://192.168.1.10:8096",
		" https://tv.example.org/ ":  "https://tv.example.org",
		"http://host:8096/jellyfin/": "http://host:8096/jellyfin",
	} {
		got, err := Base(in)
		if err != nil || got != want {
			t.Errorf("Base(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "  ", "ftp://host"} {
		if _, err := Base(bad); err == nil {
			t.Errorf("Base(%q) should fail", bad)
		}
	}
}

func TestQuickConnectWaitsForApprovalAndKeepsTheToken(t *testing.T) {
	f, srv := newFake(t)
	s := server(srv.URL, "")
	code, err := s.Ask(context.Background())
	if err != nil || code.Code != "123456" {
		t.Fatalf("Ask = %+v, %v", code, err)
	}
	code.Expires = time.Now().Add(30 * time.Second)
	login, err := s.Await(context.Background(), code)
	if err != nil {
		t.Fatal(err)
	}
	if login != (Login{Token: "tok", User: "u1", Name: "Alex"}) {
		t.Fatalf("login = %+v", login)
	}
	if !strings.Contains(f.auth[0], `DeviceId="dev1"`) || strings.Contains(f.auth[0], "Token=") {
		t.Fatalf("first call authorization = %q", f.auth[0])
	}
}

func TestQuickConnectTurnedOffSaysSo(t *testing.T) {
	f, srv := newFake(t)
	f.quick = false
	if _, err := server(srv.URL, "").Ask(context.Background()); !errors.Is(err, ErrDisabled) {
		t.Fatalf("err = %v, want ErrDisabled", err)
	}
}

func TestQuickConnectExpires(t *testing.T) {
	f, srv := newFake(t)
	f.approve = 1 << 30
	code := Code{Code: "123456", Secret: "sec", Expires: time.Now().Add(50 * time.Millisecond)}
	if _, err := server(
		srv.URL,
		"",
	).Await(context.Background(), code); !errors.Is(
		err,
		ErrExpired,
	) {
		t.Fatalf("err = %v, want ErrExpired", err)
	}
}

func TestARefusedTokenIsErrToken(t *testing.T) {
	_, srv := newFake(t)
	if _, err := server(srv.URL, "old").Check(context.Background()); !errors.Is(err, ErrToken) {
		t.Fatalf("err = %v, want ErrToken", err)
	}
}

func lib(base string) *Library { return &Library{Server: server(base, "tok"), User: "u1"} }

func TestSectionsKeepVideoAndMusicLibraries(t *testing.T) {
	_, srv := newFake(t)
	got, err := lib(srv.URL).Sections(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []Section{{Key: "m|movies", Title: "Movies", Type: "movie"},
		{Key: "s|tvshows", Title: "Shows", Type: "show"}}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("sections = %+v", got)
	}
}

func TestItemsPageMapsMoviesAndSortsDescending(t *testing.T) {
	f, srv := newFake(t)
	items, total, err := lib(srv.URL).Items(context.Background(), "m|movies",
		Query{Sort: "DateCreated:desc", Unwatched: true}, 0, 60)
	if err != nil {
		t.Fatal(err)
	}
	if total != 2 || len(items) != 2 {
		t.Fatalf("total %d, items %d", total, len(items))
	}
	a := items[0]
	if a.Type != "movie" || a.Year != 2016 || a.Duration != 2*time.Hour ||
		a.Offset != 30*time.Minute || a.Thumb != "1/Primary/p1" || !a.Playable() {
		t.Fatalf("item = %+v", a)
	}
	if p := a.Progress(); p != 0.25 {
		t.Fatalf("progress = %v", p)
	}
	if !f.called("GET /Items") {
		t.Fatal("no /Items call")
	}
}

func TestSortKeys(t *testing.T) {
	for key, want := range map[string]struct {
		by   string
		desc bool
	}{
		"":                  {"SortName", false},
		"SortName:desc":     {"SortName,ProductionYear", true},
		"DateCreated":       {"DateCreated", false},
		"PremiereDate:desc": {"PremiereDate,SortName", true},
		"random":            {"Random", false},
	} {
		by, desc := sortOf(key)
		if by != want.by || desc != want.desc {
			t.Errorf("sortOf(%q) = %q, %v", key, by, desc)
		}
	}
}

func TestEpisodeCarriesShowSeasonAndSubtitles(t *testing.T) {
	_, srv := newFake(t)
	it, err := lib(srv.URL).Item(context.Background(), "ep")
	if err != nil {
		t.Fatal(err)
	}
	if it.Type != "episode" || it.Show != "Show" || it.Season0 != 1 || it.Episode != 2 ||
		it.Poster != "sh/Primary/sp" || it.Provider != "sh" {
		t.Fatalf("episode = %+v", it)
	}
	if len(it.Subtitles) != 1 || it.Subtitles[0].ID != "3" || it.Subtitles[0].Selected {
		t.Fatalf("subtitles = %+v", it.Subtitles)
	}
	if len(it.Media) != 1 || it.Media[0].Video != "hevc" || it.Media[0].Height != 2160 {
		t.Fatalf("media = %+v", it.Media)
	}
}

func TestSeasonChildrenAreItsEpisodes(t *testing.T) {
	_, srv := newFake(t)
	items, err := lib(srv.URL).Children(context.Background(), "se")
	if err != nil || len(items) != 1 || items[0].RatingKey != "ep" {
		t.Fatalf("children = %+v, %v", items, err)
	}
}

func TestDirectPlayUsesTheFileWithTheToken(t *testing.T) {
	f, srv := newFake(t)
	l := lib(srv.URL)
	it := Item{RatingKey: "ep", Type: "episode", Title: "Pilot"}
	s, err := l.Stream(context.Background(), it, Decoder{Width: 1920, Height: 1080}, noSubtitles)
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(s.URL)
	if !s.Direct || s.ContentType != "video/x-matroska" || u.Path != "/Videos/ep/stream" ||
		u.Query().Get("ApiKey") != "tok" || u.Query().Get("static") != "true" ||
		s.Session != "ps" || s.Source != "src" {
		t.Fatalf("stream = %+v", s)
	}
	var ask struct {
		SubtitleStreamIndex int
		EnableDirectPlay    bool
		DeviceProfile       struct {
			CodecProfiles []struct {
				Codec      string
				Conditions []profileCondition
			}
		}
	}
	f.mu.Lock()
	_ = json.Unmarshal(f.bodies["/Items/ep/PlaybackInfo"], &ask)
	f.mu.Unlock()
	if ask.SubtitleStreamIndex != noSubtitles || !ask.EnableDirectPlay {
		t.Fatalf("asked = %+v", ask)
	}
	heights := 0
	for _, cp := range ask.DeviceProfile.CodecProfiles {
		for _, c := range cp.Conditions {
			if c.Property == "Height" && c.Value == "1080" {
				heights++
			}
		}
	}
	if heights != 2 {
		t.Fatalf("decoder height limit on %d codecs, want 2", heights)
	}
}

func TestTranscodeFollowsTheMasterPlaylist(t *testing.T) {
	f, srv := newFake(t)
	f.playback = "transcode"
	s, err := lib(srv.URL).Stream(context.Background(),
		Item{RatingKey: "ep", Type: "episode"}, Decoder{}, 3)
	if err != nil {
		t.Fatal(err)
	}
	if s.Direct || s.ContentType != HLSType ||
		s.URL != srv.URL+"/videos/ep/main.m3u8?MediaSourceId=src&ApiKey=tok" {
		t.Fatalf("stream = %+v", s)
	}
	var ask struct {
		SubtitleStreamIndex int
		EnableDirectPlay    bool
	}
	f.mu.Lock()
	_ = json.Unmarshal(f.bodies["/Items/ep/PlaybackInfo"], &ask)
	f.mu.Unlock()
	if ask.SubtitleStreamIndex != 3 || ask.EnableDirectPlay {
		t.Fatalf("a chosen subtitle must be burnt in: %+v", ask)
	}
}

func TestReportsStartProgressAndStop(t *testing.T) {
	f, srv := newFake(t)
	l := lib(srv.URL)
	it := Item{RatingKey: "ep"}
	s := Stream{Session: "ps", Source: "src", Method: "DirectPlay"}
	ctx := context.Background()
	if err := l.Report(ctx, it, s, Playing, time.Minute, false); err != nil {
		t.Fatal(err)
	}
	if err := l.Report(ctx, it, s, Paused, 2*time.Minute, true); err != nil {
		t.Fatal(err)
	}
	if err := l.Report(ctx, it, s, Stopped, 3*time.Minute, true); err != nil {
		t.Fatal(err)
	}
	for _, c := range []string{"POST /Sessions/Playing", "POST /Sessions/Playing/Progress",
		"POST /Sessions/Playing/Stopped"} {
		if !f.called(c) {
			t.Errorf("missing %s", c)
		}
	}
	var stop report
	f.mu.Lock()
	_ = json.Unmarshal(f.bodies["/Sessions/Playing/Stopped"], &stop)
	f.mu.Unlock()
	if stop.PositionTicks != int64(3*time.Minute/tick) || stop.PlaySessionID != "ps" ||
		stop.MediaSourceID != "src" {
		t.Fatalf("stop = %+v", stop)
	}
}

func TestPictureAndFetch(t *testing.T) {
	_, srv := newFake(t)
	l := lib(srv.URL)
	p := l.Picture("1/Primary/p1", 300, 450)
	if !strings.HasPrefix(p, "/Items/1/Images/Primary?") || !strings.Contains(p, "tag=p1") ||
		!strings.Contains(p, "fillHeight=450") {
		t.Fatalf("picture = %q", p)
	}
	if l.Picture("", 1, 1) != "" {
		t.Fatal("no path, no picture")
	}
	if _, err := l.fetch(context.Background(), "http://elsewhere/x"); err == nil {
		t.Fatal("fetch must refuse paths that are not item images")
	}
}

func TestMarkWatchedAndUnwatched(t *testing.T) {
	f, srv := newFake(t)
	l := lib(srv.URL)
	if err := l.SetWatched(context.Background(), Item{RatingKey: "1"}, true); err != nil {
		t.Fatal(err)
	}
	if err := l.SetWatched(context.Background(), Item{RatingKey: "1"}, false); err != nil {
		t.Fatal(err)
	}
	if !f.called("POST /UserPlayedItems/1") || !f.called("DELETE /UserPlayedItems/1") {
		t.Fatalf("calls = %v", f.calls)
	}
}

func TestTheSameServerTypedTwoWaysKeepsTheSignIn(t *testing.T) {
	if !sameServer("192.168.1.10:8096", "http://192.168.1.10:8096/") {
		t.Fatal("scheme and slash must not count as a new server")
	}
	if sameServer("192.168.1.10:8096", "192.168.1.11:8096") {
		t.Fatal("a different host is a different server")
	}
}
