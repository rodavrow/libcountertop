package webapp

import (
	"errors"
	"testing"
)

func TestHomeAssumesHTTPWithoutAScheme(t *testing.T) {
	u, err := home("  tv.lan:8080/live ")
	if err != nil {
		t.Fatal(err)
	}
	if got := u.String(); got != "http://tv.lan:8080/live" {
		t.Errorf("home = %q, want http://tv.lan:8080/live", got)
	}
}

func TestHomeKeepsHTTPS(t *testing.T) {
	u, err := home("https://tv.example.com")
	if err != nil {
		t.Fatal(err)
	}
	if u.Scheme != "https" {
		t.Errorf("scheme = %q, want https", u.Scheme)
	}
}

func TestHomeWithNothingTypedIsErrNoAddress(t *testing.T) {
	if _, err := home("   "); !errors.Is(err, ErrNoAddress) {
		t.Errorf("err = %v, want ErrNoAddress", err)
	}
}

func TestHomeRefusesOtherSchemesAndMissingHosts(t *testing.T) {
	for _, typed := range []string{"file:///etc/passwd", "javascript://x", "http://", "http://:80"} {
		if _, err := home(typed); err == nil {
			t.Errorf("home(%q) has no error", typed)
		}
	}
}

func TestInsideAllowsOnlyTheSameServer(t *testing.T) {
	h, err := home("http://tv.lan:8080")
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]bool{
		"http://tv.lan:8080/epg?x=1":   true,
		"HTTP://TV.LAN:8080/":          true,
		"about:blank":                  true,
		"data:text/html,hi":            true,
		"http://tv.lan:9090/":          false,
		"https://tv.lan:8080/":         false,
		"https://www.buymeacoffee.com": false,
		"http://tv.lan.evil.com:8080/": false,
		"::not a url":                  false,
	}
	for raw, want := range cases {
		if got := inside(h, raw); got != want {
			t.Errorf("inside(%q) = %v, want %v", raw, got, want)
		}
	}
}
