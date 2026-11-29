// Package dial answers DIAL discovery and launches for the apps a device offers.
package dial

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/ygelfand/libcountertop/pkg/runtime/safe"
)

const (
	Port         = 8060
	SSDPPort     = 1900
	SearchTarget = "urn:dial-multiscreen-org:service:dial:1"
	Group        = "239.255.255.250:1900"
	DescPath     = "/dd.xml"
	AppsPath     = "/apps/"
	maxDatagram  = 4096
	maxForm      = 16 << 10
)

type Device struct {
	Name         string
	Manufacturer string
	Model        string
	UDN          string
}

type Launch func(form url.Values)

type Options struct {
	Port   int
	Device func() Device
	Apps   map[string]Launch
}

type Server struct {
	o Options
}

func New(o Options) *Server {
	if o.Port == 0 {
		o.Port = Port
	}
	return &Server{o: o}
}

func (s *Server) Name() string { return "dial" }

func (s *Server) Run(ctx context.Context) error {
	group, err := net.ResolveUDPAddr("udp4", Group)
	if err != nil {
		return err
	}
	conn, err := net.ListenMulticastUDP("udp4", nil, group)
	if err != nil {
		return fmt.Errorf("dial: discovery: %w", err)
	}
	ln, err := net.Listen("tcp", fmt.Sprintf(":%d", s.o.Port))
	if err != nil {
		_ = conn.Close()
		return fmt.Errorf("dial: http: %w", err)
	}
	srv := &http.Server{Handler: s.Handler(), ReadHeaderTimeout: 5 * time.Second}
	safe.Go("dial discovery", func() { s.answer(conn) })
	safe.Go("dial http", func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Warn("dial http stopped", "port", s.o.Port, "err", err)
		}
	})
	slog.Info("dial is up", "port", s.o.Port)
	<-ctx.Done()
	_ = conn.Close()
	return srv.Close()
}

func (s *Server) answer(conn *net.UDPConn) {
	buf := make([]byte, maxDatagram)
	for {
		n, from, err := conn.ReadFromUDP(buf)
		if err != nil {
			return
		}
		if !searched(buf[:n]) {
			continue
		}
		out, err := net.DialUDP("udp4", nil, from)
		if err != nil {
			continue
		}
		local := out.LocalAddr().(*net.UDPAddr).IP.String()
		_, _ = out.Write(s.reply(local))
		_ = out.Close()
	}
}

func searched(msg []byte) bool {
	if !bytes.HasPrefix(msg, []byte("M-SEARCH")) {
		return false
	}
	st := header(string(msg), "ST")
	return st == SearchTarget || st == "ssdp:all"
}

func header(msg, key string) string {
	for line := range strings.SplitSeq(msg, "\r\n") {
		k, v, ok := strings.Cut(line, ":")
		if ok && strings.EqualFold(strings.TrimSpace(k), key) {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func (s *Server) reply(host string) []byte {
	d := s.o.Device()
	return []byte("HTTP/1.1 200 OK\r\n" +
		"CACHE-CONTROL: max-age=1800\r\n" +
		"EXT:\r\n" +
		"LOCATION: " + s.base(host) + DescPath + "\r\n" +
		"SERVER: Linux/1.0 UPnP/1.0 " + d.Model + "/1.0\r\n" +
		"ST: " + SearchTarget + "\r\n" +
		"USN: uuid:" + d.UDN + "::" + SearchTarget + "\r\n" +
		"BOOTID.UPNP.ORG: 1\r\n\r\n")
}

func (s *Server) base(host string) string {
	return fmt.Sprintf("http://%s:%d", host, s.o.Port)
}

func (s *Server) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := strings.TrimSuffix(r.URL.Path, "/")
		base := s.base(localHost(r))
		switch {
		case path == DescPath && r.Method == http.MethodGet:
			w.Header().Set("Application-URL", base+AppsPath)
			writeXML(w, s.description())
		case strings.HasPrefix(path, AppsPath):
			s.app(w, r, base, strings.TrimPrefix(path, AppsPath))
		default:
			http.NotFound(w, r)
		}
	})
}

func (s *Server) app(w http.ResponseWriter, r *http.Request, base, path string) {
	name, run, _ := strings.Cut(path, "/")
	launch, ok := s.o.Apps[name]
	if !ok {
		http.NotFound(w, r)
		return
	}
	switch {
	case r.Method == http.MethodGet && run == "":
		writeXML(w, status(name))
	case r.Method == http.MethodPost && run == "":
		body, err := io.ReadAll(io.LimitReader(r.Body, maxForm))
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		form, err := url.ParseQuery(string(body))
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		slog.Info("dial launch", "app", name, "from", r.RemoteAddr, "agent", r.UserAgent())
		w.Header().Set("Location", base+AppsPath+name+"/run")
		w.WriteHeader(http.StatusCreated)
		safe.Go("dial launch "+name, func() { launch(form) })
	case r.Method == http.MethodDelete:
		w.WriteHeader(http.StatusOK)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func localHost(r *http.Request) string {
	if a, ok := r.Context().Value(http.LocalAddrContextKey).(net.Addr); ok {
		if host, _, err := net.SplitHostPort(a.String()); err == nil {
			return host
		}
	}
	host, _, _ := net.SplitHostPort(r.Host)
	return host
}

type description struct {
	XMLName xml.Name `xml:"urn:schemas-upnp-org:device-1-0 root"`
	Spec    struct {
		Major int `xml:"major"`
		Minor int `xml:"minor"`
	} `xml:"specVersion"`
	Device struct {
		Type         string `xml:"deviceType"`
		Name         string `xml:"friendlyName"`
		Manufacturer string `xml:"manufacturer"`
		Model        string `xml:"modelName"`
		UDN          string `xml:"UDN"`
	} `xml:"device"`
}

func (s *Server) description() any {
	d := s.o.Device()
	var out description
	out.Spec.Major = 1
	out.Device.Type = "urn:dial-multiscreen-org:device:dial:1"
	out.Device.Name = d.Name
	out.Device.Manufacturer = d.Manufacturer
	out.Device.Model = d.Model
	out.Device.UDN = "uuid:" + d.UDN
	return out
}

type service struct {
	XMLName xml.Name `xml:"urn:dial-multiscreen-org:schemas:dial service"`
	Version string   `xml:"dialVer,attr"`
	Name    string   `xml:"name"`
	Options struct {
		AllowStop bool `xml:"allowStop,attr"`
	} `xml:"options"`
	State string `xml:"state"`
}

func status(name string) any {
	return service{Version: "1.7", Name: name, State: "running"}
}

func writeXML(w http.ResponseWriter, v any) {
	b, err := xml.Marshal(v)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/xml; charset=utf-8")
	_, _ = io.WriteString(w, xml.Header)
	_, _ = w.Write(b)
}
