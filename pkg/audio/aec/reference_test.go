package aec

import (
	"testing"
	"time"
)

func TestTheRingGivesBackWhatWasCommitted(t *testing.T) {
	r := NewRing(8)
	r.Commit(10, []int16{1, 2, 3, 4})
	got := make([]int16, 2)
	if !r.Read(11, got) || got[0] != 2 || got[1] != 3 {
		t.Errorf("read %v", got)
	}
	if r.Read(13, got) {
		t.Error("read past what was committed")
	}
	r.Commit(14, []int16{5, 6, 7, 8, 9, 10})
	if r.Read(10, got) {
		t.Error("read what the ring has already written over")
	}
}

func TestAlignLocksOnTheMedianOffset(t *testing.T) {
	a := Align{Rate: 48000}
	now := time.Now()
	for i := range estimates {
		skew := int64(0)
		if i%10 == 0 {
			skew = 500
		}
		a.Observe(1000, now, uint64(5000+skew), now)
	}
	if !a.Locked() || a.Offset() != 4000 {
		t.Fatalf("locked %v at %d, want 4000", a.Locked(), a.Offset())
	}
	from, ok := a.Start(2000)
	if want := uint64(2000 + 4000 - 48000/500); !ok || from != want {
		t.Errorf("start %d, want %d", from, want)
	}
}

func TestAStaleAnchorUnlocks(t *testing.T) {
	a := Align{Rate: 48000}
	now := time.Now()
	a.Observe(1000, now, 5000, now)
	a.Observe(1000, now, 5000, now.Add(-time.Second))
	if a.Locked() {
		t.Error("an anchor a second old kept the lock")
	}
}
