package streamhub

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

type section struct {
	mu sync.Mutex
	at schema.StreamHub
}

func (s *section) Read() schema.StreamHub {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.at
}

func (s *section) Update(change func(*schema.StreamHub)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	change(&s.at)
	return nil
}

type bench struct {
	t       *testing.T
	hub     *hub
	at      *section
	s       *Service
	screen  *fakeScreen
	changed chan struct{}
}

const bq = `1:7:1:0:0:0:0:0:0:0:FROM BOUQUET "userbouquet.uk.tv" ORDER BY bouquet`

func newBench(t *testing.T, at schema.StreamHub) *bench {
	b := &bench{t: t, hub: newHub(t), at: &section{at: at}, screen: &fakeScreen{},
		changed: make(chan struct{}, 1)}
	if b.at.at.Server == "hub" {
		b.at.at.Server = b.hub.URL
	}
	b.hub.reply(
		"/api/bouquets",
		map[string]any{"bouquets": [][]string{{bq, "UK"}, {"other", "Other"}}},
	)
	b.hub.reply("/api/services", map[string]any{"services": []map[string]string{
		{"servicereference": "1:64:1:0:0:0:0:0:0:0:", "servicename": "News"},
		{"servicereference": "1:0:1:A", "servicename": "A"},
		{"servicereference": "1:0:1:B", "servicename": "B"},
		{"servicereference": "1:0:1:C", "servicename": "C"},
	}})
	b.s = New(Options{Settings: b.at, HTTP: http.DefaultClient, Redraw: func() {
		select {
		case b.changed <- struct{}{}:
		default:
		}
	}})
	b.s.player.open = func(func(), func(error)) screen { return b.screen }
	b.s.retry = time.Millisecond
	b.s.player.tick = time.Millisecond
	t.Cleanup(b.s.player.Stop)
	return b
}

func signedIn() schema.StreamHub {
	return schema.StreamHub{Server: "hub", Username: "dave", Password: "secret"}
}

func (b *bench) until(what string, ok func() bool) {
	b.t.Helper()
	late := time.After(5 * time.Second)
	for !ok() {
		select {
		case <-b.changed:
		case <-time.After(time.Millisecond):
		case <-late:
			b.t.Fatalf("never happened: %s", what)
		}
	}
}

func (b *bench) channels() []Channel {
	var out []Channel
	b.until("the channels loaded", func() bool {
		cs, loaded, _ := b.s.Channels(bq)
		out = cs
		return loaded
	})
	return out
}

func TestStatusFollowsTheSettingsAndTheServer(t *testing.T) {
	if got := newBench(t, schema.StreamHub{}).s.Status(); got != NoServer {
		t.Errorf("with nothing set: %v, want NoServer", got)
	}
	if got := newBench(t, schema.StreamHub{Server: "hub"}).s.Status(); got != SignedOut {
		t.Errorf("with only a server: %v, want SignedOut", got)
	}
	b := newBench(t, signedIn())
	if got := b.s.Status(); got != Connecting {
		t.Errorf("before anything loaded: %v, want Connecting", got)
	}
	b.s.Open()
	b.until("ready", func() bool { return b.s.Status() == Ready })

	wrong := signedIn()
	wrong.Password = "wrong"
	b = newBench(t, wrong)
	b.s.Open()
	b.until("refused", func() bool { return b.s.Status() == Refused })

	b = newBench(t, signedIn())
	b.hub.Close()
	b.s.Open()
	b.until("unreachable", func() bool { return b.s.Status() == Unreachable })
}

func TestChangingTheServerForgetsTheSession(t *testing.T) {
	b := newBench(t, signedIn())
	b.s.Open()
	b.until("ready", func() bool { return b.s.Status() == Ready })
	if err := b.s.Settings().Change("password", "secret "); err != nil {
		t.Fatal(err)
	}
	if got := b.s.Status(); got != Connecting {
		t.Errorf("after a change: %v, want Connecting", got)
	}
	b.s.Open()
	b.until("ready again", func() bool { return b.s.Status() == Ready })
	if _, logins := b.hub.count(); logins != 2 {
		t.Errorf("%d logins, want 2", logins)
	}
}

func TestSteppingWrapsAroundTheBouquet(t *testing.T) {
	b := newBench(t, signedIn())
	cs := Tunable(b.channels())
	if len(cs) != 3 {
		t.Fatalf("%d tunable channels, want 3", len(cs))
	}
	if err := b.s.Watch(bq, cs[2]); err != nil {
		t.Fatal(err)
	}
	if next, ok := b.s.Step(1); !ok || next.Name != "A" {
		t.Errorf("one up from the last is %+v, %v; want A", next, ok)
	}
	b.until("A plays", func() bool {
		now, ok := b.s.Player().Now()
		return ok && now.Channel.Name == "A"
	})
	if next, ok := b.s.Step(-1); !ok || next.Name != "C" {
		t.Errorf("one down from the first is %+v, %v; want C", next, ok)
	}
	b.until("C plays", func() bool {
		now, ok := b.s.Player().Now()
		return ok && now.Channel.Name == "C"
	})
}

