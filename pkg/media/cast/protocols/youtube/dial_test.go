package youtube

import (
	"context"
	"net/http"
	"net/url"
	"testing"
)

func TestEachSenderLandsOnItsOwnScreen(t *testing.T) {
	cases := []struct {
		body  string
		theme string
		ok    bool
	}{
		{"pairingCode=a&theme=cl&dialLaunch=watch", ThemeYouTube, true},
		{"pairingCode=a&theme=cl&topic=music&dialLaunch=watch", ThemeMusic, true},
		{"pairingCode=a&theme=m&dialLaunch=watch", ThemeMusic, true},
		{"pairingCode=a&theme=up&dialLaunch=watch", ThemeTV, true},
		{"pairingCode=a&theme=xx&dialLaunch=watch", "", false},
	}
	for _, c := range cases {
		form, _ := url.ParseQuery(c.body)
		theme, ok := DialTheme(form)
		if theme != c.theme || ok != c.ok {
			t.Errorf("%s: %q %v", c.body, theme, ok)
		}
	}
}

func TestAPairingCodeIsRegisteredForTheScreen(t *testing.T) {
	rec := &recording{}
	screen := Screen{ID: "screen-1", Device: "device-1", Name: "Kitchen"}
	err := RegisterPairingCode(context.Background(), &http.Client{Transport: rec}, screen, "code-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(rec.forms) != 1 {
		t.Fatalf("%d posts", len(rec.forms))
	}
	f := rec.forms[0]
	want := map[string]string{
		"access_type":  "permanent",
		"app":          ScreenApp,
		"pairing_code": "code-1",
		"screen_id":    "screen-1",
		"screen_name":  "Kitchen",
		"device_id":    "device-1",
	}
	for k, v := range want {
		if f.Get(k) != v {
			t.Errorf("%s = %q, want %q", k, f.Get(k), v)
		}
	}
}
