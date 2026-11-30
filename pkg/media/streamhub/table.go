package streamhub

import (
	msg "github.com/ygelfand/libcountertop/pkg/say"
	setting "github.com/ygelfand/libcountertop/pkg/settings"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

const Group setting.Group = "StreamHub"

const textMost = 1024

type (
	Setting = setting.Setting[schema.StreamHub]
	Table   = setting.Table[schema.StreamHub]
)

func NewTable() *Table {
	password := setting.Words(
		Setting{Name: "password", Group: Group, Icon: "mdi:key"},
		textMost,
		func(c *schema.StreamHub) *string { return &c.Password },
	)
	password.Kind = setting.Secret
	return setting.NewTable("streamhub", []setting.Group{Group}, []Setting{
		setting.Words(
			Setting{Name: "server", Group: Group, Icon: "mdi:server"},
			textMost,
			func(c *schema.StreamHub) *string { return &c.Server },
		),
		setting.Words(
			Setting{Name: "username", Group: Group, Icon: "mdi:account"},
			textMost,
			func(c *schema.StreamHub) *string { return &c.Username },
		),
		password,
	}, setting.Messages{Text: msg.T, Missing: msg.Missing})
}
