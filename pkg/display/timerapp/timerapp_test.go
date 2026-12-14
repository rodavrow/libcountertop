package timerapp

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/ygelfand/libcountertop/pkg/assistant/timer"
	"github.com/ygelfand/libcountertop/pkg/display/shell"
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
func (c *clock) Stop() bool    { return false }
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

func TestTheBigButtonsStartFiveTenThirtyAndSixtyMinutes(t *testing.T) {
	want := []time.Duration{5 * time.Minute, 10 * time.Minute, 30 * time.Minute, time.Hour}
	if !slices.Equal(quick, want) {
		t.Errorf("quick = %v, want %v", quick, want)
	}
}

func TestTheCustomScreenKeepsItsPresets(t *testing.T) {
	if len(presets) == 0 {
		t.Error("the custom screen lost its preset chips")
	}
}

func TestTimersSitAFewToARow(t *testing.T) {
	for _, tc := range []struct {
		n        int
		portrait bool
		want     int
	}{{1, false, 1}, {2, false, 2}, {5, false, 3}, {5, true, 2}, {0, true, 1}} {
		if got := columns(tc.n, tc.portrait); got != tc.want {
			t.Errorf("columns(%d, portrait %v) = %d, want %d", tc.n, tc.portrait, got, tc.want)
		}
	}
}

func TestDialsAndKeysStayTouchable(t *testing.T) {
	dial, key := dialSides(300, 1200)
	if dial <= 0 || key < 60 {
		t.Errorf("dial %v, key %v: a key under 60 px is too small to touch", dial, key)
	}
	if big, _ := dialSides(2000, 1200); big > 1200*0.22 {
		t.Errorf("a dial of %v outgrows a 1200 px tall screen", big)
	}
}

func TestTheBigButtonsFitOnOneRow(t *testing.T) {
	for _, s := range [][2]float32{{1200, 1920}, {1920, 1200}, {1024, 600}} {
		side := quickSide(s[0], s[1])
		if all := side * float32(len(quick)+1); all > s[0] {
			t.Errorf("%v: %d buttons of %v px need %v px", s, len(quick)+1, side, all)
		}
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

func TestCustomOpensOnTheHomeScreenAtFiveMinutes(t *testing.T) {
	a := New(Options{Shell: shell.New(), Timers: &clock{}})
	a.add()
	if !a.custom {
		t.Fatal("custom did not open its panel")
	}
	if got := a.current().length(); got != 5*time.Minute {
		t.Errorf("a new custom timer is %s, want 5m", got)
	}
	a.closeCustom()
	if a.custom {
		t.Error("cancel left the panel open")
	}
}

func TestTheDialSetsHoursAndMinutesAndTheKeysSeconds(t *testing.T) {
	a := New(Options{Shell: shell.New(), Timers: &clock{}})
	a.add()
	a.turn.Set(2*60 + 30)
	a.edit(func(d *draft) { d.s = clamp(d.s+secondsStep, 0, 59) })
	if got := a.current().length(); got != 2*time.Hour+30*time.Minute+5*time.Second {
		t.Errorf("2:30 on the dial and +5 s = %s", got)
	}
	a.turn.Add(30 * 60)
	if got := a.current().h; got != 23 {
		t.Errorf("the dial went past 23 hours: %d", got)
	}
	for range 20 {
		a.edit(func(d *draft) { d.s = clamp(d.s+secondsStep, 0, 59) })
	}
	if got := a.current().s; got != 59 {
		t.Errorf("the seconds went past 59: %d", got)
	}
}

func TestCustomTogglesItsPanelUnderTheBigButtons(t *testing.T) {
	a := New(Options{Shell: shell.New(), Timers: &clock{}})
	a.add()
	if !a.custom {
		t.Fatal("custom did not open")
	}
	a.closeCustom()
	if a.custom {
		t.Error("custom pressed again left the panel open")
	}
}
