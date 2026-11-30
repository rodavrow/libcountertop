package webapp

import (
	gogui "github.com/go-gui-org/go-gui/gui"

	"github.com/ygelfand/libcountertop/pkg/media/cast/engine"
)

type key struct {
	name string
	code int
	text string
}

var keys = map[gogui.KeyCode]key{
	gogui.KeyBackspace: {name: "Backspace", code: 8},
	gogui.KeyEnter:     {name: "Enter", code: 13, text: "\r"},
}

func (k key) event(kind string) map[string]any {
	e := map[string]any{
		"type":                  kind,
		"key":                   k.name,
		"code":                  k.name,
		"windowsVirtualKeyCode": k.code,
		"nativeVirtualKeyCode":  k.code,
	}
	if kind == "keyDown" {
		e["text"] = k.text
	}
	return e
}

// Typing reports whether a text field on the page has focus, so the keyboard should show.
func (p *page) Typing() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.field && p.tab != nil
}

func (p *page) Type(ch rune) {
	if tab := p.current(); tab != nil {
		_ = tab.Call("Input.insertText", map[string]any{"text": string(ch)})
	}
}

func (p *page) Press(code gogui.KeyCode) {
	k, ok := keys[code]
	tab := p.current()
	if !ok || tab == nil {
		return
	}
	down := "rawKeyDown"
	if k.text != "" {
		down = "keyDown"
	}
	_ = tab.Call("Input.dispatchKeyEvent", k.event(down))
	_ = tab.Call("Input.dispatchKeyEvent", k.event("keyUp"))
}

func (p *page) Hide() {
	if tab := p.current(); tab != nil {
		_ = tab.Call("Runtime.evaluate", map[string]any{"expression": "window.countertopHide()"})
	}
	p.typing(false)
}

func (p *page) current() *engine.Page {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.tab
}

func (p *page) typing(on bool) {
	p.mu.Lock()
	changed := p.field != on
	p.field = on
	p.mu.Unlock()
	if changed {
		p.redraw()
	}
}
