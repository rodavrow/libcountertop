package firmwareview

import (
	_ "embed"

	gogui "github.com/go-gui-org/go-gui/gui"

	"github.com/ygelfand/libcountertop/pkg/display/ui"
	"github.com/ygelfand/libcountertop/pkg/say"
)

//go:embed mark.svg
var Mark string

func Starting(at ui.Rect) gogui.View {
	t := gogui.CurrentTheme().Cfg
	big := t.TextStyleDef
	big.Size *= 1.3
	side := min(t.TextStyleDef.Size*8, float32(at.H)*0.25)
	return gogui.Column(gogui.ContainerCfg{
		Sizing:  gogui.FillFill,
		HAlign:  gogui.HAlignCenter,
		VAlign:  gogui.VAlignMiddle,
		Padding: gogui.PaddingLarge,
		Spacing: gogui.SpacingLarge,
		Content: []gogui.View{
			gogui.Svg(gogui.SvgCfg{ID: "tessera-mark", SvgData: Mark, Width: side, Height: side}),
			gogui.Label(say.T("tessera.starting"), big),
		},
	})
}
