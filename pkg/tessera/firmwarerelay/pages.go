package firmwarerelay

import (
	"encoding/json"
	"fmt"

	esphome "github.com/ygelfand/go-esphome-device"
)

type Page struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Number int    `json:"number"`
}

func (r *Relay) Pages() ([]Page, error) {
	answer, err := r.call("list_pages", nil)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(answer)
	if err != nil {
		return nil, err
	}
	var got struct {
		Pages []Page `json:"pages"`
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		return nil, fmt.Errorf("tessera: pages: %w", err)
	}
	return got.Pages, nil
}

func (r *Relay) ShowPage(id string) error {
	_, err := r.call("show_page", map[string]any{"page": id})
	return err
}

func (r *Relay) call(name string, values map[string]any) (any, error) {
	r.mu.Lock()
	m := r.services[name]
	r.mu.Unlock()
	if m == nil {
		return nil, fmt.Errorf("tessera: the screen has no %s action", name)
	}
	call, err := esphome.NewCall(values)
	if err != nil {
		return nil, err
	}
	return r.action(m).Run(call)
}
