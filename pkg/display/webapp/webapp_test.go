package webapp

import (
	"testing"
	"time"

	"github.com/ygelfand/libcountertop/pkg/display/screens"
	"github.com/ygelfand/libcountertop/pkg/display/shell"
	"github.com/ygelfand/libcountertop/pkg/runtime/component"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

// The screens package shows the on-screen keyboard for a covering view that is a TypingPage.
var _ screens.TypingPage = (*View)(nil)

// The component registry publishes settings to Home Assistant only from component.Entities.
var _ component.Entities = (*App)(nil)

type section struct{ at schema.WebApp }

func (s *section) Read() schema.WebApp { return s.at }

func (s *section) Update(change func(*schema.WebApp)) error {
	change(&s.at)
	return nil
}

func newApp(at schema.WebApp) (*App, *section) {
	s := &section{at: at}
	return New(Options{Shell: shell.New(), Settings: s}), s
}

func TestTheTileIsNamedAfterTheSetting(t *testing.T) {
	a, _ := newApp(schema.WebApp{Name: "  TV  "})
	if got := a.App().Label(); got != "TV" {
		t.Errorf("label = %q, want TV", got)
	}
}

func TestAnUnnamedTileIsCalledWebApp(t *testing.T) {
	a, _ := newApp(schema.DefaultWebApp())
	if got := a.App().Label(); got != "Web app" {
		t.Errorf("label = %q, want Web app", got)
	}
}

func TestAnEmptyIconFallsBackToTheDefault(t *testing.T) {
	a, _ := newApp(schema.WebApp{Icon: " "})
	if got := a.App().Icon; got != schema.WebAppIcon {
		t.Errorf("icon = %q, want %q", got, schema.WebAppIcon)
	}
}

func TestTheChosenIconIsUsed(t *testing.T) {
	a, _ := newApp(schema.WebApp{Icon: "mdi:television"})
	if got := a.App().Icon; got != "mdi:television" {
		t.Errorf("icon = %q, want mdi:television", got)
	}
}

func TestOpeningPushesTheView(t *testing.T) {
	a, _ := newApp(schema.DefaultWebApp())
	a.App().Open()
	if top := a.o.Shell.Top(); top != a.view {
		t.Errorf("top = %v, want the web app", top)
	}
}

func TestTheScreenIsOnlyForItsOwnView(t *testing.T) {
	a, _ := newApp(schema.DefaultWebApp())
	if a.Screen(a.view) == nil {
		t.Error("no screen for the web app's view")
	}
	other, _ := newApp(schema.DefaultWebApp())
	if a.Screen(other.view) != nil {
		t.Error("a screen for another view")
	}
}

func TestTheViewStaysOpenUntilClosed(t *testing.T) {
	a, _ := newApp(schema.DefaultWebApp())
	if !a.view.Covers() || a.view.Timeout() < 365*24*time.Hour {
		t.Errorf("covers = %v, timeout = %v", a.view.Covers(), a.view.Timeout())
	}
}

func TestSettingsSaveThroughTheTable(t *testing.T) {
	a, s := newApp(schema.DefaultWebApp())
	if err := a.Settings().Change("url", " tv.lan:8080 "); err != nil {
		t.Fatal(err)
	}
	if err := a.Settings().Change("scale", "80"); err != nil {
		t.Fatal(err)
	}
	if s.at.URL != "tv.lan:8080" || s.at.Scale != 80 {
		t.Errorf("saved %+v, want url tv.lan:8080 and scale 80", s.at)
	}
}

func TestAScaleOutsideTheRangeIsRefused(t *testing.T) {
	a, s := newApp(schema.DefaultWebApp())
	if err := a.Settings().Change("scale", "400"); err == nil {
		t.Error("scale 400 was taken")
	}
	if s.at.Scale != schema.DefaultWebApp().Scale {
		t.Errorf("scale = %d, want the default", s.at.Scale)
	}
}

func TestAClosedPageDoesNotAskForTheKeyboard(t *testing.T) {
	a, _ := newApp(schema.DefaultWebApp())
	a.view.page.typing(true)
	if a.view.Typing() {
		t.Error("typing with no page open")
	}
}

func TestOpeningWithNoAddressStartsNoPage(t *testing.T) {
	a, _ := newApp(schema.DefaultWebApp())
	a.App().Open()
	a.view.page.mu.Lock()
	started := a.view.page.stop != nil
	a.view.page.mu.Unlock()
	if started {
		t.Error("a page session started with no address")
	}
}

func TestRegressionEveryWebAppSettingReachesHomeAssistant(t *testing.T) {
	a, _ := newApp(schema.DefaultWebApp())
	if got, want := len(a.Entities()), len(NewTable().Rows()); got != want {
		t.Errorf("%d entities, want one per setting (%d)", got, want)
	}
}
