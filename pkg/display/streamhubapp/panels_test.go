package streamhubapp

import (
	"net/http"
	"testing"
	"time"

	gogui "github.com/go-gui-org/go-gui/gui"

	"github.com/ygelfand/libcountertop/pkg/display/shell"
	"github.com/ygelfand/libcountertop/pkg/display/widgets"
	"github.com/ygelfand/libcountertop/pkg/media/streamhub"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

type screenSection struct{ s schema.Screen }

func (c *screenSection) Read() schema.Screen { return c.s }

func (c *screenSection) Update(change func(*schema.Screen)) error {
	change(&c.s)
	return nil
}

type saved struct{ change chan schema.StreamHub }

func (*saved) Read() schema.StreamHub { return schema.StreamHub{} }

func (s *saved) Update(change func(*schema.StreamHub)) error {
	var c schema.StreamHub
	change(&c)
	s.change <- c
	return nil
}

func drawable(settings *saved) *App {
	presentation := widgets.NewUI(&screenSection{s: schema.DefaultScreen()})
	presentation.Reset()
	// A real press fires after its flash, from the window's running loop.
	presentation.Toolkit.Pressable = func(
		layout func(gogui.ContainerCfg) gogui.View,
		cfg gogui.ContainerCfg,
		do func(gogui.EventCtx),
	) gogui.View {
		cfg.OnClick = do
		return layout(cfg)
	}
	return New(Options{
		UI:    presentation,
		Shell: shell.New(),
		StreamHub: streamhub.New(
			streamhub.Options{Settings: settings, HTTP: http.DefaultClient},
		),
	})
}

func tap(t *testing.T, w *gogui.Window, id string) {
	t.Helper()
	ids := w.ResolveID(id)
	if len(ids) != 1 {
		t.Fatalf("%s found as %v", id, ids)
	}
	if err := w.TestClick(ids[0]); err != nil {
		t.Fatal(err)
	}
}

func TestTheAudioKeyOpensTheTracks(t *testing.T) {
	a := drawable(&saved{})
	w := gogui.SimpleWindow("banner", 1280, 800, &struct{}{}, func(*gogui.Window) {})
	w.TestRender(func(w *gogui.Window) gogui.View {
		return a.banner(w, 1280, bbc(), bannerText{channel: "101  BBC One HD"}, a.panelOpen(), true)
	})
	tap(t, w, "streamhub-audio")
	if got := a.panelOpen(); got != audioPanel {
		t.Errorf("open = %v, want the audio panel", got)
	}
}

func TestTheAudioKeyIsLeftOutWithoutAChoice(t *testing.T) {
	a := drawable(&saved{})
	w := gogui.SimpleWindow("banner", 1280, 800, &struct{}{}, func(*gogui.Window) {})
	w.TestRender(func(w *gogui.Window) gogui.View {
		return a.banner(w, 1280, bbc(), bannerText{channel: "101  BBC One HD"}, noPanel, false)
	})
	if ids := w.ResolveID("streamhub-audio"); len(ids) != 0 {
		t.Errorf("an audio key: %v", ids)
	}
}

func TestTappingATrackPicksItAndClosesThePanel(t *testing.T) {
	settings := &saved{change: make(chan schema.StreamHub, 1)}
	a := drawable(settings)
	a.toggle(audioPanel)
	tracks := []streamhub.Track{
		{ID: "0x102", Label: "English (MP2)"},
		{ID: "0x101", Label: "English – Audio description (MP2)"},
	}
	w := gogui.SimpleWindow("tracks", 1280, 800, &struct{}{}, func(*gogui.Window) {})
	w.TestRender(func(w *gogui.Window) gogui.View {
		return a.trackList(w, 1280, 800, "1:0:1:A", tracks, "0x102")
	})
	tap(t, w, "streamhub-track-1")
	select {
	case got := <-settings.change:
		if got.Tracks["1:0:1:A"] != "0x101" {
			t.Errorf("saved %v", got.Tracks)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("nothing was saved")
	}
	if got := a.panelOpen(); got != noPanel {
		t.Errorf("open = %v, want none", got)
	}
}
