package apps

import (
	"fmt"
	"maps"

	"github.com/ygelfand/libcountertop/pkg/say"
	setting "github.com/ygelfand/libcountertop/pkg/settings"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

// SectionsDomain is where the web page finds the App groups settings.
const SectionsDomain = "appsections"

// SectionSettings move apps between the Apps screen's sections, one row per app.
// The rows follow the app list, so apps added later, such as custom dashboards, appear too.
type SectionSettings struct{ apps *Apps }

func (a *Apps) SectionSettings() *SectionSettings { return &SectionSettings{apps: a} }

func (s *SectionSettings) Domain() string { return SectionsDomain }

func (s *SectionSettings) Names() []string {
	list := s.apps.List()
	out := make([]string, len(list))
	for i, app := range list {
		out[i] = app.ID
	}
	return out
}

func (s *SectionSettings) find(name string) (App, bool) {
	for _, app := range s.apps.List() {
		if app.ID == name {
			return app, true
		}
	}
	return App{}, false
}

func (s *SectionSettings) Value(name string) (string, error) {
	app, ok := s.find(name)
	if !ok {
		return "", fmt.Errorf("apps: no app %q", name)
	}
	return string(s.apps.sectionOf(app)), nil
}

// Change moves an app; back to its own section, the move is forgotten.
func (s *SectionSettings) Change(name, value string) error {
	to := Section(value)
	gs := groups(s.apps.options.Settings.Read())
	if !has(gs, to) {
		return fmt.Errorf("apps: %q is not a section", value)
	}
	app, ok := s.find(name)
	if !ok {
		app = App{ID: name}
	}
	own := placeIn(gs, nil, app)
	s.apps.set("sections", func(c *schema.Apps) {
		moved := maps.Clone(c.Sections)
		if moved == nil {
			moved = map[string]string{}
		}
		if to == own {
			delete(moved, name)
		} else {
			moved[name] = string(to)
		}
		if len(moved) == 0 {
			moved = nil
		}
		c.Sections = moved
	})
	return nil
}

func (s *SectionSettings) Fields() []setting.Field {
	gs := groups(s.apps.options.Settings.Read())
	choices := make([]setting.FieldChoice, len(gs))
	for i, g := range gs {
		choices[i] = setting.FieldChoice{Value: g.ID, Label: label(g)}
	}
	list := s.apps.List()
	out := make([]setting.Field, 0, len(list))
	for _, app := range list {
		out = append(out, setting.Field{
			ID:      SectionsDomain + "_" + app.ID,
			Name:    app.ID,
			Title:   app.Label(),
			Group:   say.T("appsections.group"),
			Kind:    setting.Choice.String(),
			Value:   string(s.apps.sectionOf(app)),
			Choices: choices,
		})
	}
	return out
}

// Export and Import carry the moves to other devices.
func (s *SectionSettings) Export() map[string]string {
	out := map[string]string{}
	for _, name := range s.Names() {
		if v, err := s.Value(name); err == nil {
			out[name] = v
		}
	}
	return out
}

func (s *SectionSettings) Import(values map[string]string) (int, error) {
	changed := 0
	var errs []error
	for name, v := range values {
		if now, err := s.Value(name); err == nil && now == v {
			continue
		}
		if err := s.Change(name, v); err != nil {
			errs = append(errs, err)
			continue
		}
		changed++
	}
	if len(errs) > 0 {
		return changed, fmt.Errorf("apps: %v", errs)
	}
	return changed, nil
}
