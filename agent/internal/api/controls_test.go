package api

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lostb053/Argus100/agent/internal/collect"
	"github.com/lostb053/Argus100/agent/internal/fix"
	"github.com/lostb053/Argus100/agent/internal/services"
)

// rack is a machine with one container.
type rack struct {
	shop
	did []string
}

func (r *rack) Do(_ context.Context, w collect.Way, what string) error {
	r.did = append(r.did, what+" "+w.Name)
	return nil
}
func (*rack) Runs(context.Context, collect.Way) (bool, error) { return true, nil }
func (*rack) Options(context.Context, []string, collect.Way) (*collect.Options, error) {
	return &collect.Options{Kinds: []string{collect.UnitDocker}}, nil
}

func (*rack) Log(_ context.Context, l collect.Log) (string, error) {
	return "the log of " + l.Name + l.Path, nil
}

func (*rack) Read(_ context.Context, path string) ([]byte, error) {
	if path != "/opt/compose.yaml" {
		return nil, collect.ErrNoFolder
	}
	return []byte("services: {shop: {container_name: shop-1, ports: ['81:80']}}"), nil
}

func (*rack) LogsIn(context.Context, []string) (map[string][]string, error) {
	return map[string][]string{}, nil
}
func (*rack) Composes(context.Context) ([]string, error) { return []string{"/opt/compose.yaml"}, nil }

