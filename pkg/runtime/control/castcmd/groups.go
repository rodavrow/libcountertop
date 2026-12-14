package castcmd

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/ygelfand/libcountertop/pkg/media/castgroups"
	"github.com/ygelfand/libcountertop/pkg/runtime/control"
)

type Groups interface {
	Multizone() bool
	Link() string
	Groups() []castgroups.GroupState
	SweepGroups(ctx context.Context) bool
	Reregister()
}

var (
	errNoGroups  = errors.New("cast: speaker groups are off (settings cast.multizone on)")
	errNotJoined = errors.New(
		"cast: speaker groups have not started; try again once the cast receiver is up",
	)
)

func groupsCommand(groups func() Groups) *cobra.Command {
	cmd := control.Says(&cobra.Command{
		Use:   "groups",
		Short: "Speaker groups: the Google Home link and every group with this device's role",
		Args:  cobra.NoArgs,
	}, func([]string) (string, error) {
		return DescribeGroups(groups()), nil
	})
	cmd.AddCommand(
		control.ContextSays(&cobra.Command{
			Use:   "sweep",
			Short: "Browse for speaker groups and cast devices now, then list the groups",
			Args:  cobra.NoArgs,
		}, func(ctx context.Context, _ []string) (string, error) {
			g := groups()
			if !g.Multizone() {
				return "", errNoGroups
			}
			if !g.SweepGroups(ctx) {
				return "", errNotJoined
			}
			return DescribeGroups(g), nil
		}),
		control.Says(&cobra.Command{
			Use:   "register",
			Short: "Register with Google again; the link state follows in cast groups",
			Args:  cobra.NoArgs,
		}, func([]string) (string, error) {
			g := groups()
			if !g.Multizone() {
				return "", errNoGroups
			}
			g.Reregister()
			return "registering", nil
		}),
	)
	return cmd
}

func DescribeGroups(g Groups) string {
	var b strings.Builder
	if !g.Multizone() {
		return "speaker groups: off"
	}
	fmt.Fprintf(&b, "speaker groups: on\ngoogle home: %s\n", g.Link())
	all := g.Groups()
	if len(all) == 0 {
		b.WriteString("no groups\n")
		return strings.TrimSuffix(b.String(), "\n")
	}
	for _, s := range all {
		fmt.Fprintf(&b, "%s  %q  %s", s.UUID, s.Name, role(s))
		if s.Member {
			fmt.Fprintf(&b, "  %s", memberState(s))
		}
		if s.Leader != "" {
			fmt.Fprintf(&b, "  led by %q", s.Leader)
		}
		b.WriteString("\n")
	}
	return strings.TrimSuffix(b.String(), "\n")
}

func role(s castgroups.GroupState) string {
	switch {
	case s.Leading:
		return "leader"
	case s.Member:
		return "member"
	}
	return "not a member"
}

func memberState(s castgroups.GroupState) string {
	switch {
	case s.Playing:
		return "playing"
	case s.Following:
		return "ready"
	}
	return "looking"
}
