package videopage

import (
	"testing"

	"github.com/ygelfand/libcountertop/pkg/display/geometry"
	"github.com/ygelfand/libcountertop/pkg/display/shell"
)

func shrinking(t *testing.T) (*Page, *shell.Shell, *[]geometry.Rect, *int) {
	t.Helper()
	stack := shell.New()
	t.Cleanup(stack.Close)
	left := 0
	p := New(playing(), Dependencies{Shell: stack, Left: func() { left++ }})
	var moves []geometry.Rect
	p.FloatWith(func(at geometry.Rect) { moves = append(moves, at) })
	p.Show()
	return p, stack, &moves, &left
}

func TestShrinkingLeavesTheStackWithoutEndingThePlayback(t *testing.T) {
	p, stack, moves, left := shrinking(t)
	p.SetFrame(1920, 1080)
	p.Shrink(1280, 800, 30)
	if stack.Top() == p || stack.Floating() != p || *left != 0 {
		t.Fatalf("top %v, floating %v, left %d times", stack.Top(), stack.Floating(), *left)
	}
	window := geometry.Rect{X: 1280 - 384 - 38, Y: 800 - 216 - 38, W: 384, H: 216}
	at, small := p.SmallWindow(1280, 800, 30)
	if !small || at != window || (*moves)[len(*moves)-1] != window {
		t.Fatalf("window %v, moves %v, want %v", at, *moves, window)
	}
	p.SetPicture(true)
	if stack.Top() == p {
		t.Fatal("a new picture brought the page back while small")
	}
}

func TestExpandingPutsThePageBackFullScreen(t *testing.T) {
	p, stack, moves, _ := shrinking(t)
	p.Shrink(1280, 800, 30)
	p.Expand()
	if stack.Top() != p || stack.Floating() != nil {
		t.Fatalf("top %v, floating %v", stack.Top(), stack.Floating())
	}
	if (*moves)[len(*moves)-1] != (geometry.Rect{}) {
		t.Fatalf("the picture stayed in the window: %v", *moves)
	}
	if _, small := p.SmallWindow(1280, 800, 30); small {
		t.Fatal("still small after expanding")
	}
}

func TestClosingTheWindowEndsThePlayback(t *testing.T) {
	p, stack, _, left := shrinking(t)
	p.Shrink(1280, 800, 30)
	p.Leave()
	if *left != 1 || stack.Floating() != nil || stack.Top() == p {
		t.Fatalf("left %d times, floating %v, top %v", *left, stack.Floating(), stack.Top())
	}
}

func TestTheWindowDragsAndStaysOnScreen(t *testing.T) {
	p, _, _, _ := shrinking(t)
	p.Shrink(1280, 800, 30)
	start, _ := p.SmallWindow(1280, 800, 30)
	p.StartWindowDrag(1000, 700)
	p.DragWindow(900, 650)
	if at, _ := p.SmallWindow(1280, 800, 30); at.X != start.X-100 || at.Y != start.Y-50 {
		t.Fatalf("dragged to %v from %v", at, start)
	}
	p.DragWindow(-5000, -5000)
	if at, _ := p.SmallWindow(1280, 800, 30); at.X != 0 || at.Y != 0 {
		t.Fatalf("dragged off screen to %v", at)
	}
	p.Expand()
	p.Shrink(1280, 800, 30)
	if at, _ := p.SmallWindow(1280, 800, 30); at.X != 0 || at.Y != 0 {
		t.Fatalf("shrinking again moved the window to %v", at)
	}
}

func TestTurningKeepsTheWindowOnScreen(t *testing.T) {
	p, _, _, _ := shrinking(t)
	p.Shrink(1280, 800, 30)
	at, _ := p.SmallWindow(800, 1280, 30)
	if at.X+at.W > 800 || at.Y+at.H > 1280 || at.W != 384 {
		t.Fatalf("turned window %v", at)
	}
}

func TestTheSizeFollowsTheSettingAndZeroDoesNotShrink(t *testing.T) {
	p, stack, _, _ := shrinking(t)
	p.Shrink(1280, 800, 0)
	if stack.Floating() != nil || stack.Top() != p {
		t.Fatal("shrank at size 0")
	}
	p.Shrink(1280, 800, 30)
	if at, _ := p.SmallWindow(1280, 800, 50); at.W != 640 {
		t.Fatalf("width %d at 50%%, want 640", at.W)
	}
}
