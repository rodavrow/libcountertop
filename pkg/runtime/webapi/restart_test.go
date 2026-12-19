package webapi

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/ygelfand/libcountertop/pkg/say"
)

type pending struct {
	needed   bool
	restarts []string
}

func (p *pending) Needed() bool       { return p.needed }
func (p *pending) Restart(why string) { p.restarts = append(p.restarts, why) }

func TestRestartNeedsTheRestarter(t *testing.T) {
	a, settings := controlFixture(t)
	if w := controlRequest(
		a,
		http.MethodGet,
		"/restart",
		"",
		nil,
		settings.v.Password,
	); w.Code != http.StatusNotFound {
		t.Errorf("restart without one = %d, want 404", w.Code)
	}
}

func TestRestartSaysWhenItIsNeededAndRestarts(t *testing.T) {
	a, settings := controlFixture(t)
	p := &pending{needed: true}
	a.o.Restart = p
	pass := settings.v.Password

	if w := controlRequest(
		a,
		http.MethodPost,
		"/restart",
		"",
		nil,
		"",
	); w.Code != http.StatusUnauthorized ||
		len(p.restarts) != 0 {
		t.Errorf("restart signed out = %d, %d restarts; want 401, none", w.Code, len(p.restarts))
	}
	w := controlRequest(a, http.MethodGet, "/restart", "", nil, pass)
	var got restartReply
	if w.Code != http.StatusOK || json.NewDecoder(w.Body).Decode(&got) != nil || !got.Needed {
		t.Errorf("restart state = %d %+v, want needed", w.Code, got)
	}
	if w := controlRequest(
		a,
		http.MethodPost,
		"/restart",
		"",
		nil,
		pass,
	); w.Code != http.StatusNoContent ||
		len(p.restarts) != 1 {
		t.Errorf("restart = %d, %d restarts; want 204, one", w.Code, len(p.restarts))
	}
}

func TestASectionNoteNeedsWords(t *testing.T) {
	if got, _ := noteOf("settings.system"); got != "" {
		t.Errorf("a section with no note has %q", got)
	}
	notes["probe.title"] = note{key: "probe.note", onRestart: true}
	t.Cleanup(func() { delete(notes, "probe.title") })
	if err := say.Load("en", "probe:\n  note: Restart to apply\n"); err != nil {
		t.Fatal(err)
	}
	if got, onRestart := noteOf("probe.title"); got != "Restart to apply" || !onRestart {
		t.Errorf(
			"note with words = %q, on restart %v; want it kept to a pending restart",
			got,
			onRestart,
		)
	}
}
