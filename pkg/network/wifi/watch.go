package wifi

import (
	"context"
	"encoding/hex"
	"fmt"
	"log/slog"
	"net"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/ygelfand/libcountertop/pkg/network/dhcp"
)

const (
	watchEvery  = 30 * time.Second
	deadAfter   = 3 * time.Minute
	firstRest   = 5 * time.Minute
	longestRest = time.Hour
	avoidFor    = time.Hour

	routeGateway = 0x2
)

type commander interface {
	Cmd(cmd string) (string, error)
}

// watchdog rejoins the network when the supplicant holds an association that carries nothing: an
// access point can keep a station associated after it stops forwarding for it, and nothing else
// notices.
type watchdog struct {
	now     func() time.Time
	up      func() bool
	gateway func() net.IP
	reach   func(gateway net.IP) (bool, error)
	rejoin  func() (left string, err error)
	avoid   func(bssid string)
	forgive func()

	// asked is the gateway last asked, and seen whether it has ever answered. Until it has,
	// silence may only mean that asking does not work on this device or network.
	asked net.IP
	seen  bool

	silent time.Time
	rest   time.Duration
	next   time.Time
	tries  int

	// left is the access point the last rejoin moved away from, avoided since then. The
	// supplicant forgets what it avoids once it is connected, so it is told again after that.
	left    string
	avoided time.Time
	told    bool
}

func (w *watchdog) check() {
	now := w.now()
	if w.left != "" && now.Sub(w.avoided) >= avoidFor {
		w.left = ""
		w.forgive()
	}
	if !w.up() {
		w.silent = time.Time{}
		return
	}

	gateway := w.gateway()
	if gateway != nil && !gateway.Equal(w.asked) {
		w.asked, w.seen, w.silent = gateway, false, time.Time{}
	}
	// No gateway is an address that went with its lease: nothing gets through either.
	if gateway != nil {
		answered, err := w.reach(gateway)
		if err != nil {
			slog.Debug("could not ask the gateway", "gateway", gateway, "err", err)
			w.silent = time.Time{}
			return
		}
		if answered {
			w.answered(now)
			return
		}
	}
	if !w.seen {
		return
	}

	if w.silent.IsZero() {
		w.silent = now
	}
	if now.Sub(w.silent) < deadAfter || now.Before(w.next) {
		return
	}
	w.rest = min(max(2*w.rest, firstRest), longestRest)
	w.next = now.Add(w.rest)
	w.tries++

	left, err := w.rejoin()
	if left != "" {
		w.left, w.avoided, w.told = left, now, false
	}
	if err != nil {
		slog.Warn("the gateway is unreachable and wifi would not rejoin",
			"gateway", w.asked, "silent", now.Sub(w.silent), "attempt", w.tries, "err", err)
		return
	}
	slog.Warn("the gateway is unreachable, rejoining wifi",
		"gateway", w.asked, "silent", now.Sub(w.silent), "left", left,
		"attempt", w.tries, "next", w.rest)
}

// answered ends the silence. The rests end only once one has passed, so a link that answers
// for a moment after each rejoin is not rejoined every few minutes.
func (w *watchdog) answered(now time.Time) {
	w.seen, w.silent = true, time.Time{}
	if w.left != "" && !w.told {
		w.told = true
		w.avoid(w.left)
	}
	if w.tries == 0 || now.Before(w.next) {
		return
	}
	slog.Info("the gateway answers again", "gateway", w.asked, "rejoins", w.tries)
	w.rest, w.next, w.tries = 0, time.Time{}, 0
}

func (w *watchdog) run(ctx context.Context) {
	tick := time.NewTicker(watchEvery)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			w.check()
		}
	}
}

func (r *Radio) watchdog() *watchdog {
	iface := r.opts.Interface
	return &watchdog{
		now: time.Now,
		up: func() bool {
			r.mu.Lock()
			defer r.mu.Unlock()
			return r.up
		},
		gateway: func() net.IP {
			routes, err := os.ReadFile("/proc/net/route")
			if err != nil {
				return nil
			}
			return gatewayOf(string(routes), iface)
		},
		reach: func(gateway net.IP) (bool, error) {
			from, err := addressOf(iface)
			if err != nil {
				return false, err
			}
			return dhcp.Reach(iface, from, gateway)
		},
		rejoin: func() (string, error) {
			c, err := r.Dial()
			if err != nil {
				return "", err
			}
			defer c.Close()
			return leave(c)
		},
		avoid: func(bssid string) {
			c, err := r.Dial()
			if err != nil {
				return
			}
			defer c.Close()
			if s, err := c.Status(); err != nil || s["bssid"] == bssid {
				return
			}
			avoid(c, bssid)
		},
		forgive: func() {
			c, err := r.Dial()
			if err != nil {
				return
			}
			defer c.Close()
			if out, err := c.Cmd("BLACKLIST clear"); err != nil || !strings.HasPrefix(out, "OK") {
				slog.Debug("the avoided access points were not forgiven", "said", out, "err", err)
			}
		},
	}
}

func addressOf(iface string) (net.IP, error) {
	link, err := net.InterfaceByName(iface)
	if err != nil {
		return nil, fmt.Errorf("wifi: %s: %w", iface, err)
	}
	addrs, err := link.Addrs()
	if err != nil {
		return nil, fmt.Errorf("wifi: %s: %w", iface, err)
	}
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil {
			return n.IP.To4(), nil
		}
	}
	return nil, fmt.Errorf("wifi: %s has no IPv4 address", iface)
}

// gatewayOf reads iface's default gateway from the kernel's /proc/net/route, whose addresses are
// hex in the machine's byte order.
func gatewayOf(routes, iface string) net.IP {
	for line := range strings.SplitSeq(routes, "\n") {
		f := strings.Fields(line)
		if len(f) < 4 || f[0] != iface || f[1] != "00000000" {
			continue
		}
		flags, err := strconv.ParseUint(f[3], 16, 16)
		if err != nil || flags&routeGateway == 0 {
			continue
		}
		raw, err := hex.DecodeString(f[2])
		if err != nil || len(raw) != 4 {
			continue
		}
		return net.IPv4(raw[3], raw[2], raw[1], raw[0])
	}
	return nil
}

func avoid(c commander, bssid string) {
	if out, err := c.Cmd("BLACKLIST " + bssid); err != nil || !strings.HasPrefix(out, "OK") {
		slog.Debug("the access point could not be avoided",
			"bssid", bssid, "said", out, "err", err)
	}
}

// leave has the supplicant drop its association and join again, away from the access point it
// was on when the network has another.
func leave(c commander) (string, error) {
	var bssid string
	if out, err := c.Cmd("STATUS"); err == nil {
		for line := range strings.SplitSeq(out, "\n") {
			if v, ok := strings.CutPrefix(strings.TrimSpace(line), "bssid="); ok {
				bssid = v
			}
		}
	}
	if bssid != "" {
		avoid(c, bssid)
	}
	out, err := c.Cmd("REASSOCIATE")
	if err != nil {
		return bssid, err
	}
	if !strings.HasPrefix(out, "OK") {
		return bssid, fmt.Errorf("wifi: REASSOCIATE said %q", out)
	}
	return bssid, nil
}
