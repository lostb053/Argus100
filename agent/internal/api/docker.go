package api

import (
	"context"
	"net/http"
)

// DockerHost is a host whose containers can be listed.
type DockerHost struct {
	Name string `json:"name"`
	On   bool   `json:"on"`
	// Fixed means config.yaml switches it on, so the page can't change it.
	Fixed bool `json:"fixed,omitempty"`
	// Error is why its containers can't be listed, although it is on.
	Error string `json:"error,omitempty"`
}

// Docker switches the listing of containers on and off, host by host.
type Docker struct {
	Hosts func() []DockerHost
	// Set saves the choice and lists the host's containers again. It returns
	// services.ErrNotFound for a host it can't change.
	Set func(ctx context.Context, host string, on bool) error
}

// register adds, only for requests from the agent's own computer:
//
//	GET /v1/docker         the hosts, and whether their containers are listed
//	PUT /v1/docker/{host}  switch one on or off
func (d Docker) register(local func(string, http.HandlerFunc)) {
	if d.Hosts == nil {
		return
	}
	list := func(w http.ResponseWriter) {
		writeJSON(w, http.StatusOK, map[string][]DockerHost{"hosts": append([]DockerHost{}, d.Hosts()...)})
	}
	local("GET /v1/docker", func(w http.ResponseWriter, _ *http.Request) { list(w) })
	local("PUT /v1/docker/{host}", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ On bool }
		if !readJSON(w, r, &in) {
			return
		}
		slow(w)
		if err := d.Set(r.Context(), r.PathValue("host"), in.On); err != nil {
			failChange(w, err)
			return
		}
		list(w)
	})
}
