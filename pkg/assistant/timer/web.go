package timer

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
)

const (
	bodyMost = 4 << 10
	startFor = 10 * time.Second
	longest  = 24 * time.Hour
	nameMost = 60
)

type webEntry struct {
	ID     string `json:"id"`
	Name   string `json:"name,omitempty"`
	LeftMs int64  `json:"left_ms"`
	OfMs   int64  `json:"of_ms"`
	Paused bool   `json:"paused,omitempty"`
	Done   bool   `json:"done,omitempty"`
	Failed bool   `json:"failed,omitempty"`
}

type webView struct {
	Timers  []webEntry `json:"timers"`
	Ringing bool       `json:"ringing"`
}

// Starter is what the web page starts, pauses, resumes, cancels and stops timers through.
type Starter interface {
	Now() Card
	Start(ctx context.Context, name string, d time.Duration) error
	Pause(id string)
	Resume(id string)
	Cancel(id string)
	Stop() bool
}

// Handler serves the web page's timers.
func Handler(t Starter) http.Handler {
	r := chi.NewRouter()
	r.Get("/", func(w http.ResponseWriter, _ *http.Request) { reply(w, view(t.Now())) })
	r.Post("/", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Name    string `json:"name"`
			Seconds int64  `json:"seconds"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, bodyMost)).Decode(&body); err != nil {
			http.Error(w, "send name and seconds", http.StatusBadRequest)
			return
		}
		d := time.Duration(body.Seconds) * time.Second
		if d <= 0 || d > longest {
			http.Error(w, "a timer runs from one second to a day", http.StatusBadRequest)
			return
		}
		name := strings.TrimSpace(body.Name)
		if r := []rune(name); len(r) > nameMost {
			name = string(r[:nameMost])
		}
		ctx, cancel := context.WithTimeout(r.Context(), startFor)
		defer cancel()
		answer(w, t.Start(ctx, name, d))
	})
	r.Post("/{id}/pause", func(w http.ResponseWriter, r *http.Request) {
		t.Pause(chi.URLParam(r, "id"))
		answer(w, nil)
	})
	r.Post("/{id}/resume", func(w http.ResponseWriter, r *http.Request) {
		t.Resume(chi.URLParam(r, "id"))
		answer(w, nil)
	})
	r.Delete("/{id}", func(w http.ResponseWriter, r *http.Request) {
		t.Cancel(chi.URLParam(r, "id"))
		answer(w, nil)
	})
	r.Post("/stop", func(w http.ResponseWriter, _ *http.Request) {
		t.Stop()
		answer(w, nil)
	})
	return r
}

func view(c Card) webView {
	out := webView{Timers: []webEntry{}, Ringing: c.Ringing}
	for _, e := range c.All {
		out.Timers = append(out.Timers, webEntry{
			ID:     e.ID,
			Name:   e.Name,
			LeftMs: e.Left.Milliseconds(),
			OfMs:   e.Of.Milliseconds(),
			Paused: e.Paused,
			Done:   e.Done,
			Failed: e.Failed,
		})
	}
	return out
}

func answer(w http.ResponseWriter, err error) {
	if err != nil {
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func reply(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if err := json.NewEncoder(w).Encode(v); err != nil && !errors.Is(err, http.ErrHandlerTimeout) {
		slog.Debug("writing a timers reply failed", "err", err)
	}
}
