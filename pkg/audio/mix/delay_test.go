package mix

import (
	"testing"
	"time"
)

func TestADelayHoldsSamplesBack(t *testing.T) {
	var d Delay[int16]
	d.Set(4)
	first := []int16{1, 2, 3, 4, 5, 6}
	d.Run(first)
	second := []int16{7, 8, 9}
	d.Run(second)
	if want := []int16{0, 0, 0, 0, 1, 2}; !equal(first, want) {
		t.Errorf("first %v, want %v", first, want)
	}
	if want := []int16{3, 4, 5}; !equal(second, want) {
		t.Errorf("second %v, want %v", second, want)
	}
}

func TestChangingTheDelayKeepsWhatIsHeld(t *testing.T) {
	var d Delay[int16]
	d.Set(4)
	d.Run([]int16{1, 2, 3, 4})

	d.Set(2)
	out := []int16{5, 6}
	d.Run(out)
	if want := []int16{3, 4}; !equal(out, want) {
		t.Errorf("shorter: %v, want the newest held %v", out, want)
	}

	d.Set(4)
	out = []int16{7, 8, 9, 10}
	d.Run(out)
	if want := []int16{0, 0, 5, 6}; !equal(out, want) {
		t.Errorf("longer: %v, want a gap then %v", out, want)
	}
}

func TestNoDelayPassesThrough(t *testing.T) {
	var d Delay[float32]
	s := []float32{1, 2}
	d.Run(s)
	if s[0] != 1 || s[1] != 2 {
		t.Errorf("%v", s)
	}
}

func TestDelaysRoundDownToTheStepAndKeepChannelsTogether(t *testing.T) {
	if got := DelaySamples(158*time.Millisecond, 48000, 2); got != 150*48*2 {
		t.Errorf("158 ms came out as %d samples", got)
	}
	if got := DelaySamples(-time.Second, 48000, 2); got != 0 {
		t.Errorf("a negative delay came out as %d samples", got)
	}
}

func equal(a, b []int16) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
