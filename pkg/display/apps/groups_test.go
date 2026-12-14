package apps

import (
	"slices"
	"testing"

	"github.com/ygelfand/libcountertop/pkg/display/theme"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

func TestEveryBuiltInAppHasItsSection(t *testing.T) {
	want := map[Section][]string{
		SectionHome: {schema.AppLights, schema.AppSwitches, schema.AppThermostat, schema.AppCameras,
			schema.AppDoorbell, schema.AppHomeAlarm},
		SectionEveryday: {
			schema.AppAlarms,
			schema.AppTimers,
			schema.AppCalendar,
			schema.AppShopping,
			schema.AppRecipes,
			schema.AppRadar,
		},
		SectionListen: {schema.AppPlayer, schema.AppMusic, schema.AppRadio},
		SectionWatch: {schema.AppTV, schema.AppYouTube, schema.AppPlex, schema.AppJellyfin,
			schema.AppTwitch, schema.AppPhotos},
		SectionMore: {schema.AppCalls, schema.AppMirror},
	}
	for sec, ids := range want {
		for _, id := range ids {
			if got := SectionOf(App{ID: id}); got != sec {
				t.Errorf("%s sits in %s, want %s", id, got, sec)
			}
		}
	}
	if got := SectionOf(App{ID: "dashboard1"}); got != SectionMore {
		t.Errorf("an unknown app sits in %s, want more", got)
	}
	if got := SectionOf(App{ID: "dashboard1", Section: SectionHome}); got != SectionHome {
		t.Errorf("an app's own section is ignored: %s", got)
	}
}

func TestAppsCanBeMovedBetweenSectionsAndBack(t *testing.T) {
	a, st, _ := rig(t)
	s := a.SectionSettings()
	if got, _ := s.Value(schema.AppPlayer); got != string(SectionListen) {
		t.Fatalf("the player starts in %s", got)
	}
	if err := s.Change(schema.AppPlayer, string(SectionHome)); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Value(schema.AppPlayer); got != string(SectionHome) {
		t.Errorf("the player moved to %s, want home", got)
	}
	if got := st.Get().Sections[schema.AppPlayer]; got != string(SectionHome) {
		t.Errorf("the move was saved as %q", got)
	}
	if err := s.Change(schema.AppPlayer, string(SectionListen)); err != nil {
		t.Fatal(err)
	}
	if st.Get().Sections != nil {
		t.Errorf("moving back left %v saved, want nothing", st.Get().Sections)
	}
	if err := s.Change(schema.AppPlayer, "garage"); err == nil {
		t.Error("a section that does not exist was taken")
	}
}

func TestTheWebPageListsEveryAppByName(t *testing.T) {
	a, _, _ := rig(t)
	fields := a.SectionSettings().Fields()
	if len(fields) != 3 {
		t.Fatalf("fields = %d, want one per app", len(fields))
	}
	for _, f := range fields {
		if f.Kind != "choice" || len(f.Choices) != len(Sections) || f.Title != f.Name {
			t.Errorf("field %+v", f)
		}
	}
}

func TestMovingAnAppStaysInItsSection(t *testing.T) {
	list := []App{
		named("a1"),
		named(schema.AppLights),
		named("a2"),
		named(schema.AppThermostat),
		named("a3"),
	}
	home := []App{named(schema.AppLights), named(schema.AppThermostat)}
	order := moveWithin(list, home, 1, 0, SectionOf)
	want := []string{"a1", schema.AppThermostat, "a2", schema.AppLights, "a3"}
	if !slices.Equal(order, want) {
		t.Errorf("order = %v, want %v: other apps keep their places", order, want)
	}
}

func TestSectionsShowInOrderAndEmptyOnesHide(t *testing.T) {
	list := []App{named(schema.AppCalls), named(schema.AppLights), named("x")}
	got := grouped(list, groups(schema.Apps{}), SectionOf)
	if len(got) != 2 || got[0][0].ID != schema.AppLights ||
		len(got[1]) != 2 || got[1][0].ID != schema.AppCalls || got[1][1].ID != "x" {
		t.Errorf("sections = %v, want home, then more with intercom and the unknown app", got)
	}
}

func TestTheBuiltInSectionsAreTheDefault(t *testing.T) {
	ids := make([]string, len(Sections))
	for i, sec := range Sections {
		ids[i] = string(sec)
	}
	gs, err := fitGroups(
		ids,
		make([]string, len(ids)),
		[]string{"accent", "warning", "accent2", "danger", "muted"},
	)
	if err != nil || gs != nil {
		t.Errorf("the built-in sections saved as %v, %v; want nothing: the default", gs, err)
	}
	if got := groups(schema.Apps{}); !slices.Equal(got, defaultGroups) {
		t.Errorf("nothing saved shows %v", got)
	}
	for i, g := range defaultGroups {
		if g.ID != string(Sections[i]) {
			t.Errorf("default group %d is %s, want %s", i, g.ID, Sections[i])
		}
	}
}

func TestSectionsCanBeRenamedReorderedAddedAndRemoved(t *testing.T) {
	gs, err := fitGroups(
		[]string{"watch", "home", "", ""},
		[]string{"", " House ", "Kitchen", "Kids"},
		[]string{"", "", "", ""},
	)
	if err != nil {
		t.Fatal(err)
	}
	want := []schema.AppGroup{
		{ID: "watch"},
		{ID: "home", Name: "House"},
		{ID: "group1", Name: "Kitchen"},
		{ID: "group2", Name: "Kids"},
	}
	if !slices.Equal(gs, want) {
		t.Errorf("groups = %v, want %v", gs, want)
	}
	if label(gs[1]) != "House" || label(gs[0]) != "Watch" || label(gs[2]) != "Kitchen" {
		t.Errorf("labels %q %q %q", label(gs[0]), label(gs[1]), label(gs[2]))
	}
}

func TestBadSectionListsAreRefused(t *testing.T) {
	for what, c := range map[string][3][]string{
		"no sections":         {{}, {}, {}},
		"a section twice":     {{"home", "home"}, {"", ""}, {"", ""}},
		"a new one unnamed":   {{"home", ""}, {"", " "}, {"", ""}},
		"a custom unnamed":    {{"group7"}, {""}, {""}},
		"lengths that clash":  {{"home"}, {"", ""}, {""}},
		"colors that clash":   {{"home"}, {""}, {"", ""}},
		"a color not #rrggbb": {{"home"}, {""}, {"blue"}},
		"a theme color typo":  {{"home"}, {""}, {"accent3"}},
		"a short hex color":   {{"home"}, {""}, {"#abc"}},
	} {
		if _, err := fitGroups(c[0], c[1], c[2]); err == nil {
			t.Errorf("%s was taken", what)
		}
	}
}

func TestAnAppAlwaysFindsASection(t *testing.T) {
	gs := []schema.AppGroup{{ID: "watch"}, {ID: "group1", Name: "Kitchen"}}
	moved := map[string]string{schema.AppLights: "group1", schema.AppTimers: "gone"}
	for app, want := range map[string]Section{
		schema.AppLights: "group1", // moved there
		schema.AppPhotos: "watch",  // its own
		schema.AppTimers: "group1", // moved somewhere gone, own gone, no More: the last
	} {
		if got := placeIn(gs, moved, App{ID: app}); got != want {
			t.Errorf("%s sits in %s, want %s", app, got, want)
		}
	}
}

func TestRemovingASectionForgetsMovesIntoIt(t *testing.T) {
	a, st, _ := rig(t)
	if err := a.SetGroups(
		[]string{"listen", "talk", ""},
		[]string{"", "", "Kitchen"},
		[]string{"", "", ""},
	); err != nil {
		t.Fatal(err)
	}
	if err := a.SectionSettings().Change(schema.AppPlayer, "group1"); err != nil {
		t.Fatal(err)
	}
	if got := a.sectionOf(named(schema.AppPlayer)); got != "group1" {
		t.Fatalf("the player is in %s, want the new group", got)
	}
	if err := a.SetGroups(
		[]string{"listen", "talk"},
		[]string{"", ""},
		[]string{"", ""},
	); err != nil {
		t.Fatal(err)
	}
	if st.Get().Sections != nil {
		t.Errorf("a move into a removed section stayed: %v", st.Get().Sections)
	}
	if got := a.sectionOf(named(schema.AppPlayer)); got != SectionListen {
		t.Errorf("the player went to %s, want back to listen", got)
	}
	ids, _, labels, _ := a.GroupList()
	if !slices.Equal(ids, []string{"listen", "talk"}) || labels[0] != "Listen" {
		t.Errorf("groups now %v %v", ids, labels)
	}
}

func TestResetBringsBackTheBuiltInSections(t *testing.T) {
	a, st, _ := rig(t)
	if err := a.SetGroups([]string{""}, []string{"Everything"}, []string{""}); err != nil {
		t.Fatal(err)
	}
	if err := a.ResetGroups(); err != nil {
		t.Fatal(err)
	}
	if st.Get().Groups != nil {
		t.Errorf("after a reset the groups are %v, want the default", st.Get().Groups)
	}
}

func TestThePreviewListsAppsWithTheirOwnSection(t *testing.T) {
	a, _, _ := rig(t)
	ids, labels, _, _, owns := a.AppList()
	if len(ids) != 3 || labels[0] != ids[0] {
		t.Fatalf("apps %v %v", ids, labels)
	}
	for i, id := range ids {
		if owns[i] != string(SectionOf(App{ID: id})) {
			t.Errorf("%s says it belongs to %s", id, owns[i])
		}
	}
}

func TestTalkIsNoLongerBuiltInButAListSavedWithItStillReads(t *testing.T) {
	if slices.Contains(Sections, Section("talk")) {
		t.Error("talk is still a built-in section")
	}
	gs, err := fitGroups([]string{"home", "talk"}, []string{"", ""}, []string{"", ""})
	if err != nil {
		t.Fatalf("a list saved with talk is refused: %v", err)
	}
	if got := label(gs[1]); got != "Talk" {
		t.Errorf("talk reads %q, want Talk", got)
	}
}

func TestThePreviewGetsEachAppsGlyph(t *testing.T) {
	a, _, _ := rig(t)
	a.Add(App{ID: "lights2", Name: func() string { return "Lights" }, Icon: "mdi:lightbulb"})
	ids, _, glyphs, _, _ := a.AppList()
	for i, id := range ids {
		if id == "lights2" && glyphs[i] == "" {
			t.Error("an app with an mdi icon has no glyph")
		}
	}
	if len(a.IconFont()) == 0 {
		t.Error("no icon font")
	}
}

func TestASectionKeepsTheColorItWasGiven(t *testing.T) {
	gs, err := fitGroups(
		[]string{"home", "watch", ""},
		[]string{"", "", "Kitchen"},
		[]string{" #AA3366 ", "", "336699"},
	)
	if err != nil {
		t.Fatal(err)
	}
	if gs == nil || gs[0].Color != "#aa3366" || gs[1].Color != "" || gs[2].Color != "#336699" {
		t.Errorf("colors saved as %+v", gs)
	}
	gs, err = fitGroups([]string{"home"}, []string{""}, []string{" Accent2 "})
	if err != nil || gs[0].Color != "accent2" {
		t.Errorf("colors saved as %+v", gs)
	}
}

func TestAColoredBuiltInListIsNoLongerTheDefault(t *testing.T) {
	ids := make([]string, len(Sections))
	colors := []string{"#112233", "warning", "accent2", "danger", "muted"}
	for i, sec := range Sections {
		ids[i] = string(sec)
	}
	gs, err := fitGroups(ids, make([]string, len(ids)), colors)
	if err != nil || gs == nil || gs[0].Color != "#112233" {
		t.Errorf("the built-in sections with a color saved as %v, %v", gs, err)
	}
}

func TestASectionTakesItsThemeColorOrItsOwn(t *testing.T) {
	ocean, _ := theme.ByName("Ocean")
	plum, _ := theme.ByName("Plum")
	own, _ := theme.ParseColor("#112233")
	home := schema.AppGroup{ID: "home", Color: "warning"}

	if got := tint(ocean, home, 0); got != ocean.Warning {
		t.Errorf("home in Ocean = %v, want its warning %v", got, ocean.Warning)
	}
	if got := tint(plum, home, 0); got != plum.Warning {
		t.Errorf("home in Plum = %v, want its warning %v", got, plum.Warning)
	}
	if got := tint(plum, schema.AppGroup{ID: "home", Color: "#112233"}, 0); got != own {
		t.Errorf("home with its own color = %v, want %v", got, own)
	}
	if got := tint(ocean, schema.AppGroup{ID: "group1"}, 1); got != ocean.Accent2 {
		t.Errorf("a section with no color = %v, want the theme's in turn %v", got, ocean.Accent2)
	}
}

func TestThePaletteIsThePanelsTheme(t *testing.T) {
	a, _, _ := rig(t)
	names, colors := a.GroupPalette()
	pal := theme.Default()
	if !slices.Equal(names, theme.NamedColors) || len(colors) != len(names) ||
		colors[0] != pal.Accent.String() {
		t.Errorf("palette %v %v", names, colors)
	}
}
