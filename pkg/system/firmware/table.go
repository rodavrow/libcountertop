package firmware

import (
	"slices"
	"strings"

	"github.com/ygelfand/libcountertop/pkg/network/releases"
	"github.com/ygelfand/libcountertop/pkg/say"
	setting "github.com/ygelfand/libcountertop/pkg/settings"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

const Group setting.Group = "Updates"

const ChannelCustom = "custom"

func table(channels []string) *setting.Table[schema.Update] {
	options := make([]setting.Option, len(channels))
	for i, c := range channels {
		options[i] = setting.Option{Value: c, Label: c}
	}
	var t *setting.Table[schema.Update]
	t = setting.NewTable(
		"update",
		[]setting.Group{Group},
		[]setting.Setting[schema.Update]{{
			Name:    "channel",
			Group:   Group,
			ID:      "update_channel",
			Icon:    "mdi:source-branch",
			Kind:    setting.Choice,
			Options: options,
			Read:    func(u *schema.Update) string { return u.Channel },
			Write: func(u *schema.Update, v string) error {
				if !slices.Contains(channels, v) {
					return t.MustRow("channel").Bad(v, "")
				}
				u.Channel = v
				return nil
			},
		}, {
			Name:     "source",
			Group:    Group,
			ID:       "update_custom_source",
			Icon:     "mdi:link-variant",
			Kind:     setting.Text,
			NoEntity: true,
			Read:     func(u *schema.Update) string { return u.Source },
			Write: func(u *schema.Update, v string) error {
				v = strings.TrimSpace(v)
				if v != "" {
					if _, err := releases.ParseSource(v); err != nil {
						return err
					}
				}
				u.Source = v
				return nil
			},
		}},
		setting.Messages{Text: say.T, Missing: say.Missing},
	)
	return t
}
