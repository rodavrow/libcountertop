package castgroups

import (
	"net/netip"
	"testing"
)

func TestZoneTextListsEachGroupWithItsFlags(t *testing.T) {
	got := zoneGroups([]string{
		"id=0123456789ABCDEF0123456789ABCDEF",
		"11111111-2222-4333-8444-555555555555=9|kitchen",
		"aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee=72|whole | house",
		"UDS",
		"CGS",
		"bbbbbbbb-bbbb-4ccc-8ddd-eeeeeeeeeeee=x|bad",
	})
	if len(got) != 2 || got["11111111-2222-4333-8444-555555555555"] != 9 ||
		got["aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee"] != 72 {
		t.Errorf("groups %v", got)
	}
}

func TestTheLeaderIsTheDeviceWithTheActingLeaderBit(t *testing.T) {
	const group = "11111111-2222-4333-8444-555555555555"
	devices := []zoneDevice{
		{
			instance: "member",
			addrs:    []netip.Addr{netip.MustParseAddr("10.0.0.2")},
			port:     10001,
			groups:   map[string]int{group: 8},
		},
		{
			instance: "newer member",
			addrs:    []netip.Addr{netip.MustParseAddr("10.0.0.3")},
			port:     10001,
			groups:   map[string]int{group: 72},
		},
		{
			instance: "other leader",
			addrs:    []netip.Addr{netip.MustParseAddr("10.0.0.4")},
			port:     10001,
			groups:   map[string]int{"other": 9},
		},
		{
			instance: "leader",
			addrs:    []netip.Addr{netip.MustParseAddr("fe80::1"), netip.MustParseAddr("10.0.0.5")},
			port:     10001,
			groups:   map[string]int{group: 11},
		},
	}
	at, ok := leaderOf(devices, group, "self")
	if !ok || at != netip.MustParseAddrPort("10.0.0.5:10001") {
		t.Errorf("leader %v %v", at, ok)
	}
}

func TestWeNeverFollowOurselves(t *testing.T) {
	const group = "11111111-2222-4333-8444-555555555555"
	devices := []zoneDevice{
		{
			instance: "self",
			addrs:    []netip.Addr{netip.MustParseAddr("10.0.0.9")},
			port:     10001,
			groups:   map[string]int{group: 9},
		},
	}
	if at, ok := leaderOf(devices, group, "self"); ok {
		t.Errorf("followed ourselves at %v", at)
	}
}