func TestControls(t *testing.T) {
	r := &rack{}
	db, st := openStore(t)
	log := slog.New(slog.DiscardHandler)
	m := services.NewMonitor(st, db, log)
	f, err := fix.New(db, []fix.Machine{{Name: "pc", Local: true, Starter: r, Look: func(context.Context) {}}}, m, func() []collect.Snapshot { return nil }, log)
	if err != nil {
		t.Fatal(err)
	}
	h := opened(t, staticSource{}, Logs{}, Services{Store: st, Access: keeper(t, db), Monitor: m, Fixes: f}, "1", time.Unix(0, 0))
	step := func(method, path, body, from string, want int, contains string) string {
		t.Helper()
		rec := call(h, method, path, body, from, token)
		if rec.Code != want || !strings.Contains(rec.Body.String(), contains) {
			t.Fatalf("%s %s %s = %d %s", method, path, body, rec.Code, rec.Body)
		}
		return rec.Body.String()
	}
	step("PUT", "/v1/hosts/pc", `{"name":"PC","addresses":[{"address":"127.0.0.1"}]}`, here, 200, "")
	step("PUT", "/v1/services/shop", `{"name":"Shop","type":"sonarr","host":"pc","port":81}`, here, 200, "")
	step("PUT", "/v1/fixes", `{"on":true}`, here, 200, "")

	const path = "/v1/controls/shop"
	step("GET", path, "", here, 200, `"needsKey":true`)
	step("GET", "/v1/controls/none", "", here, 404, "not found")
	for _, c := range [][3]string{
		{"PUT", path, `{}`}, {"GET", path + "/options", ""}, {"PUT", path + "/fixes/a1", `{}`}, {"DELETE", path + "/fixes/a1", ""}, {"GET", path + "/logs/own", ""}, {"POST", "/v1/services/shop/do", `{}`},
		{"GET", "/v1/compose", ""}, {"POST", "/v1/compose", `{}`}, {"PUT", "/v1/compose", `{}`},
	} {
		step(c[0], c[1], c[2], other, 403, "own computer")
	}
	step("PUT", path, `{"kind":"docker","name":"a b"}`, here, 400, "choose what it is called")
	step("PUT", path, `{"kind":"docker","name":"shop","logs":["/var/log/shop.log"]}`, here, 200, `"state":"running"`)
	step("GET", path+"/options", "", here, 200, `"kinds":["docker"]`)
	step("GET", path+"/logs/own", "", here, 200, "the log of shop")
	step("GET", path+"/logs/7", "", here, 400, "no such log")
	step("POST", "/v1/services/shop/do", `{"action":"rss"}`, here, 400, "API key")
	step("GET", "/v1/compose", "", here, 200, `"files":[{"machine":"pc","path":"/opt/compose.yaml"}]`)
	step("POST", "/v1/compose", `{"machine":"pc","path":"/opt/other.yaml"}`, here, 400, "no such")
	step("PUT", "/v1/compose", `{"machine":"pc","path":"/opt/compose.yaml","matches":[{"entry":"shop","service":"shop"}]}`, here, 200, "ok")
	step("GET", path, "", here, 200, `"name":"shop-1"`)

	step("POST", "/v1/fix", `{"key":"service:shop","do":"auto-fix:a1"}`, here, 409, "no such fix")
	step("PUT", path+"/fixes/a1", `{"name":"Clear it"}`, here, 400, "what it should run")
	step("PUT", "/v1/controls/none/fixes/a1", `{"name":"Clear it","script":"x"}`, here, 404, "not found")
	step("PUT", path+"/fixes/a1", `{"name":"Clear it","script":"rm cache"}`, here, 200, `"fixes":[{"id":"a1","name":"Clear it","can":true}]`)
	step("PUT", path+"/fixes/b2", `{"name":"clear IT","script":"rm all"}`, here, 400, "already")
	step("PUT", path+"/fixes/b2", `{"name":"Clear all","script":"rm all"}`, here, 200, `{"id":"b2","name":"Clear all","can":true}]`)
	step("DELETE", path+"/fixes/c3", "", here, 400, "no such fix")

	// A phone sees no more than it needs, and does nothing without a proof.
	seen := step("GET", path, "", other, 200, `"logs":[{"id":"own","name":"Container"},{"id":"0","name":"shop.log"}]`)
	for _, secret := range []string{"/var/log", "choice", "docker restart", "rm cache", "canWrite"} {
		if strings.Contains(seen, secret) {
			t.Errorf("a phone is told %q: %s", secret, seen)
		}
	}
	sign := func(what string) string {
		var in struct{ Challenge string }
		if err := json.Unmarshal([]byte(step("POST", "/v1/fix/challenge", "", other, 200, "")), &in); err != nil {
			t.Fatal(err)
		}
		return fmt.Sprintf(`"challenge":%q,"proof":%q}`, in.Challenge, base64.StdEncoding.EncodeToString(fixProof(st.PairingSecret(), in.Challenge, what)))
	}
	const key = "service:shop"
	step("POST", "/v1/fix", `{"key":"`+key+`","do":"stop",`+sign(key), other, 403, "pair") // that proof is only for a fix
	step("POST", "/v1/fix", `{"key":"`+key+`","do":"stop",`+sign(key+"\x00stop"), other, 200, "Shop is stopped")
	step("POST", "/v1/fix", `{"key":"`+key+`","do":"auto-on",`+sign(key+"\x00auto-on"), other, 200, "when it stops")
	step("GET", path, "", other, 200, `"auto":true`)
	step("POST", "/v1/fix", `{"key":"`+key+`","do":"auto-fix:b2",`+sign(key+"\x00auto-fix:a1"), other, 403, "pair") // that proof is for another
	step("POST", "/v1/fix", `{"key":"`+key+`","do":"auto-fix:b2",`+sign(key+"\x00auto-fix:b2"), other, 200, "once")
	step("GET", path, "", other, 200, `"auto":false,"canAuto":true,"fixes":[{"id":"a1","name":"Clear it","can":true},{"id":"b2","name":"Clear all","can":true}],"autoFix":"b2"`)
	step("POST", "/v1/fix", `{"key":"pc:unit:x","do":"auto-on"}`, here, 404, "doesn't know")
	step("POST", "/v1/fix", `{"key":"`+key+`","do":"explode"}`, here, 404, "doesn't know")
	if !slices.Equal(r.did, []string{"stop shop-1"}) {
		t.Errorf("did %v", r.did)
	}

	step("POST", "/v1/log", `{"service":"shop","log":"own"}`, other, 403, "pair")
	step("POST", "/v1/log", `{"service":"shop","log":"0",`+sign(key+"\x00log:own"), other, 403, "pair")
	sealed := step("POST", "/v1/log", `{"service":"shop","log":"0",`+sign(key+"\x00log:0"), other, 200, "")
	if strings.Contains(sealed, "the log of") {
		t.Errorf("anyone can read it: %s", sealed)
	}
	if got := unseal(t, st.PairingSecret(), sealed); got != "the log of /var/log/shop.log" {
		t.Errorf("got %q", got)
	}
	step("DELETE", "/v1/services/shop", "", here, http.StatusOK, "")
	step("GET", path, "", here, 404, "")
}

func unseal(t *testing.T, secret []byte, body string) string {
	t.Helper()
	var s services.SealedKeys
	if err := json.Unmarshal([]byte(body), &s); err != nil {
		t.Fatal(err)
	}
	const purpose = "argus-agent log v1"
	key, err := hkdf.Key(sha256.New, secret, s.Salt, purpose, 32)
	if err != nil {
		t.Fatal(err)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatal(err)
	}
	plain, err := gcm.Open(nil, s.Nonce, s.Data, []byte(purpose))
	if err != nil {
		t.Fatal(err)
	}
	return string(plain)
}
