package customdashboards

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ygelfand/libcountertop/pkg/display/apps"
	"github.com/ygelfand/libcountertop/pkg/display/shell"
	"github.com/ygelfand/libcountertop/pkg/homeassistant/lovelaceview"
	"github.com/ygelfand/libcountertop/pkg/hook"
	setting "github.com/ygelfand/libcountertop/pkg/settings"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
	"github.com/ygelfand/libcountertop/pkg/settings/storage"
)

type lists struct{}

func (lists) Dashboards() []setting.Option {
	return []setting.Option{{Value: "energy", Label: "Energy"}}
}

func (lists) Views(string) []setting.Option { return nil }

func (lists) View(name string, path func() string) *lovelaceview.View {
	return lovelaceview.NewView(lovelaceview.Options{Name: name, Path: path})
}

func rig(t *testing.T) *Dashboards {
	t.Helper()
	return rigWith(t, nil)
}

func rigWith(t *testing.T, tessera *screen) *Dashboards {
	t.Helper()
	dir := t.TempDir()
	st, err := storage.Load(filepath.Join(dir, "dashboards.json"), schema.Dashboards{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := storage.Load(filepath.Join(dir, "apps.json"), schema.Apps{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	s := shell.New()
	t.Cleanup(s.Close)
	o := Options{
		Settings: storage.Bind(
			func() *storage.Store[schema.Dashboards] { return st },
			func(c *schema.Dashboards) *schema.Dashboards { return c },
		),
		Lovelace: lists{},
		Listed:   &hook.Hook[struct{}]{},
		Shell:    s,
		Apps: apps.New(apps.Options{
			Settings: storage.Bind(
				func() *storage.Store[schema.Apps] { return saved },
				func(c *schema.Apps) *schema.Apps { return c },
			),
			Shell: s,
		}),
	}
	if tessera != nil {
		o.Tessera, o.Running = tessera, &tessera.running
	}
	return New(o)
}

func write(t *testing.T, d *Dashboards, c *schema.Dashboards, setting, value string) error {
	t.Helper()
	s, ok := d.knobs.Table.Find(setting)
	if !ok {
		t.Fatalf("no setting %s", setting)
	}
	return s.Write(c, value)
}

func TestASlotBecomesAnApp(t *testing.T) {
	d := rig(t)
	var c schema.Dashboards
	for _, w := range [][2]string{
		{"custom3_name", " Energy "},
		{"custom3_dashboard", "/dashboard-energy/"},
		{"custom3_view", "today"},
	} {
		if err := write(t, d, &c, w[0], w[1]); err != nil {
			t.Fatal(err)
		}
	}
	entries := c.Entries()
	if len(entries) != 1 {
		t.Fatalf("entries = %+v, want one", entries)
	}
	e := entries[0]
	if e.ID != "dashboard3" || e.Name != "Energy" || e.Path() != "dashboard-energy/today" ||
		e.Glyph() != schema.DefaultDashboardIcon {
		t.Errorf("entry = %+v, path %q", e, e.Path())
	}
}

func TestAnotherDashboardForgetsTheView(t *testing.T) {
	d := rig(t)
	c := schema.Dashboards{List: []schema.CustomDashboard{{Dashboard: "a", View: "v"}}}
	if err := write(t, d, &c, "custom1_dashboard", "b"); err != nil {
		t.Fatal(err)
	}
	if got := c.Slot(0); got.Dashboard != "b" || got.View != "" {
		t.Errorf("slot = %+v, want dashboard b and no view", got)
	}
}

func TestWritingLeavesTheSavedListAlone(t *testing.T) {
	d := rig(t)
	saved := schema.Dashboards{List: make([]schema.CustomDashboard, 1, 4)}
	c := saved
	if err := write(t, d, &c, "custom1_name", "Kitchen"); err != nil {
		t.Fatal(err)
	}
	if saved.List[0].Name != "" {
		t.Errorf("the saved list changed: %+v", saved.List)
	}
}

func TestAppIDs(t *testing.T) {
	d := rig(t)
	c := schema.Dashboards{List: []schema.CustomDashboard{{ID: "energy", Dashboard: "a"}}}
	for _, tc := range []struct{ value, says string }{
		{"Bad Id", "lowercase"},
		{"player", "built-in"},
		{"energy", "custom dashboard 1"},
		{"dashboard3", "custom dashboard 3"},
	} {
		err := write(t, d, &c, "custom2_app", tc.value)
		if err == nil || !strings.Contains(err.Error(), tc.says) {
			t.Errorf("app ID %q: %v, want an error saying %q", tc.value, err, tc.says)
		}
	}
	if err := write(t, d, &c, "custom2_app", "garden"); err != nil {
		t.Errorf("app ID garden: %v", err)
	}
	if err := write(t, d, &c, "custom2_app", ""); err != nil {
		t.Errorf("clearing the app ID: %v", err)
	}
}

func TestEverySlotHasWords(t *testing.T) {
	d := rig(t)
	for _, f := range d.knobs.Fields() {
		if strings.HasPrefix(f.Title, domain+".") || strings.HasPrefix(f.Group, domain+".") ||
			strings.Contains(f.Help, domain+".") {
			t.Errorf(
				"%s shows an identifier: title %q, group %q, help %q",
				f.Name,
				f.Title,
				f.Group,
				f.Help,
			)
		}
	}
	s, _ := d.knobs.Table.Find("custom4_app")
	if !strings.Contains(s.Help(), "dashboard4") {
		t.Errorf("slot 4's app ID help %q does not name its own ID", s.Help())
	}
	if got := d.knobs.Table.Title(group(4)); !strings.Contains(got, "5") {
		t.Errorf("slot 5's group reads %q", got)
	}
}

func TestTheIconsAreInTheFont(t *testing.T) {
	if got := len(offered()); got != len(icons) {
		t.Errorf("the font draws %d of the %d offered icons", got, len(icons))
	}
}

func TestIcons(t *testing.T) {
	d := rig(t)
	var c schema.Dashboards
	for _, tc := range []struct{ value, want string }{
		{"mdi:flash", "mdi:flash"},
		{"Solar power", "mdi:solar-power"},
		{"MDI:Rocket", "mdi:rocket"},
		{"", ""},
	} {
		if err := write(t, d, &c, "custom1_icon", tc.value); err != nil {
			t.Errorf("icon %q: %v", tc.value, err)
			continue
		}
		if got := c.Slot(0).Icon; got != tc.want {
			t.Errorf("icon %q saved as %q, want %q", tc.value, got, tc.want)
		}
	}
	if err := write(t, d, &c, "custom1_icon", "mdi:no-such-icon-here"); err == nil {
		t.Error("an icon the font lacks was taken")
	}
}

func change(t *testing.T, d *Dashboards, setting, value string) {
	t.Helper()
	if err := d.knobs.Change(setting, value); err != nil {
		t.Fatalf("%s = %q: %v", setting, value, err)
	}
}

func shown(d *Dashboards) map[string]string {
	out := map[string]string{}
	for _, a := range d.o.Apps.List() {
		out[a.ID] = a.Icon
	}
	return out
}

func TestTheAppsFollowTheSlotsWithoutARestart(t *testing.T) {
	d := rig(t)
	if got := shown(d); len(got) != 0 {
		t.Fatalf("apps before any slot: %v", got)
	}

	change(t, d, "custom3_dashboard", "energy")
	if got := shown(d); len(got) != 1 || got["dashboard3"] != schema.DefaultDashboardIcon {
		t.Fatalf("after filling slot 3: %v", got)
	}
	first := d.list[2]

	change(t, d, "custom3_name", "Power")
	change(t, d, "custom3_view", "today")
	if d.list[2] != first {
		t.Error("a new name or view replaced the app")
	}
	if got := d.o.Apps.List()[0].Label(); got != "Power" {
		t.Errorf("the app reads %q after a rename, want Power", got)
	}

	change(t, d, "custom3_icon", "mdi:flash")
	change(t, d, "custom3_app", "power")
	if got := shown(d); len(got) != 1 || got["power"] != "mdi:flash" {
		t.Errorf("after a new icon and app ID: %v", got)
	}

	change(t, d, "custom3_dashboard", "")
	if got := shown(d); len(got) != 0 {
		t.Errorf("after clearing slot 3: %v", got)
	}
}

func TestAnOpenDashboardClosesWhenItsSlotIsCleared(t *testing.T) {
	d := rig(t)
	change(t, d, "custom1_dashboard", "energy")
	d.o.Apps.List()[0].Open()
	if !slices.Contains(d.o.Shell.Views(), shell.View(d.list[0])) {
		t.Fatal("opening the app showed nothing")
	}
	change(t, d, "custom1_dashboard", "")
	if len(d.o.Shell.Views()) != 0 {
		t.Errorf("the cleared slot's page is still open: %v", d.o.Shell.Views())
	}
}
