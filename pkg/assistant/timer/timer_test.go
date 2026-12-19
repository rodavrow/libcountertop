package timer

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	esphome "github.com/ygelfand/go-esphome-device"
	"github.com/ygelfand/go-esphome-device/api"
)

func TestARunningTimerCountsDownWithoutBeingTold(t *testing.T) {
	c := &timer{
		total:  time.Minute,
		left:   time.Minute,
		at:     time.Now().Add(-20 * time.Second),
		active: true,
	}

	if got := c.remaining(time.Now()); got < 39*time.Second || got > 40*time.Second {
		t.Errorf("%s left, want about 40s", got)
	}
}

func TestAPausedTimerHoldsWhereItWasStopped(t *testing.T) {
	c := &timer{total: time.Minute, left: 40 * time.Second, at: time.Now().Add(-20 * time.Second)}

	if got := c.remaining(time.Now()); got != 40*time.Second {
		t.Errorf("%s left, want 40s", got)
	}
}

func TestARunningTimerNeverGoesPastZero(t *testing.T) {
	c := &timer{
		total:  time.Minute,
		left:   time.Minute,
		at:     time.Now().Add(-2 * time.Minute),
		active: true,
	}

	if got := c.remaining(time.Now()); got != 0 {
		t.Errorf("%s left, want 0", got)
	}
}

func TestTheSoonestRunningTimerIsTheOneShown(t *testing.T) {
	now := time.Now()
	ts := New(Options{})
	ts.held = map[string]*timer{
		"long":  {name: "pasta", left: 10 * time.Minute, at: now, active: true},
		"short": {name: "eggs", left: 2 * time.Minute, at: now, active: true},
	}

	if got := ts.soonest(now); got == nil || got.name != "eggs" {
		t.Errorf("showing %v, want eggs", got)
	}
}

func TestTheCardShowsARunningTimerFirstThenAPausedOne(t *testing.T) {
	now := time.Now()
	ts := New(Options{})
	ts.held = map[string]*timer{
		"pasta": {name: "pasta", left: 10 * time.Minute, at: now, active: true},
		"eggs":  {name: "eggs", left: 2 * time.Minute, at: now},
	}
	if c := ts.Now(); c.ID != "pasta" || c.Paused || !c.Showing {
		t.Errorf("card %+v, want running pasta", c)
	}

	ts.held = map[string]*timer{
		"eggs": {name: "eggs", left: 2 * time.Minute, at: now, first: now},
		"rice": {name: "rice", left: 5 * time.Minute, at: now, first: now.Add(time.Second)},
	}
	ts.failed["eggs"] = true
	if c := ts.Now(); c.ID != "eggs" || !c.Paused || !c.Failed || !c.Showing ||
		c.Left != 2*time.Minute {
		t.Errorf("card %+v, want the oldest paused timer, eggs, marked failed", c)
	}
}

func TestAPausedTimerIsNotShownEvenWhenItIsTheSoonest(t *testing.T) {
	now := time.Now()
	ts := New(Options{})
	ts.held = map[string]*timer{
		"running": {name: "pasta", left: 10 * time.Minute, at: now, active: true},
		"paused":  {name: "eggs", left: 2 * time.Minute, at: now},
	}

	if got := ts.soonest(now); got == nil || got.name != "pasta" {
		t.Errorf("showing %v, want pasta", got)
	}

	ts.held = map[string]*timer{"paused": {name: "eggs", left: 2 * time.Minute, at: now}}
	if got := ts.soonest(now); got != nil {
		t.Errorf("showing %v, want nothing", got)
	}
}

func TestACancelledTimerIsForgotten(t *testing.T) {
	ts := New(Options{})
	ts.Event(started("kettle", 180))

	if len(ts.held) != 1 {
		t.Fatalf("holding %d timers, want 1", len(ts.held))
	}

	ts.Event(esphome.TimerEvent{
		Type:    api.VoiceAssistantTimerEvent_VOICE_ASSISTANT_TIMER_CANCELLED,
		TimerID: "kettle",
	})
	if len(ts.held) != 0 {
		t.Errorf("holding %d timers, want none", len(ts.held))
	}
}

