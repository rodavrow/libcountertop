package alarms

import (
	"slices"
	"testing"
	"time"

	"github.com/ygelfand/libcountertop/pkg/assistant/alarm"
	"github.com/ygelfand/libcountertop/pkg/display/shell"
)

func TestWithoutUITheAppKeepsItsList(t *testing.T) {
	a := New(Options{Shell: shell.New()})
	if a.Screen(a.home) != nil {
		t.Error("the graphical home was drawn without a UI")
	}
	a.open()
	if _, ok := a.o.Shell.Top().(*shell.Page); !ok {
		t.Errorf("opening without a UI showed %T, want the list page", a.o.Shell.Top())
	}
}

func TestAddingStartsAtTheDefaultAlarm(t *testing.T) {
	a := New(Options{Shell: shell.New()})
	a.openAdd()
	want := alarm.Default()
	got := a.draft()
	if !a.adding.open || got.Hour != want.Hour || got.Minute != want.Minute || !got.On ||
		!slices.Equal(got.Days, want.Days) {
		t.Errorf(
			"a new alarm is %+v, want %02d:%02d on, days %v",
			got,
			want.Hour,
			want.Minute,
			want.Days,
		)
	}
	a.closeAdd()
	if a.adding.open {
		t.Error("cancel left the add panel open")
	}
}

func TestTheDialSetsTheTimeRoundMidnight(t *testing.T) {
	a := New(Options{Shell: shell.New()})
	a.openAdd()
	a.adding.turn.Set(23*60 + 30)
	a.adding.turn.Add(60)
	if got := a.draft(); got.Hour != 0 || got.Minute != 30 {
		t.Errorf("23:30 and an hour = %02d:%02d, want 00:30", got.Hour, got.Minute)
	}
}

func TestDaysToggleOnTheAddPanel(t *testing.T) {
	a := New(Options{Shell: shell.New()})
	a.openAdd()
	a.adding.days = nil
	a.toggleDay(time.Friday)
	a.toggleDay(time.Monday)
	if got := a.draft().Days; !slices.Equal(got, alarm.Weekdays{time.Monday, time.Friday}) {
		t.Errorf("days = %v, want Monday and Friday in order", got)
	}
	a.toggleDay(time.Friday)
	if got := a.draft().Days; !slices.Equal(got, alarm.Weekdays{time.Monday}) {
		t.Errorf("days = %v after untoggling Friday", got)
	}
}

func TestAlarmCardsSitAFewToARow(t *testing.T) {
	if cardsPerRow(4, true) != 2 || cardsPerRow(4, false) != 3 || cardsPerRow(1, false) != 1 ||
		cardsPerRow(0, true) != 1 {
		t.Error("cards per row are off")
	}
	if firstLetters("Mon") != "Mo" || firstLetters("T") != "T" || firstLetters("Đi") != "Đi" {
		t.Error("day dots read wrong")
	}
}
