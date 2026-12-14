package castreceiver

import (
	"context"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"strings"

	"github.com/ygelfand/libcountertop/pkg/media/cast"
	"github.com/ygelfand/libcountertop/pkg/media/castgroups"
	"github.com/ygelfand/libcountertop/pkg/runtime/safe"
)

type zoneListener struct {
	tcp net.Listener
}

func listenZone(
	ctx context.Context,
	certificate func(context.Context) (tls.Certificate, error),
) (*zoneListener, error) {
	raw, err := net.Listen("tcp", fmt.Sprintf(":%d", cast.ZonePort))
	if err != nil {
		return nil, fmt.Errorf("cast: listening on zone tcp %d: %w", cast.ZonePort, err)
	}
	tcp := tls.NewListener(raw, &tls.Config{
		MaxVersion: tls.VersionTLS12,
		ClientAuth: tls.RequestClientCert,
		GetCertificate: func(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
			cert, err := certificate(hello.Context())
			if err != nil {
				return nil, err
			}
			return &cert, nil
		},
	})
	z := &zoneListener{tcp: tcp}
	safe.Go("cast zone tcp", func() { z.accept(ctx) })
	return z, nil
}

func (z *zoneListener) accept(ctx context.Context) {
	for {
		conn, err := z.tcp.Accept()
		if err != nil {
			if ctx.Err() == nil && !errors.Is(err, net.ErrClosed) {
				slog.Warn("a cast zone connection could not be accepted", "err", err)
			}
			return
		}
		safe.Go("cast zone peer", func() { readZone(conn) })
	}
}

func readZone(conn net.Conn) {
	defer conn.Close()
	peer := conn.RemoteAddr().String()
	slog.Info("cast zone connection", "peer", peer)
	for {
		body, err := castgroups.ReadFrame(conn)
		if err != nil {
			slog.Info("cast zone connection closed", "peer", peer, "err", err)
			return
		}
		slog.Debug("cast zone message", "peer", peer, "hex", hex.EncodeToString(body))
		c, err := castgroups.ParseControl(body)
		if err != nil {
			slog.Warn("cast zone message unreadable", "peer", peer, "err", err)
			continue
		}
		slog.Info("cast zone message", "peer", peer, "kinds", strings.Join(kinds(c), ","),
			"control", fmt.Sprintf("%+v", c))
	}
}

func kinds(c castgroups.Control) []string {
	var k []string
	add := func(present bool, name string) {
		if present {
			k = append(k, name)
		}
	}
	add(c.Hello != nil, "hello")
	add(c.Connect != nil, "connect")
	add(c.Launch != nil, "launch")
	add(c.Start != nil, "start")
	add(c.Stop != nil, "stop")
	add(c.Pause != nil, "pause")
	add(c.Resume != nil, "resume")
	add(len(c.Media) > 0, "media")
	add(c.Volume != nil, "volume")
	add(c.Muted != nil, "muted")
	add(c.StreamVolume != nil, "stream_volume")
	add(len(c.Namespace) > 0, "namespace")
	add(c.CommonTime != nil, "common_time")
	if len(k) == 0 {
		k = append(k, "other")
	}
	return k
}

func (z *zoneListener) close() {
	_ = z.tcp.Close()
}
