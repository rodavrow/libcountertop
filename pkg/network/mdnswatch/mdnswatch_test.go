package mdnswatch

import (
	"net/netip"
	"testing"
	"time"
)

func entry(instance string, at time.Time, text ...string) Entry {
	return Entry{
		Instance: instance,
		Host:     instance + ".local",
		Port:     10001,
		Addrs:    []netip.Addr{netip.MustParseAddr("10.0.0.2")},
		Text:     text,
		Seen:     at,
	}
}

func TestANewInstanceIsFoundOnceAndAChangeIsReported(t *testing.T) {
	w := New("_test._tcp")
	var found, changed int
	w.Found.Listen(func(Entry) { found++ })
	w.Changed.Listen(func(Entry) { changed++ })
	now := time.Now()

	w.saw(entry("a", now, "g=8|x"))
	w.saw(entry("a", now.Add(time.Second), "g=8|x"))
	if found != 1 || changed != 0 {
		t.Fatalf("found %d changed %d after a repeat, want 1 and 0", found, changed)
	}
	w.saw(entry("a", now.Add(2*time.Second), "g=9|x"))
	if changed != 1 {
		t.Errorf("changed %d after the text changed, want 1", changed)
	}
}

func TestAnInstanceUnseenForSixSweepsIsLost(t *testing.T) {
	w := New("_test._tcp")
	var lost []string
	w.Lost.Listen(func(e Entry) { lost = append(lost, e.Instance) })
	start := time.Now()

	w.saw(entry("old", start.Add(-missed*every-time.Second)))
	w.saw(entry("fresh", start.Add(-time.Minute)))
	w.finish(start)

	if len(lost) != 1 || lost[0] != "old" {
		t.Errorf("lost %v, want [old]", lost)
	}
	if _, ok := w.Find("fresh"); !ok {
		t.Error("the fresh instance was dropped")
	}
}

func TestRecentHoldsOnlyWhatTheLastSweepSaw(t *testing.T) {
	w := New("_test._tcp")
	start := time.Now()
	w.saw(entry("before", start.Add(-time.Minute)))
	w.finish(start)
	w.saw(entry("during", start.Add(time.Second)))

	recent := w.Recent()
	if len(recent) != 1 || recent[0].Instance != "during" {
		t.Errorf("recent %v, want only during", recent)
	}
	if len(w.Entries()) != 2 {
		t.Errorf("entries %d, want 2", len(w.Entries()))
	}
}

func TestTouchKeepsAnInstance(t *testing.T) {
	w := New("_test._tcp")
	start := time.Now()
	w.saw(entry("a", start.Add(-missed*every-time.Second)))
	w.Touch("a")
	w.finish(start)
	if _, ok := w.Find("a"); !ok {
		t.Error("a touched instance was dropped")
	}
}
