package castreceiver

import (
	"context"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/ygelfand/libcountertop/pkg/audio/timed"
	"github.com/ygelfand/libcountertop/pkg/fetch"
	"github.com/ygelfand/libcountertop/pkg/media/cast"
	"github.com/ygelfand/libcountertop/pkg/media/cast/preferences"
	"github.com/ygelfand/libcountertop/pkg/media/castgroups"
	"github.com/ygelfand/libcountertop/pkg/media/castreceiver/ccs"
	"github.com/ygelfand/libcountertop/pkg/media/playback"
	"github.com/ygelfand/libcountertop/pkg/media/urlplayer"
	mdns "github.com/ygelfand/libcountertop/pkg/network/advertise"
	"github.com/ygelfand/libcountertop/pkg/runtime/safe"
)

const (
	describeWait  = 5 * time.Second
	appDeviceWait = 30 * time.Second
)

var errNoForecast = errors.New("cast: no forecast signer configured")

type Config struct {
	Name         func() string
	Manufacturer string
	Model        string
	Version      string
	Hardware     func() string
	Host         func(name string) string
	Logo         func() []byte
	Address      func() string
	Timezone     func() string

	CredentialsPath string
	BundlePath      string
	AuthorityPath   string
	AppDir          string
	Oracle          func() string
	Bundle          func() string
	Forecast        func() cast.Forecast
	Multizone       func() bool
	Synced          func(do func()) (stop func())
	Credentials     func(*cast.Credentials)
	Link            func(state string)
	Notice          func(title, body string)

	// Cloud says whether the receiver may ask Google what a stock Cast device asks it: the
	// certificate revocation list, and each app's name, icon and receiver page. nil means it may.
	Cloud func() bool

	Volume      Volume
	GroupOutput *timed.Output
	GroupTurns  castgroups.Arbitration
	GroupMedia  castgroups.Media
	Video       func() playback.Target
	Output      func(ended func()) playback.Output
	Resample    func(from int) func(stereo []int16) []int16
	Apps        []cast.Maker

	Preferences preferences.Provider
}

type Server struct {
	config Config

	mu       sync.Mutex
	service  *cast.Service
	listener net.Listener
	setup    *http.Server
	advert   *cast.Advertiser
	zone     *cast.Zone
	zoneIn   *zoneListener
	stop     context.CancelFunc

	loud    *loudness
	refused *refused

	keys      *keys
	presence  *ccs.Manager
	followed  *castgroups.Groups
	forecast  *forecastChain
	groups    *groups
	protocols []cast.Protocol
	player    *urlplayer.Player
}

func New(c Config) *Server {
	return &Server{
		config:   c,
		loud:     newLoudness(c.Volume),
		refused:  newRefused(),
		forecast: &forecastChain{forecast: c.Forecast},
		groups:   newGroups(store(c.AppDir)("multizone")),
	}
}

func (s *Server) current() *cast.Service {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.service
}

func (s *Server) Setup() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		setup := s.setup
		s.mu.Unlock()
		if setup == nil {
			http.NotFound(w, r)
			return
		}
		setup.Handler.ServeHTTP(w, r)
	})
}

func (s *Server) appDevice(app, id string) (cast.AppDevice, error) {
	if app != cast.HomeApp {
		return cast.AppDevice{}, cast.ErrUnknownApp
	}
	ctx, cancel := context.WithTimeout(context.Background(), appDeviceWait)
	defer cancel()
	f, chain, err := s.forecast.get(ctx)
	if err != nil {
		return cast.AppDevice{}, err
	}
	return f.AppDevice(ctx, chain, id)
}

func (s *Server) sign(e *cast.Eureka) error {
	ctx, cancel := context.WithTimeout(context.Background(), appDeviceWait)
	defer cancel()
	f, chain, err := s.forecast.get(ctx)
	if err != nil {
		return err
	}
	e.DeviceInfo.HotspotBSSID = cast.HotspotBSSID(chain[0])
	signed, err := f.EurekaSign(ctx, chain, *e)
	if err != nil {
		return err
	}
	e.Sign = signed
	return nil
}

