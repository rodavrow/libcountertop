package twitch

import (
	msg "github.com/ygelfand/libcountertop/pkg/say"
	setting "github.com/ygelfand/libcountertop/pkg/settings"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

const Group setting.Group = "Twitch"

type (
	Setting = setting.Setting[schema.Twitch]
	Table   = setting.Table[schema.Twitch]
)

func NewTable() *Table {
	return setting.NewTable("twitch", []setting.Group{Group}, []Setting{
		setting.Flag(
			Setting{Name: "chat", Group: Group, Icon: "mdi:chat-outline"},
			func(c *schema.Twitch) *bool { return &c.Chat },
		),
		setting.Flag(
			Setting{Name: "adblock", Group: Group, Icon: "mdi:shield-check-outline"},
			func(c *schema.Twitch) *bool { return &c.AdBlock },
		),
		setting.Flag(
			Setting{Name: "points", Group: Group, Icon: "mdi:gift-outline"},
			func(c *schema.Twitch) *bool { return &c.Points },
		),
	}, setting.Messages{Text: msg.T, Missing: msg.Missing})
}
