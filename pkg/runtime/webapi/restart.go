package webapi

import "net/http"

// Restarter says whether settings wait on a restart of the app, and restarts it.
type Restarter interface {
	Needed() bool
	Restart(why string)
}

type restartReply struct {
	Needed bool `json:"needed"`
}

func (a *API) restartState(w http.ResponseWriter, r *http.Request) {
	if a.o.Restart == nil {
		http.NotFound(w, r)
		return
	}
	reply(w, restartReply{Needed: a.o.Restart.Needed()})
}

func (a *API) restart(w http.ResponseWriter, r *http.Request) {
	if a.o.Restart == nil {
		http.NotFound(w, r)
		return
	}
	a.o.Restart.Restart("asked for on the web page")
	w.WriteHeader(http.StatusNoContent)
}
