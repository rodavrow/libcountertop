package turndial

import (
	"math"
	"testing"
)

func TestAQuarterTurnIsAQuarterOfTheSteps(t *testing.T) {
	steps, left := Turned(0, math.Pi/2, 60, 0)
	if steps != 15 || math.Abs(left) > 1e-9 {
		t.Errorf("a quarter turn = %d steps, %v left; want 15, 0", steps, left)
	}
	if steps, _ := Turned(math.Pi/2, 0, 60, 0); steps != -15 {
		t.Errorf("a quarter turn back = %d steps, want -15", steps)
	}
}

func TestTurningAcrossTheSeamIsAShortTurn(t *testing.T) {
	// Just past the left end of atan2's range back round to just before it.
	from, to := math.Pi-0.05, -math.Pi+0.05
	steps, left := Turned(from, to, 60, 0)
	turned := float64(steps) + left
	if want := 0.1 / (2 * math.Pi) * 60; math.Abs(turned-want) > 1e-9 {
		t.Errorf("turning across the seam = %v steps, want %v", turned, want)
	}
}

func TestSmallMovesAddUp(t *testing.T) {
	carry, total := 0.0, 0
	for i := 0; i < 100; i++ {
		var steps int
		steps, carry = Turned(float64(i)*0.01, float64(i+1)*0.01, 60, carry)
		total += steps
	}
	turned := 1.0 / (2 * math.Pi) * 60
	if want := int(turned); total != want {
		t.Errorf("a hundred small moves = %d steps, want %d", total, want)
	}
}

func TestADialStopsAtItsEnds(t *testing.T) {
	d := &Dial{Least: 0, Most: 1439, PerTurn: 60}
	d.Set(5)
	d.Add(-10)
	if got := d.Get(); got != 0 {
		t.Errorf("below the least = %d, want 0", got)
	}
	d.Set(5000)
	if got := d.Get(); got != 1439 {
		t.Errorf("past the most = %d, want 1439", got)
	}
}

func TestAWrappingDialGoesRoundMidnight(t *testing.T) {
	d := &Dial{Least: 0, Most: 1439, PerTurn: 60, Wrap: true}
	d.Set(23*60 + 50)
	d.Add(20)
	if got := d.Get(); got != 10 {
		t.Errorf("23:50 and 20 minutes = %d, want 10 (00:10)", got)
	}
	d.Add(-30)
	if got := d.Get(); got != 23*60+40 {
		t.Errorf("00:10 less 30 minutes = %d, want 23:40", got)
	}
}

func TestDraggingTurnsTheDial(t *testing.T) {
	d := &Dial{Least: 0, Most: 1439, PerTurn: 60}
	d.Set(50)
	d.press(0, -100) // the top
	if !d.move(100, 0) {
		t.Fatal("a quarter turn moved nothing")
	}
	if got := d.Get(); got != 65 {
		t.Errorf("50 and a quarter turn = %d, want 65", got)
	}
	d.down = false
	if d.move(0, 100) {
		t.Error("the dial turned with no finger on it")
	}
}

func TestATouchPanTurnsTheDialAndHoldsOffTheMouse(t *testing.T) {
	d := &Dial{Least: 0, Most: 1439, PerTurn: 60}
	d.Set(0)
	d.touch(true)
	d.press(0, -100)
	if !d.isTouching() {
		t.Fatal("a pan under way does not hold off the mouse")
	}
	if !d.move(0, 100) {
		t.Fatal("half a turn of a pan moved nothing")
	}
	if got := d.Get(); got != 30 {
		t.Errorf("half a turn = %d, want 30", got)
	}
	d.touch(false)
	d.release()
	if d.isTouching() || d.move(100, 0) {
		t.Error("the dial still turns after the pan ended")
	}
}
