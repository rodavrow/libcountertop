package iptvapp

import (
	gogui "github.com/go-gui-org/go-gui/gui"

	"github.com/ygelfand/libcountertop/pkg/display/style"
	"github.com/ygelfand/libcountertop/pkg/display/widgets"
	"github.com/ygelfand/libcountertop/pkg/media/xtream"
)

func (a *App) choice(p *Page) (category, filter string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.category[p], a.filter[p]
}

func (a *App) header(p *Page, cats []xtream.Category, all, find string) gogui.View {
	category, filter := a.choice(p)
	options := make([]gogui.SelectOption, 0, len(cats)+1)
	options = append(options, gogui.NewSelectOption(all, ""))
	for _, c := range cats {
		options = append(options, gogui.NewSelectOption(c.Name, c.ID))
	}
	reach := style.Reach()
	picker := gogui.Select(gogui.SelectCfg{
		ID:        "iptv-category-" + p.name,
		TextStyle: gogui.CurrentTheme().Cfg.TextStyleDef,
		Options:   options,
		Selected:  []string{category},
		Padding:   gogui.NewPadding(reach*0.18, reach*0.32, reach*0.18, reach*0.32),
		Radius:    gogui.RadiusLarge,
		Sizing:    gogui.FitFit,
		OnSelect: func(values []string, e gogui.EventCtx) {
			if len(values) == 0 {
				return
			}
			a.mu.Lock()
			a.category[p] = values[0]
			a.mu.Unlock()
			e.Window.InvalidateLayout()
		},
	})
	search := a.o.UI.Search(gogui.InputCfg{
		ID:          "iptv-find-" + p.name,
		Text:        filter,
		Placeholder: find,
		Sizing:      gogui.FillFit,
		OnTextChanged: func(text string, e gogui.EventCtx) {
			a.mu.Lock()
			a.filter[p] = text
			a.mu.Unlock()
			e.Window.InvalidateLayout()
		},
	}, nil)
	return gogui.Row(gogui.ContainerCfg{
		Sizing: gogui.FillFit, Padding: gogui.NoPadding, Spacing: gogui.SpacingMedium,
		VAlign: gogui.VAlignMiddle, Content: []gogui.View{picker, search},
	})
}

func (a *App) spinning(w *gogui.Window, views ...gogui.View) gogui.View {
	if a.isStarting("") {
		vw, vh := w.WindowSize()
		views = append(views, gogui.Column(gogui.ContainerCfg{
			Float: true, FloatAnchor: gogui.FloatMiddleCenter, FloatTieOff: gogui.FloatMiddleCenter,
			Padding: gogui.NoPadding,
			Content: []gogui.View{widgets.SpinnerGlyph(float32(min(vw, vh)) / spinnerPart)},
		}))
	}
	return gogui.Column(gogui.ContainerCfg{
		Sizing: gogui.FillFill, Padding: gogui.NoPadding, Spacing: gogui.SpacingMedium,
		Content: views,
	})
}

func (a *App) heading(w *gogui.Window, name string) gogui.View {
	st := gogui.CurrentTheme().TextStyleDisplay
	room := widgets.PageWidth(w) - style.Reach()*1.5
	return gogui.Label(widgets.Ellipsize(w, name, st, room), st)
}
