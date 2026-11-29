package youtube

import (
	"log/slog"
	"net/url"
)

const DialApp = "YouTube"

func DialTheme(form url.Values) (string, bool) {
	if form.Get("topic") == "music" {
		return ThemeMusic, true
	}
	switch theme := form.Get("theme"); theme {
	case ThemeYouTube, ThemeMusic, ThemeTV:
		return theme, true
	}
	return "", false
}

func (p *Protocol) Launch(form url.Values) {
	theme, ok := DialTheme(form)
	if !ok {
		slog.Warn(
			"youtube dial launch for no known theme",
			"theme",
			form.Get("theme"),
			"topic",
			form.Get("topic"),
		)
		return
	}
	code := form.Get("pairingCode")
	if code == "" {
		slog.Warn("youtube dial launch without a pairing code", "theme", theme)
		return
	}
	s := p.keeper
	s.mu.Lock()
	ctx := s.ctx
	s.mu.Unlock()
	if ctx == nil {
		slog.Warn("youtube dial launch before the lounge runs", "theme", theme)
		return
	}
	if err := s.pair(ctx, theme, code); err != nil {
		slog.Warn("youtube dial launch", "theme", theme, "err", err)
	}
}
