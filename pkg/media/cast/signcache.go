package cast

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"sync"
	"time"
)

// Forever keeps a forecast signature for as long as its key matches.
const Forever time.Duration = -1

// SignCache keeps forecast signatures by identity and input, saved through a Kept.
type SignCache struct {
	mu      sync.Mutex
	kept    Kept
	entries map[string]signEntry
}

type signEntry struct {
	Signature string    `json:"signature"`
	Until     time.Time `json:"until,omitzero"`
}

func NewSignCache(kept Kept) *SignCache {
	c := &SignCache{kept: kept, entries: map[string]signEntry{}}
	kept.Load(&c.entries)
	return c
}

func signKey(url string, ask map[string]string) string {
	b, _ := json.Marshal(struct {
		URL string            `json:"url"`
		Ask map[string]string `json:"ask"`
	}{url, ask})
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func (c *SignCache) get(key string, now time.Time) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries[key]
	if !ok || (!e.Until.IsZero() && !now.Before(e.Until)) {
		return "", false
	}
	return e.Signature, true
}

func (c *SignCache) put(key, signature string, now time.Time, keep time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for k, e := range c.entries {
		if !e.Until.IsZero() && !now.Before(e.Until) {
			delete(c.entries, k)
		}
	}
	e := signEntry{Signature: signature}
	if keep != Forever {
		e.Until = now.Add(keep)
	}
	c.entries[key] = e
	if err := c.kept.Save(c.entries); err != nil {
		slog.Warn("forecast signatures not saved", "err", err)
	}
}
