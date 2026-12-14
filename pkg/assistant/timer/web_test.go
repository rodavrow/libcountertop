package timer

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type kitchen struct {
	card    Card
	started []string
	did     []string
	fail    error
}

func (k *kitchen) Now() Card { return k.card }
func (k *kitchen) Start(_ context.Context, name string, d time.Duration) error {
	k.started = append(k.started, name+" "+d.String())
	return k.fail
}
func (k *kitchen) Pause(id string)  { k.did = append(k.did, "pause "+id) }
func (k *kitchen) Resume(id string) { k.did = append(k.did, "resume "+id) }
func (k *kitchen) Cancel(id string) { k.did = append(k.did, "cancel "+id) }
func (k *kitchen) Stop() bool       { k.did = append(k.did, "stop"); return true }

func call(h http.Handler, method, path, body string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
	return w
}

func TestTheWebPageSeesEveryTimer(t *testing.T) {
	k := &kitchen{card: Card{Ringing: true, All: []Entry{
		{ID: "a", Name: "Pasta", Left: 90 * time.Second, Of: 10 * time.Minute},
		{ID: "b", Left: 0, Of: time.Minute, Done: true},
	}}}
	w := call(Handler(k), http.MethodGet, "/", "")
	var got webView
	if w.Code != http.StatusOK || json.NewDecoder(w.Body).Decode(&got) != nil {
		t.Fatalf("list = %d: %s", w.Code, w.Body.String())
	}
	if !got.Ringing || len(got.Timers) != 2 || got.Timers[0].LeftMs != 90000 ||
		got.Timers[0].OfMs != 600000 || got.Timers[0].Name != "Pasta" || !got.Timers[1].Done {
		t.Errorf("list = %+v", got)
	}
	if w := call(
		Handler(&kitchen{}),
		http.MethodGet,
		"/",
		"",
	); !strings.Contains(
		w.Body.String(),
		`"timers":[]`,
	) {
		t.Errorf("no timers reads %s, want an empty list", w.Body.String())
	}
}

func TestTheWebPageStartsATimer(t *testing.T) {
	k := &kitchen{}
	h := Handler(k)
	if w := call(
		h,
		http.MethodPost,
		"/",
		`{"name":" Tea ","seconds":180}`,
	); w.Code != http.StatusNoContent {
		t.Errorf("start = %d: %s", w.Code, w.Body.String())
	}
	for _, body := range []string{`{"seconds":0}`, `{"seconds":90000}`, `not json`} {
		if w := call(h, http.MethodPost, "/", body); w.Code != http.StatusBadRequest {
			t.Errorf("start %s = %d, want 400", body, w.Code)
		}
	}
	if len(k.started) != 1 || k.started[0] != "Tea 3m0s" {
		t.Errorf("started %v, want just Tea 3m0s", k.started)
	}
	k.fail = errors.New("home assistant is away")
	if w := call(
		h,
		http.MethodPost,
		"/",
		`{"seconds":60}`,
	); w.Code != http.StatusUnprocessableEntity {
		t.Errorf("a failed start = %d, want 422", w.Code)
	}
}

func TestTheWebPageControlsTimers(t *testing.T) {
	k := &kitchen{}
	h := Handler(k)
	for _, c := range []struct{ method, path string }{
		{http.MethodPost, "/a/pause"},
		{http.MethodPost, "/a/resume"},
		{http.MethodDelete, "/a"},
		{http.MethodPost, "/stop"},
	} {
		if w := call(h, c.method, c.path, ""); w.Code != http.StatusNoContent {
			t.Errorf("%s %s = %d, want 204", c.method, c.path, w.Code)
		}
	}
	want := []string{"pause a", "resume a", "cancel a", "stop"}
	if strings.Join(k.did, ",") != strings.Join(want, ",") {
		t.Errorf("did %v, want %v", k.did, want)
	}
}
