package dial

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func server(launched chan url.Values) *Server {
	return New(Options{
		Device: func() Device {
			return Device{Name: "Kitchen", Manufacturer: "Maker", Model: "Panel", UDN: "1234"}
		},
		Apps: map[string]Launch{
			"YouTube": func(form url.Values) { launched <- form },
		},
	})
}

func TestOnlyADialSearchIsAnswered(t *testing.T) {
	cases := map[string]bool{
		"M-SEARCH * HTTP/1.1\r\nST: " + SearchTarget + "\r\n\r\n": true,
		"M-SEARCH * HTTP/1.1\r\nst: ssdp:all\r\n\r\n":             true,
		"M-SEARCH * HTTP/1.1\r\nST: upnp:rootdevice\r\n\r\n":      false,
		"NOTIFY * HTTP/1.1\r\nNT: " + SearchTarget + "\r\n\r\n":   false,
	}
	for msg, want := range cases {
		if got := searched([]byte(msg)); got != want {
			t.Errorf("searched(%q) = %v", msg, got)
		}
	}
}

func TestTheReplyPointsAtTheDescriptionOnTheAskedAddress(t *testing.T) {
	reply := string(server(nil).reply("10.0.0.5"))
	for _, want := range []string{
		"LOCATION: http://10.0.0.5:8060/dd.xml\r\n",
		"ST: " + SearchTarget + "\r\n",
		"USN: uuid:1234::" + SearchTarget + "\r\n",
	} {
		if !strings.Contains(reply, want) {
			t.Errorf("reply lacks %q:\n%s", want, reply)
		}
	}
}

func TestTheDescriptionCarriesOneApplicationURL(t *testing.T) {
	rec := httptest.NewRecorder()
	server(
		nil,
	).Handler().
		ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://10.0.0.5:8060/dd.xml", nil))
	if got := rec.Header().
		Values("Application-URL"); len(got) != 1 ||
		got[0] != "http://10.0.0.5:8060/apps/" {
		t.Errorf("Application-URL %v", got)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`<root xmlns="urn:schemas-upnp-org:device-1-0">`,
		"<friendlyName>Kitchen</friendlyName>",
		"<UDN>uuid:1234</UDN>",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("description lacks %q:\n%s", want, body)
		}
	}
}

func TestAnOfferedAppIsAlwaysRunning(t *testing.T) {
	rec := httptest.NewRecorder()
	server(nil).Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/apps/YouTube", nil))
	body := rec.Body.String()
	for _, want := range []string{
		`<service xmlns="urn:dial-multiscreen-org:schemas:dial" dialVer="1.7">`,
		"<name>YouTube</name>",
		"<state>running</state>",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("status lacks %q:\n%s", want, body)
		}
	}
}

func TestALaunchIsCreatedAndHandsOverItsForm(t *testing.T) {
	launched := make(chan url.Values, 1)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(
		http.MethodPost,
		"http://10.0.0.5:8060/apps/YouTube",
		strings.NewReader("pairingCode=abc&theme=cl&dialLaunch=watch"),
	)
	req.Header.Set("Content-Type", `text/plain; charset="utf-8"`)
	server(launched).Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status %d", rec.Code)
	}
	if got := rec.Header().Get("Location"); got != "http://10.0.0.5:8060/apps/YouTube/run" {
		t.Errorf("Location %q", got)
	}
	select {
	case form := <-launched:
		if form.Get("pairingCode") != "abc" || form.Get("theme") != "cl" {
			t.Errorf("form %v", form)
		}
	case <-time.After(time.Second):
		t.Fatal("no launch")
	}
}

func TestAnAppNotOfferedIsNotFound(t *testing.T) {
	rec := httptest.NewRecorder()
	server(nil).Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/apps/Netflix", nil))
	if rec.Code != http.StatusNotFound {
		t.Errorf("status %d", rec.Code)
	}
}
