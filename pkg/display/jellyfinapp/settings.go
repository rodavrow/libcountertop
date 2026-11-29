package jellyfinapp

import (
	"log/slog"

	"github.com/ygelfand/libcountertop/pkg/display/menu"
	"github.com/ygelfand/libcountertop/pkg/display/shell"
	"github.com/ygelfand/libcountertop/pkg/media/jellyfin"
	"github.com/ygelfand/libcountertop/pkg/say"
)

func (a *App) Page() *shell.Page { return SettingsPage(a.o.Jellyfin, a.o.Shell) }

func SettingsPage(s *jellyfin.Service, sh *shell.Shell) *shell.Page {
	return &shell.Page{
		Title: say.T("jellyfin.app"),
		Build: func() ([]menu.Row, []func(int)) {
			rows := []menu.Row{{Label: say.T("jellyfin.status"), Value: Says(s.Status())}}
			acts := []func(int){nil}
			c := s.Settings()
			at := c.Read()
			for _, st := range c.Table.Rows() {
				save := func(v string) {
					if err := c.Change(st.Name, v); err != nil {
						slog.Error("saving a setting failed", "setting", "jellyfin."+st.Name,
							"err", err)
					}
				}
				rows = append(rows, menu.Row{
					Label: st.Title(), Hint: st.Help(), Value: st.Read(&at), Save: save,
					Kind: menu.Field,
				})
				acts = append(acts, nil)
			}
			if user := s.User(); user != "" {
				rows = append(rows, menu.Row{Label: say.T("jellyfin.user"), Value: user})
				acts = append(acts, nil)
			}
			switch s.Status() {
			case jellyfin.NoServer, jellyfin.SignedOut, jellyfin.Signing:
				return rows, acts
			}
			rows = append(rows, menu.Row{Label: say.T("jellyfin.signout"), Kind: menu.Chevron})
			acts = append(acts, func(int) {
				s.SignOut()
				sh.Pop()
			})
			return rows, acts
		},
	}
}

func Says(st jellyfin.Status) string {
	return say.T("jellyfin.status." + [...]string{
		"signedout", "signing", "connecting", "ready", "refused", "unreachable", "noserver",
	}[st])
}
