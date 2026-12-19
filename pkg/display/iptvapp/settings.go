package iptvapp

import (
	"slices"

	"github.com/ygelfand/libcountertop/pkg/display/menu"
	"github.com/ygelfand/libcountertop/pkg/display/settings"
	"github.com/ygelfand/libcountertop/pkg/display/shell"
	"github.com/ygelfand/libcountertop/pkg/media/xtream"
	"github.com/ygelfand/libcountertop/pkg/say"
)

func (a *App) Page() *shell.Page { return SettingsPage(a.o.IPTV) }

func SettingsPage(s *xtream.Service) *shell.Page {
	page := settings.ServicePage(say.T("features.iptv"), s.Settings())
	rows := page.Build
	page.Build = func() ([]menu.Row, []func(int)) {
		fields, taps := rows()
		head := []menu.Row{{Label: say.T("iptv.status"), Value: Says(s.Status())}}
		if acc := s.Account(); s.Status() == xtream.Ready && !acc.Expires.IsZero() {
			head = append(head, menu.Row{
				Label: say.T("iptv.expires"), Value: acc.Expires.Format("2006-01-02"),
			})
		}
		return slices.Concat(head, fields), slices.Concat(make([]func(int), len(head)), taps)
	}
	return page
}

func Says(st xtream.Status) string {
	return say.T("iptv.status." + [...]string{
		"noaccount", "connecting", "ready", "refused", "unreachable",
	}[st])
}
