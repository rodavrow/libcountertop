package jellyfin

import (
	msg "github.com/ygelfand/libcountertop/pkg/say"
	setting "github.com/ygelfand/libcountertop/pkg/settings"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

const Group setting.Group = "Jellyfin"

const textMost = 1024

type (
	Setting = setting.Setting[schema.Jellyfin]
	Table   = setting.Table[schema.Jellyfin]
)

// NewTable holds the one setting people type: the server address. The sign-in itself comes
// from Quick Connect on the app.
func NewTable() *Table {
	return setting.NewTable("jellyfin", []setting.Group{Group}, []Setting{
		setting.Words(
			Setting{Name: "server", Group: Group, Icon: "mdi:server"},
			textMost,
			func(c *schema.Jellyfin) *string { return &c.Server },
		),
	}, setting.Messages{Text: msg.T, Missing: msg.Missing})
}
