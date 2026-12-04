package callvideo

import (
	"testing"

	display "github.com/ygelfand/libcountertop/pkg/display/geometry"
	"github.com/ygelfand/libcountertop/pkg/display/surface"
)

type noHelper struct{}

func (noHelper) Helper() *surface.Client          { return nil }
func (noHelper) Orientation() display.Orientation { return display.Orientation(0) }
func (noHelper) Native() (int, int)               { return 1280, 800 }

func TestAPlacedStreamFitsInsideItsBox(t *testing.T) {
	s := NewStream(noHelper{}, surface.AVC, 940, -3)
	s.l.size = Size{Width: 512, Height: 512}
	box := display.Rect{X: 100, Y: 50, W: 400, H: 300}

	s.Place(box, 6)

	got, ok := s.Fitted(1280, 800)
	if !ok || !inside(got, box) || got.H != box.H {
		t.Fatalf("fitted %+v (ok %v), want the height of %+v", got, ok, box)
	}
}

func TestHidingAStreamKeepsItsPlace(t *testing.T) {
	s := NewStream(noHelper{}, surface.AVC, 940, -3)
	s.l.size = Size{Width: 512, Height: 512}
	box := display.Rect{X: 10, Y: 10, W: 200, H: 200}
	s.Place(box, -3)

	s.Hide()

	if !s.l.hidden {
		t.Error("the stream is not hidden")
	}
	if got, _ := s.Fitted(1280, 800); got != box {
		t.Errorf("hidden stream moved to %+v", got)
	}
	s.Place(box, 6)
	if s.l.hidden || s.l.z != 6 {
		t.Error("placing the stream again leaves it hidden")
	}
}

func TestACoveringStreamFillsItsBoxAndCropsTheOverflowEvenly(t *testing.T) {
	s := NewStream(noHelper{}, surface.AVC, 950, 1)
	s.l.size = Size{Width: 1280, Height: 720}
	box := display.Rect{W: 1280, H: 800}
	s.Cover(true)

	s.Place(box, 1)

	got, _ := s.Fitted(1280, 800)
	if want := (display.Rect{X: -71, Y: 0, W: 1422, H: 800}); got != want {
		t.Errorf("covering stream at %+v, want %+v", got, want)
	}
}

func TestACoveringStreamCropsATallPictureAboveAndBelow(t *testing.T) {
	s := NewStream(noHelper{}, surface.AVC, 950, 1)
	s.l.size = Size{Width: 720, Height: 1280}
	box := display.Rect{X: 10, Y: 20, W: 800, H: 1280}
	s.Cover(true)

	s.Place(box, 1)

	got, _ := s.Fitted(800, 1280)
	if want := (display.Rect{X: 10, Y: -51, W: 800, H: 1422}); got != want {
		t.Errorf("covering stream at %+v, want %+v", got, want)
	}
}

func TestAStreamOfTheBoxShapeIsPlacedTheSameCoveringOrNot(t *testing.T) {
	s := NewStream(noHelper{}, surface.AVC, 950, 1)
	s.l.size = Size{Width: 640, Height: 400}
	box := display.Rect{W: 1280, H: 800}
	s.Cover(true)

	s.Place(box, 1)

	if got, _ := s.Fitted(1280, 800); got != box {
		t.Errorf("covering stream at %+v, want %+v", got, box)
	}
}

func TestTurningCoverOffFitsTheStreamInsideItsBoxAgain(t *testing.T) {
	s := NewStream(noHelper{}, surface.AVC, 950, 1)
	s.l.size = Size{Width: 1280, Height: 720}
	box := display.Rect{W: 1280, H: 800}
	s.Cover(true)
	s.Place(box, 1)

	s.Cover(false)

	got, _ := s.Fitted(1280, 800)
	if want := (display.Rect{X: 0, Y: 40, W: 1280, H: 720}); got != want {
		t.Errorf("fitted stream at %+v, want %+v", got, want)
	}
}
