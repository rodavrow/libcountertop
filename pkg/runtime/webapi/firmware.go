package webapi

import (
	"net/http"

	"github.com/ygelfand/libcountertop/pkg/system/firmware"
)

// Firmware is what the web page needs to check for and install updates.
type Firmware interface {
	Version() string
	Channel() string
	Offer() firmware.Offer
	Upgrade() firmware.Upgrade
	CheckLater()
	InstallLater()
}

type firmwareReply struct {
	Version    string            `json:"version"`
	Channel    string            `json:"channel"`
	Finding    string            `json:"finding"`
	Available  *firmwareRelease  `json:"available,omitempty"`
	Installing *firmwareProgress `json:"installing,omitempty"`
}

type firmwareRelease struct {
	Version    string `json:"version"`
	Notes      string `json:"notes,omitempty"`
	ReleaseURL string `json:"release_url,omitempty"`
}

type firmwareProgress struct {
	Version string  `json:"version"`
	At      float32 `json:"at"`
}

var findings = map[firmware.Finding]string{
	firmware.Unchecked:   "unchecked",
	firmware.Checking:    "checking",
	firmware.Current:     "current",
	firmware.Available:   "available",
	firmware.Unreachable: "unreachable",
}

func (a *API) firmwareState(w http.ResponseWriter, r *http.Request) {
	if a.o.Firmware == nil {
		http.NotFound(w, r)
		return
	}
	reply(w, a.firmwareNow())
}

func (a *API) firmwareNow() firmwareReply {
	f := a.o.Firmware
	offer := f.Offer()
	out := firmwareReply{
		Version: f.Version(),
		Channel: f.Channel(),
		Finding: findings[offer.Finding],
	}
	if offer.Finding == firmware.Available {
		out.Available = &firmwareRelease{
			Version:    offer.Release.Version,
			Notes:      offer.Release.Notes,
			ReleaseURL: offer.Release.ReleaseURL,
		}
	}
	if up := f.Upgrade(); up.Active() {
		out.Installing = &firmwareProgress{Version: up.Version, At: up.At}
	}
	return out
}

func (a *API) firmwareCheck(w http.ResponseWriter, r *http.Request) {
	if a.o.Firmware == nil {
		http.NotFound(w, r)
		return
	}
	a.o.Firmware.CheckLater()
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) firmwareInstall(w http.ResponseWriter, r *http.Request) {
	if a.o.Firmware == nil {
		http.NotFound(w, r)
		return
	}
	now := a.firmwareNow()
	switch {
	case now.Installing != nil:
		http.Error(w, "already installing "+now.Installing.Version, http.StatusConflict)
		return
	case now.Available == nil:
		http.Error(w, "no update is available; check for updates first", http.StatusConflict)
		return
	}
	a.o.Firmware.InstallLater()
	w.WriteHeader(http.StatusNoContent)
}
