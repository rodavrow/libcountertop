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
