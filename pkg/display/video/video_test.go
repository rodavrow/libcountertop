package video

import (
	"bytes"
	"image"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ygelfand/libcountertop/pkg/display/geometry"
	"github.com/ygelfand/libcountertop/pkg/display/surface"
)

var hd = image.Pt(1920, 1080)

func TestAKeyframeNamesItsFormat(t *testing.T) {
	avc := []byte{
		0x67, 0x42, 0xc0, 0x0a, 0xd9, 0x04, 0x26, 0xc0, 0x44, 0x00, 0x00, 0x03,
		0x00, 0x04, 0x00, 0x00, 0x03, 0x00, 0x50, 0x3c, 0x48, 0x99, 0x20,
	}
	hevc := []byte{
		0x42, 0x01, 0x01, 0x02, 0x20, 0x00, 0x00, 0x03, 0x00, 0x90, 0x00, 0x00, 0x03, 0x00,
		0x00, 0x03, 0x00, 0x1e, 0xa0, 0x20, 0x81, 0x04, 0xd9, 0x65, 0x66, 0x92, 0x4c, 0xaf,
		0x01, 0x68, 0x08, 0x00, 0x00, 0x03, 0x00, 0x08, 0x00, 0x00, 0x03, 0x00, 0x50, 0x40,
	}
	frame := func(nal []byte) []byte {
		return slices.Concat(
			[]byte{0, 0, 0, 1, 0x09, 0xf0, 0, 0, 0, 1},
			nal,
			[]byte{0, 0, 1, 0x65, 0x88},
		)
	}
	for _, c := range []struct {
		codec uint32
		data  []byte
		want  string
	}{
		{surface.AVC, frame(avc), "H.264 Baseline level 1.0"},
		{surface.HEVC, frame(hevc), "HEVC Main 10 level 1.0 10-bit"},
		{surface.VP9, []byte{0x82}, "VP9"},
	} {
		if got := describe(c.codec, c.data); !strings.HasPrefix(got, c.want) {
			t.Errorf("described %q, want it to start %q", got, c.want)
		}
	}
	if got := describe(surface.AVC, []byte{0, 0, 1, 0x65, 0x88}); got != "" {
		t.Errorf("a frame without an SPS described as %q", got)
	}
}

func TestAnMPEG4KeyframeSplitsIntoHeaderAndPicture(t *testing.T) {
	head := []byte{
		0,
		0,
		1,
		0xb0,
		0x03,
		0,
		0,
		1,
		0xb5,
		0x0b,
		0,
		0,
		1,
		0,
		0,
		0,
		1,
		0x20,
		0x00,
		0x06,
		0x84,
	}
	picture := []byte{0, 0, 1, 0xb6, 0x10, 0x60, 0x4b}
	got, rest := mpeg4Header(surface.MPEG4, slices.Concat(head, picture))
	if !bytes.Equal(got, head) || !bytes.Equal(rest, picture) {
		t.Errorf("split into % x and % x, want the headers then the picture", got, rest)
	}
	if got, rest := mpeg4Header(surface.MPEG4, picture); got != nil || !bytes.Equal(rest, picture) {
		t.Errorf("a frame that starts with its picture split off % x", got)
	}
	if got, _ := mpeg4Header(surface.AVC, slices.Concat(head, picture)); got != nil {
		t.Errorf("an H.264 frame split off % x", got)
	}
}

func TestAnH264LevelAboveTheMostIsCapped(t *testing.T) {
	frame := []byte{
		0, 0, 0, 1, 0x09, 0xf0,
		0, 0, 0, 1, 0x67, 0x64, 0x00, 42, 0xac,
		0, 0, 0, 1, 0x68, 0xee,
		0, 0, 1, 0x65, 0x88, 42, 42,
	}
	want := bytes.Clone(frame)
	want[13] = maxH264Level
	capH264Level(frame)
	if !bytes.Equal(frame, want) {
		t.Errorf("frame % x, want % x", frame, want)
	}
	low := []byte{0, 0, 0, 1, 0x67, 0x64, 0x00, 40, 0xac}
	kept := bytes.Clone(low)
	if capH264Level(low); !bytes.Equal(low, kept) {
		t.Errorf("a level under the most changed to % x", low)
	}
}

func TestANewPictureSizeIsPlacedThroughTheOpenLayer(t *testing.T) {
	x, y, m, at := placement(
		geometry.Rotate0,
		1280,
		800,
		image.Pt(1280, 800),
		image.Pt(1066, 800),
		0,
	)
	if x != 107 || y != 0 || m != (surface.Matrix{DsDx: 1066.0 / 1280, DsDy: 1}) {
		t.Errorf("position %v,%v matrix %+v", x, y, m)
	}
	if at != (geometry.Rect{X: 107, Y: 0, W: 1066, H: 800}) {
		t.Errorf("at %+v, want the 4:3 picture pillarboxed", at)
	}
}

func TestAFloatingPictureFitsItsWindow(t *testing.T) {
	window := geometry.Rect{X: 858, Y: 546, W: 384, H: 216}
	x, y, m, at := floating(geometry.Rotate0, 1280, 800, hd, hd, window)
	if x != 858 || y != 546 || at != window {
		t.Fatalf("placed at %v,%v in %v", x, y, at)
	}
	if m.DsDx != 0.2 || m.DsDy != 0.2 {
		t.Fatalf("matrix %+v", m)
	}
}

