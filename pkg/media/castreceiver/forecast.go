package castreceiver

import (
	"context"
	"sync"

	"github.com/ygelfand/libcountertop/pkg/fetch"
	"github.com/ygelfand/libcountertop/pkg/media/cast"
)

type forecastChain struct {
	forecast func() cast.Forecast

	mu   sync.Mutex
	from cast.Forecast
	der  [][]byte
}

func (c *forecastChain) cached() [][]byte {
	f := c.forecast()
	c.mu.Lock()
	defer c.mu.Unlock()
	if f.URL == "" || c.from != f {
		return nil
	}
	return c.der
}

func (c *forecastChain) get(ctx context.Context) (cast.Forecast, [][]byte, error) {
	f := c.forecast()
	if f.URL == "" {
		return cast.Forecast{}, nil, errNoForecast
	}
	key := f
	f.Client = fetch.Client(appDeviceWait)
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.der != nil && c.from == key {
		return f, c.der, nil
	}
	der, err := f.Chain(ctx)
	if err != nil {
		return f, nil, err
	}
	c.der, c.from = der, key
	return f, der, nil
}
