package webapp

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
)

var ErrNoAddress = errors.New("webapp: no address is set")

// home reads the address people typed. Like the other server settings, http is assumed when
// no scheme is given.
func home(typed string) (*url.URL, error) {
	typed = strings.TrimSpace(typed)
	if typed == "" {
		return nil, ErrNoAddress
	}
	if !strings.Contains(typed, "://") {
		typed = "http://" + typed
	}
	u, err := url.Parse(typed)
	if err != nil {
		return nil, fmt.Errorf("webapp: %q is not an address: %w", typed, err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, fmt.Errorf("webapp: %q is not an http or https address", typed)
	}
	if u.Hostname() == "" {
		return nil, fmt.Errorf("webapp: %q names no server", typed)
	}
	return u, nil
}

// inside reports whether the page at raw belongs to the server the app was set up for, so
// that a link to another site does not turn the display into an open browser.
func inside(home *url.URL, raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	switch u.Scheme {
	case "about", "data", "blob":
		return true
	}
	return strings.EqualFold(u.Scheme, home.Scheme) && strings.EqualFold(u.Host, home.Host)
}
