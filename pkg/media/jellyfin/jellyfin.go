package jellyfin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	msg "github.com/ygelfand/libcountertop/pkg/say"
)

var (
	ErrToken    = errors.New("jellyfin: the token was refused")
	ErrExpired  = errors.New("jellyfin: the sign-in code expired")
	ErrDisabled = errors.New("jellyfin: Quick Connect is turned off on the server")
	ErrNoServer = errors.New("jellyfin: no server set")
	ErrEmpty    = errors.New("jellyfin: the library is empty")
)

const replyMost = 8 << 20

type Identity struct {
	Client  string
	Version string
	Device  string
	Name    string
}

// header is the MediaBrowser authorization Jellyfin expects from every client.
func (id Identity) header(token string) string {
	q := func(s string) string { return strings.NewReplacer(`"`, "", ",", " ").Replace(s) }
	h := `MediaBrowser Client="` + q(id.Client) + `", Device="` + q(id.Name) +
		`", DeviceId="` + q(id.Device) + `", Version="` + q(id.Version) + `"`
	if token != "" {
		h += `, Token="` + q(token) + `"`
	}
	return h
}

// Server is one Jellyfin server reached with one identity and, once signed in, one token.
type Server struct {
	ID    Identity
	HTTP  *http.Client
	Base  string
	Token string
}

func Base(address string) (string, error) {
	address = strings.TrimSpace(address)
	if address == "" {
		return "", ErrNoServer
	}
	if !strings.Contains(address, "://") {
		address = "http://" + address
	}
	u, err := url.Parse(address)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return "", fmt.Errorf("jellyfin: %q is not a server address", address)
	}
	return strings.TrimRight(u.String(), "/"), nil
}

func (s Server) call(ctx context.Context, method, path string, q url.Values, in, out any) error {
	what := strings.SplitN(strings.TrimPrefix(path, "/"), "/", 2)[0]
	u := s.Base + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	var body io.Reader
	if in != nil {
		raw, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", s.ID.header(s.Token))
	req.Header.Set("Accept", "application/json")
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := s.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("jellyfin: %s: %w", what, err)
	}
	defer res.Body.Close()
	if err := status(res.StatusCode, what); err != nil {
		_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, replyMost))
		return err
	}
	if out == nil {
		_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, replyMost))
		return nil
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, replyMost)).Decode(out); err != nil {
		return fmt.Errorf("jellyfin: %s: unreadable reply: %w", what, err)
	}
	return nil
}

func status(code int, what string) error {
	switch {
	case code == http.StatusUnauthorized:
		return ErrToken
	case code >= 300:
		return fmt.Errorf("jellyfin: %s: HTTP %d", what, code)
	}
	return nil
}

// address is a server URL carrying the token as a query parameter, for players that
// cannot send headers.
func (s Server) address(path string, q url.Values) string {
	if q == nil {
		q = url.Values{}
	}
	q.Set("ApiKey", s.Token)
	return s.Base + path + "?" + q.Encode()
}

func say(id string) string { return msg.T(id) }

func sayf(id string, v map[string]any) string { return msg.F(id, v) }
