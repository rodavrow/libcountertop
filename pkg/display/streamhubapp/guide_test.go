package streamhubapp

import (
	"testing"
	"time"

	"github.com/ygelfand/libcountertop/pkg/media/streamhub"
)

func clockAt(h, m int) time.Time { return time.Date(2026, 11, 30, h, m, 0, 0, time.UTC) }

func TestTheWindowStartsOnAHalfHour(t *testing.T) {
	g := windowAt(clockAt(20, 47), 900)
	if !g.from.Equal(clockAt(20, 30)) || !g.to().Equal(clockAt(23, 0)) {
		t.Errorf("window %v to %v", g.from, g.to())
	}
	if x := g.x(clockAt(21, 45)); x != 450 {
		t.Errorf("the middle of the window is at %v, want 450", x)
	}
}

func TestBlocksAreClippedToTheWindow(t *testing.T) {
	g := windowAt(clockAt(20, 30), 900)
	got := g.blocks([]streamhub.Event{
		{Title: "Before", Start: clockAt(19, 0), End: clockAt(20, 30)},
		{Title: "Straddles the start", Start: clockAt(20, 0), End: clockAt(21, 0)},
		{Title: "Inside", Start: clockAt(21, 30), End: clockAt(22, 0)},
		{Title: "Straddles the end", Start: clockAt(22, 30), End: clockAt(23, 30)},
		{Title: "After", Start: clockAt(23, 0), End: clockAt(23, 30)},
	}, clockAt(20, 40))
	if len(got) != 3 {
		t.Fatalf("%d blocks, want 3: %+v", len(got), got)
	}
	first, inside, last := got[0], got[1], got[2]
	if first.gap != 0 || first.width != 180 || !first.now {
		t.Errorf("the first block: %+v", first)
	}
	if inside.gap != 180 || inside.width != 180 || inside.now {
		t.Errorf("the inside block: %+v", inside)
	}
	if last.gap != 180 || last.width != 180 {
		t.Errorf("the last block: %+v", last)
	}
}

func TestAnEmptyScheduleHasNoBlocks(t *testing.T) {
	if got := windowAt(clockAt(20, 0), 900).blocks(nil, clockAt(20, 0)); len(got) != 0 {
		t.Errorf("got %+v", got)
	}
}

func TestEarlierStopsAtNowAndLaterAtAWeek(t *testing.T) {
	if got := shifted(0, -1); got != 0 {
		t.Errorf("earlier than now is %v", got)
	}
	if got := shifted(0, 1); got != guideStep {
		t.Errorf("one later is %v, want %v", got, guideStep)
	}
	if got := shifted(guideAhead, 1); got != guideAhead {
		t.Errorf("later than a week is %v", got)
	}
}
