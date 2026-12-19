package customdashboards

import (
	"slices"
	"time"

	"github.com/ygelfand/libcountertop/pkg/say"
	setting "github.com/ygelfand/libcountertop/pkg/settings"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
	"github.com/ygelfand/libcountertop/pkg/tessera/firmwareview"
)

func label(p firmwareview.Page, screens bool) string {
	name := p.Title
	if name == "" {
		name = say.F(domain+".page", map[string]any{"N": p.Number})
	}
	if !screens {
		return name
	}
	return say.F(domain+".on_screen", map[string]any{
		"Page":   name,
		"Screen": say.T(domain + ".screen." + p.Screen),
	})
}

func (d *Dashboards) pages() []setting.Option {
	if d.o.Tessera == nil {
		return nil
	}
	list := d.o.Tessera.Pages()
	if len(list) == 0 {
		return nil
	}
	screens := slices.ContainsFunc(
		list,
		func(p firmwareview.Page) bool { return p.Screen != list[0].Screen },
	)
	out := make([]setting.Option, 0, len(list))
	titles := make(map[string]string, len(list))
	for _, p := range list {
		l := label(p, screens)
		titles[p.ID] = l
		out = append(out, setting.Option{Value: p.ID, Label: l})
	}
	d.mu.Lock()
	d.titles = titles
	d.mu.Unlock()
	return out
}

func (d *Dashboards) title(id string) string {
	d.mu.Lock()
	t, ok := d.titles[id]
	d.mu.Unlock()
	if ok {
		return t
	}
	d.refresh()
	return say.T(domain + ".tessera_page")
}

func (d *Dashboards) refresh() {
	d.mu.Lock()
	if time.Since(d.asked) < pagesAgain {
		d.mu.Unlock()
		return
	}
	d.asked = time.Now()
	d.mu.Unlock()
	go func() {
		if len(d.pages()) > 0 {
			d.o.Shell.Redraw()
		}
	}()
}

func (d *Dashboards) dashboardChoices() []setting.Option {
	out := d.o.Lovelace.Dashboards()
	if d.o.Tessera == nil {
		return out
	}
	return append(slices.Clip(out), setting.Option{Value: schema.TesseraDashboard, Key: "tessera"})
}

func (d *Dashboards) viewChoices(slot int) func() []setting.Option {
	return func() []setting.Option {
		c := d.current(slot)
		if !c.Tessera() {
			return d.o.Lovelace.Views(c.Dashboard)
		}
		out := d.pages()
		if c.View == "" ||
			slices.ContainsFunc(out, func(o setting.Option) bool { return o.Value == c.View }) {
			return out
		}
		return append(out, setting.Option{Value: c.View, Label: d.title(c.View)})
	}
}
