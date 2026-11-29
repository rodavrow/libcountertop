package youtube

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"testing"

	"github.com/ygelfand/libcountertop/pkg/media/cast"
	"github.com/ygelfand/libcountertop/pkg/media/cast/preferences"
)

type closing struct {
	Media
	closed bool
}

func (c *closing) Close() { c.closed = true }

func playingFor(keep bool, phones ...string) (*station, *closing, *recording) {
	rec := &recording{}
	st := &station{
		ctx: context.Background(),
		env: cast.Env{Preferences: preferences.Provider{Read: func() preferences.Settings {
			return preferences.Settings{YouTube: preferences.YouTube{KeepPlaying: keep}}
		}}},
		phones: phones,
	}
	st.bind(&Session{short: &http.Client{Transport: rec}})
	m := &closing{}
	st.cur = &track{station: st, Media: m}
	return st, m, rec
}

func gone(id string) Message {
	return Message{Name: "remoteDisconnected", Payload: json.RawMessage(`{"id":"` + id + `"}`)}
}

func TestTheLastPhoneLeavingStopsPlayback(t *testing.T) {
	st, m, _ := playingFor(false, "phone")
	st.handle(gone("phone"))
	if st.current() != nil || !m.closed {
		t.Error("still playing after the last phone left")
	}
}

func TestKeepPlayingOutlastsTheLastPhone(t *testing.T) {
	st, m, _ := playingFor(true, "phone")
	st.handle(gone("phone"))
	if st.current() == nil || m.closed {
		t.Error("stopped although keep playing is on")
	}
}

func TestPlaybackContinuesWhileAnotherPhoneStays(t *testing.T) {
	st, m, _ := playingFor(false, "phone", "tablet")
	st.handle(gone("phone"))
	if st.current() == nil || m.closed {
		t.Error("stopped while another phone is connected")
	}
}

func TestStoppingOnTheScreenReleasesThePhones(t *testing.T) {
	st, m, rec := playingFor(true, "phone")
	st.cur.Stop()
	if st.current() != nil || !m.closed || len(st.phones) != 0 {
		t.Fatal("still playing or holding phones after a stop on the screen")
	}
	var names []string
	for _, f := range rec.forms {
		for _, k := range []string{"req0__sc", "req1__sc", "req2__sc"} {
			if v := f.Get(k); v != "" {
				names = append(names, v)
			}
		}
	}
	if !slices.Equal(names, []string{"loungeScreenDisconnected"}) {
		t.Errorf("sent %v, want only the screen leaving", names)
	}
}
