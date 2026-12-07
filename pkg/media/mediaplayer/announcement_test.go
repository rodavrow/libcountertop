package mediaplayer

import (
	"encoding/binary"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	esphome "github.com/ygelfand/go-esphome-device"

	"github.com/ygelfand/libcountertop/pkg/audio/sound"
)

type announcementSink struct {
	speaker
	samples atomic.Int32
}

func (s *announcementSink) PlayVoice(pcm []int16) { s.samples.Add(int32(len(pcm))) }

type announcementMusic struct{ held, ducked atomic.Bool }

func (p *announcementMusic) Stand(on bool)        { p.held.Store(on) }
func (p *announcementMusic) Duck(on bool)         { p.ducked.Store(on) }
func (*announcementMusic) Requeue()               {}
func (*announcementMusic) MixAnnouncements() bool { return true }

func announcementWAV() []byte {
	b := make([]byte, 44+320)
	copy(b, "RIFF")
	binary.LittleEndian.PutUint32(b[4:], uint32(len(b)-8))
	copy(b[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(b[16:], 16)
	binary.LittleEndian.PutUint16(b[20:], 1)
	binary.LittleEndian.PutUint16(b[22:], 1)
	binary.LittleEndian.PutUint32(b[24:], 16000)
	binary.LittleEndian.PutUint32(b[28:], 32000)
	binary.LittleEndian.PutUint16(b[32:], 2)
	binary.LittleEndian.PutUint16(b[34:], 16)
	copy(b[36:], "data")
	binary.LittleEndian.PutUint32(b[40:], 320)
	for i := 44; i < len(b); i += 2 {
		binary.LittleEndian.PutUint16(b[i:], 1000)
	}
	return b
}

func TestMediaAnnouncementUsesDuckingForSuccessFetchErrorAndCancellation(t *testing.T) {
	for _, outcome := range []string{"complete", "error", "cancel"} {
		t.Run(outcome, func(t *testing.T) {
			release := make(chan struct{})
			requested := make(chan struct{})
			srv := httptest.NewServer(
				http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					close(requested)
					select {
					case <-release:
					case <-r.Context().Done():
						return
					}
					if outcome == "error" {
						w.WriteHeader(http.StatusInternalServerError)
						return
					}
					w.Header().Set("Content-Type", "audio/wav")
					_, _ = w.Write(announcementWAV())
				}),
			)
			defer srv.Close()
			spk := &announcementSink{}
			d := sound.NewDriver(spk)
			defer d.Silence()
			p := New(
				Options[*announcementSink]{
					Media:    spk,
					Sound:    d,
					Rate:     48000,
					Channels: 2,
					Volume:   volume{},
				},
			)
			music := &announcementMusic{}
			d.Backgrounds().Took(music)
			p.command(
				esphome.MediaCommand{HasMediaURL: true, MediaURL: srv.URL, Announcement: true},
			)
			select {
			case <-requested:
			case <-time.After(3 * time.Second):
				t.Fatal("announcement was not fetched")
			}
			if music.held.Load() || !music.ducked.Load() {
				t.Fatal("media announcement did not keep music playing ducked")
			}
			if outcome == "cancel" {
				d.Silence()
			}
			close(release)
			deadline := time.Now().Add(3 * time.Second)
			for d.Busy() || p.speaking.Load() {
				if time.Now().After(deadline) {
					t.Fatal("announcement did not finish")
				}
				time.Sleep(time.Millisecond)
			}
			if music.held.Load() || music.ducked.Load() {
				t.Fatal("announcement left music held or ducked")
			}
			if got := spk.samples.Load(); (got > 0) != (outcome == "complete") {
				t.Fatalf("unexpected voice samples for %s: %d", outcome, got)
			}
		})
	}
}
