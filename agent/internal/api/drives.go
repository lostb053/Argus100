package api

import (
	"net/http"
	"sync"
	"time"

	"github.com/lostb053/Argus100/agent/internal/drivereader"
)

// promptTimeout leaves time to answer the Windows prompt, which gives up by
// itself after two minutes, and for the first reading after it.
const promptTimeout = 4 * time.Minute

// DriveReader switches the reading of external drives on and off.
type DriveReader struct {
	State func() drivereader.State
	// Set asks for administrator rights and waits for the answer.
	Set func(on bool) error
}

// register adds, only for requests from the agent's own computer:
//
//	GET /v1/drive-reader  whether external drives need it, and whether it is on
//	PUT /v1/drive-reader  set it up or remove it, after a Windows prompt
func (d DriveReader) register(mux *http.ServeMux, token string) {
	if d.State == nil {
		return
	}
	var asking sync.Mutex
	mux.Handle("GET /v1/drive-reader", requireToken(token, onlyLocal(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, d.State())
	})))
	mux.Handle("PUT /v1/drive-reader", requireToken(token, onlyLocal(func(w http.ResponseWriter, r *http.Request) {
		var in struct{ On bool }
		if !readJSON(w, r, &in) {
			return
		}
		if !asking.TryLock() { // one prompt at a time
			fail(w, http.StatusConflict, "Windows is already asking; look for its prompt")
			return
		}
		defer asking.Unlock()
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(promptTimeout))
		if err := d.Set(in.On); err != nil {
			fail(w, http.StatusBadGateway, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, d.State())
	})))
}
