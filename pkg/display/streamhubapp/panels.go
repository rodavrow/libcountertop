package streamhubapp

import (
	"log/slog"

	gogui "github.com/go-gui-org/go-gui/gui"

	"github.com/ygelfand/libcountertop/pkg/display/style"
	"github.com/ygelfand/libcountertop/pkg/display/widgets"
	"github.com/ygelfand/libcountertop/pkg/media/streamhub"
	"github.com/ygelfand/libcountertop/pkg/runtime/safe"
	"github.com/ygelfand/libcountertop/pkg/say"
)

const audioIcon = "mdi:headphones"

// panel is the list open beside the picture.
type panel int

const (
	noPanel panel = iota
	channelPanel
	audioPanel
)

func (a *App) panelOpen() panel {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.panel
}

func (a *App) toggle(p panel) {
	a.mu.Lock()
	if a.panel == p {
		p = noPanel
	}
	a.panel = p
	a.mu.Unlock()
	a.linger()
}

func (a *App) closePanel(p panel) {
	a.mu.Lock()
	if a.panel == p {
		a.panel = noPanel
	}
	a.mu.Unlock()
}

func choice(tracks []streamhub.Track) bool { return len(tracks) > 1 }

func panelInner(vw int) float32 { return float32(vw)*panelShare - 2*gogui.PadMedium }

func (a *App) panelFrame(id string, vw, vh int, rows []gogui.View) gogui.View {
	reach := style.Reach()
	return gogui.Column(gogui.ContainerCfg{
		ID:    id,
		Float: true, FloatAnchor: gogui.FloatTopRight, FloatTieOff: gogui.FloatTopRight,
		FloatOffsetX: -reach * 0.4, FloatOffsetY: reach * 2.4,
		Width: float32(vw) * panelShare, Height: float32(vh) * panelTall,
		Sizing:  gogui.FixedFixed,
		Padding: gogui.PaddingMedium, Spacing: gogui.SpacingSmall, Radius: gogui.RadiusLarge,
		Color: glass, Scrollable: true, ScrollMode: gogui.ScrollVerticalOnly, Clip: true,
		OnGesture: a.o.UI.HoldStill, Content: rows,
	})
}

func (a *App) trackList(
	w *gogui.Window,
	vw, vh int,
	ref string,
	tracks []streamhub.Track,
	heard string,
) gogui.View {
	inner := panelInner(vw)
	body := gogui.CurrentTheme().Cfg.TextStyleDef
	body.Color = white
	small := widgets.Secondary()
	small.Color = faint
	rows := []gogui.View{gogui.Label(say.T("streamhub.audio"), small)}
	for i, track := range tracks {
		fill := gogui.Color{}
		if track.ID == heard {
			fill = gogui.RGBA(0xff, 0xff, 0xff, 0x24)
		}
		label := widgets.Ellipsize(w, track.Label, body, inner-2*gogui.PadSmall)
		rows = append(rows, a.o.UI.Toolkit.Pressable(gogui.Row, gogui.ContainerCfg{
			ID: "streamhub-track-" + itoa(i), Width: inner, Height: style.Reach(),
			Sizing: gogui.FixedFixed, Padding: gogui.PaddingSmall, VAlign: gogui.VAlignMiddle,
			Radius: gogui.RadiusMedium, Color: fill,
			Content: []gogui.View{gogui.Label(label, body)},
		}, func(e gogui.EventCtx) {
			a.pick(ref, track)
			e.Consume()
		}))
	}
	return a.panelFrame("streamhub-tracks", vw, vh, rows)
}

func (a *App) pick(ref string, track streamhub.Track) {
	a.closePanel(audioPanel)
	safe.Go("streamhub track", func() {
		if err := a.o.StreamHub.PickTrack(ref, track.ID); err != nil {
			slog.Warn("streamhub track", "track", track.Label, "err", err)
		}
		a.redraw()
	})
	a.linger()
}
