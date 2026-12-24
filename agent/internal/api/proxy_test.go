package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestProxiesAreNotThisComputer(t *testing.T) {
	h := managed(t)
	for _, name := range []string{"X-Forwarded-For", "Forwarded", "Via", "Cf-Connecting-Ip"} {
		req := httptest.NewRequest("GET", "/v1/manage", nil)
		req.RemoteAddr = here
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set(name, "192.0.2.8")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Errorf("with %s = %d", name, rec.Code)
		}
	}
}
