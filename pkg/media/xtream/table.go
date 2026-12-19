package xtream

import (
	msg "github.com/ygelfand/libcountertop/pkg/say"
	setting "github.com/ygelfand/libcountertop/pkg/settings"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

const Group setting.Group = "IPTV"

const textMost = 1024

type (
	Setting = setting.Setting[schema.IPTV]
	Table   = setting.Table[schema.IPTV]
)

func NewTable() *Table {
	password := setting.Words(
		Setting{Name: "password", Group: Group, Icon: "mdi:form-textbox-password", NoEntity: true},
		textMost,
		func(c *schema.IPTV) *string { return &c.Password },
	)
	password.Kind = setting.Credential
	return setting.NewTable("iptv", []setting.Group{Group}, []Setting{
		setting.Words(
			Setting{Name: "server", Group: Group, Icon: "mdi:server", NoEntity: true},
			textMost,
			func(c *schema.IPTV) *string { return &c.Server },
		),
		setting.Words(
			Setting{Name: "username", Group: Group, Icon: "mdi:account", NoEntity: true},
			textMost,
			func(c *schema.IPTV) *string { return &c.Username },
		),
		password,
	}, setting.Messages{Text: msg.T, Missing: msg.Missing})
}
