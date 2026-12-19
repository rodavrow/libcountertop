package doorbellview

import (
	"testing"

	"github.com/ygelfand/libcountertop/pkg/display/shell"
)

func TestASessionEndedBeforeItStartsNeverStreams(t *testing.T) {
	l := &session{v: &View{o: Options{Shell: shell.New()}}, view: &Live{}}
	l.end()
	l.start()

	l.mu.Lock()
	defer l.mu.Unlock()
	if l.stop != nil {
		t.Error("an ended session started streaming")
	}
}

type testAudio struct{ played int }

func (a *testAudio) Play([]int16)      { a.played++ }
func (*testAudio) Queued() int         { return 0 }
func (*testAudio) Speak([]int16) error { return nil }
func (*testAudio) Close() error        { return nil }

func TestVisitorAudioDuringTalkback(t *testing.T) {
	audio := &testAudio{}
	l := &session{v: &View{o: Options{Speaker: audio}}, audible: true, talker: audio}
	l.play(nil)
	if audio.played != 0 {
		t.Fatal("talkback should silence the visitor by default")
	}
	l.duplex = true
	l.play(nil)
	if audio.played != 1 {
		t.Fatal("full duplex silenced the visitor")
	}
	l.audible = false
	l.play(nil)
	if audio.played != 1 {
		t.Fatal("full duplex ignored the speaker mute")
	}
}
