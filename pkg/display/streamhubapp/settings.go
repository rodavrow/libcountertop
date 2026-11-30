package streamhubapp

import (
	"github.com/ygelfand/libcountertop/pkg/display/menu"
	"github.com/ygelfand/libcountertop/pkg/display/settings"
	"github.com/ygelfand/libcountertop/pkg/display/shell"
	"github.com/ygelfand/libcountertop/pkg/media/streamhub"
	"github.com/ygelfand/libcountertop/pkg/say"
)

func (a *App) Page() *shell.Page { return SettingsPage(a.o.StreamHub) }

func SettingsPage(s *streamhub.Service) *shell.Page {
	page := settings.ServicePage(say.T("streamhub.app"), s.Settings())
	typed := page.Build
	page.Build = func() ([]menu.Row, []func(int)) {
		rows, acts := typed()
		status := menu.Row{
			Label: say.T("streamhub.status"),
			Value: say.T("streamhub.status." + statusKey(s.Status())),
		}
		return append([]menu.Row{status}, rows...), append([]func(int){nil}, acts...)
	}
	return page
}