func (s *Server) Retarget() {
	s.mu.Lock()
	k := s.keys
	s.mu.Unlock()
	if k != nil {
		k.Retarget()
	}
}

func (s *Server) link(state string) {
	if s.config.Link != nil {
		s.config.Link(state)
	}
}

// Groups lists the speaker groups on the network and this device's place in each.
func (s *Server) Groups() []castgroups.GroupState {
	s.mu.Lock()
	g := s.followed
	s.mu.Unlock()
	if g == nil {
		return nil
	}
	return g.States()
}

// SweepGroups browses for speaker groups now, and reports whether groups are being followed.
func (s *Server) SweepGroups(ctx context.Context) bool {
	s.mu.Lock()
	g := s.followed
	s.mu.Unlock()
	if g == nil {
		return false
	}
	g.Sweep(ctx)
	return true
}

// Reregister makes cloud presence register again with the current forecast identity.
func (s *Server) Reregister() {
	s.mu.Lock()
	p := s.presence
	s.mu.Unlock()
	if p != nil {
		p.Reregister()
	}
}

func (s *Server) keyed(name string) error {
	if s.keys != nil {
		return nil
	}
	k, err := newKeys(
		name,
		s.config.CredentialsPath,
		s.config.BundlePath,
		s.config.AuthorityPath,
	)
	if err != nil {
		return err
	}
	k.oracle = s.config.Oracle
	k.bundle = s.config.Bundle
	k.cloud = s.cloud
	k.forecast = s.config.Forecast
	k.synced = s.config.Synced
	k.changed = s.config.Credentials
	s.config.Credentials(k.Current())
	s.keys = k
	return nil
}

func (s *Server) Prepare() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.keyed(s.config.Name())
}

func (s *Server) profileFor(c *cast.Credentials) cast.Profile {
	if s.config.Video == nil || cast.AudioOnly(c) {
		return cast.SmartSpeaker
	}
	return cast.SmartDisplay
}

