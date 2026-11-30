// Package streamhub watches satellite TV through an E2StreamHub server in front of an
// Enigma2 receiver: bouquets, channels, the programme guide and live channels.
package streamhub

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	callTime  = 15 * time.Second
	replyMost = 8 << 20
)

var (
	ErrNoServer = errors.New("streamhub: no server is set")
	ErrLogin    = errors.New("streamhub: the sign-in was refused")
	ErrReceiver = errors.New("streamhub: the receiver can't be reached")
	ErrBusy     = errors.New("streamhub: the receiver is busy or the channel is unavailable")
	ErrEmpty    = errors.New("streamhub: nothing here")
)

type Account struct {
	Server, Username, Password string
}

type Client struct {
	http    *http.Client
	account func() Account

	mu      sync.Mutex
	signing sync.Mutex
	signed  int
	refused bool
}

func NewClient(base *http.Client, account func() Account) *Client {
	copied := *base
	copied.Jar = &session{}
	return &Client{http: &copied, account: account}
}

func (c *Client) HTTP() *http.Client { return c.http }

func (c *Client) Forget() {
	c.http.Jar.(*session).reset()
	c.mu.Lock()
	c.refused = false
	c.mu.Unlock()
}

// session is a cookie jar that can be emptied while requests are using it.
type session struct {
	mu  sync.Mutex
	jar http.CookieJar
}

func (s *session) inner() http.CookieJar {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.jar == nil {
		s.jar, _ = cookiejar.New(nil)
	}
	return s.jar
}

func (s *session) reset() {
	s.mu.Lock()
	s.jar = nil
	s.mu.Unlock()
}

func (s *session) SetCookies(
	u *url.URL,
	cookies []*http.Cookie,
) {
	s.inner().SetCookies(u, cookies)
}

func (s *session) Cookies(u *url.URL) []*http.Cookie { return s.inner().Cookies(u) }

func address(typed string) (string, error) {
	typed = strings.TrimSpace(typed)
	if typed == "" {
		return "", ErrNoServer
	}
	if !strings.Contains(typed, "://") {
		typed = "http://" + typed
	}
	u, err := url.Parse(typed)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return "", fmt.Errorf("%w: %q is not a server address", ErrNoServer, typed)
	}
	return u.Scheme + "://" + u.Host, nil
}

func (c *Client) url(path string) (string, error) {
	base, err := address(c.account().Server)
	if err != nil {
		return "", err
	}
	return base + path, nil
}

func (c *Client) state() (signed int, refused bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.signed, c.refused
}

func (c *Client) call(ctx context.Context, method, path string, q url.Values, in, out any) error {
	signed, refused := c.state()
	if refused {
		return ErrLogin
	}
	code, err := c.once(ctx, method, path, q, in, out)
	if code != http.StatusUnauthorized {
		return err
	}
	if err := c.login(ctx, signed); err != nil {
		return err
	}
	code, err = c.once(ctx, method, path, q, in, out)
	if code == http.StatusUnauthorized {
		return ErrLogin
	}
	return err
}

func (c *Client) once(
	ctx context.Context, method, path string, q url.Values, in, out any,
) (int, error) {
	what := strings.TrimPrefix(path, "/")
	u, err := c.url(path)
	if err != nil {
		return 0, err
	}
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	var body io.Reader
	if in != nil {
		raw, err := json.Marshal(in)
		if err != nil {
			return 0, err
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, body)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Accept", "application/json")
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.HTTP().Do(req)
	if err != nil {
		return 0, fmt.Errorf("streamhub: %s: %w", what, err)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, replyMost))
	if err != nil {
		return res.StatusCode, fmt.Errorf("streamhub: %s: %w", what, err)
	}
	switch {
	case res.StatusCode == http.StatusUnauthorized:
		return res.StatusCode, ErrLogin
	case res.StatusCode == http.StatusBadGateway:
		return res.StatusCode, ErrReceiver
	case res.StatusCode == http.StatusServiceUnavailable:
		return res.StatusCode, ErrBusy
	case res.StatusCode >= 300:
		return res.StatusCode, fmt.Errorf("streamhub: %s: HTTP %d", what, res.StatusCode)
	}
	switch out := out.(type) {
	case nil:
		return res.StatusCode, nil
	case *[]byte:
		*out = raw
		return res.StatusCode, nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return res.StatusCode, fmt.Errorf("streamhub: %s: unreadable reply: %w", what, err)
	}
	return res.StatusCode, nil
}

// login signs in unless another call already has since the caller saw signed. The server
// locks an address out after ten refusals, so a refusal stands until Forget.
func (c *Client) login(ctx context.Context, seen int) error {
	c.signing.Lock()
	defer c.signing.Unlock()
	signed, refused := c.state()
	if refused {
		return ErrLogin
	}
	if signed != seen {
		return nil
	}
	a := c.account()
	var reply struct {
		Success bool `json:"success"`
	}
	code, err := c.once(ctx, http.MethodPost, "/auth/login", nil, map[string]any{
		"username": a.Username, "password": a.Password, "rememberMe": true,
	}, &reply)
	c.mu.Lock()
	defer c.mu.Unlock()
	switch {
	case code == http.StatusUnauthorized || code == http.StatusTooManyRequests ||
		(err == nil && !reply.Success):
		c.refused = true
		return ErrLogin
	case err != nil:
		return err
	}
	c.signed++
	return nil
}
