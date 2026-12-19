package apps

import (
	"slices"
	"testing"

	gogui "github.com/go-gui-org/go-gui/gui"

	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

func TestTheIconSettingSizesTheIcons(t *testing.T) {
	small := gridFor(1100, schema.AppIconsSmall)
	medium := gridFor(1100, schema.AppIconsMedium)
	large := gridFor(1100, schema.AppIconsLarge)
	if small.icon >= medium.icon || medium.icon >= large.icon {
		t.Errorf("icons small %v, medium %v, large %v", small.icon, medium.icon, large.icon)
	}
	if small.cols <= medium.cols || medium.cols <= large.cols || large.cols < 3 {
		t.Errorf("columns small %d, medium %d, large %d", small.cols, medium.cols, large.cols)
	}
	if gridFor(1100, "") != medium {
		t.Error("no icon size is not medium")
	}
}

func TestTileTextAndIconsComeFromTheTheme(t *testing.T) {
	text := gogui.CurrentTheme().Cfg.TextStyleDef.Size
	g := gridFor(1100, schema.AppIconsMedium)
	if g.name != text || g.icon != text*iconInText {
		t.Errorf("name %v icon %v, want %v and %v from the theme's text size",
			g.name, g.icon, text, text*iconInText)
	}
	if g.side < text*tileWideInText {
		t.Errorf("tiles %v wide, narrower than %v", g.side, text*tileWideInText)
	}
	if wide := gridFor(2200, schema.AppIconsMedium); wide.name != g.name || wide.icon != g.icon {
		t.Error("a wider screen changed the text or icon size")
	}
}

func TestATouchFindsItsTile(t *testing.T) {
	g := gridFor(1000, schema.AppIconsMedium)
	for n := range 12 {
		at := g.cell(n)
		if got := g.at(float32(at.X)+g.side/2, float32(at.Y)+g.tall/2, 12); got != n {
			t.Errorf("the middle of tile %d finds %d", n, got)
		}
	}
}

func TestTheDockFollowsItsOwnOrder(t *testing.T) {
	a, st, _ := rig(t)
	if err := st.Update(
		func(c *schema.Apps) { c.Dock = []string{"notes", schema.AppPlayer} },
	); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range a.Dock() {
		got = append(got, e.Name())
	}
	if !slices.Equal(got, []string{"notes", schema.AppPlayer}) {
		t.Errorf("dock = %v, want notes then player, as listed", got)
	}
}
