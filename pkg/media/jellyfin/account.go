package jellyfin

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"time"
)

const (
	codeEvery = 2 * time.Second
	codeLife  = 10 * time.Minute
)

// Code is a Quick Connect code waiting for approval in another Jellyfin app.
type Code struct {
	Code    string
	Secret  string
	Expires time.Time
}

type quickConnect struct {
	Authenticated bool
	Secret        string
	Code          string
}

type authenticated struct {
	AccessToken string
	User        struct {
		ID   string `json:"Id"`
		Name string
	}
}

// Sign-in result: the token and the user it belongs to.
type Login struct {
	Token string
	User  string
	Name  string
}

func (s Server) QuickConnectOn(ctx context.Context) (bool, error) {
	var on bool
	err := s.call(ctx, http.MethodGet, "/QuickConnect/Enabled", nil, nil, &on)
	return on, err
}

func (s Server) Ask(ctx context.Context) (Code, error) {
	if on, err := s.QuickConnectOn(ctx); err != nil {
		return Code{}, err
	} else if !on {
		return Code{}, ErrDisabled
	}
	var r quickConnect
	if err := s.call(ctx, http.MethodPost, "/QuickConnect/Initiate", nil, nil, &r); err != nil {
		if errors.Is(err, ErrToken) {
			return Code{}, ErrDisabled
		}
		return Code{}, err
	}
	if r.Code == "" || r.Secret == "" {
		return Code{}, errors.New("jellyfin: asking for a sign-in code: empty reply")
	}
	return Code{Code: r.Code, Secret: r.Secret, Expires: time.Now().Add(codeLife)}, nil
}

func (s Server) Await(ctx context.Context, c Code) (Login, error) {
	ctx, cancel := context.WithDeadline(ctx, c.Expires)
	defer cancel()
	tick := time.NewTicker(codeEvery)
	defer tick.Stop()
	q := url.Values{"secret": {c.Secret}}
	for {
		var r quickConnect
		err := s.call(ctx, http.MethodGet, "/QuickConnect/Connect", q, nil, &r)
		switch {
		case ctx.Err() != nil:
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return Login{}, ErrExpired
			}
			return Login{}, ctx.Err()
		case err != nil && !errors.Is(err, ErrToken):
			// The server forgets a secret once it expires; anything else is worth retrying.
		case err != nil:
			return Login{}, ErrExpired
		case r.Authenticated:
			return s.exchange(ctx, c.Secret)
		}
		select {
		case <-ctx.Done():
		case <-tick.C:
		}
	}
}

func (s Server) exchange(ctx context.Context, secret string) (Login, error) {
	var r authenticated
	err := s.call(ctx, http.MethodPost, "/Users/AuthenticateWithQuickConnect", nil,
		map[string]string{"Secret": secret}, &r)
	if err != nil {
		return Login{}, err
	}
	if r.AccessToken == "" || r.User.ID == "" {
		return Login{}, errors.New("jellyfin: sign-in: empty reply")
	}
	return Login{Token: r.AccessToken, User: r.User.ID, Name: r.User.Name}, nil
}

// Check confirms the saved token still works and returns the user's name.
func (s Server) Check(ctx context.Context) (string, error) {
	var me struct{ Name string }
	err := s.call(ctx, http.MethodGet, "/Users/Me", nil, nil, &me)
	return me.Name, err
}

// Forget ends the session on the server, so the device drops out of the user's devices.
func (s Server) Forget(ctx context.Context) error {
	return s.call(ctx, http.MethodPost, "/Sessions/Logout", nil, nil, nil)
}
