package cast

import (
	"fmt"
	"sync"

	"github.com/libp2p/zeroconf/v2"
)

const (
	ZoneServiceType = "_googlezone._tcp"
	ZonePort        = 10001
)

const zoneMember = 8

func ZoneRecords(cloudID string, groups []MultizoneGroup) []string {
	text := []string{"id=" + cloudID}
	for _, g := range groups {
		text = append(text, fmt.Sprintf("%s=%d|%s", g.UUID, zoneMember, g.Name))
	}
	return append(text, "UDS", "CGS")
}

type Zone struct {
	mu       sync.Mutex
	on       *zeroconf.Server
	instance string
	text     []string
}

func NewZone(instance string, text []string) *Zone {
	return &Zone{instance: instance, text: text}
}

func (z *Zone) On(host string, ips []string) error {
	z.mu.Lock()
	defer z.mu.Unlock()
	if z.on != nil {
		z.on.Shutdown()
		z.on = nil
	}
	server, err := zeroconf.RegisterProxy(
		z.instance,
		ZoneServiceType,
		"local.",
		ZonePort,
		host,
		ips,
		z.text,
		nil,
	)
	if err != nil {
		return fmt.Errorf("cast: advertising the zone: %w", err)
	}
	z.on = server
	return nil
}

func (z *Zone) Set(text []string) {
	z.mu.Lock()
	defer z.mu.Unlock()
	z.text = text
	if z.on != nil {
		z.on.SetText(text)
	}
}

func (z *Zone) Close() {
	z.mu.Lock()
	defer z.mu.Unlock()
	if z.on != nil {
		z.on.Shutdown()
		z.on = nil
	}
}
