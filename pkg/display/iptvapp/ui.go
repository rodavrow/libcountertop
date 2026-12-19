package iptvapp

import (
	gogui "github.com/go-gui-org/go-gui/gui"

	"github.com/ygelfand/libcountertop/pkg/display/icons"
	"github.com/ygelfand/libcountertop/pkg/display/style"
	"github.com/ygelfand/libcountertop/pkg/display/widgets"
	"github.com/ygelfand/libcountertop/pkg/say"
)

func (a *App) noAccount() gogui.View {
	return centered(
		wrap(say.T("iptv.noaccount"), widgets.Secondary()),
		a.chip("iptv-open-settings", "mdi:cog-outline", say.T("settings.title"), true,
			func() { a.o.Shell.OpenSettings(a.Page()) }),
	)
}

func (a *App) trouble(text string) gogui.View {
	if err := a.o.IPTV.Problem(); err != nil {
		text += "\n" + err.Error()
	}
	return centered(
		wrap(text, widgets.Secondary()),
		gogui.Row(gogui.ContainerCfg{
			Sizing: gogui.FitFit, Padding: gogui.NoPadding, Spacing: gogui.SpacingMedium,
			Content: []gogui.View{
				a.chip("iptv-retry", "mdi:refresh", say.T("common.actions.retry"), true,
					a.o.IPTV.Retry),
				a.chip("iptv-settings-again", "mdi:cog-outline", say.T("settings.title"), false,
					func() { a.o.Shell.OpenSettings(a.Page()) }),
			},
		}),
	)
}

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
	if icon != "" {
		cfg.Content = append(cfg.Content, gogui.Label(icons.Glyph(icons.Named(icon)), glyph))
	}
	cfg.Content = append(cfg.Content, gogui.Label(label, st))
	return a.o.UI.Toolkit.Pressable(gogui.Row, cfg, func(e gogui.EventCtx) {
		do()
		e.Consume()
	})
}

func (a *App) scroll(id string, views []gogui.View) gogui.View {
	return gogui.Column(gogui.ContainerCfg{
		ID: id, Sizing: gogui.FillFill, Padding: gogui.NewPadding(0, style.Reach()*0.4, 0, 0),
		Spacing: gogui.SpacingLarge, Scrollable: true, ScrollMode: gogui.ScrollVerticalOnly,
		OnGesture: a.o.UI.HoldStill, Content: views,
	})
}

func note(text string) gogui.View {
	return gogui.Column(gogui.ContainerCfg{
		Sizing: gogui.FillFill, Padding: gogui.PaddingLarge,
		HAlign: gogui.HAlignCenter, VAlign: gogui.VAlignMiddle,
		Content: []gogui.View{wrap(text, widgets.Secondary())},
	})
}

func centered(views ...gogui.View) gogui.View {
	return gogui.Column(gogui.ContainerCfg{
		Sizing: gogui.FillFill, Padding: gogui.PaddingLarge, Spacing: gogui.SpacingLarge,
		HAlign: gogui.HAlignCenter, VAlign: gogui.VAlignMiddle, Content: views,
	})
}

func wrap(text string, st gogui.TextStyle) gogui.View {
	return gogui.Text(gogui.TextCfg{Text: text, TextStyle: st, Mode: gogui.TextModeWrap})
}
