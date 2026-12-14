package apps

import (
	"slices"
	"testing"

	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

func TestSmallerIconsStartWithMoreColumns(t *testing.T) {
	small := columnsFor(1100, schema.AppIconsSmall)
	medium := columnsFor(1100, schema.AppIconsMedium)
	large := columnsFor(1100, schema.AppIconsLarge)
	if small <= medium || medium <= large || large < 3 {
		t.Errorf("columns small %d, medium %d, large %d", small, medium, large)
	}
	if columnsFor(1100, "") != medium {
		t.Error("no icon size is not medium")
	}
}

func TestTheGridShrinksUntilEverySectionFits(t *testing.T) {
	counts := []int{6, 6, 3, 6, 2}
	roomy := fitted(1100, 5000, 40, schema.AppIconsLarge, counts)
	if roomy.cols != columnsFor(1100, schema.AppIconsLarge) {
		t.Errorf("with room to spare the grid has %d columns, want the icon size's own", roomy.cols)
	}
	room := roomy.need(40, counts) - 1
	tight := fitted(1100, room, 40, schema.AppIconsLarge, counts)
	if tight.cols <= roomy.cols || tight.need(40, counts) > room {
		t.Errorf(
			"tight room: %d columns needing %v of %v",
			tight.cols,
			tight.need(40, counts),
			room,
		)
	}
	cramped := fitted(1100, 10, 40, schema.AppIconsLarge, counts)
	if cramped.cols != mostColumns {
		t.Errorf("no room at all: %d columns, want the most, %d", cramped.cols, mostColumns)
	}
}

func TestATouchFindsItsTileWithShorterRows(t *testing.T) {
	g := gridOf(1000, 5)
	for n := range 12 {
		at := g.cell(n)
		if got := g.at(float32(at.X)+g.side/2, float32(at.Y)+g.tall/2, 12); got != n {
			t.Errorf("the middle of tile %d finds %d", n, got)
		}
	}
	if g.tall >= g.side {
		t.Error("tiles are no shorter than they are wide")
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