func (s *Server) Up() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.listener != nil {
		return nil
	}

	name := s.config.Name()
	if err := s.keyed(name); err != nil {
		return err
	}

	listener, err := tls.Listen("tcp", fmt.Sprintf(":%d", cast.Port), cast.TLS(s.keys.Current))
	if err != nil {
		return fmt.Errorf("cast: listening on %d: %w", cast.Port, err)
	}

	device := cast.Identify(
		s.config.Hardware(),
		name,
		s.config.Model,
		s.profileFor(s.keys.Current()),
	)

	advert, err := cast.NewAdvertiser(device, cast.Port)
	if err != nil {
		_ = listener.Close()
		return err
	}

	s.keys.changed = func(c *cast.Credentials) {
		d := advert.Device()
		d.Profile = s.profileFor(c)
		advert.Update(d)
		if s.config.Credentials != nil {
			s.config.Credentials(c)
		}
	}

	service := cast.NewService(cast.NewReceiver(name))
	service.Fault = func(err error) { slog.Debug("a cast sender sent something unreadable", "err", err) }

	unspoken := map[string]bool{}
	describer := fetch.Client(describeWait)
	service.Receiver.Describe = func(app string) cast.AppConfig {
		c, err := s.describe(describer, app)
		if err != nil {
			slog.Info("a cast app has no config", "id", app, "err", err)
		}
		return c
	}
	service.Receiver.Launched = func(app cast.App) {
		unspoken = map[string]bool{}
		slog.Info("a cast app launched", "app", app.Name, "id", app.ID)
		advert.Playing(true, app.Name)
	}
	service.Receiver.Stopped = func(string) { advert.Playing(false, "") }
	service.Receiver.Loaded = func(m cast.Media) {
		slog.Info("a cast sender loaded", "type", m.ContentType, "stream", m.StreamType,
			"content", contentShape(m.ContentID), "custom", len(m.CustomData) > 0)
	}
	service.Receiver.Unspoken = func(namespace, kind string) {
		if unspoken[namespace] {
			return
		}
		unspoken[namespace] = true
		slog.Debug(
			"a cast sender used a namespace this does not speak",
			"namespace",
			namespace,
			"type",
			kind,
		)
	}
	service.Receiver.Volume = s.loud.asked
	service.Receiver.Credentials = s.keys.Current
	service.Receiver.CRL = s.keys.CRL
	service.Receiver.Identity = advert.Device
	service.Receiver.Available = s.refused.allows
	service.Receiver.Refused = s.tellRefused
	if s.protocols == nil {
		env := s.env(name, device)
		s.protocols = cast.Protocols(env, s.config.Apps)
		if env.Output != nil {
			s.player = urlplayer.New(urlplayer.Options{
				HTTP:     env.Long,
				Output:   env.Output,
				Resample: env.Resample,
				Screen:   env.Video != nil,
				Target:   env.Video,
			})
		}
	}
	for _, p := range s.protocols {
		service.Receiver.Register(p)
	}
	if s.player != nil {
		service.Receiver.Player = s.player
	}
	started := time.Now()
	grouped := s.config.Multizone() && s.config.Forecast().URL != ""
	if !grouped {
		s.link("off")
	}
	service.Receiver.Eureka = func() cast.Eureka {
		e := cast.NewEureka(advert.Device(), s.config.Manufacturer, s.config.Version)
		e.Place(s.config.Address(), s.config.Timezone(), time.Since(started).Seconds())
		e.DeviceInfo.PublicKey = s.keys.authority.PublicKey()
		if !grouped {
			withoutGroups(&e)
			return e
		}
		if chain := s.forecast.cached(); chain != nil {
			e.DeviceInfo.HotspotBSSID = cast.HotspotBSSID(chain[0])
		}
		e.Multizone.Groups = s.groups.all()
		return e
	}
	zone := cast.NewZone(device.UDN(), cast.ZoneRecords(device.CloudID(), s.groups.all()))
	var following *castgroups.Groups
	if grouped {
		following = s.following(device)
		s.followed = following
		following.Follow(s.groups.all())
		service.Receiver.JoinGroup = func(g cast.MultizoneGroup) error {
			err := s.groups.join(g)
			slog.Info("joined a cast group", "uuid", g.UUID, "name", g.Name, "err", err)
			zone.Set(cast.ZoneRecords(device.CloudID(), s.groups.all()))
			following.Follow(s.groups.all())
			return err
		}
		service.Receiver.LeaveGroup = func(uuid string) error {
			err := s.groups.leave(uuid)
			slog.Info("left a cast group", "uuid", uuid, "err", err)
			zone.Set(cast.ZoneRecords(device.CloudID(), s.groups.all()))
			following.Follow(s.groups.all())
			return err
		}
	}
	if grouped {
		service.Receiver.Sign = func(e *cast.Eureka) error {
			err := s.sign(e)
			if err != nil {
				slog.Warn("no eureka signature for a cast sender", "err", err)
			}
			return err
		}
		service.Receiver.AppDevice = func(app string) (cast.AppDevice, error) {
			d, err := s.appDevice(app, advert.Device().CloudID())
			if err != nil {
				slog.Warn("no app-device id for a cast sender", "app", app, "err", err)
			}
			return d, err
		}
	}
	service.Receiver.Setup = func(kind string, data json.RawMessage) {
		slog.Debug("a cast sender sent a setup request", "type", kind, "data", string(data))
	}
	service.Receiver.Challenged = func(c cast.Challenge, answered bool) {
		slog.Debug(
			"a cast sender asked for device authentication",
			"hash",
			c.Hash,
			"algorithm",
			c.Algorithm,
			"nonce",
			len(c.Nonce) > 0,
			"answered",
			answered,
		)
	}

	ctx, stop := context.WithCancel(context.Background())
	keys := s.keys
	safe.Go("cast credentials", func() { keys.run(ctx) })
	for _, p := range s.protocols {
		safe.Go("cast protocol "+p.Name(), func() { p.Run(ctx) })
	}

	s.setup = &http.Server{
		Addr:              fmt.Sprintf(":%d", cast.SetupPort),
		ReadHeaderTimeout: 5 * time.Second,
		Handler: cast.SetupHandler(
			service.Receiver.Eureka,
			service.Receiver.Sign,
			s.config.Logo,
			func(req *http.Request, status int) {
				slog.Debug(
					"a cast sender asked the setup endpoint",
					"peer",
					req.RemoteAddr,
					"method",
					req.Method,
					"url",
					req.URL.String(),
					"status",
					status,
				)
			},
		),
	}
	setup := s.setup
	safe.Go("cast setup", func() {
		if err := setup.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Warn("the cast setup endpoint stopped", "port", cast.SetupPort, "err", err)
		}
	})

	var zoneIn *zoneListener
	if grouped {
		zoneIn, err = listenZone(ctx, s.groupCertificate)
		if err != nil {
			slog.Warn("the cast zone port is not listening", "port", cast.ZonePort, "err", err)
		}
	}

	s.listener, s.advert, s.service, s.stop = listener, advert, service, stop
	s.zone, s.zoneIn = zone, zoneIn
	s.loud.serve(service)
	safe.Go("cast accept", func() { accept(ctx, listener, service) })

	host := s.config.Host(name)
	safe.Go("cast advertise", func() {
		mdns.Advertise(ctx, "cast", func(ips []net.IP) (func(), error) {
			if err := advert.On(host, mdns.Strings(ips)); err != nil {
				return nil, err
			}
			return advert.Close, nil
		})
	})
	if grouped {
		safe.Go("cast zone advertise", func() {
			mdns.Advertise(ctx, "cast zone", func(ips []net.IP) (func(), error) {
				if err := zone.On(host, mdns.Strings(ips)); err != nil {
					return nil, err
				}
				return zone.Close, nil
			})
		})
		safe.Go("cast groups", func() {
			stop := s.config.Volume.Listen(func(level int) {
				following.Report(float32(level)/100, s.config.Volume.Muted())
			})
			defer stop()
			if err := following.Run(ctx); err != nil {
				slog.Warn("cast groups stopped", "err", err)
			}
		})
		presence := ccs.New(ccs.Config{
			Keep:     store(s.config.AppDir),
			Device:   advert.Device,
			Forecast: s.forecast.get,
			Build:    cast.CastBuild,
			Client:   fetch.Client(appDeviceWait),
			Volume: func() (float64, bool) {
				return float64(s.config.Volume.Level()) / 100, s.config.Volume.Muted()
			},
			Link: s.link,
		})
		s.presence = presence
		safe.Go("cast cloud presence", func() { presence.Run(ctx) })
	}

	slog.Info("the cast receiver is up", "name", name, "port", cast.Port)
	return nil
}

