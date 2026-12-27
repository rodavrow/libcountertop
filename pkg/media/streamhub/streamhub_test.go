package streamhub

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

type hub struct {
	*httptest.Server
	t *testing.T

	mu       sync.Mutex
	user     string
	password string
	sessions map[string]bool
	attempts int
	logins   int
	origins  int
	calls    []string
	replies  map[string]func(w http.ResponseWriter, r *http.Request)
	live     map[string]string
	started  int
	hold     chan struct{}
	tracks   []Track
}

func newHub(t *testing.T) *hub {
	h := &hub{
		t: t, user: "dave", password: "secret", sessions: map[string]bool{},
		replies: map[string]func(http.ResponseWriter, *http.Request){}, live: map[string]string{},
	}
	h.Server = httptest.NewServer(http.HandlerFunc(h.serve))
	t.Cleanup(h.Close)
	return h
}

func (h *hub) reply(path string, body any) {
	h.on(path, func(w http.ResponseWriter, _ *http.Request) { _ = json.NewEncoder(w).Encode(body) })
}

func (h *hub) on(path string, f func(http.ResponseWriter, *http.Request)) {
	h.mu.Lock()
	h.replies[path] = f
	h.mu.Unlock()
}

func (h *hub) expire() {
	h.mu.Lock()
	h.sessions = map[string]bool{}
	h.mu.Unlock()
}

func (h *hub) count() (attempts, logins int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.attempts, h.logins
}

func (h *hub) serve(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	if r.Header.Get("Origin") != "" || r.Header.Get("Sec-Fetch-Site") != "" {
		h.origins++
	}
	h.mu.Unlock()
	if r.URL.Path == "/auth/login" {
		h.login(w, r)
		return
	}
	c, err := r.Cookie("connect.sid")
	h.mu.Lock()
	ok := err == nil && h.sessions[c.Value]
	f := h.replies[r.URL.Path]
	h.mu.Unlock()
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"Unauthorized"}`))
		return
	}
	switch {
	case f != nil:
		f(w, r)
	case r.URL.Path == "/hls/start":
		h.start(w, r)
	case r.URL.Path == "/hls/stop":
		h.stop(w, r)
	default:
		http.NotFound(w, r)
	}
}

func (h *hub) login(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Username, Password string
		RememberMe         bool
	}
	_ = json.NewDecoder(r.Body).Decode(&in)
	h.mu.Lock()
	defer h.mu.Unlock()
	h.attempts++
	if in.Username != h.user || in.Password != h.password || !in.RememberMe {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"Invalid credentials"}`))
		return
	}
	h.logins++
	id := fmt.Sprint("s", h.logins)
	h.sessions[id] = true
	http.SetCookie(w, &http.Cookie{Name: "connect.sid", Value: id, Path: "/"})
	_, _ = w.Write([]byte(`{"success":true}`))
}

func (h *hub) start(w http.ResponseWriter, r *http.Request) {
	var in struct {
		SRef  string  `json:"sRef"`
		Track *string `json:"audioTrack"`
	}
	_ = json.NewDecoder(r.Body).Decode(&in)
	h.mu.Lock()
	h.started++
	id := fmt.Sprint("h", h.started)
	call := "start " + in.SRef
	if in.Track != nil {
		call += " track " + *in.Track
	}
	h.calls = append(h.calls, call)
	tracks := h.tracks
	hold := h.hold
	h.hold = nil
	h.mu.Unlock()
	if hold != nil {
		<-hold
	}
	h.mu.Lock()
	h.live[id] = in.SRef
	h.mu.Unlock()
	reply := map[string]any{"sessionId": id, "playlist": "/hls/" + id + "/index.m3u8"}
	if len(tracks) > 0 {
		reply["audioTracks"] = tracks
		reply["audioTrack"] = tracks[0].ID
		for _, track := range tracks {
			if in.Track != nil && *in.Track == track.ID {
				reply["audioTrack"] = track.ID
			}
		}
	}
	_ = json.NewEncoder(w).Encode(reply)
}

