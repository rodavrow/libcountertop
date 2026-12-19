package iptvapp

import (
	gogui "github.com/go-gui-org/go-gui/gui"

	"github.com/ygelfand/libcountertop/pkg/display/icons"
	"github.com/ygelfand/libcountertop/pkg/display/style"
	"github.com/ygelfand/libcountertop/pkg/display/theme"
	"github.com/ygelfand/libcountertop/pkg/display/widgets"
	"github.com/ygelfand/libcountertop/pkg/media/xtream"
	"github.com/ygelfand/libcountertop/pkg/say"
)

const (
	tileShare = 0.62
	ringShare = 0.42
	tint      = 0x2e
)

type door struct {
	id, icon, name string
	color          theme.Color
	kinds          func() ([]xtream.Category, bool, error)
	to             *Page
}

func (a *App) choices(w *gogui.Window) gogui.View {
	pal := a.o.UI.Palette()
	doors := []door{
		{
			"live",
			"mdi:television-classic",
			say.T("iptv.live"),
			pal.Danger,
			a.o.IPTV.Categories,
			a.live,
		},
		{
			"movies",
			"mdi:movie-open",
			say.T("iptv.movies"),
			pal.Accent,
			a.o.IPTV.MovieCategories,
			a.movies,
		},
		{"series", "mdi:filmstrip-box-multiple", say.T("iptv.series"), pal.Accent2,
			a.o.IPTV.ShowCategories, a.series},
	}
	vw, vh := w.WindowSize()
	width := widgets.PageWidth(w)
	gap := gogui.CurrentTheme().Cfg.SpacingLarge
	wide := vw >= vh
	var tileW, tileH float32
	if wide {
		tileW = (width - 2*gap) / 3
		tileH = min(float32(vh)*tileShare, tileW*1.25)
	} else {
		tileW = width
		tileH = (float32(vh)*0.75 - 2*gap) / 3
	}
	tiles := make([]gogui.View, 0, len(doors))
	for _, d := range doors {
		tiles = append(tiles, a.tile(d, tileW, tileH, wide))
	}
	line := gogui.Row
	if !wide {
		line = gogui.Column
	}
	return gogui.Column(gogui.ContainerCfg{
		Sizing: gogui.FillFill, Padding: gogui.NoPadding,
		HAlign: gogui.HAlignCenter, VAlign: gogui.VAlignMiddle,
		Content: []gogui.View{line(gogui.ContainerCfg{
			Sizing: gogui.FitFit, Padding: gogui.NoPadding, Spacing: gogui.SpacingLarge,
			Content: tiles,
		})},
	})
}

func (a *App) tile(d door, w, h float32, upright bool) gogui.View {
	color := widgets.Color(d.color)
	ring := min(w, h) * ringShare
	if !upright {
		ring = h * 0.6
	}
	glyph := widgets.IconStyle(color)
	glyph.Family, glyph.Size = icons.Family, ring*0.5
	badge := gogui.Column(gogui.ContainerCfg{
		Width: ring, Height: ring, Sizing: gogui.FixedFixed, Padding: gogui.NoPadding,
		Radius: gogui.RadiusPx(ring / 2), Color: gogui.RGBA(color.R, color.G, color.B, tint),
		HAlign: gogui.HAlignCenter, VAlign: gogui.VAlignMiddle,
		Content: []gogui.View{gogui.Label(icons.Glyph(icons.Named(d.icon)), glyph)},
	})
	name := gogui.CurrentTheme().TextStyleTitle
	count := " "
	if kinds, loaded, err := d.kinds(); loaded && err == nil && len(kinds) > 0 {
		count = say.F("iptv.kinds", map[string]any{"N": len(kinds)})
	}
	words := gogui.Column(gogui.ContainerCfg{
		Sizing: gogui.FitFit, Padding: gogui.NoPadding, Spacing: gogui.SpacingSmall,
		HAlign: gogui.HAlignCenter,
		Content: []gogui.View{
			gogui.Label(d.name, name),
			gogui.Label(count, widgets.Secondary()),
		},
	})
	cfg := gogui.ContainerCfg{
		ID: "iptv-door-" + d.id, Width: w, Height: h, Sizing: gogui.FixedFixed,
		Padding: gogui.PaddingLarge, Spacing: gogui.SpacingLarge,
		Radius: gogui.RadiusPx(style.Reach() * 0.3), Color: gogui.CurrentTheme().Cfg.ColorPanel,
		HAlign: gogui.HAlignCenter, VAlign: gogui.VAlignMiddle,
		Content: []gogui.View{badge, words},
	}
	shape := gogui.Column
	if !upright {
		cfg.HAlign = gogui.HAlignStart
		words = gogui.Column(gogui.ContainerCfg{
			Sizing: gogui.FitFit, Padding: gogui.NoPadding, Spacing: gogui.SpacingSmall,
			Content: []gogui.View{
				gogui.Label(d.name, name),
				gogui.Label(count, widgets.Secondary()),
			},
		})
		cfg.Content = []gogui.View{badge, words}
		shape = gogui.Row
	}
	return a.o.UI.Toolkit.Pressable(shape, cfg, func(e gogui.EventCtx) {
		a.o.Shell.Push(d.to)
		e.Consume()
	})
}
