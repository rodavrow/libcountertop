package discovery

import (
	"context"
	"log/slog"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/libp2p/zeroconf/v2"

	"github.com/ygelfand/libcountertop/pkg/hook"
	mdns "github.com/ygelfand/libcountertop/pkg/network/advertise"
	"github.com/ygelfand/libcountertop/pkg/network/mdnswatch"
	sharedpeer "github.com/ygelfand/libcountertop/pkg/network/peer"
	"github.com/ygelfand/libcountertop/pkg/runtime/safe"
)

const (
	service = "_countertop._tcp"
	domain  = "local."
	proto   = "1"
	ttl     = 120
)

type Peer = sharedpeer.Peer
type Identity interface{ Self() Peer }
type Judge interface {
	Standing(id string) sharedpeer.Standing
}

type Discovery struct {
	identity Identity
	judge    Judge
	watch    *mdnswatch.Watcher
	Changed  hook.Hook[struct{}]
	Found    hook.Hook[Peer]
	Lost     hook.Hook[Peer]
	mu       sync.Mutex
	peers    map[string]Peer
	instance map[string]string
}

func New(identity Identity, judge Judge) *Discovery {
	return &Discovery{
		identity: identity,
		judge:    judge,
		watch:    mdnswatch.New(service),
		peers:    map[string]Peer{},
		instance: map[string]string{},
	}
}
func (d *Discovery) Name() string { return "discovery" }

func (d *Discovery) Self() Peer { return d.identity.Self() }

func (d *Discovery) Peers() []Peer {
	d.mu.Lock()
	out := make([]Peer, 0, len(d.peers))
	for _, p := range d.peers {
		out = append(out, clonePeer(p))
	}
	d.mu.Unlock()
	for i := range out {
		out[i].Standing = d.judge.Standing(out[i].ID)
		d.seen(&out[i])
	}
	slices.SortFunc(
		out,
		func(a, b Peer) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) },
	)
	return out
}

func (d *Discovery) PeerNames() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := make([]string, 0, len(d.peers))
	for _, p := range d.peers {
		out = append(out, p.Name)
	}
	return out
}

func (d *Discovery) Touch(id string) {
	d.mu.Lock()
	instance, ok := d.instance[id]
	d.mu.Unlock()
	if ok {
		d.watch.Touch(instance)
	}
}

func (d *Discovery) Find(id string) (Peer, bool) {
	d.mu.Lock()
	p, ok := d.peers[id]
	d.mu.Unlock()
	p = clonePeer(p)
	if ok {
		p.Standing = d.judge.Standing(id)
		d.seen(&p)
	}
	return p, ok
}

func (d *Discovery) seen(p *Peer) {
	d.mu.Lock()
	instance, ok := d.instance[p.ID]
	d.mu.Unlock()
	if !ok {
		return
	}
	if e, ok := d.watch.Find(instance); ok {
		p.Seen = e.Seen
	}
}

func (d *Discovery) Run(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	self := d.Self().ID
	advertised := make(chan struct{})
	safe.Go("discovery advertise", func() { defer close(advertised); d.advertise(ctx) })
	defer func() { cancel(); <-advertised }()
	stops := []func(){
		d.watch.Found.Listen(func(e mdnswatch.Entry) { d.saw(e, self) }),
		d.watch.Changed.Listen(func(e mdnswatch.Entry) { d.saw(e, self) }),
		d.watch.Lost.Listen(d.lost),
	}
	defer func() {
		for _, stop := range stops {
			stop()
		}
	}()
	return d.watch.Run(ctx)
}

func record(p Peer) []string {
	return []string{
		"id=" + p.ID,
		"name=" + p.Name,
		"model=" + p.Model,
		"board=" + p.Board,
		"project=" + p.Project,
		"version=" + p.Version,
		"proto=" + proto,
		"caps=" + strings.Join(p.Caps, ","),
		"secure=" + strconv.Itoa(p.Secure),
		"arbitration=" + strconv.Itoa(p.Arbitration),
		"dial=" + strconv.Itoa(p.Dial),
	}
}
func (d *Discovery) advertise(ctx context.Context) {
	mdns.Advertise(ctx, "countertop", func(ips []net.IP) (func(), error) {
		p := d.Self()
		srv, err := zeroconf.RegisterProxy(
			p.Name,
			service,
			domain,
			p.Port,
			p.Host,
			mdns.Strings(ips),
			record(p),
			nil,
			zeroconf.TTL(ttl),
		)
		if err != nil {
			return nil, err
		}
		return srv.Shutdown, nil
	})
}
func (d *Discovery) saw(e mdnswatch.Entry, self string) {
	p := parse(e)
	if p.ID == "" || p.ID == self {
		return
	}
	d.mu.Lock()
	_, known := d.peers[p.ID]
	d.peers[p.ID] = p
	d.instance[p.ID] = e.Instance
	d.mu.Unlock()
	if !known {
		slog.Info("peer found", "name", p.Name, "model", p.Model, "addrs", p.Addrs)
		d.Found.Emit(clonePeer(p))
		d.Changed.Emit(struct{}{})
	}
}

func (d *Discovery) lost(e mdnswatch.Entry) {
	d.mu.Lock()
	var gone []Peer
	for id, instance := range d.instance {
		if instance != e.Instance {
			continue
		}
		if p, ok := d.peers[id]; ok {
			gone = append(gone, p)
		}
		delete(d.peers, id)
		delete(d.instance, id)
	}
	d.mu.Unlock()
	for _, p := range gone {
		slog.Info("peer lost", "name", p.Name)
		d.Lost.Emit(p)
	}
	if len(gone) > 0 {
		d.Changed.Emit(struct{}{})
	}
}

func parse(e mdnswatch.Entry) Peer {
	txt := map[string]string{}
	for _, kv := range e.Text {
		k, v, _ := strings.Cut(kv, "=")
		txt[strings.ToLower(k)] = v
	}
	p := Peer{
		ID:      txt["id"],
		Name:    txt["name"],
		Model:   txt["model"],
		Board:   txt["board"],
		Project: txt["project"],
		Version: txt["version"],
		Host:    e.Host,
		Port:    e.Port,
		Seen:    e.Seen,
	}
	for _, a := range e.Addrs {
		p.Addrs = append(p.Addrs, net.IP(a.AsSlice()))
	}
	if c := txt["caps"]; c != "" {
		p.Caps = strings.Split(c, ",")
	}
	if n, err := strconv.Atoi(txt["secure"]); err == nil {
		p.Secure = n
	}
	if n, err := strconv.Atoi(txt["arbitration"]); err == nil {
		p.Arbitration = n
	}
	if n, err := strconv.Atoi(txt["dial"]); err == nil {
		p.Dial = n
	}
	if p.Name == "" {
		p.Name = e.Instance
	}
	return p
}

func clonePeer(p Peer) Peer {
	p.Caps = slices.Clone(p.Caps)
	ips := make([]net.IP, len(p.Addrs))
	for i, ip := range p.Addrs {
		ips[i] = slices.Clone(ip)
	}
	p.Addrs = ips
	return p
}
