package streamhubapp

import (
	"time"

	gogui "github.com/go-gui-org/go-gui/gui"

	"github.com/ygelfand/libcountertop/pkg/display/style"
	"github.com/ygelfand/libcountertop/pkg/display/widgets"
	"github.com/ygelfand/libcountertop/pkg/media/streamhub"
	"github.com/ygelfand/libcountertop/pkg/say"
)

type programme struct {
	bouquet string
	channel streamhub.Channel
	event   streamhub.Event
}

func (a *App) close() {
	a.mu.Lock()
	a.shown = nil
	a.mu.Unlock()
}

func (a *App) sheet(p programme) gogui.View {
	reach := style.Reach()
	e := p.event
	big := gogui.CurrentTheme().Cfg.TextStyleDef
	big.Size *= 1.4
	body := gogui.CurrentTheme().Cfg.TextStyleDef
	small := widgets.Secondary()
	when := e.Start.Format("Mon 2 · ") + a.clock(e.Start) + "–" + a.clock(e.End)
	keys := []gogui.View{
		a.chip("streamhub-sheet-back", "mdi:arrow-left", say.T("streamhub.guide"), false, a.close),
	}
	if now := time.Now(); !e.Start.After(now) && e.End.After(now) {
		keys = append(keys, a.chip("streamhub-sheet-watch", "mdi:play", say.T("streamhub.watch"),
			true, func() {
				a.close()
				a.watch(p.bouquet, p.channel)
			}))
	}
	logoH := reach * 0.9
	text := []gogui.View{
		gogui.Row(gogui.ContainerCfg{
			Sizing: gogui.FillFit, Padding: gogui.NoPadding, Spacing: gogui.SpacingMedium,
			VAlign: gogui.VAlignMiddle,
			Content: []gogui.View{
				a.picon(p.channel.Ref, logoH*5/3, logoH),
				gogui.Label(itoa(p.channel.Number)+"  "+p.channel.Name, small),
			},
		}),
		wrap(e.Title, big),
		gogui.Label(when, small),
	}
	if e.Short != "" && e.Short != e.Title {
		text = append(text, wrap(e.Short, body))
	}
	if e.Long != "" {
		text = append(text, wrap(e.Long, small))
	}
	return gogui.Column(gogui.ContainerCfg{
		Sizing: gogui.FillFill, Padding: gogui.NoPadding, Spacing: gogui.SpacingMedium,
		Content: []gogui.View{
			gogui.Row(gogui.ContainerCfg{
				Sizing: gogui.FillFit, Padding: gogui.NoPadding, Spacing: gogui.SpacingMedium,
				Content: keys,
			}),
			gogui.Column(gogui.ContainerCfg{
				ID: "streamhub-sheet", Sizing: gogui.FillFill, Padding: gogui.NoPadding,
				Spacing: gogui.SpacingMedium, Scrollable: true,
				ScrollMode: gogui.ScrollVerticalOnly, Clip: true, OnGesture: a.o.UI.HoldStill,
				Content: text,
			}),
		},
	})
}