func TestAFinishedTimerRingsUntilItIsStopped(t *testing.T) {
	ts := New(Options{})
	t.Cleanup(func() { ts.Stop() })

	ts.Event(started("kettle", 180))
	ts.Event(esphome.TimerEvent{
		Type:    api.VoiceAssistantTimerEvent_VOICE_ASSISTANT_TIMER_FINISHED,
		TimerID: "kettle",
		Name:    "kettle",
	})

	if !ts.Ringing() {
		t.Fatal("not ringing")
	}
	if len(ts.held) != 0 {
		t.Errorf(
			"holding %d timers, want none: a finished timer is gone at both ends",
			len(ts.held),
		)
	}
	if !ts.Stop() {
		t.Error("Stop reported nothing to stop")
	}

	for range 100 {
		if !ts.Ringing() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Error("still ringing after being stopped")
}

func TestWhatIsCountingDownIsNamedSoonestFirst(t *testing.T) {
	ts := New(Options{})
	ts.Event(started("pasta", 600))
	ts.Event(started("eggs", 240))

	if got := ts.names.Get(); got != "eggs, pasta" {
		t.Errorf("naming %q, want %q", got, "eggs, pasta")
	}

	ts.Event(esphome.TimerEvent{
		Type:    api.VoiceAssistantTimerEvent_VOICE_ASSISTANT_TIMER_CANCELLED,
		TimerID: "eggs",
	})
	if got := ts.names.Get(); got != "pasta" {
		t.Errorf("naming %q, want %q", got, "pasta")
	}
}

func TestAnUnnamedTimerStillHasSomethingToCallIt(t *testing.T) {
	ts := New(Options{})
	e := started("kettle", 180)
	e.Name = ""
	ts.Event(e)

	if got := ts.names.Get(); got != "Timer" {
		t.Errorf("naming %q, want %q", got, "Timer")
	}
}

func TestStopSaysWhenThereWasNothingRinging(t *testing.T) {
	ts := New(Options{})
	ts.Event(started("kettle", 180))

	if ts.Stop() {
		t.Error("Stop claimed to have silenced a timer that was still running")
	}
}

func TestForgettingLeavesARingingTimerAlone(t *testing.T) {
	ts := New(Options{})
	t.Cleanup(func() { ts.Stop() })

	ts.Event(started("pasta", 600))
	ts.Event(esphome.TimerEvent{
		Type:    api.VoiceAssistantTimerEvent_VOICE_ASSISTANT_TIMER_FINISHED,
		TimerID: "kettle",
		Name:    "kettle",
	})
	ts.Forget()

	if len(ts.held) != 0 {
		t.Errorf("holding %d timers, want none", len(ts.held))
	}
	if !ts.Ringing() {
		t.Error("stopped ringing")
	}
}

func started(id string, seconds uint32) esphome.TimerEvent {
	return esphome.TimerEvent{
		Type:         api.VoiceAssistantTimerEvent_VOICE_ASSISTANT_TIMER_STARTED,
		TimerID:      id,
		Name:         id,
		TotalSeconds: seconds,
		SecondsLeft:  seconds,
		IsActive:     true,
	}
}

type shown struct {
	left, total time.Duration
	cleared     int
}

func (s *shown) Show(left, total time.Duration) { s.left, s.total = left, total }
func (s *shown) Clear()                         { s.cleared++ }

func TestTheCountdownFollowsTheSoonestTimerAndClearsWhenNoneRun(t *testing.T) {
	var s shown
	ts := New(Options{Countdown: &s})

	ts.Event(started("pasta", 600))
	ts.Event(started("eggs", 240))
	if s.total != 240*time.Second {
		t.Errorf("counting down %s, want 4m0s", s.total)
	}

	ts.Forget()
	if s.cleared == 0 {
		t.Error("the countdown was not cleared once nothing was running")
	}
}

func TestTheAlarmIsReleasedWhenTheRingingStops(t *testing.T) {
	var released atomic.Bool
	ts := New(Options{Alarm: func() func() { return func() { released.Store(true) } }})

	ts.Event(esphome.TimerEvent{
		Type:    api.VoiceAssistantTimerEvent_VOICE_ASSISTANT_TIMER_FINISHED,
		TimerID: "kettle",
	})
	ts.Stop()

	for range 100 {
		if released.Load() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Error("the alarm was never released")
}

type house struct {
	heard  chan string
	refuse error
	hold   chan struct{}
	next   atomic.Int32
	listed []Listed
}

func newHouse() *house { return &house{heard: make(chan string, 16)} }

func (h *house) StartTimer(_ context.Context, node, name string, d time.Duration) (string, error) {
	id := fmt.Sprintf("ha-%d", h.next.Add(1))
	h.heard <- fmt.Sprintf("start %s %s %s as %s", node, name, d, id)
	return id, h.refuse
}

func (h *house) ListTimers(_ context.Context, node string) ([]Listed, error) {
	h.heard <- "list " + node
	return h.listed, h.refuse
}

func (h *house) PauseTimer(_ context.Context, id string) error {
	if h.hold != nil {
		<-h.hold
	}
	h.heard <- "pause " + id
	return h.refuse
}

func (h *house) ResumeTimer(_ context.Context, id string) error {
	h.heard <- "resume " + id
	return h.refuse
}

func (h *house) CancelTimer(_ context.Context, id string) error {
	h.heard <- "cancel " + id
	return h.refuse
}

func (h *house) next1(t *testing.T) string {
	t.Helper()
	select {
	case s := <-h.heard:
		return s
	case <-time.After(2 * time.Second):
		t.Fatal("Home Assistant was never called")
		return ""
	}
}

func homed(h *house) *Timers {
	return New(Options{Home: h, Node: func() string { return "kitchen" }})
}

func TestARecipeTimerIsStartedInHomeAssistant(t *testing.T) {
	h := newHouse()
	homed(h).Count("step", "Simmer", 90*time.Second)
	if got := h.next1(t); got != "start kitchen Simmer 1m30s as ha-1" {
		t.Errorf("heard %q", got)
	}
}

func TestRestartingARecipeTimerLeavesOnlyTheNewOne(t *testing.T) {
	h := newHouse()
	ts := homed(h)
	ts.Count("step", "Rest", time.Hour)
	ts.Count("step", "Rest", 2*time.Hour)

	var heard []string
	for {
		s := h.next1(t)
		heard = append(heard, s)
		if strings.Contains(s, " 2h0m0s ") {
			break
		}
	}
	for _, s := range heard {
		if !strings.HasPrefix(s, "start ") || strings.Contains(s, " 2h0m0s ") {
			continue
		}
		id := s[strings.LastIndex(s, " ")+1:]
		if !slices.Contains(heard, "cancel "+id) {
			t.Errorf("the first timer %s was left running: %q", id, heard)
		}
	}
}

func TestPauseResumeAndCancelReachHomeAssistant(t *testing.T) {
	h := newHouse()
	ts := homed(h)
	ts.Pause("a")
	ts.Resume("b")
	ts.Cancel("c")
	heard := []string{h.next1(t), h.next1(t), h.next1(t)}
	slices.Sort(heard)
	if want := []string{"cancel c", "pause a", "resume b"}; !slices.Equal(heard, want) {
		t.Errorf("heard %q, want %q", heard, want)
	}
}

func TestRecoveringTakesHomeAssistantsTimers(t *testing.T) {
	h := newHouse()
	h.listed = []Listed{
		{ID: "pasta", Name: "Pasta", Total: 10 * time.Minute, Left: 4 * time.Minute},
		{ID: "eggs", Name: "Eggs", Total: 6 * time.Minute, Left: 2 * time.Minute, Paused: true},
	}
	ts := homed(h)
	ts.Event(started("gone", 300))

	ts.Recover()
	if got := h.next1(t); got != "list kitchen" {
		t.Fatalf("heard %q", got)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		all := ts.Now().All
		if len(all) == 2 && all[0].ID == "pasta" && all[1].ID == "eggs" && all[1].Paused &&
			all[1].Left == 2*time.Minute {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Errorf("recovered %+v, want pasta then paused eggs and nothing else", ts.Now().All)
}

func TestAKeyNeverWaitsForHomeAssistant(t *testing.T) {
	h := newHouse()
	h.hold = make(chan struct{})
	ts := homed(h)

	begun := time.Now()
	ts.Pause("pasta")
	if took := time.Since(begun); took > 100*time.Millisecond {
		t.Errorf("the key waited %s for Home Assistant", took)
	}
	close(h.hold)
	if got := h.next1(t); got != "pause pasta" {
		t.Errorf("heard %q", got)
	}
}

func TestARefusedKeyMarksItsTimer(t *testing.T) {
	h := newHouse()
	h.refuse = errors.New("no such action")
	ts := homed(h)
	ts.Event(started("pasta", 600))
	ts.Event(started("eggs", 240))

	ts.Pause("pasta")
	h.next1(t)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		all := ts.Now().All
		if all[0].Failed && !all[1].Failed {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Errorf("the refused timer was not marked: %+v", ts.Now().All)
}

func TestASilentRingShowsWithoutTheAlarm(t *testing.T) {
	var sounded atomic.Bool
	ts := New(Options{
		Alarm: func() func() { sounded.Store(true); return func() {} },
		Chime: func() time.Duration { sounded.Store(true); return 0 },
	})

	ts.RingSilently()
	if !ts.Now().Ringing {
		t.Fatal("not ringing")
	}
	time.Sleep(20 * time.Millisecond)
	if !ts.Stop() {
		t.Error("Stop reported nothing to stop")
	}
	if sounded.Load() {
		t.Error("a silent ring sounded the alarm")
	}
}
