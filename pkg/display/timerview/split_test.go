package timerview

import (
	"slices"
	"testing"
	"time"

	gogui "github.com/go-gui-org/go-gui/gui"

	"github.com/ygelfand/libcountertop/pkg/assistant/timer"
	"github.com/ygelfand/libcountertop/pkg/display/theme"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

func TestCellsForOneTwoThreeAndFourTimers(t *testing.T) {
	full := Cell{0, 0, 1920, 1200}
	tl, tr := Cell{0, 0, 960, 600}, Cell{960, 0, 960, 600}
	bl, br := Cell{0, 600, 960, 600}, Cell{960, 600, 960, 600}
	cases := map[int][]Cell{
		1: {full},
		2: {{0, 0, 960, 1200}, {960, 0, 960, 1200}},
		3: {tl, tr, bl},
		4: {tl, tr, bl, br},
	}
	for n, want := range cases {
		got := splitCells(n, 1920, 1200)
		if len(got) != len(want) {
			t.Fatalf("%d timers: %d cells, want %d", n, len(got), len(want))
		}
		for i := range want {
			if got[i] != want[i] {
				t.Errorf("%d timers, cell %d = %+v, want %+v", n, i, got[i], want[i])
			}
		}
	}
	if got := splitCells(0, 1920, 1200); len(got) != 0 {
		t.Errorf("no timers: %d cells, want 0", len(got))
	}
}

func TestFiveTimersShowFourAndPlusOne(t *testing.T) {
	if got := splitCells(5, 1920, 1200); len(got) != 4 {
		t.Errorf("5 timers: %d cells, want 4", len(got))
	}
	if got := plusMark(5); got != "+1" {
		t.Errorf("plusMark(5) = %q, want +1", got)
	}
	if got := plusMark(4); got != "" {
		t.Errorf("plusMark(4) = %q, want nothing", got)
	}
}

type keys struct {
	stopped int
	asked   []string
}

func (k *keys) Stop() bool       { k.stopped++; return true }
func (k *keys) Pause(id string)  { k.asked = append(k.asked, "pause "+id) }
func (k *keys) Resume(id string) { k.asked = append(k.asked, "resume "+id) }
func (k *keys) Cancel(id string) { k.asked = append(k.asked, "cancel "+id) }

func TestTheKeysPauseResumeAndCancelThatTimer(t *testing.T) {
	var k keys
	v := &View{Timers: &k}

	v.press(timer.Entry{ID: "t1", Left: time.Minute}, opPause)()
	v.press(timer.Entry{ID: "t1", Paused: true}, opPause)()
	v.press(timer.Entry{ID: "t2"}, opCancel)()
	if want := []string{"pause t1", "resume t1", "cancel t2"}; !slices.Equal(k.asked, want) {
		t.Errorf("asked %q, want %q", k.asked, want)
	}
	if k.stopped != 0 {
		t.Errorf("stopped the ring %d times, want 0", k.stopped)
	}
}

func TestTheXOnAFinishedTimerOnlyStopsTheRing(t *testing.T) {
	var k keys
	v := &View{Timers: &k}

	v.press(timer.Entry{ID: "t1", Done: true}, opCancel)()
	v.press(timer.Entry{ID: "t1", Done: true}, opPause)()
	if len(k.asked) != 0 {
		t.Errorf("asked %q, want nothing", k.asked)
	}
	if k.stopped != 2 {
		t.Errorf("stopped the ring %d times, want 2", k.stopped)
	}
}

func TestEveryStyleGetsKeysForTheTimerItShows(t *testing.T) {
	var k keys
	v := &View{Timers: &k}
	e := cardEntry(timer.Card{ID: "pasta", Name: "Pasta"})
	v.press(e, opPause)()
	v.press(e, opCancel)()
	v.press(cardEntry(timer.Card{ID: "eggs", Paused: true}), opPause)()
	if want := []string{
		"pause pasta",
		"cancel pasta",
		"resume eggs",
	}; !slices.Equal(
		k.asked,
		want,
	) {
		t.Errorf("asked %q, want %q", k.asked, want)
	}
}

func TestNoTimerKeysWhileRingingOrWithNoTimer(t *testing.T) {
	v := &View{Timers: &keys{}}
	if got := v.cardKeys(timer.Card{ID: "pasta", Ringing: true}, 64); got != nil {
		t.Errorf("%d keys while ringing, want none", len(got))
	}
	if got := v.cardKeys(timer.Card{}, 64); got != nil {
		t.Errorf("%d keys with no timer, want none", len(got))
	}
}

func TestTheShownNameSaysPausedOrNotSent(t *testing.T) {
	cases := map[string]timer.Card{
		"Pasta":            {Name: "Pasta"},
		"Pasta · Paused":   {Name: "Pasta", Paused: true},
		"Pasta · Not sent": {Name: "Pasta", Paused: true, Failed: true},
		"Paused":           {Paused: true},
	}
	for want, c := range cases {
		if got := cardName(c); got != want {
			t.Errorf("cardName(%+v) = %q, want %q", c, got, want)
		}
	}
}

func TestAFailedKeyIsWrittenInsideTheDial(t *testing.T) {
	if got := dialNote(timer.Entry{Name: "eggs", Failed: true}); got != "Not sent" {
		t.Errorf("failed dial note %q, want Not sent", got)
	}
	if got := dialNote(timer.Entry{Name: "eggs", Paused: true, Failed: true}); got != "Not sent" {
		t.Errorf("failed paused dial note %q, want Not sent", got)
	}
}

func TestSplitCoversWhileAnyTimerIsListed(t *testing.T) {
	paused := timer.Card{All: []timer.Entry{{ID: "a", Paused: true}}}
	if !covers(paused, schema.TimerSplit) {
		t.Error("Split does not cover with only a paused timer")
	}
	if covers(timer.Card{}, schema.TimerSplit) {
		t.Error("Split covers with no timers")
	}
	if !covers(timer.Card{Showing: true}, schema.TimerDial) {
		t.Error("Dial does not cover")
	}
	if covers(timer.Card{Showing: true}, schema.TimerCorner) {
		t.Error("Corner covers")
	}
	if !covers(timer.Card{Showing: true}, schema.TimerFull) {
		t.Error("Full screen stopped covering")
	}
}

func TestAMinimizedTimerStopsCoveringUntilItRings(t *testing.T) {
	v := &View{minimized: true}
	running := timer.Card{Showing: true, ID: "a", All: []timer.Entry{{ID: "a"}}}
	if v.Covers(running, schema.TimerFull, false) || v.Covers(running, schema.TimerSplit, false) {
		t.Error("a minimized timer still covers the screen")
	}
	ringing := running
	ringing.Ringing = true
	if !v.Covers(ringing, schema.TimerFull, false) {
		t.Error("a ringing timer does not take the screen back")
	}
	v.Covers(timer.Card{}, schema.TimerFull, false)
	if v.minimized || v.expanded {
		t.Error("the view kept its state after every timer was gone")
	}
}

func TestATimerOverAVideoStartsMinimized(t *testing.T) {
	v := &View{}
	v.Covers(timer.Card{}, schema.TimerSplit, true)
	running := timer.Card{Showing: true, ID: "a", All: []timer.Entry{{ID: "a"}}}
	if v.Covers(running, schema.TimerSplit, true) {
		t.Error("a new timer over a video opened Split")
	}
	v.minimized = false
	if !v.Covers(running, schema.TimerSplit, true) {
		t.Error("an expanded timer over a video does not show Split")
	}
}

func TestBarAndBannerExpandToEveryTimer(t *testing.T) {
	c := timer.Card{
		Showing: true,
		ID:      "a",
		All:     []timer.Entry{{ID: "a"}, {ID: "b"}, {ID: "c", Done: true}},
	}
	v := &View{}
	if got := v.stripCards(c); len(got) != 1 {
		t.Errorf("collapsed: %d strips, want 1", len(got))
	}
	if got := moreMark(false, running(c)); got != "+1" {
		t.Errorf("collapsed mark %q, want +1", got)
	}
	v.expanded = true
	if got := v.stripCards(c); len(got) != 2 || got[0].ID != "a" || got[1].ID != "b" {
		t.Errorf("expanded strips %+v, want a and b", got)
	}
	if got := moreMark(false, 1); got != "" {
		t.Errorf("one timer gets mark %q, want none", got)
	}
}

func TestShownEntriesAddARingWhenForgottenCellsLeftOnlyTheRing(t *testing.T) {
	got := shownEntries(timer.Card{Ringing: true, Showing: true, Name: "pasta"})
	if len(got) != 1 || !got[0].Done || got[0].Name != "pasta" {
		t.Errorf("got %+v, want one finished cell named pasta", got)
	}
	got = shownEntries(timer.Card{All: []timer.Entry{{ID: "a"}}})
	if len(got) != 1 || got[0].ID != "a" {
		t.Errorf("got %+v, want the listed timer", got)
	}
}

func TestAFinishedCellSaysWhichTimerItIs(t *testing.T) {
	got := cellLines(timer.Entry{Name: "eggs", Done: true})
	if len(got) != 2 || got[0] != "eggs" || got[1] != "0:00 · Time's up" {
		t.Errorf("finished cell reads %q, want [eggs, 0:00 · Time's up]", got)
	}
	if got := cellLines(timer.Entry{Name: "eggs", Paused: true}); len(got) != 0 {
		t.Errorf(
			"paused cell reads %q under the dial, want nothing: Paused goes inside the dial",
			got,
		)
	}
	if got := cellLines(timer.Entry{Name: "eggs"}); len(got) != 0 {
		t.Errorf("running cell reads %q, want nothing under the dial", got)
	}
}

func TestTheGridHasNoGapsThatPushCellsOffScreen(t *testing.T) {
	if got := splitRowCfg(nil).Spacing; got != gogui.NoSpacing {
		t.Errorf("row spacing %v, want none", got)
	}
	if got := splitScreenCfg(nil, 1920, 1200, gogui.Color{}).Spacing; got != gogui.NoSpacing {
		t.Errorf("screen spacing %v, want none", got)
	}
}

func TestACellAndItsDialHaveDifferentIDs(t *testing.T) {
	if cellID(0) == dialID(0) || cellID(0) == cellID(1) || dialID(0) == dialID(1) {
		t.Errorf("ids clash: cell %q/%q dial %q/%q", cellID(0), cellID(1), dialID(0), dialID(1))
	}
}

func TestATapAnywhereOnAFinishedCellStopsTheRing(t *testing.T) {
	var k keys
	v := &View{Timers: &k}
	if v.cellTap(timer.Entry{ID: "t1"}) != nil {
		t.Error("a running cell stops something when tapped")
	}
	tap := v.cellTap(timer.Entry{ID: "t1", Done: true})
	if tap == nil {
		t.Fatal("a finished cell does nothing when tapped")
	}
	tap()
	if k.stopped != 1 || len(k.asked) != 0 {
		t.Errorf("stopped %d, asked %q; want 1, nothing", k.stopped, k.asked)
	}
}

func TestTheXIsLeftAndPauseIsRight(t *testing.T) {
	left, right := cellKeys(timer.Entry{ID: "t1"})
	if left != opCancel || right != opPause {
		t.Errorf("keys %q | %q, want cancel left, pause right", left, right)
	}
	left, right = cellKeys(timer.Entry{ID: "t1", Done: true})
	if left != opCancel || right != "" {
		t.Errorf("finished keys %q | %q, want only cancel on the left", left, right)
	}
}

func TestTheKeysAreIcons(t *testing.T) {
	cases := []struct {
		e    timer.Entry
		op   string
		want string
	}{
		{timer.Entry{}, opCancel, gogui.IconClose},
		{timer.Entry{}, opPause, gogui.IconPause},
		{timer.Entry{Paused: true}, opPause, gogui.IconPlay},
	}
	for _, c := range cases {
		if got := keyGlyph(c.e, c.op); got != c.want {
			t.Errorf("keyGlyph(%+v, %s) = %q, want %q", c.e, c.op, got, c.want)
		}
	}
}

func TestTheKeyCirclesStandOutFromTheBackground(t *testing.T) {
	pal := theme.Theme{
		Background: theme.Color{R: 0xf5, G: 0xf3, B: 0xef},
		Surface:    theme.Color{R: 0xff, G: 0xff, B: 0xff},
	}
	fill := roundKeyFill(pal)
	back := gogui.RGB(0xf5, 0xf3, 0xef)
	if fill.R == back.R && fill.G == back.G && fill.B == back.B {
		t.Errorf("circle fill %+v is the background colour", fill)
	}
	if fill.A != 255 {
		t.Errorf("circle fill opacity %d, want solid", fill.A)
	}
}

func TestTheDialAndKeysFitInEveryCell(t *testing.T) {
	const gaps = 4 * 48
	for n := 1; n <= 4; n++ {
		for _, cell := range splitCells(n, 1920, 1200) {
			dial, key := cellSizes(cell)
			if wide := dial + 2*key + gaps; wide > cell.W {
				t.Errorf(
					"%d timers: dial %.0f + keys 2x%.0f + gaps = %.0f, wider than the cell %.0f",
					n,
					dial,
					key,
					wide,
					cell.W,
				)
			}
			if dial > cell.H*0.7 {
				t.Errorf("%d timers: dial %.0f too tall for the cell %.0f", n, dial, cell.H)
			}
			if key < 64 {
				t.Errorf("%d timers: key %.0f px is too small to tap", n, key)
			}
		}
	}
}

func TestPausedIsWrittenInsideTheDial(t *testing.T) {
	if got := dialNote(timer.Entry{Name: "eggs", Paused: true}); got != "Paused" {
		t.Errorf("paused dial note %q, want Paused", got)
	}
	if got := dialNote(timer.Entry{Name: "eggs"}); got != "" {
		t.Errorf("running dial note %q, want none", got)
	}
}
