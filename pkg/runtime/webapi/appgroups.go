package webapi

import (
	"encoding/json"
	"io"
	"net/http"
)

const groupsBodyMost = 8 << 10

// AppGroups is the Apps screen's sections, for the web page's group editor.
type AppGroups interface {
	GroupList() (ids, names, labels, colors []string)
	GroupPalette() (names, colors []string)
	SetGroups(ids, names, colors []string) error
	ResetGroups() error
	// AppList is every app with its icon and usual section, for the previews: the icon
	// is a glyph of IconFont, or an SVG.
	AppList() (ids, labels, glyphs, svgs, owns []string)
	IconFont() []byte
}

type groupedApp struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Glyph string `json:"glyph,omitempty"`
	SVG   string `json:"svg,omitempty"`
	Own   string `json:"own"`
}

type appGroup struct {
	ID    string `json:"id"`
	Name  string `json:"name,omitempty"`
	Label string `json:"label,omitempty"`
	Color string `json:"color,omitempty"`
}

type namedColor struct {
	Name  string `json:"name"`
	Color string `json:"color"`
}

func (a *API) appGroups(w http.ResponseWriter, r *http.Request) {
	if a.o.AppGroups == nil {
		http.NotFound(w, r)
		return
	}
	ids, names, labels, colors := a.o.AppGroups.GroupList()
	out := make([]appGroup, len(ids))
	for i := range ids {
		out[i] = appGroup{ID: ids[i], Name: names[i], Label: labels[i], Color: colors[i]}
	}
	ids, labels, glyphs, svgs, owns := a.o.AppGroups.AppList()
	list := make([]groupedApp, len(ids))
	for i := range ids {
		list[i] = groupedApp{
			ID:    ids[i],
			Label: labels[i],
			Glyph: glyphs[i],
			SVG:   svgs[i],
			Own:   owns[i],
		}
	}
	names, colors = a.o.AppGroups.GroupPalette()
	palette := make([]namedColor, len(names))
	for i := range names {
		palette[i] = namedColor{Name: names[i], Color: colors[i]}
	}
	reply(w, struct {
		Groups  []appGroup   `json:"groups"`
		Apps    []groupedApp `json:"apps"`
		Palette []namedColor `json:"palette"`
	}{out, list, palette})
}

func (a *API) setAppGroups(w http.ResponseWriter, r *http.Request) {
	if a.o.AppGroups == nil {
		http.NotFound(w, r)
		return
	}
	var body struct {
		Groups []appGroup `json:"groups"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, groupsBodyMost)).Decode(&body); err != nil {
		http.Error(w, "send groups", http.StatusBadRequest)
		return
	}
	ids := make([]string, len(body.Groups))
	names := make([]string, len(body.Groups))
	colors := make([]string, len(body.Groups))
	for i, g := range body.Groups {
		ids[i], names[i], colors[i] = g.ID, g.Name, g.Color
	}
	if err := a.o.AppGroups.SetGroups(ids, names, colors); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) resetAppGroups(w http.ResponseWriter, r *http.Request) {
	if a.o.AppGroups == nil {
		http.NotFound(w, r)
		return
	}
	if err := a.o.AppGroups.ResetGroups(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// iconFont serves the font the previews draw app glyphs with; it does not change, so
// the browser keeps it.
func (a *API) iconFont(w http.ResponseWriter, r *http.Request) {
	if a.o.AppGroups == nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "font/ttf")
	w.Header().Set("Cache-Control", "private, max-age=604800")
	_, _ = w.Write(a.o.AppGroups.IconFont())
}
