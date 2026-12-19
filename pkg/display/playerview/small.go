package playerview

import (
	gogui "github.com/go-gui-org/go-gui/gui"

	backend "github.com/ygelfand/libcountertop/pkg/display/gogui"
	"github.com/ygelfand/libcountertop/pkg/display/ui"
	videoplayer "github.com/ygelfand/libcountertop/pkg/display/videopage"
	"github.com/ygelfand/libcountertop/pkg/display/widgets"
	"github.com/ygelfand/libcountertop/pkg/media/nowplaying"
)

const PrioritySmall = PriorityMini + 1

func (pv *Renderer) pictureSize() int {
	if pv.options.PictureSize == nil {
		return 0
	}
	return pv.options.PictureSize()
}

func (pv *Renderer) shrinks(p *videoplayer.Page) bool {
	return p.Shrinks() && pv.pictureSize() > 0
}

func (pv *Renderer) Small(w *gogui.Window) gogui.View {
	p, ok := pv.options.Shell.Floating().(*videoplayer.Page)
	if !ok {
		return nil
	}
	vw, vh := w.WindowSize()
	at, small := p.SmallWindow(vw, vh, pv.pictureSize())
	if !small {
		return nil
	}
	look := p.Look()
	var content []gogui.View
	if look.Shown {
		content = append(content, pv.smallControls(p, look))
	}
	return widgets.Placed(
		ui.Rect{X: at.X, Y: at.Y, W: at.W, H: at.H},
		gogui.Column(gogui.ContainerCfg{
			ID:      "video-small",
			Sizing:  gogui.FillFill,
			Padding: gogui.NoPadding,
			Shader:  backend.Cut(),
			Content: content,
			OnClick: func(e gogui.EventCtx) { e.Consume() },
			OnGesture: func(e gogui.EventCtx) {
				ev := e.Event
				if ev == nil {
					return
				}
				switch {
				case tapped(e):
					if look.Shown {
						p.Conceal()
					} else {
						p.Reveal()
					}
				case ev.GestureType != gogui.GesturePan:
					return
				case ev.GesturePhase == gogui.GesturePhaseBegan:
					p.StartWindowDrag(ev.CentroidX, ev.CentroidY)
				default:
					p.DragWindow(ev.CentroidX, ev.CentroidY)
				}
				e.Consume()
				e.Window.InvalidateLayout()
			},
		}),
	)
}

func (pv *Renderer) smallControls(p *videoplayer.Page, look videoplayer.Look) gogui.View {
	press := pv.options.UI.Presses.Pressable
	corner := func(id, glyph string, tap func()) gogui.View {
		return widgets.GlyphButton(press, id, glyph, widgets.CornerFloating, 1, tap)
	}
	var middle []gogui.View
	if c := look.Controls; c != nil {
		now := c.Now()
		if now.Can.Has(nowplaying.CanPause) {
			b := videoControl{glyph: gogui.IconPlay, do: c.Play, primary: true}
			if now.Playing && !now.Paused {
				b = videoControl{glyph: gogui.IconPause, do: c.Pause, primary: true}
			}
			middle = append(middle, pv.videoButton("video-small-play", b, p))
		}
	}
	return gogui.Column(gogui.ContainerCfg{
		Sizing:  gogui.FillFill,
		Padding: gogui.PaddingSmall,
		Color:   videoScrim,
		Content: []gogui.View{
			gogui.Row(gogui.ContainerCfg{
				Sizing:  gogui.FillFit,
				Padding: gogui.NoPadding,
				Content: []gogui.View{
					corner("video-small-close", gogui.IconClose, p.Leave),
					gogui.Row(gogui.ContainerCfg{Sizing: gogui.FillFit, Padding: gogui.NoPadding}),
					corner("video-small-expand", gogui.IconExpand, p.Expand),
				},
			}),
			gogui.Column(gogui.ContainerCfg{
				Sizing:  gogui.FillFill,
				Padding: gogui.NoPadding,
				HAlign:  gogui.HAlignCenter,
				VAlign:  gogui.VAlignMiddle,
				Content: middle,
			}),
		},
	})
}