func (s *Server) env(name string, device cast.Device) cast.Env {
	v := s.config.Volume
	return cast.Env{
		Name:   name,
		Model:  s.config.Model,
		Device: device,
		HTTP:   fetch.Client(30 * time.Second),
		Long:   fetch.Client(0),
		Cloud:  s.cloud,
		Video:  s.config.Video,
		Attest: func(ctx context.Context, appID, sessionID, privateData, claimTemplate string) (map[string]string, error) {
			f := s.config.Forecast()
			if f.URL == "" {
				return nil, errNoForecast
			}
			f.Client = fetch.Client(30 * time.Second)
			peer, key, err := cast.NewPeer(name, time.Now())
			if err != nil {
				return nil, err
			}
			creds, _, err := f.Sign(ctx, peer, nil, []cast.Hash{cast.SHA256}, key)
			if err != nil {
				return nil, fmt.Errorf("cast: forecast identity: %w", err)
			}
			return cast.AttestHeaders(ctx, cast.AttestInput{
				DeviceID:      device.ID,
				AppID:         appID,
				SessionID:     sessionID,
				Prod:          "chromecast",
				PrivateData:   privateData,
				ClaimTemplate: claimTemplate,
				Creds:         creds,
			}, f.SignInput)
		},
		Volume:    v.Level,
		Muted:     v.Muted,
		SetVolume: v.SetLevel,
		SetMuted:  v.Mute,
		VolumeChanged: func(do func()) func() {
			return v.Listen(func(int) { do() })
		},
		Publish: func(control cast.Controls, p *cast.Published) {
			if svc := s.current(); svc != nil {
				svc.Publish(control, p)
			}
		},
		Advertise: func(app, name string, namespaces []string) {
			if svc := s.current(); svc != nil {
				svc.Advertise(app, name, namespaces)
			}
		},
		End: func() {
			if svc := s.current(); svc != nil {
				svc.End()
			}
		},
		Refuse: func(app string) {
			s.refused.add(app)
			s.tellRefused(app)
		},
		Keep: store(s.config.AppDir),
		Send: func(m cast.Message) {
			if svc := s.current(); svc != nil {
				svc.Send(m)
			}
		},
		Output: s.config.Output(func() {
			if svc := s.current(); svc != nil {
				svc.Done()
			}
		}),
		Resample:    s.config.Resample,
		Preferences: s.config.Preferences,
	}
}

