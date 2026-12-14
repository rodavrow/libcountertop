package discovery

import (
	"net/netip"
	"testing"
	"time"

	"github.com/ygelfand/libcountertop/pkg/network/mdnswatch"
	sharedpeer "github.com/ygelfand/libcountertop/pkg/network/peer"
)

type self struct{}

func (self) Self() Peer { return Peer{ID: "me", Name: "me"} }

type open struct{}

func (open) Standing(string) sharedpeer.Standing { return sharedpeer.Open }

func countertop(instance, id string) mdnswatch.Entry {
	return mdnswatch.Entry{
		Instance: instance,
		Host:     instance + ".local",
		Port:     6053,
		Addrs:    []netip.Addr{netip.MustParseAddr("10.0.0.7")},
		Text:     []string{"id=" + id, "name=" + instance, "caps=call,cast"},
		Seen:     time.Now(),
	}
}

func TestAPeerIsFoundAndLostByItsInstance(t *testing.T) {
	d := New(self{}, open{})
	var found, lost []string
	d.Found.Listen(func(p Peer) { found = append(found, p.ID) })
	d.Lost.Listen(func(p Peer) { lost = append(lost, p.ID) })

	d.saw(countertop("kitchen", "k1"), "me")
	d.saw(countertop("kitchen", "k1"), "me")
	if len(found) != 1 || found[0] != "k1" {
		t.Fatalf("found %v, want [k1] once", found)
	}
	p, ok := d.Find("k1")
	if !ok || p.Name != "kitchen" || len(p.Caps) != 2 || len(p.Addrs) != 1 {
		t.Fatalf("peer %+v %v", p, ok)
	}

	d.lost(countertop("kitchen", "k1"))
	if len(lost) != 1 || lost[0] != "k1" {
		t.Errorf("lost %v, want [k1]", lost)
	}
	if _, ok := d.Find("k1"); ok {
		t.Error("a lost peer is still found")
	}
}

func TestOurOwnAdvertIsNotAPeer(t *testing.T) {
	d := New(self{}, open{})
	d.saw(countertop("me", "me"), "me")
	if len(d.Peers()) != 0 {
		t.Errorf("peers %v, want none", d.Peers())
	}
}
