package customdashboards

import (
	"slices"
	"sync"
	"testing"
	"time"

	gogui "github.com/go-gui-org/go-gui/gui"

	"github.com/ygelfand/libcountertop/pkg/display/shell"
	"github.com/ygelfand/libcountertop/pkg/display/ui"
	"github.com/ygelfand/libcountertop/pkg/hook"
	"github.com/ygelfand/libcountertop/pkg/tessera/firmwarerelay"
	"github.com/ygelfand/libcountertop/pkg/tessera/firmwareview"
)

type screen struct {
	running hook.Hook[bool]
	pages   []firmwareview.Page
	shown   chan string

	mu         sync.Mutex
	home, kept bool
}

func newScreen(pages ...firmwareview.Page) *screen {
	return &screen{pages: pages, shown: make(chan string, 4)}
}

func (s *screen) On() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.home
}

func (s *screen) Runs() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.home || s.kept
}

func (s *screen) Keep(on bool) {
	s.mu.Lock()
	was := s.home || s.kept
	s.kept = on
	now := s.home || s.kept
	s.mu.Unlock()
	if now != was {
		s.running.Emit(now)
	}
}

func (s *screen) Hide() {}

func (s *screen) Pages() []firmwareview.Page {
	if !s.Runs() {
		return nil
	}
	return s.pages
}

func (s *screen) ShowPage(id string) error {
	s.shown <- id
	return nil
}

func (s *screen) Draw(ui.Rect) gogui.View { return gogui.Column(gogui.ContainerCfg{}) }

func page(screen, id, title string, number int) firmwareview.Page {
	return firmwareview.Page{
		Screen: screen,
		Page:   firmwarerelay.Page{ID: id, Title: title, Number: number},
	}
}

func choices(d *Dashboards, slot int) []string {
	var out []string
	for _, o := range d.viewChoices(slot)() {
		out = append(out, o.Label)
	}
	return out
}

func TestTesseraIsADashboard(t *testing.T) {
	d := rigWith(t, newScreen())
	s, _ := d.knobs.Table.Find("custom1_dashboard")
	if !slices.Contains(s.Labels(), "Tessera") {
		t.Errorf("dashboards offered: %q", s.Labels())
	}
	if s, _ := rig(
		t,
	).knobs.Table.Find(
		"custom1_dashboard",
	); slices.Contains(
		s.Labels(),
		"Tessera",
	) {
		t.Error("Tessera offered on a device without it")
	}
}

func TestTesseraOffersItsPagesAsViews(t *testing.T) {
	d := rigWith(t, newScreen(
		page("dashboard", "00000000000000a1", "Kitchen", 1),
		page("dashboard", "00000000000000b2", "", 2),
	))
	change(t, d, "tessera", "on")
	change(t, d, "custom1_dashboard", "tessera")
	if got, want := choices(d, 0), []string{"Kitchen", "Page 2"}; !slices.Equal(got, want) {
		t.Errorf("pages read %q, want %q", got, want)
	}
}

func TestPagesNameTheirScreenOnABoardWithTwo(t *testing.T) {
	d := rigWith(t, newScreen(
		page("landscape", "00000000000000a1", "Kitchen", 1),
		page("portrait", "00000000000000b2", "", 1),
	))
	change(t, d, "tessera", "on")
	change(t, d, "custom1_dashboard", "tessera")
	got := choices(d, 0)
	want := []string{"Kitchen (Landscape)", "Page 1 (Portrait)"}
	if !slices.Equal(got, want) {
		t.Errorf("pages read %q, want %q", got, want)
	}
}

func TestATesseraPageAppNeedsTesseraRunning(t *testing.T) {
	tessera := newScreen(page("dashboard", "00000000000000a1", "Kitchen", 1))
	d := rigWith(t, tessera)
	change(t, d, "custom2_dashboard", "tessera")
	change(t, d, "custom2_view", "00000000000000a1")
	if got := shown(d); len(got) != 0 {
		t.Fatalf("a page app with Tessera stopped: %v", got)
	}

	change(t, d, "tessera", "on")
	if !tessera.Runs() {
		t.Fatal("the toggle left Tessera stopped")
	}
	if got := shown(d); len(got) != 1 {
		t.Fatalf("apps with Tessera running: %v", got)
	}
	choices(d, 1)
	if got := d.o.Apps.List()[0].Label(); got != "Kitchen" {
		t.Errorf("the app reads %q, want the page's title", got)
	}

	change(t, d, "tessera", "off")
	if tessera.Runs() {
		t.Error("turning the toggle off left Tessera running")
	}
	if got := shown(d); len(got) != 0 {
		t.Errorf("apps after the toggle went off: %v", got)
	}
}

func TestTesseraHomeShowsPagesWithoutTheToggle(t *testing.T) {
	tessera := newScreen()
	tessera.home = true
	d := rigWith(t, tessera)
	change(t, d, "custom1_dashboard", "tessera")
	if got := shown(d); len(got) != 1 {
		t.Errorf("apps with Tessera as home: %v", got)
	}
	if got := d.o.Apps.List()[0].Label(); got != "Tessera" {
		t.Errorf("a Tessera app with no page reads %q", got)
	}
}

func opened(t *testing.T, tessera *screen) string {
	t.Helper()
	select {
	case id := <-tessera.shown:
		return id
	case <-time.After(time.Second):
		t.Fatal("no page was shown")
		return ""
	}
}

func TestOpeningAPageOutsideTesseraHome(t *testing.T) {
	tessera := newScreen()
	d := rigWith(t, tessera)
	change(t, d, "tessera", "on")
	change(t, d, "custom1_dashboard", "tessera")
	change(t, d, "custom1_view", "00000000000000a1")
	d.o.Apps.List()[0].Open()
	if !slices.Contains(d.o.Shell.Views(), shell.View(d.list[0])) {
		t.Error("the page app did not open its own screen")
	}
	if got := opened(t, tessera); got != "00000000000000a1" {
		t.Errorf("showed page %q", got)
	}
}

func TestOpeningAPageOnTesseraHome(t *testing.T) {
	tessera := newScreen()
	tessera.home = true
	d := rigWith(t, tessera)
	change(t, d, "custom1_dashboard", "tessera")
	d.o.Shell.Push(&Dashboard{})
	d.o.Apps.List()[0].Open()
	if got := d.o.Shell.Views(); len(got) != 0 {
		t.Errorf("screens over home after opening the page: %v", got)
	}
	if got := opened(t, tessera); got != firstPage {
		t.Errorf("a slot with no page showed %q, want the first", got)
	}
}
