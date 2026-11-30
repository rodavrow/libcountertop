package streamhubapp

import (
	"errors"
	"fmt"
	"net/url"
	"testing"
	"time"

	"github.com/ygelfand/libcountertop/pkg/media/streamhub"
	"github.com/ygelfand/libcountertop/pkg/say"
)

func clock(t time.Time) string { return t.Format("15:04") }

func bbc() streamhub.Playing {
	return streamhub.Playing{
		Channel: streamhub.Channel{Ref: "1:0:1:A", Name: "BBC One HD", Number: 101},
	}
}

func TestTheLayerDrawsNothingWhenNothingIsPlaying(t *testing.T) {
	if v := newApp().VideoLayer(nil, 1280, 800, true); v != nil {
		t.Error("a layer with nothing playing")
	}
}

func TestTheBannerNamesTheChannelWhenThereIsNoGuide(t *testing.T) {
	got := describe(bbc(), nil, streamhub.Event{}, clockAt(20, 10), clock)
	if got.channel != "101  BBC One HD" || got.now != "" || got.next != "" || got.progress != 0 {
		t.Errorf("got %+v", got)
	}
}

func TestTheBannerShowsNowAndNext(t *testing.T) {
	events := []streamhub.Event{
		{Title: "News", Start: clockAt(20, 0), End: clockAt(21, 0)},
		{Title: "Panorama", Start: clockAt(21, 0), End: clockAt(21, 30)},
	}
	got := describe(bbc(), events, streamhub.Event{}, clockAt(20, 15), clock)
	if got.now != "20:00  News" || got.next != "21:00  Panorama" || got.progress != 0.25 {
		t.Errorf("got %+v", got)
	}
}

func TestTheBannerFallsBackToTheBouquetsNowWhileTheScheduleLoads(t *testing.T) {
	on := streamhub.Event{Title: "News", Start: clockAt(20, 0), End: clockAt(21, 0)}
	got := describe(bbc(), nil, on, clockAt(20, 30), clock)
	if got.now != "20:00  News" || got.next != "" || got.progress != 0.5 {
		t.Errorf("got %+v", got)
	}
	if got := describe(bbc(), nil, on, clockAt(21, 30), clock); got.now != "" {
		t.Errorf("a programme that ended is still on: %+v", got)
	}
}

func TestAFailureSaysWhy(t *testing.T) {
	for err, want := range map[error]string{
		fmt.Errorf("start: %w", streamhub.ErrBusy):         "streamhub.busy",
		fmt.Errorf("start: %w", streamhub.ErrReceiver):     "streamhub.receiver",
		&url.Error{Op: "Get", Err: errors.New("no route")}: "streamhub.status.unreachable",
		errors.New("hls: segment 0: EOF"):                  "streamhub.broken",
		fmt.Errorf("start: %w", streamhub.ErrLogin):        "streamhub.status.refused",
	} {
		got := failureKey(err)
		if got != want || say.Missing(got) {
			t.Errorf("failureKey(%v) = %q, want %q with a string", err, got, want)
		}
	}
}

func TestTheBannerLingersAfterAZap(t *testing.T) {
	a := newApp()
	if a.lingering(clockAt(20, 0)) {
		t.Error("lingering before any zap")
	}
	a.zapped = clockAt(20, 0)
	if !a.lingering(clockAt(20, 0).Add(bannerFor - time.Second)) {
		t.Error("gone before its time")
	}
	if a.lingering(clockAt(20, 0).Add(bannerFor + time.Second)) {
		t.Error("still there after its time")
	}
}

func TestTroubleNamesTheChannelAndTheReason(t *testing.T) {
	got := trouble(bbc(), fmt.Errorf("start: %w", streamhub.ErrBusy))
	want := "BBC One HD · " + say.T("streamhub.busy")
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
