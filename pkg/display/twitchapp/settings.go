package twitchapp

import (
	"github.com/ygelfand/libcountertop/pkg/display/menu"
	"github.com/ygelfand/libcountertop/pkg/display/shell"
	"github.com/ygelfand/libcountertop/pkg/media/twitch"
	"github.com/ygelfand/libcountertop/pkg/say"
)

func (a *App) Page() *shell.Page { return SettingsPage(a.o.Twitch, a.o.Shell) }

func SettingsPage(s *twitch.Service, sh *shell.Shell) *shell.Page {
	return &shell.Page{
		Title: say.T("twitch.app"),
		Build: func() ([]menu.Row, []func(int)) {
			c := s.Settings().Read()
			var rows []menu.Row
			var acts []func(int)
			toggle := func(label, hint string, on bool, name string) {
				rows = append(rows, menu.Row{Label: label, Hint: hint, Kind: menu.Toggle, On: on})
				acts = append(acts, func(int) { s.Choose(name, !on) })
			}
			if s.SignedIn() {
				rows = append(rows, menu.Row{Label: say.T("twitch.user"), Value: s.User()})
				acts = append(acts, nil)
			} else {
				rows = append(rows, menu.Row{Label: say.T("twitch.signin"),
					Hint: say.T("twitch.signin.hint"), Kind: menu.Chevron})
				acts = append(acts, func(int) {
					s.SignIn()
					sh.Pop()
				})
			}
			toggle(say.T("twitch.chat"), say.T("twitch.chat.hint"), c.Chat, "chat")
			toggle(say.T("twitch.adblock"), say.T("twitch.adblock.hint"), c.AdBlock, "adblock")
			if s.SignedIn() {
				toggle(say.T("twitch.points"), say.T("twitch.points.hint"), c.Points, "points")
				rows = append(rows, menu.Row{Label: say.T("twitch.signout"), Kind: menu.Chevron})
				acts = append(acts, func(int) {
					s.SignOut()
					sh.Pop()
				})
			}
			return rows, acts
		},
	}
}
