package streamhubapp

import (
	gogui "github.com/go-gui-org/go-gui/gui"

	"github.com/ygelfand/libcountertop/pkg/display/style"
	"github.com/ygelfand/libcountertop/pkg/say"
)

func (a *App) bouquets(w *gogui.Window) gogui.View {
	s := a.o.StreamHub
	a.mu.Lock()
	filter := a.filter
	a.mu.Unlock()
	all, _, _ := s.Bouquets()
	chosen, _ := s.Bouquet()
	field := a.o.UI.Search(gogui.InputCfg{
		ID:          "streamhub-filter",
		Text:        filter,
		Placeholder: say.T("streamhub.filter"),
		Sizing:      gogui.FillFit,
		OnTextChanged: func(text string, e gogui.EventCtx) {
			a.mu.Lock()
			a.filter = text
			a.mu.Unlock()
			e.Window.InvalidateLayout()
		},
	}, a.redraw)
	width := a.bodyWidth(w)
	body := gogui.CurrentTheme().Cfg.TextStyleDef
	var rows []gogui.View
	for i, b := range filtered(all, filter) {
		fill := gogui.Color{}
		if b.Ref == chosen.Ref {
			fill = gogui.CurrentTheme().Cfg.ColorPanel
		}
		rows = append(rows, a.o.UI.Toolkit.Pressable(gogui.Row, gogui.ContainerCfg{
			ID: "streamhub-bouquet-" + itoa(i), Width: width, Height: style.Reach(),
			Sizing: gogui.FixedFixed, Padding: gogui.PaddingSmall, VAlign: gogui.VAlignMiddle,
			Radius: gogui.RadiusMedium, Color: fill,
			Content: []gogui.View{gogui.Label(b.Name, body)},
		}, func(e gogui.EventCtx) {
			s.Choose(b)
			a.mu.Lock()
			a.picking, a.filter = false, ""
			a.mu.Unlock()
			e.Consume()
		}))
	}
	if len(rows) == 0 {
		rows = append(rows, note(say.T("streamhub.empty")))
	}
	return gogui.Column(gogui.ContainerCfg{
		Sizing: gogui.FillFill, Padding: gogui.NoPadding, Spacing: gogui.SpacingMedium,
		Content: []gogui.View{field, gogui.Column(gogui.ContainerCfg{
			ID: "streamhub-bouquets", Sizing: gogui.FillFill, Padding: gogui.NoPadding,
			Spacing: gogui.SpacingSmall, Scrollable: true, ScrollMode: gogui.ScrollVerticalOnly,
			Clip: true, OnGesture: a.o.UI.HoldStill, Content: rows,
		})},
	})
}
