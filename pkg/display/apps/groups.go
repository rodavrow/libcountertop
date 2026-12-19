package apps

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/ygelfand/libcountertop/pkg/display/icons"
	"github.com/ygelfand/libcountertop/pkg/display/theme"
	"github.com/ygelfand/libcountertop/pkg/display/widgets"
	"github.com/ygelfand/libcountertop/pkg/say"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

// Section is a group of apps on the Apps screen, by its ID.
type Section string

// The built-in sections, the ones the screen starts with.
const (
	SectionHome     Section = "home"
	SectionEveryday Section = "everyday"
	SectionListen   Section = "listen"
	SectionWatch    Section = "watch"
	// SectionMore holds whatever no other section claims.
	SectionMore Section = "more"
)

// Sections are the built-in sections, in the order the screen starts with.
var Sections = []Section{
	SectionHome, SectionEveryday, SectionListen, SectionWatch, SectionMore,
}

var defaultGroups = []schema.AppGroup{
	{ID: string(SectionHome), Color: "accent"},
	{ID: string(SectionEveryday), Color: "warning"},
	{ID: string(SectionListen), Color: "accent2"},
	{ID: string(SectionWatch), Color: "danger"},
	{ID: string(SectionMore), Color: "muted"},
}

const (
	groupsMost = 20
	nameMost   = 40
)

var builtin = map[string]Section{
	schema.AppLights:     SectionHome,
	schema.AppSwitches:   SectionHome,
	schema.AppThermostat: SectionHome,
	schema.AppCameras:    SectionHome,
	schema.AppDoorbell:   SectionHome,
	schema.AppHomeAlarm:  SectionHome,

	schema.AppAlarms:   SectionEveryday,
	schema.AppTimers:   SectionEveryday,
	schema.AppCalendar: SectionEveryday,
	schema.AppShopping: SectionEveryday,
	schema.AppRecipes:  SectionEveryday,
	schema.AppRadar:    SectionEveryday,

	schema.AppPlayer: SectionListen,
	schema.AppMusic:  SectionListen,
	schema.AppRadio:  SectionListen,

	schema.AppTV:       SectionWatch,
	schema.AppYouTube:  SectionWatch,
	schema.AppPlex:     SectionWatch,
	schema.AppJellyfin: SectionWatch,
	schema.AppTwitch:   SectionWatch,
	schema.AppIPTV:     SectionWatch,
	schema.AppPhotos:   SectionWatch,
}

// SectionOf is the built-in section an app belongs to.
func SectionOf(app App) Section {
	if slices.Contains(Sections, app.Section) {
		return app.Section
	}
	if g, ok := builtin[app.ID]; ok {
		return g
	}
	return SectionMore
}

// groups are the sections the screen shows now, in order.
func groups(c schema.Apps) []schema.AppGroup {
	if len(c.Groups) > 0 {
		return c.Groups
	}
	return slices.Clone(defaultGroups)
}

func has(gs []schema.AppGroup, id Section) bool {
	return slices.ContainsFunc(gs, func(g schema.AppGroup) bool { return g.ID == string(id) })
}

// placeIn is where an app sits among gs: where it was moved, else its built-in section,
// else More, else the last section, so no app ever goes missing.
func placeIn(gs []schema.AppGroup, moved map[string]string, app App) Section {
	for _, try := range []Section{Section(moved[app.ID]), SectionOf(app), SectionMore} {
		if try != "" && has(gs, try) {
			return try
		}
	}
	return Section(gs[len(gs)-1].ID)
}

// catalogued is whether a section has a name of its own in the catalog: the built-in ones,
// and ones that used to be, so a list saved with them still reads.
func catalogued(id string) bool { return !say.Missing("apps.section." + id) }

// label is a section's name: the one given it, else its catalog one.
func label(g schema.AppGroup) string {
	if g.Name != "" {
		return g.Name
	}
	if catalogued(g.ID) {
		return say.T("apps.section." + g.ID)
	}
	return g.ID
}

// tint is a section's color: a theme color by name, a #rrggbb, else the theme's in turn.
func tint(pal theme.Theme, g schema.AppGroup, at int) theme.Color {
	if c, ok := pal.Named(g.Color); ok {
		return c
	}
	if c, ok := theme.ParseColor(g.Color); ok {
		return c
	}
	cycle := []theme.Color{pal.Accent, pal.Accent2, pal.Success, pal.Warning, pal.Danger}
	return cycle[at%len(cycle)]
}

func fitColor(s string) (string, error) {
	c := strings.ToLower(strings.TrimSpace(s))
	if c == "" || slices.Contains(theme.NamedColors, c) {
		return c, nil
	}
	if _, ok := theme.ParseColor(c); !ok {
		return "", fmt.Errorf("color %q is not a theme color or #rrggbb", s)
	}
	if !strings.HasPrefix(c, "#") {
		c = "#" + c
	}
	return c, nil
}

// grouped splits the app list into its sections, each in app order; empty ones are left out.
func grouped(list []App, gs []schema.AppGroup, sectionOf func(App) Section) [][]App {
	var out [][]App
	for _, g := range gs {
		var in []App
		for _, app := range list {
			if sectionOf(app) == Section(g.ID) {
				in = append(in, app)
			}
		}
		if len(in) > 0 {
			out = append(out, in)
		}
	}
	return out
}

