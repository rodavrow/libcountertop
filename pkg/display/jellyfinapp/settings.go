package jellyfinapp

import (
	"slices"

	"github.com/ygelfand/libcountertop/pkg/display/menu"
	"github.com/ygelfand/libcountertop/pkg/display/settings"
	"github.com/ygelfand/libcountertop/pkg/display/shell"
	"github.com/ygelfand/libcountertop/pkg/media/jellyfin"
	"github.com/ygelfand/libcountertop/pkg/say"
)

func (a *App) Page() *shell.Page { return SettingsPage(a.o.Jellyfin, a.o.Shell) }

func SettingsPage(s *jellyfin.Service, sh *shell.Shell) *shell.Page {
	page := settings.ServicePage(say.T("jellyfin.app"), s.Settings())
	rows := page.Build
	page.Build = func() ([]menu.Row, []func(int)) {
		fields, taps := rows()
		head := []menu.Row{{Label: say.T("jellyfin.status"), Value: Says(s.Status())}}
		var tail []menu.Row
		var tailTaps []func(int)
		if user := s.User(); user != "" {
			tail = append(tail, menu.Row{Label: say.T("jellyfin.user"), Value: user})
			tailTaps = append(tailTaps, nil)
		}
		switch s.Status() {
		case jellyfin.NoServer, jellyfin.SignedOut, jellyfin.Signing:
		default:
			tail = append(tail, menu.Row{Label: say.T("jellyfin.signout"), Kind: menu.Chevron})
			tailTaps = append(tailTaps, func(int) {
				s.SignOut()
				sh.Pop()
			})
		}
		return slices.Concat(head, fields, tail),
			slices.Concat(make([]func(int), len(head)), taps, tailTaps)
	}
	return page
}

func Says(st jellyfin.Status) string {
	return say.T("jellyfin.status." + [...]string{
		"signedout", "signing", "connecting", "ready", "refused", "unreachable", "noserver",
	}[st])
}
