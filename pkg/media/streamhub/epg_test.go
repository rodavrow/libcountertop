package streamhub

import (
	"context"
	"net/http"
	"testing"
	"time"
)

const ref1 = "1:0:19:287B:800:2:11A0000:0:0:0:"

func at(min int) time.Time { return time.Unix(1796035500, 0).Add(time.Duration(min) * time.Minute) }

func TestEventsAreDecoded(t *testing.T) {
	h := newHub(t)
	h.on("/api/epg", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("sRef") != ref1 {
			t.Errorf("asked for %q", r.URL.Query().Get("sRef"))
		}
		_, _ = w.Write([]byte(`{"events":[
			{"id":16104,"begin_timestamp":1796037300,"duration_sec":3600,"title":"Later","sref":"` + ref1 + `"},
			{"id":16103,"begin_timestamp":1796035500,"duration_sec":1800,"title":"Farm 999 &amp; Co",
			 "shortdesc":"It&#x27;s lambing","longdesc":"Long &quot;text&quot;","sref":"` + ref1 + `"}]}`))
	})
	got, err := h.client().Schedule(context.Background(), ref1)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("%d events, want 2", len(got))
	}
	e := got[0]
	if e.ID != "16103" || e.Title != "Farm 999 & Co" || e.Short != "It's lambing" ||
		e.Long != `Long "text"` || e.Ref != ref1 {
		t.Errorf("first event = %+v", e)
	}
	if !e.Start.Equal(at(0)) || !e.End.Equal(at(30)) {
		t.Errorf("times = %v to %v", e.Start, e.End)
	}
}

func TestPlaceholderEventsAreDropped(t *testing.T) {
	h := newHub(t)
	h.on("/api/epg", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"events":[
			{"id":1,"begin_timestamp":0,"duration_sec":0,"title":"N/A"},
			{"id":2,"begin_timestamp":1796035500,"duration_sec":60,"title":""},
			{"id":3,"begin_timestamp":1796035500,"duration_sec":0,"title":"No length"}]}`))
	})
	got, err := h.client().Schedule(context.Background(), ref1)
	if err != nil || len(got) != 0 {
		t.Errorf("got %+v, %v; want none", got, err)
	}
}

func TestAnIDMayBeAStringOrANumber(t *testing.T) {
	h := newHub(t)
	h.on("/api/epg", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"events":[
			{"id":"7","begin_timestamp":1796035500,"duration_sec":60,"title":"A"},
			{"id":8,"begin_timestamp":"1796035560","duration_sec":"60","title":"B"}]}`))
	})
	got, err := h.client().Schedule(context.Background(), ref1)
	if err != nil || len(got) != 2 || got[0].ID != "7" || got[1].ID != "8" {
		t.Fatalf("got %+v, %v", got, err)
	}
	if !got[1].End.Equal(at(2)) {
		t.Errorf("an event with quoted numbers ends %v", got[1].End)
	}
}

func TestNowIsKeyedByService(t *testing.T) {
	h := newHub(t)
	h.on("/api/epgbouquet", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("bRef") != "bq" {
			t.Errorf("asked for %q", r.URL.Query().Get("bRef"))
		}
		_, _ = w.Write([]byte(`{"events":[
			{"id":1,"begin_timestamp":1796035500,"duration_sec":1800,"title":"News","sref":"a"},
			{"id":2,"begin_timestamp":0,"title":"N/A","sref":"b"}]}`))
	})
	got, err := h.client().Now(context.Background(), "bq")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got.For("a").Title != "News" {
		t.Errorf("got %+v", got)
	}
}

func events() []Event {
	return []Event{
		{Title: "One", Start: at(0), End: at(30)},
		{Title: "Two", Start: at(30), End: at(60)},
		{Title: "Three", Start: at(90), End: at(120)},
	}
}

func TestAroundFindsNowAndNext(t *testing.T) {
	on, next := Around(events(), at(10))
	if on.Title != "One" || next.Title != "Two" {
		t.Errorf("on %q next %q", on.Title, next.Title)
	}
}

func TestAroundInAGapStillHasWhatIsNext(t *testing.T) {
	on, next := Around(events(), at(70))
	if on.Title != "" || next.Title != "Three" {
		t.Errorf("on %q next %q", on.Title, next.Title)
	}
}

func TestAroundWithNothingLeftIsEmpty(t *testing.T) {
	on, next := Around(events(), at(500))
	if on.Title != "" || next.Title != "" {
		t.Errorf("on %q next %q", on.Title, next.Title)
	}
	if on, next := Around(nil, at(0)); on.Title != "" || next.Title != "" {
		t.Error("an empty schedule has something on")
	}
}

func TestProgressIsClamped(t *testing.T) {
	e := Event{Start: at(0), End: at(30)}
	for now, want := range map[time.Time]float64{at(-5): 0, at(15): 0.5, at(45): 1} {
		if got := e.Progress(now); got != want {
			t.Errorf("progress at %v = %v, want %v", now, got, want)
		}
	}
	if got := (Event{}).Progress(at(0)); got != 0 {
		t.Errorf("an empty event is %v through", got)
	}
}

func TestNowIsFoundForAChannelWhoseRefCarriesItsName(t *testing.T) {
	h := newHub(t)
	h.on("/api/epgbouquet", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"events":[
			{"id":1,"begin_timestamp":1796035500,"duration_sec":1800,"title":"News",
			 "sref":"1:0:19:515E:842:2:11A0000:0:0:0:"}]}`))
	})
	got, err := h.client().Now(context.Background(), "bq")
	if err != nil {
		t.Fatal(err)
	}
	if e := got.For("1:0:19:515E:842:2:11A0000:0:0:0::ITV1 London HD"); e.Title != "News" {
		t.Errorf("a named ref found %+v", e)
	}
	if e := got.For("1:0:19:515E:842:2:11A0000:0:0:0:"); e.Title != "News" {
		t.Errorf("the plain ref found %+v", e)
	}
	if e := got.For("1:0:19:9999:842:2:11A0000:0:0:0:"); e.Title != "" {
		t.Errorf("another channel found %+v", e)
	}
}
