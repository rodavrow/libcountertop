package castgroups

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"strconv"
	"strings"

	"github.com/ygelfand/libcountertop/pkg/network/mdnsresolve"
	"github.com/ygelfand/libcountertop/pkg/network/mdnswatch"
)

const actingLeader = 1

var ErrNoLeader = errors.New("castgroups: no device is leading the group")

type zoneDevice struct {
	instance string
	host     string
	addrs    []netip.Addr
	port     int
	groups   map[string]int
}

func zoneGroups(text []string) map[string]int {
	groups := map[string]int{}
	for _, t := range text {
		uuid, rest, ok := strings.Cut(t, "=")
		if !ok || uuid == "id" {
			continue
		}
		flags, _, ok := strings.Cut(rest, "|")
		if !ok {
			continue
		}
		n, err := strconv.Atoi(flags)
		if err != nil {
			continue
		}
		groups[uuid] = n
	}
	return groups
}

func zoneDevices(entries []mdnswatch.Entry) []zoneDevice {
	out := make([]zoneDevice, 0, len(entries))
	for _, e := range entries {
		out = append(out, zoneDevice{
			instance: e.Instance,
			host:     e.Host,
			addrs:    e.Addrs,
			port:     e.Port,
			groups:   zoneGroups(e.Text),
		})
	}
	return out
}

func leaderOf(devices []zoneDevice, group, self string) (netip.AddrPort, bool) {
	_, at, ok := leading(devices, group, self)
	return at, ok
}

func leading(devices []zoneDevice, group, self string) (zoneDevice, netip.AddrPort, bool) {
	for _, d := range devices {
		if d.instance == self || d.groups[group]&actingLeader == 0 {
			continue
		}
		for _, a := range d.addrs {
			if a.Is4() {
				return d, netip.AddrPortFrom(a, uint16(d.port)), true
			}
		}
		if len(d.addrs) > 0 {
			return d, netip.AddrPortFrom(d.addrs[0], uint16(d.port)), true
		}
	}
	return zoneDevice{}, netip.AddrPort{}, false
}

func findLeader(
	ctx context.Context,
	zone *mdnswatch.Watcher,
	group, self string,
) (netip.AddrPort, error) {
	devices := zoneDevices(zone.Recent())
	d, at, ok := leading(devices, group, self)
	if !ok {
		zone.Sweep(ctx)
		devices = zoneDevices(zone.Recent())
		d, at, ok = leading(devices, group, self)
	}
	if !ok {
		return netip.AddrPort{}, fmt.Errorf(
			"%w %s (%d devices seen)",
			ErrNoLeader,
			group,
			len(devices),
		)
	}
	if !at.Addr().Is4() {
		if a4, ok := mdnsresolve.IPv4(ctx, d.host); ok {
			at = netip.AddrPortFrom(a4, at.Port())
		}
	}
	return at, nil
}
