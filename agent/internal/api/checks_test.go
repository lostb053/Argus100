package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestChecks(t *testing.T) {
	h := managed(t)
	code := http.StatusUnauthorized
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(code) }))
	t.Cleanup(site.Close)
	body := `{"kind": "login", "name": "Photos", "url": "` + site.URL + `"}`
	rec := call(h, "PUT", "/v1/checks/p1", body, here, token)
	if got := rec.Body.String(); rec.Code != http.StatusOK || !strings.Contains(got, `"id":"p1"`) || !strings.Contains(got, `"level":"ok"`) || !strings.Contains(got, `"machines":[{"name":"pc","local":true}]`) {
		t.Fatalf("got %d %s", rec.Code, got)
	}
	status := func() Status {
		var st Status
		if err := json.Unmarshal(call(h, "GET", "/v1/status", "", other, token).Body.Bytes(), &st); err != nil {
			t.Fatal(err)
		}
		return st
	}
	if st := status(); len(st.Problems) != 0 || len(st.Eyes) != 1 || st.Eyes[0].Key != "check:p1" || st.Eyes[0].Note != "behind a login" ||
		len(st.Checks) != 1 || st.Checks[0].URL != site.URL || st.Checks[0].CheckedAt.IsZero() {
		t.Errorf("got %+v", st)
	}
	code = http.StatusOK
	if rec := call(h, "PUT", "/v1/checks/p2", body, here, token); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "nobody asks for a login") {
		t.Errorf("an open address: got %d %s", rec.Code, rec.Body)
	}
	for range 2 { // to be sure
		if rec := call(h, "POST", "/v1/checks/p1/look", "", here, token); rec.Code != http.StatusOK {
			t.Errorf("looking now = %d", rec.Code)
		}
	}
	if st := status(); len(st.Problems) != 1 || st.Problems[0].Text != "Photos is open to everyone, without a login" {
		t.Errorf("got %+v", st.Problems)
	}
	if c := call(h, "DELETE", "/v1/checks/p2", "", here, token).Code; c != http.StatusNotFound {
		t.Errorf("deleting what isn't there = %d", c)
	}
	if rec := call(h, "DELETE", "/v1/checks/p1", "", here, token); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"checks":[]`) {
		t.Errorf("deleting = %d %s", rec.Code, rec.Body)
	}
}