func (s *Server) cloud() bool { return s.config.Cloud == nil || s.config.Cloud() }

// describe looks an app up through client, unless Google lookups are off.
func (s *Server) describe(client *http.Client, app string) (cast.AppConfig, error) {
	return cast.Env{HTTP: client, Cloud: s.cloud}.Describe(context.Background(), app)
}

func contentShape(id string) string {
	if u, err := url.Parse(id); err == nil && u.Host != "" &&
		(u.Scheme == "http" || u.Scheme == "https") {
		return u.Scheme + "://" + u.Host
	}
	return fmt.Sprintf("opaque, %d characters", len(id))
}

func accept(ctx context.Context, listener net.Listener, service *cast.Service) {
	for {
		conn, err := listener.Accept()
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
				return
			}
			slog.Warn("a cast sender could not be accepted", "err", err)
			continue
		}

		safe.Go("cast sender", func() {
			c := cast.NewConn(conn)
			peer := c.Peer()
			c.Trace = func(in bool, m cast.Message) { trace(peer, in, m) }
			slog.Debug("cast connection opened", "peer", peer)
			err := service.Serve(c)
			slog.Debug("cast connection closed", "peer", peer, "err", err)
		})
	}
}

func trace(peer string, in bool, m cast.Message) {
	if m.Namespace == cast.NSHeartbeat || m.Namespace == cast.NSDeviceAuth {
		return
	}
	dir := "out"
	if in {
		dir = "in"
	}
	body := m.Payload
	if m.Binary != nil {
		body = hex.EncodeToString(m.Binary)
	}
	slog.Debug("cast "+dir, "peer", peer, "from", m.Source, "to", m.Destination,
		"namespace", m.Namespace, "body", body)
}

func (s *Server) Down() {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.loud.serve(nil)
	if s.stop != nil {
		s.stop()
		s.stop = nil
	}
	s.presence = nil
	s.followed = nil
	s.link("off")
	if s.advert != nil {
		s.advert.Close()
		s.advert = nil
	}
	if s.zone != nil {
		s.zone.Close()
		s.zone = nil
	}
	if s.zoneIn != nil {
		s.zoneIn.close()
		s.zoneIn = nil
	}
	if s.listener != nil {
		_ = s.listener.Close()
		s.listener = nil
	}
	if s.setup != nil {
		_ = s.setup.Close()
		s.setup = nil
	}
	if s.service != nil {
		s.service.Receiver.Forget()
		s.service.Close()
		s.service = nil
	}
}

func (s *Server) Listening() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.listener != nil
}

func (s *Server) Playing() *cast.Media {
	if svc := s.current(); svc != nil {
		return svc.Receiver.Media()
	}
	return nil
}