func (h *hub) stop(w http.ResponseWriter, r *http.Request) {
	var in struct {
		SessionID string `json:"sessionId"`
	}
	_ = json.NewDecoder(r.Body).Decode(&in)
	h.mu.Lock()
	h.calls = append(h.calls, "stop "+h.live[in.SessionID])
	delete(h.live, in.SessionID)
	h.mu.Unlock()
	_, _ = w.Write([]byte(`{}`))
}

func (h *hub) client() *Client {
	return NewClient(http.DefaultClient, func() Account {
		h.mu.Lock()
		defer h.mu.Unlock()
		return Account{Server: h.URL, Username: h.user, Password: "secret"}
	})
}

func TestTheFirstCallLogsInAndKeepsTheCookie(t *testing.T) {
	h := newHub(t)
	h.reply("/api/ping", map[string]bool{"ok": true})
	c := h.client()
	for range 2 {
		var out struct{ OK bool }
		if err := c.call(
			context.Background(),
			http.MethodGet,
			"/api/ping",
			nil,
			nil,
			&out,
		); err != nil {
			t.Fatal(err)
		}
		if !out.OK {
			t.Fatal("the reply was not read")
		}
	}
	if _, logins := h.count(); logins != 1 {
		t.Errorf("%d logins, want 1", logins)
	}
}

func TestAnExpiredSessionLogsInOnceAndRepeatsTheCall(t *testing.T) {
	h := newHub(t)
	h.reply("/api/ping", map[string]bool{"ok": true})
	c := h.client()
	if err := c.call(context.Background(), http.MethodGet, "/api/ping", nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	h.expire()
	if err := c.call(context.Background(), http.MethodGet, "/api/ping", nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	if _, logins := h.count(); logins != 2 {
		t.Errorf("%d logins, want 2", logins)
	}
}

func TestARefusedLoginIsErrLoginAndIsNotTriedAgain(t *testing.T) {
	h := newHub(t)
	h.reply("/api/ping", map[string]bool{"ok": true})
	h.password = "changed"
	c := h.client()
	for range 2 {
		err := c.call(context.Background(), http.MethodGet, "/api/ping", nil, nil, nil)
		if !errors.Is(err, ErrLogin) {
			t.Fatalf("err = %v, want ErrLogin", err)
		}
	}
	if attempts, _ := h.count(); attempts != 1 {
		t.Errorf("%d login attempts, want 1", attempts)
	}
	c.Forget()
	_ = c.call(context.Background(), http.MethodGet, "/api/ping", nil, nil, nil)
	if attempts, _ := h.count(); attempts != 2 {
		t.Errorf("%d login attempts after Forget, want 2", attempts)
	}
}

func TestAReceiverErrorIsErrReceiver(t *testing.T) {
	h := newHub(t)
	h.on("/api/bouquets", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"error":"down"}`))
	})
	err := h.client().call(context.Background(), http.MethodGet, "/api/bouquets", nil, nil, nil)
	if !errors.Is(err, ErrReceiver) {
		t.Errorf("err = %v, want ErrReceiver", err)
	}
}

func TestAddressesAreTidied(t *testing.T) {
	for typed, want := range map[string]string{
		"tv.lan:2000":          "http://tv.lan:2000",
		" http://tv.lan:2000/": "http://tv.lan:2000",
		"https://tv.lan/app/":  "https://tv.lan",
	} {
		if got, err := address(typed); err != nil || got != want {
			t.Errorf("address(%q) = %q, %v; want %q", typed, got, err, want)
		}
	}
	for _, typed := range []string{"", "  ", "ftp://tv.lan", "http://"} {
		if _, err := address(typed); !errors.Is(err, ErrNoServer) {
			t.Errorf("address(%q) err = %v, want ErrNoServer", typed, err)
		}
	}
}

func TestNoOriginHeaderIsSent(t *testing.T) {
	h := newHub(t)
	h.reply("/api/ping", map[string]bool{"ok": true})
	if err := h.client().
		call(context.Background(), http.MethodGet, "/api/ping", nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.origins != 0 {
		t.Errorf("%d requests carried Origin or Sec-Fetch-Site", h.origins)
	}
}
