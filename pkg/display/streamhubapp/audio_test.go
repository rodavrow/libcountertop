package streamhubapp

import (
	"testing"

	"github.com/ygelfand/libcountertop/pkg/display/icons"
	"github.com/ygelfand/libcountertop/pkg/media/streamhub"
	"github.com/ygelfand/libcountertop/pkg/say"
)

func TestTracksAreOfferedOnlyWhenThereIsAChoice(t *testing.T) {
	one := streamhub.Track{ID: "0x101", Label: "English (MP2)"}
	two := streamhub.Track{ID: "0x102", Label: "Deutsch (AC3)"}
	for _, tracks := range [][]streamhub.Track{nil, {one}} {
		if choice(tracks) {
			t.Errorf("a menu for %d tracks", len(tracks))
		}
	}
	if !choice([]streamhub.Track{one, two}) {
		t.Error("no menu for two tracks")
	}
}

func TestOnePanelIsOpenAtATime(t *testing.T) {
	a := newApp()
	a.toggle(channelPanel)
	a.toggle(audioPanel)
	if got := a.panelOpen(); got != audioPanel {
		t.Errorf("open = %v, want the audio panel", got)
	}
	a.toggle(audioPanel)
	if got := a.panelOpen(); got != noPanel {
		t.Errorf("open = %v after closing it, want none", got)
	}
}

func TestChangingChannelClosesTheAudioPanel(t *testing.T) {
	a := newApp()
	a.toggle(audioPanel)
	a.watch("bq", streamhub.Channel{Ref: "1:0:1:A"})
	if got := a.panelOpen(); got != noPanel {
		t.Errorf("open = %v, want none", got)
	}
}

func TestTheAudioKeyHasItsIconAndTitle(t *testing.T) {
	if icons.Named(audioIcon) == 0 {
		t.Errorf("%s is not in the icon font", audioIcon)
	}
	if say.Missing("streamhub.audio") {
		t.Error("the audio panel has no title")
	}
}
