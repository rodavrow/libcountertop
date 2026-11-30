package streamhub

import (
	"context"
	"net/http"
	"testing"
)

func rows(refs ...[2]string) []service {
	out := make([]service, len(refs))
	for i, r := range refs {
		out[i] = service{Ref: r[0], Name: r[1]}
	}
	return out
}

func TestChannelsAreNumberedPastPlaceholders(t *testing.T) {
	in := rows(
		[2]string{"1:0:19:1:1:2:11A0000:0:0:0:", "One"},
		[2]string{"1:832:D:0:0:0:0:0:0:0:", "<n/a>"},
		[2]string{"1:832:D:0:0:0:0:0:0:0:", "<n/a>"},
		[2]string{"1:0:19:2:1:2:11A0000:0:0:0:", "Two"},
	)
	got := numbered(in)
	if len(got) != 2 || got[0].Number != 1 || got[1].Number != 4 || got[1].Name != "Two" {
		t.Errorf("got %+v, want One at 1 and Two at 4", got)
	}
}

func TestAHundredPlaceholdersPutTheFirstChannelAt101(t *testing.T) {
	var in []service
	for range 100 {
		in = append(in, service{Ref: "1:832:D:0:0:0:0:0:0:0:", Name: "<n/a>"})
	}
	in = append(in, service{Ref: "1:0:19:287B:800:2:11A0000:0:0:0:", Name: "BBC One HD"})
	got := numbered(in)
	if len(got) != 1 || got[0].Number != 101 {
		t.Errorf("got %+v, want BBC One HD at 101", got)
	}
}

func TestMarkersBecomeHeadings(t *testing.T) {
	got := numbered(rows(
		[2]string{"1:64:1:0:0:0:0:0:0:0:", " Entertainment "},
		[2]string{"1:0:1:1:1:1:C00000:0:0:0:", "One"},
	))
	if len(got) != 2 || !got[0].Heading || got[0].Name != "Entertainment" || got[0].Number != 0 {
		t.Errorf("got %+v, want a heading then a channel", got)
	}
	if got[1].Number != 1 {
		t.Errorf("the channel after a heading is %d, want 1", got[1].Number)
	}
}

func TestNamelessAndInvisibleMarkersAreLeftOut(t *testing.T) {
	got := numbered(rows(
		[2]string{"1:64:1:0:0:0:0:0:0:0:", "<n/a>"},
		[2]string{"1:64:2:0:0:0:0:0:0:0:", ""},
		[2]string{"1:576:3:0:0:0:0:0:0:0:", "Hidden"},
	))
	if len(got) != 0 {
		t.Errorf("got %+v, want nothing", got)
	}
}

func TestSubBouquetsAndIPTVRowsAreLeftOut(t *testing.T) {
	got := numbered(rows(
		[2]string{"1:7:1:0:0:0:0:0:0:0:FROM BOUQUET \"x\"", "Folder"},
		[2]string{"4097:0:1:0:0:0:0:0:0:0:http%3a//example/stream", "IPTV"},
		[2]string{"1:0:1:1:1:1:C00000:0:0:0:", "One"},
	))
	if len(got) != 1 || got[0].Name != "One" {
		t.Fatalf("got %+v, want only One", got)
	}
	if got[0].Number != 2 {
		t.Errorf("One is %d, want 2: the receiver counts the IPTV row before it", got[0].Number)
	}
}

func TestABouquetOfOnlyMarkersHasNoTunableChannels(t *testing.T) {
	got := numbered(rows(
		[2]string{"1:64:1:0:0:0:0:0:0:0:", "News"},
		[2]string{"1:832:D:0:0:0:0:0:0:0:", "<n/a>"},
	))
	if n := len(Tunable(got)); n != 0 {
		t.Errorf("%d tunable channels, want 0", n)
	}
}

func TestBouquetsAreReadAsPairs(t *testing.T) {
	h := newHub(t)
	h.reply(
		"/api/bouquets",
		map[string]any{"bouquets": [][]string{{"ref1", "FreeSat UK"}, {"bad"}}},
	)
	got, err := h.client().Bouquets(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != (Bouquet{Ref: "ref1", Name: "FreeSat UK"}) {
		t.Errorf("got %+v", got)
	}
}

func TestTheBouquetRefIsQueryEscaped(t *testing.T) {
	const ref = `1:7:1:0:0:0:0:0:0:0:FROM BOUQUET "userbouquet.a&b.tv" ORDER BY bouquet`
	h := newHub(t)
	var asked string
	h.on("/api/services", func(w http.ResponseWriter, r *http.Request) {
		asked = r.URL.Query().Get("sRef")
		_, _ = w.Write(
			[]byte(
				`{"services":[{"servicereference":"1:0:1:1:1:1:C00000:0:0:0:","servicename":"One"}]}`,
			),
		)
	})
	got, err := h.client().Channels(context.Background(), ref)
	if err != nil {
		t.Fatal(err)
	}
	if asked != ref {
		t.Errorf("the server was asked for %q", asked)
	}
	if len(got) != 1 || got[0].Ref != "1:0:1:1:1:1:C00000:0:0:0:" {
		t.Errorf("got %+v", got)
	}
}
