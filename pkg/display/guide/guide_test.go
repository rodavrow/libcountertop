package guide

import (
	"testing"
	"time"
)

func at(clock string) time.Time {
	t, _ := time.Parse(time.RFC3339, "2026-11-04T"+clock+":00Z")
	return t
}

func programme(title, from, to string) Programme {
	return Programme{Title: title, Start: at(from), End: at(to)}
}

func TestTheWindowStartsOnTheHalfHour(t *testing.T) {
	if got := windowAt(at("15:47"), 150).from; !got.Equal(at("15:30")) {
		t.Errorf("window starts %v, want 15:30", got)
	}
}

func TestBlocksSpanTheirTimeAndLeaveGaps(t *testing.T) {
	g := windowAt(at("15:10"), 150)
	got := g.blocks([]Programme{
		programme("Late", "16:30", "17:00"),
		programme("Now", "14:30", "15:30"),
		programme("Next", "15:30", "16:00"),
		programme("Broken", "16:00", "15:00"),
		programme("Gone", "13:00", "14:00"),
	}, at("15:10"))
	want := []struct {
		title      string
		gap, width float32
		now        bool
	}{
		{"Now", 0, 30, true},
		{"Next", 0, 30, false},
		{"Late", 30, 30, false},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d blocks, want %d: %+v", len(got), len(want), got)
	}
	for i, w := range want {
		b := got[i]
		if b.programme.Title != w.title || b.gap != w.gap || b.width != w.width || b.now != w.now {
			t.Errorf("block %d = %s gap %v width %v now %v, want %+v",
				i, b.programme.Title, b.gap, b.width, b.now, w)
		}
	}
}

func TestABlockPastTheWindowIsCut(t *testing.T) {
	g := windowAt(at("15:00"), 150)
	got := g.blocks([]Programme{programme("Movie", "16:00", "19:00")}, at("15:00"))
	if len(got) != 1 || got[0].gap != 60 || got[0].width != 90 {
		t.Errorf("blocks %+v, want gap 60 width 90", got)
	}
}

func TestOverlappingProgrammesDoNotOverlapOnScreen(t *testing.T) {
	g := windowAt(at("15:00"), 150)
	got := g.blocks([]Programme{
		programme("First", "15:00", "16:00"),
		programme("Overlap", "15:30", "16:30"),
	}, at("15:00"))
	if len(got) != 2 || got[1].gap != 0 || got[1].width != 30 {
		t.Errorf("blocks %+v, want the second to start where the first ends", got)
	}
}

func TestOnFindsTheProgrammeAiringNow(t *testing.T) {
	list := []Programme{programme("Before", "14:00", "15:00"), programme("Now", "15:00", "16:00")}
	if p, ok := On(list, at("15:20")); !ok || p.Title != "Now" {
		t.Errorf("On = %q %v, want Now", p.Title, ok)
	}
	if _, ok := On(list, at("16:00")); ok {
		t.Error("On found a programme after the last one ended")
	}
}
