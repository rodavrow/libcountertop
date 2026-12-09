package airplay

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"time"

	"github.com/libp2p/zeroconf/v2"

	"github.com/ygelfand/libcountertop/pkg/fetch"
	"github.com/ygelfand/libcountertop/pkg/runtime/safe"
)

const (
	dacpService  = "_dacp._tcp"
	dacpDomain   = "local."
	dacpInstance = "iTunes_Ctrl_"
	dacpFind     = 5 * time.Second
	dacpSend     = 3 * time.Second
)

type remote struct {
	id, active string
}

type controller struct {
	active string
	addr   string
	client *http.Client
}

func (r remote) find(ctx context.Context) (*controller, error) {
	ctx, cancel := context.WithTimeout(ctx, dacpFind)
	defer cancel()
	entries := make(chan *zeroconf.ServiceEntry, 4)
	done := make(chan struct{})
	safe.Go("airplay dacp lookup", func() {
		defer close(done)
		_ = zeroconf.Lookup(ctx, dacpInstance+r.id, dacpService, dacpDomain, entries)
	})
	defer func() {
		cancel()
		<-done
	}()
	for {
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("airplay: no DACP server for %s", r.id)
		case e, ok := <-entries:
			if !ok {
				return nil, fmt.Errorf("airplay: no DACP server for %s", r.id)
			}
			if addr := entryAddress(e); addr != "" {
				return &controller{
					active: r.active,
					addr:   addr,
					client: fetch.Client(dacpSend),
				}, nil
			}
		}
	}
}

func entryAddress(e *zeroconf.ServiceEntry) string {
	if e == nil || e.Port <= 0 {
		return ""
	}
	port := strconv.Itoa(e.Port)
	for _, ip := range e.AddrIPv4 {
		return net.JoinHostPort(ip.String(), port)
	}
	for _, ip := range e.AddrIPv6 {
		return net.JoinHostPort(ip.String(), port)
	}
	return ""
}

func (c *controller) send(ctx context.Context, command string) error {
	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodGet,
		"http://"+c.addr+"/ctrl-int/1/"+command,
		nil,
	)
	if err != nil {
		return err
	}
	req.Header.Set("Active-Remote", c.active)
	resp, err := c.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	if resp.StatusCode/100 != 2 {
		return errors.New("airplay: DACP " + command + ": " + resp.Status)
	}
	return nil
}