func TestSteppingWithNothingPlayingDoesNothing(t *testing.T) {
	b := newBench(t, signedIn())
	b.channels()
	if next, ok := b.s.Step(1); ok {
		t.Errorf("stepped to %+v with nothing playing", next)
	}
}

func TestSchedulesLoadSixAtATime(t *testing.T) {
	b := newBench(t, signedIn())
	var in, most, done atomic.Int32
	b.hub.on("/api/epg", func(w http.ResponseWriter, _ *http.Request) {
		n := in.Add(1)
		for {
			m := most.Load()
			if n <= m || most.CompareAndSwap(m, n) {
				break
			}
		}
		time.Sleep(5 * time.Millisecond)
		in.Add(-1)
		done.Add(1)
		_, _ = w.Write([]byte(`{"events":[]}`))
	})
	for i := range 20 {
		b.s.Schedule(fmt.Sprint("1:0:1:", i))
	}
	b.until("every schedule loaded", func() bool { return done.Load() == 20 })
	if most.Load() > 6 {
		t.Errorf("%d schedules were asked for at once, want at most 6", most.Load())
	}
}

func TestAMissingPiconIsErrEmpty(t *testing.T) {
	b := newBench(t, signedIn())
	b.hub.on("/picon/1:0:1:A", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(make([]byte, 68))
	})
	b.hub.on("/picon/1:0:1:B", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(make([]byte, 4096))
	})
	if _, err := b.s.Fetch(context.Background(), b.s.Picon("1:0:1:A")); !errors.Is(err, ErrEmpty) {
		t.Errorf("a 1x1 picon: err = %v, want ErrEmpty", err)
	}
	if got, err := b.s.Fetch(
		context.Background(),
		b.s.Picon("1:0:1:B"),
	); err != nil ||
		len(got) != 4096 {
		t.Errorf("a real picon: %d bytes, %v", len(got), err)
	}
	if _, err := b.s.Fetch(context.Background(), "http://elsewhere/x.png"); err == nil {
		t.Error("a picture from another server was fetched")
	}
}

func TestEverySettingReachesHomeAssistant(t *testing.T) {
	b := newBench(t, signedIn())
	if got, want := len(b.s.Entities()), len(NewTable().Rows()); got != want {
		t.Errorf("%d entities, want %d", got, want)
	}
}

func TestTheLastBouquetAndChannelAreSaved(t *testing.T) {
	b := newBench(t, signedIn())
	b.s.Open()
	b.until("ready", func() bool { return b.s.Status() == Ready })
	if got, ok := b.s.Bouquet(); !ok || got.Name != "UK" {
		t.Fatalf("with none saved the bouquet is %+v, %v; want the first", got, ok)
	}
	b.s.Choose(Bouquet{Ref: "other", Name: "Other"})
	if got, _ := b.s.Bouquet(); got.Name != "Other" {
		t.Errorf("after choosing: %+v", got)
	}
	cs := Tunable(b.channels())
	if err := b.s.Watch(bq, cs[1]); err != nil {
		t.Fatal(err)
	}
	if at := b.at.Read(); at.Bouquet != bq || at.Channel != "1:0:1:B" {
		t.Errorf("saved %+v", at)
	}
}

func TestABouquetWithNoChannelsDoesNotStep(t *testing.T) {
	b := newBench(t, signedIn())
	b.hub.reply("/api/services", map[string]any{"services": []map[string]string{
		{"servicereference": "1:64:1:0:0:0:0:0:0:0:", "servicename": "News"},
	}})
	b.channels()
	_ = b.s.Watch(bq, Channel{Ref: "1:0:1:A", Name: "A"})
	if next, ok := b.s.Step(1); ok {
		t.Errorf("stepped to %+v in a bouquet with no channels", next)
	}
}

func down(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadGateway) }

func TestAFailedRefreshKeepsTheListAndTheAppReady(t *testing.T) {
	b := newBench(t, signedIn())
	b.until("ready", func() bool { return b.s.Status() == Ready })
	b.hub.on("/api/bouquets", down)
	b.s.mu.Lock()
	b.s.bouquets.at = time.Time{}
	b.s.mu.Unlock()
	b.until("the refresh failed", func() bool {
		_, _, err := b.s.Bouquets()
		return err != nil
	})
	if got := b.s.Status(); got != Ready {
		t.Errorf("status %v with a list in hand, want Ready", got)
	}
	if all, _, _ := b.s.Bouquets(); len(all) != 2 {
		t.Errorf("%d bouquets kept, want 2", len(all))
	}
}

func TestAnUnreachableServerIsTriedAgainByAskingForTheStatus(t *testing.T) {
	b := newBench(t, signedIn())
	b.hub.on("/api/bouquets", down)
	b.until("unreachable", func() bool { return b.s.Status() == Unreachable })
	b.hub.reply("/api/bouquets", map[string]any{"bouquets": [][]string{{bq, "UK"}}})
	b.until("ready once the receiver is back", func() bool { return b.s.Status() == Ready })
}