// moveWithin moves an app inside its section and keeps the one app order the settings hold.
func moveWithin(list []App, group []App, from, to int, sectionOf func(App) Section) []string {
	if from == to || from < 0 || to < 0 || from >= len(group) || to >= len(group) {
		return nil
	}
	moved := group[from]
	in := slices.Insert(slices.Delete(slices.Clone(group), from, from+1), to, moved)
	next := 0
	order := make([]string, len(list))
	for n, app := range list {
		if sectionOf(app) == sectionOf(moved) {
			app = in[next]
			next++
		}
		order[n] = app.ID
	}
	return order
}

// fitGroups checks an edited list of sections: names trimmed, new ones given IDs, at
// least one kept. The built-in list, unrenamed, comes back as nil: the default.
func fitGroups(ids, names, colors []string) ([]schema.AppGroup, error) {
	if len(ids) != len(names) || len(ids) != len(colors) {
		return nil, fmt.Errorf(
			"apps: %d section IDs for %d names and %d colors", len(ids), len(names), len(colors))
	}
	if len(ids) == 0 {
		return nil, fmt.Errorf("apps: keep at least one section")
	}
	if len(ids) > groupsMost {
		return nil, fmt.Errorf("apps: at most %d sections", groupsMost)
	}
	taken := map[string]bool{}
	for _, id := range ids {
		if id != "" {
			if taken[id] {
				return nil, fmt.Errorf("apps: section %q is listed twice", id)
			}
			taken[id] = true
		}
	}
	out := make([]schema.AppGroup, len(ids))
	next := 1
	for i, id := range ids {
		name := strings.TrimSpace(names[i])
		if r := []rune(name); len(r) > nameMost {
			name = string(r[:nameMost])
		}
		if id == "" {
			if name == "" {
				return nil, fmt.Errorf("apps: a new section needs a name")
			}
			for taken["group"+strconv.Itoa(next)] {
				next++
			}
			id = "group" + strconv.Itoa(next)
			taken[id] = true
		}
		if name == "" && !catalogued(id) {
			return nil, fmt.Errorf("apps: section %q needs a name", id)
		}
		color, err := fitColor(colors[i])
		if err != nil {
			return nil, fmt.Errorf("apps: section %q: %w", id, err)
		}
		out[i] = schema.AppGroup{ID: id, Name: name, Color: color}
	}
	if slices.Equal(out, defaultGroups) {
		return nil, nil
	}
	return out, nil
}

// sectionOf is where an app sits now.
func (a *Apps) sectionOf(app App) Section {
	c := a.options.Settings.Read()
	return placeIn(groups(c), c.Sections, app)
}

// GroupList is the Apps screen's sections now, for the web page's group editor.
func (a *Apps) GroupList() (ids, names, labels, colors []string) {
	for _, g := range groups(a.options.Settings.Read()) {
		ids = append(ids, g.ID)
		names = append(names, g.Name)
		labels = append(labels, label(g))
		colors = append(colors, g.Color)
	}
	return ids, names, labels, colors
}

// SetGroups replaces the sections. Apps moved into one that is gone go back to their own.
func (a *Apps) SetGroups(ids, names, colors []string) error {
	gs, err := fitGroups(ids, names, colors)
	if err != nil {
		return err
	}
	a.set("groups", func(c *schema.Apps) {
		c.Groups = gs
		kept := groups(*c)
		var moved map[string]string
		for app, to := range c.Sections {
			if has(kept, Section(to)) {
				if moved == nil {
					moved = map[string]string{}
				}
				moved[app] = to
			}
		}
		c.Sections = moved
	})
	return nil
}

// GroupPalette is each theme color a section can name, as the panel's theme draws it now.
func (a *Apps) GroupPalette() (names, colors []string) {
	pal := widgets.Palette(a.options.Screen.Read())
	for _, name := range theme.NamedColors {
		c, _ := pal.Named(name)
		names = append(names, name)
		colors = append(colors, c.String())
	}
	return names, colors
}

// ResetGroups goes back to the built-in sections, unrenamed, in their own colors.
func (a *Apps) ResetGroups() error {
	ids := make([]string, len(defaultGroups))
	colors := make([]string, len(defaultGroups))
	for i, g := range defaultGroups {
		ids[i], colors[i] = g.ID, g.Color
	}
	return a.SetGroups(ids, make([]string, len(ids)), colors)
}

// AppList is every app, in app order, with its usual section, for the web page's preview.
// Each app comes with its icon as the screen draws it: a glyph of IconFont, or an SVG.
func (a *Apps) AppList() (ids, labels, glyphs, svgs, owns []string) {
	for _, app := range a.List() {
		ids = append(ids, app.ID)
		labels = append(labels, app.Label())
		glyph := ""
		if app.SVG == "" {
			glyph = icons.Glyph(icons.Named(app.Icon))
		}
		glyphs = append(glyphs, glyph)
		svgs = append(svgs, app.SVG)
		owns = append(owns, string(SectionOf(app)))
	}
	return ids, labels, glyphs, svgs, owns
}

// IconFont is the font the app glyphs are drawn from, for the web page's previews.
func (a *Apps) IconFont() []byte { return icons.MDI }