func TestATallPictureThroughAWideLayerFillsATallWindow(t *testing.T) {
	window := geometry.Rect{X: 858, Y: 400, W: 225, H: 400}
	_, _, m, at := floating(
		geometry.Rotate0,
		1280,
		800,
		image.Pt(640, 360),
		image.Pt(360, 640),
		window,
	)
	if at != window {
		t.Fatalf("placed in %v, want %v", at, window)
	}
	if m.DsDx != 225.0/640 || m.DsDy != 400.0/360 {
		t.Fatalf("matrix %+v", m)
	}
}

func TestUprightVideoIsScaledIntoPlace(t *testing.T) {
	x, y, m, at := placement(geometry.Rotate0, 1200, 1920, hd, hd, 0)
	if x != 0 || y != 622 || m != (surface.Matrix{DsDx: 0.625, DsDy: 0.625}) {
		t.Errorf("position %v,%v matrix %+v", x, y, m)
	}
	if at != (geometry.Rect{X: 0, Y: 622, W: 1200, H: 675}) {
		t.Errorf("at %+v", at)
	}
}

func TestSidewaysVideoIsTurnedIntoPlace(t *testing.T) {
	x, y, m, at := placement(geometry.Rotate90, 1200, 1920, hd, hd, 0)
	if x != 60 || y != 1920 || m != (surface.Matrix{DtDx: -1, DtDy: 1}) {
		t.Errorf("position %v,%v matrix %+v", x, y, m)
	}
	if at != (geometry.Rect{X: 60, Y: 0, W: 1080, H: 1920}) {
		t.Errorf("at %+v", at)
	}
}

func TestASlideMovesThePictureNotItsPlace(t *testing.T) {
	x, y, _, at := placement(geometry.Rotate0, 1200, 1920, hd, hd, -300)
	if x != 0 || y != 322 {
		t.Errorf("slid position %v,%v, want 0,322", x, y)
	}
	if at != (geometry.Rect{X: 0, Y: 622, W: 1200, H: 675}) {
		t.Errorf("at %+v, want the unslid place", at)
	}
}

func TestItFillsThePanelWithoutStretching(t *testing.T) {
	for _, c := range []struct {
		w, h int
		want geometry.Rect
	}{
		{1080, 1920, geometry.Rect{X: 60, Y: 0, W: 1080, H: 1920}},
		{1920, 1080, geometry.Rect{X: 0, Y: 622, W: 1200, H: 675}},
		{1200, 1920, geometry.Rect{W: 1200, H: 1920}},
	} {
		if got := fit(1200, 1920, c.w, c.h); got != c.want {
			t.Errorf("%dx%d on 1200x1920: %+v, want %+v", c.w, c.h, got, c.want)
		}
	}
}

func TestAStreamThatRunsDryIsStalled(t *testing.T) {
	t0 := time.Unix(0, 0)
	var w stallWatch
	w.show(t0)
	w.stalled(t0, time.Second, true, 1, 0, false)

	if w.stalled(t0.Add(300*time.Millisecond), 1300*time.Millisecond, true, 1, 0, false) {
		t.Error("stalled before the wait was up")
	}
	if !w.stalled(t0.Add(500*time.Millisecond), 1500*time.Millisecond, true, 1, 0, false) {
		t.Error("no pictures for 500ms while the sound played on, and not stalled")
	}
	w.show(t0.Add(600 * time.Millisecond))
	if w.stalled(t0.Add(700*time.Millisecond), 1700*time.Millisecond, true, 2, 0, false) {
		t.Error("still stalled after a picture")
	}
}

func TestAClockThatStopsWhilePlayingIsStalled(t *testing.T) {
	t0 := time.Unix(0, 0)
	var w stallWatch
	w.show(t0)
	w.stalled(t0, time.Second, true, 1, 3, false)

	if w.stalled(t0.Add(300*time.Millisecond), time.Second, true, 1, 3, false) {
		t.Error("stalled before the wait was up")
	}
	if !w.stalled(t0.Add(500*time.Millisecond), time.Second, true, 1, 3, false) {
		t.Error("the clock stood still for 500ms with pictures waiting, and not stalled")
	}
}

func TestPicturesWaitingOnAMovingClockAreNotAStall(t *testing.T) {
	t0 := time.Unix(0, 0)
	var w stallWatch
	w.show(t0)
	for i := range 10 {
		at := time.Duration(i) * 100 * time.Millisecond
		if w.stalled(t0.Add(at), time.Second+at, true, 1, 2, false) {
			t.Fatalf("a slow picture rate stalled at %v", at)
		}
	}
}

func TestPausedStartingOrFinishedIsNotAStall(t *testing.T) {
	t0 := time.Unix(0, 0)
	later := t0.Add(2 * time.Second)

	var w stallWatch
	w.show(t0)
	if w.stalled(later, time.Second, false, 1, 0, false) {
		t.Error("a pause stalled")
	}
	if w.stalled(later.Add(300*time.Millisecond), time.Second, true, 1, 3, false) {
		t.Error("stalled the moment it resumed")
	}

	var fresh stallWatch
	if fresh.stalled(later, time.Second, true, 0, 0, false) {
		t.Error("stalled before the first picture")
	}
	if fresh.stalled(later, time.Second, true, 5, 0, true) {
		t.Error("stalled at the end of the stream")
	}
}
