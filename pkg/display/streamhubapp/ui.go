package streamhubapp

import (
	"strconv"

	gogui "github.com/go-gui-org/go-gui/gui"

	"github.com/ygelfand/libcountertop/pkg/display/icons"
	"github.com/ygelfand/libcountertop/pkg/display/style"
	"github.com/ygelfand/libcountertop/pkg/display/widgets"
)

func (a *App) chip(id, icon, label string, on bool, do func()) gogui.View {
	reach := style.Reach()
	glyph := gogui.CurrentTheme().TextStyleIconMedium
	glyph.Family, glyph.Size = icons.Family, reach*0.5
	cfg := gogui.ContainerCfg{
		ID:      id,
		Sizing:  gogui.FitFit,
		Padding: gogui.NewPadding(reach*0.18, reach*0.32, reach*0.18, reach*0.32),
		Spacing: gogui.SpacingSmall,
		VAlign:  gogui.VAlignMiddle,
	}
	st := gogui.CurrentTheme().Cfg.TextStyleDef
	a.o.UI.Toolkit.Tab(&cfg, &st, widgets.Chosen(on))
	glyph.Color = st.Color
	var content []gogui.View
	if icon != "" {
		content = append(content, gogui.Label(icons.Glyph(icons.Named(icon)), glyph))
	}
	if label != "" {
		content = append(content, gogui.Label(label, st))
	}
	cfg.Content = content
	return a.o.UI.Toolkit.Pressable(gogui.Row, cfg, func(e gogui.EventCtx) {
		do()
		e.Consume()
		a.redraw()
	})
}

func (a *App) picon(ref string, w, h float32) gogui.View {
	if src := a.pictures.Src(a.o.StreamHub.Picon(ref), int(w)); src != "" {
		return gogui.Column(gogui.ContainerCfg{
			Width: w, Height: h, Sizing: gogui.FixedFixed, Padding: gogui.NoPadding,
			Content: []gogui.View{gogui.Image(gogui.ImageCfg{Src: src, Width: w, Height: h})},
		})
	}
	st := gogui.CurrentTheme().TextStyleIconMedium
	st.Family, st.Size = icons.Family, min(w, h)*0.6
	st.Color = widgets.Secondary().Color
	return gogui.Column(gogui.ContainerCfg{
		Width: w, Height: h, Sizing: gogui.FixedFixed, Padding: gogui.NoPadding,
		HAlign: gogui.HAlignCenter, VAlign: gogui.VAlignMiddle,
		Content: []gogui.View{gogui.Label(icons.Glyph(icons.Named("mdi:television-classic")), st)},
	})
}

func bar(width, filled float32) gogui.View {
	t := gogui.CurrentTheme().Cfg
	height := style.Reach() * 0.05
	return gogui.Row(gogui.ContainerCfg{
		Width: width, Height: height, Sizing: gogui.FixedFixed, Padding: gogui.NoPadding,
		Radius: gogui.RadiusPx(height / 2), Color: t.ColorPanel, Clip: true,
		Content: []gogui.View{gogui.Row(gogui.ContainerCfg{
			Width: filled, Height: height, Sizing: gogui.FixedFixed,
			Padding: gogui.NoPadding, Color: t.ColorAccent,
		})},
	})
}

func spacer(width, height float32) gogui.View {
	return gogui.Row(gogui.ContainerCfg{
		Width: width, Height: height, Sizing: gogui.FixedFixed, Padding: gogui.NoPadding,
	})
}

func scrolled(w *gogui.Window, id string) float32 {
	for _, found := range w.ResolveID(id) {
		return w.ScrollVerticalOffset(found)
	}
	return 0
}

func note(text string) gogui.View {
	return gogui.Column(gogui.ContainerCfg{
		Sizing: gogui.FillFill, Padding: gogui.PaddingLarge,
		HAlign: gogui.HAlignCenter, VAlign: gogui.VAlignMiddle,
		Content: []gogui.View{wrap(text, widgets.Secondary())},
	})
}

func wrap(text string, st gogui.TextStyle) gogui.View {
	return gogui.Text(gogui.TextCfg{Text: text, TextStyle: st, Mode: gogui.TextModeWrap})
}

func itoa(n int) string { return strconv.Itoa(n) }
