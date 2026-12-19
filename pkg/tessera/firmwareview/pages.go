package firmwareview

import (
	"errors"
	"log/slog"

	"github.com/ygelfand/libcountertop/pkg/tessera/firmwarerelay"
)

type Page struct {
	Screen string
	firmwarerelay.Page
}

func (v *View) Pages() []Page {
	var out []Page
	for _, r := range v.relays() {
		pages, err := r.Pages()
		if err != nil {
			slog.Debug("tessera pages", "screen", r.Word(), "err", err)
			continue
		}
		for _, p := range pages {
			out = append(out, Page{Screen: r.Word(), Page: p})
		}
	}
	return out
}

func (v *View) ShowPage(id string) error {
	v.mu.Lock()
	var r *firmwarerelay.Relay
	if v.front != nil {
		r = v.front.screen.Relay
	}
	v.mu.Unlock()
	if r == nil {
		return errors.New("tessera: the screen is not running")
	}
	return r.ShowPage(id)
}
