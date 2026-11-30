package timerapp

import (
	"context"
	"testing"
	"time"

	"github.com/ygelfand/libcountertop/pkg/assistant/timer"
)

type clock struct {
	card    timer.Card
	started chan string
}

func (c *clock) Now() timer.Card { return c.card }
func (c *clock) Start(_ context.Context, name string, d time.Duration) error {
	c.started <- name + " " + d.String()
	return nil
}
func (c *clock) Pause(string)  {}
func (c *clock) Resume(string) {}
func (c *clock) Cancel(string) {}

func TestPresetsReadInMinutes(t *testing.T) {
	if got := presetLabel(10 * time.Minute); got != "10 min" {
		t.Errorf("presetLabel(10m) = %q, want 10 min", got)
	}
}

func TestTheListLeavesOutFinishedTimers(t *testing.T) {
	c := timer.Card{All: []timer.Entry{{ID: "a"}, {ID: "b", Done: true}, {ID: "c", Paused: true}}}
	got := running(c)
	if len(got) != 2 || got[0].ID != "a" || got[1].ID != "c" {
		t.Errorf("running = %+v, want a and c", got)
	}
	if _, ok := find(c, "b"); ok {
		t.Error("a finished timer can still be opened")
	}
}

func TestACustomTimerAddsUpItsParts(t *testing.T) {
	if got := (draft{h: 1, m: 30, s: 15}).length(); got != 90*time.Minute+15*time.Second {
		t.Errorf("length = %s, want 1h30m15s", got)
	}
}

func TestAPresetFillsTheReadout(t *testing.T) {
	var d draft
	d.set(15 * time.Minute)
	if d.h != 0 || d.m != 15 || d.s != 0 || d.length() != 15*time.Minute {
		t.Errorf("draft %+v after a 15 min preset", d)
	}
}

func TestATimerRowSaysPausedOrNotSent(t *testing.T) {
	if row := entryRow(timer.Entry{Name: "Pasta", Paused: true}, 0); row.Hint != "Paused" {
		t.Errorf("paused hint %q", row.Hint)
	}
	if row := entryRow(
		timer.Entry{Name: "Pasta", Paused: true, Failed: true},
		0,
	); row.Hint != "Not sent" {
		t.Errorf("failed hint %q", row.Hint)
	}
}

func TestStartingATimerReachesTheTimers(t *testing.T) {
	c := &clock{started: make(chan string, 1)}
	New(Options{Timers: c}).start("Tea", 3*time.Minute)
	select {
	case got := <-c.started:
		if got != "Tea 3m0s" {
			t.Errorf("started %q, want Tea 3m0s", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the timer was never started")
	}
}
