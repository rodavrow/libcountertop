package streamhubapp

import (
	"net/http"
	"testing"

	"github.com/ygelfand/libcountertop/pkg/display/shell"
	"github.com/ygelfand/libcountertop/pkg/media/streamhub"
	"github.com/ygelfand/libcountertop/pkg/say"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

type section struct{ at schema.StreamHub }

func (s *section) Read() schema.StreamHub { return s.at }

func (s *section) Update(change func(*schema.StreamHub)) error {
	change(&s.at)
	return nil
}

func newApp() *App {
	s := streamhub.New(streamhub.Options{Settings: &section{}, HTTP: http.DefaultClient})
	return New(Options{Shell: shell.New(), StreamHub: s})
}

func TestTheTileOpensTheApp(t *testing.T) {
	a := newApp()
	tile := a.App()
	if tile.ID != schema.AppStreamHub || tile.Label() != "Satellite TV" {
		t.Errorf("tile %q named %q", tile.ID, tile.Label())
	}
	tile.Open()
	if a.o.Shell.Top() != a.browse {
		t.Error("the tile did not open the app")
	}
}

func TestTheScreenIsOnlyForItsOwnView(t *testing.T) {
	a := newApp()
	if a.Screen(a.browse) == nil {
		t.Error("no screen for the app's view")
	}
	if a.Screen(&shell.Page{}) != nil {
		t.Error("a screen for another view")
	}
}

func TestBouquetsFilterWithoutCase(t *testing.T) {
	all := []streamhub.Bouquet{
		{Name: "FreeSat UK"},
		{Name: "Sky Deutschland"},
		{Name: "freesat extra"},
	}
	if got := filtered(all, " FREESAT "); len(got) != 2 || got[0].Name != "FreeSat UK" {
		t.Errorf("got %+v", got)
	}
	if got := filtered(all, ""); len(got) != 3 {
		t.Errorf("an empty filter kept %d of 3", len(got))
	}
	if got := filtered(all, "nothing"); len(got) != 0 {
		t.Errorf("got %+v", got)
	}
}

func TestEveryStatusHasAString(t *testing.T) {
	for st := streamhub.NoServer; st <= streamhub.Unreachable; st++ {
		if key := "streamhub.status." + statusKey(st); say.Missing(key) {
			t.Errorf("status %d has no string (%s)", st, key)
		}
	}
}
