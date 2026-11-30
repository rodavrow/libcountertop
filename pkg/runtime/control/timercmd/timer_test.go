package timercmd

import (
	"bytes"
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ygelfand/libcountertop/pkg/assistant/timer"
)

type clock struct {
	card  timer.Card
	asked []string
}

func (c *clock) Now() timer.Card { return c.card }
func (c *clock) Start(_ context.Context, name string, d time.Duration) error {
	c.asked = append(c.asked, "start "+name+" "+d.String())
	return nil
}
func (c *clock) Pause(id string)  { c.asked = append(c.asked, "pause "+id) }
func (c *clock) Resume(id string) { c.asked = append(c.asked, "resume "+id) }
func (c *clock) Cancel(id string) { c.asked = append(c.asked, "cancel "+id) }
func (c *clock) Stop() bool       { c.asked = append(c.asked, "stop"); return true }
func (c *clock) Ring()            { c.asked = append(c.asked, "ring") }
func (c *clock) RingSilently()    { c.asked = append(c.asked, "ring silent") }

func run(t *testing.T, c *clock, args ...string) string {
	t.Helper()
	cmd := command(func() Timers { return c })
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs(args)
	if err := cmd.Execute(); err != nil {
		t.Fatalf("%v: %v", args, err)
	}
	return out.String()
}

func TestDurationsReadAsSecondsOrGoDurations(t *testing.T) {
	for in, want := range map[string]time.Duration{"90": 90 * time.Second, "5m": 5 * time.Minute, "1h30m": 90 * time.Minute} {
		if got, err := Duration(in); err != nil || got != want {
			t.Errorf("Duration(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
	for _, bad := range []string{"0", "-3", "soon", "500ms"} {
		if _, err := Duration(bad); err == nil {
			t.Errorf("Duration(%q) accepted", bad)
		}
	}
}

func TestATimerIsFoundByIDOrUniqueName(t *testing.T) {
	c := timer.Card{
		All: []timer.Entry{
			{ID: "01A", Name: "Pasta"},
			{ID: "01B", Name: "Timer"},
			{ID: "01C", Name: "Timer"},
		},
	}
	if e, err := Find(c, "01B"); err != nil || e.ID != "01B" {
		t.Errorf("by id: %+v %v", e, err)
	}
	if e, err := Find(c, "pasta"); err != nil || e.ID != "01A" {
		t.Errorf("by name: %+v %v", e, err)
	}
	if _, err := Find(c, "Timer"); err == nil || !strings.Contains(err.Error(), "use the id") {
		t.Errorf("an ambiguous name was accepted: %v", err)
	}
	if _, err := Find(c, "eggs"); err == nil {
		t.Error("an unknown timer was accepted")
	}
}

func TestTheCommandsReachTheTimers(t *testing.T) {
	c := &clock{
		card: timer.Card{
			All: []timer.Entry{{ID: "01A", Name: "Pasta", Left: time.Minute, Of: 5 * time.Minute}},
		},
	}
	if out := run(t, c, "list"); !strings.Contains(out, `01A "Pasta" 1:00 of 5:00 running`) {
		t.Errorf("list printed %q", out)
	}
	run(t, c, "start", "5m", "Tea", "leaves")
	run(t, c, "pause", "pasta")
	run(t, c, "resume", "01A")
	run(t, c, "cancel", "Pasta")
	run(t, c, "ring")
	run(t, c, "ring", "silent")
	run(t, c, "stop")
	want := []string{
		"start Tea leaves 5m0s", "pause 01A", "resume 01A", "cancel 01A",
		"ring", "ring silent", "stop",
	}
	if !slices.Equal(c.asked, want) {
		t.Errorf("asked %q, want %q", c.asked, want)
	}
}
