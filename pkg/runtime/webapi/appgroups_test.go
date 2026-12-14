package webapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"testing"
)

type shelves struct {
	ids, names, colors []string
	refuse             bool
}

func (s *shelves) GroupList() (ids, names, labels, colors []string) {
	labels = make([]string, len(s.ids))
	for i, id := range s.ids {
		labels[i] = id
		if s.names[i] != "" {
			labels[i] = s.names[i]
		}
	}
	colors = s.colors
	if colors == nil {
		colors = make([]string, len(s.ids))
	}
	return s.ids, s.names, labels, colors
}

func (s *shelves) AppList() (ids, labels, glyphs, svgs, owns []string) {
	return []string{
		"player",
	}, []string{
		"Media",
	}, []string{
		"\U000F040A",
	}, []string{
		"",
	}, []string{
		"listen",
	}
}

func (s *shelves) IconFont() []byte { return []byte("font") }

func (s *shelves) ResetGroups() error {
	s.ids, s.names, s.colors = []string{"home"}, []string{""}, []string{""}
	return nil
}

func (s *shelves) GroupPalette() (names, colors []string) {
	return []string{"accent", "muted"}, []string{"#36b6d6", "#7d9aa8"}
}

func (s *shelves) SetGroups(ids, names, colors []string) error {
	if s.refuse {
		return errors.New("apps: keep at least one section")
	}
	s.ids, s.names, s.colors = ids, names, colors
	return nil
}

func TestAppGroupsNeedTheApps(t *testing.T) {
	a, settings := controlFixture(t)
	if w := controlRequest(
		a,
		http.MethodGet,
		"/appgroups",
		"",
		nil,
		settings.v.Password,
	); w.Code != http.StatusNotFound {
		t.Errorf("app groups without them = %d, want 404", w.Code)
	}
}

func TestTheWebPageEditsAppGroups(t *testing.T) {
	a, settings := controlFixture(t)
	s := &shelves{ids: []string{"home", "watch"}, names: []string{"", ""}}
	a.o.AppGroups = s
	pass := settings.v.Password

	w := controlRequest(a, http.MethodGet, "/appgroups", "", nil, pass)
	var got struct {
		Groups  []appGroup
		Palette []namedColor
	}
	if w.Code != http.StatusOK || json.NewDecoder(w.Body).Decode(&got) != nil ||
		len(got.Groups) != 2 ||
		got.Groups[0].Label != "home" ||
		len(got.Palette) != 2 || got.Palette[0] != (namedColor{"accent", "#36b6d6"}) {
		t.Fatalf("groups = %d %+v", w.Code, got)
	}

	body := `{"groups":[{"id":"watch"},{"id":"home","name":"House","color":"#336699"},{"name":"Kitchen","color":"accent"}]}`
	if w := controlRequest(
		a,
		http.MethodPut,
		"/appgroups",
		body,
		nil,
		pass,
	); w.Code != http.StatusNoContent {
		t.Fatalf("saving = %d: %s", w.Code, w.Body.String())
	}
	if len(s.ids) != 3 || s.ids[0] != "watch" || s.names[1] != "House" || s.ids[2] != "" ||
		s.names[2] != "Kitchen" || s.colors[0] != "" || s.colors[1] != "#336699" || s.colors[2] != "accent" {
		t.Errorf("saved %v %v %v", s.ids, s.names, s.colors)
	}

	s.refuse = true
	if w := controlRequest(
		a,
		http.MethodPut,
		"/appgroups",
		`{"groups":[]}`,
		nil,
		pass,
	); w.Code != http.StatusBadRequest {
		t.Errorf("a refused list = %d, want 400", w.Code)
	}
	if w := controlRequest(
		a,
		http.MethodPut,
		"/appgroups",
		`nope`,
		nil,
		pass,
	); w.Code != http.StatusBadRequest {
		t.Errorf("not JSON = %d, want 400", w.Code)
	}
}

func TestTheWebPageResetsAppGroups(t *testing.T) {
	a, settings := controlFixture(t)
	s := &shelves{ids: []string{"group1"}, names: []string{"Everything"}}
	a.o.AppGroups = s
	w := controlRequest(a, http.MethodDelete, "/appgroups", "", nil, settings.v.Password)
	if w.Code != http.StatusNoContent || len(s.ids) != 1 || s.ids[0] != "home" {
		t.Errorf("reset = %d, groups %v", w.Code, s.ids)
	}
}

func TestThePreviewGetsEveryAppAndItsSection(t *testing.T) {
	a, settings := controlFixture(t)
	a.o.AppGroups = &shelves{ids: []string{"listen"}, names: []string{""}}
	w := controlRequest(a, http.MethodGet, "/appgroups", "", nil, settings.v.Password)
	var got struct{ Apps []groupedApp }
	if w.Code != http.StatusOK || json.NewDecoder(w.Body).Decode(&got) != nil ||
		len(got.Apps) != 1 ||
		got.Apps[0].Own != "listen" ||
		got.Apps[0].Label != "Media" {
		t.Errorf("apps = %d %+v", w.Code, got)
	}
}

func TestThePreviewsGetTheRealIcons(t *testing.T) {
	a, settings := controlFixture(t)
	a.o.AppGroups = &shelves{ids: []string{"listen"}, names: []string{""}}
	pass := settings.v.Password
	w := controlRequest(a, http.MethodGet, "/appgroups", "", nil, pass)
	var got struct{ Apps []groupedApp }
	if json.NewDecoder(w.Body).Decode(&got) != nil || len(got.Apps) != 1 ||
		got.Apps[0].Glyph != "\U000F040A" {
		t.Errorf("apps = %+v, want the player's glyph", got)
	}
	w = controlRequest(a, http.MethodGet, "/appgroups/font", "", nil, pass)
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "font/ttf" ||
		w.Body.String() != "font" {
		t.Errorf("font = %d %s %q", w.Code, w.Header().Get("Content-Type"), w.Body.String())
	}
}
