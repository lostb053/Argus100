package api

import (
	"context"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log/slog"
	"maps"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/lostb053/Argus100/agent/internal/fix"
)

// registerFixes adds the route to get something going again:
//
//	POST /v1/fix            what, by the key of its problem; answers when it is well.
//	                        With do, it is started, stopped or restarted, problem or
//	                        not, a service's own fix is run, or it is set what is
//	                        done about a service by itself
//	POST /v1/fix/challenge  what a phone has to sign for that
//
// and, only for requests from the agent's own computer:
//
//	GET  /v1/fixes          whether that is allowed, and what it would do
//	PUT  /v1/fixes          allow it or not
//	POST /v1/fixes/find     find out anew how everything runs
//	PUT  /v1/fixes/custom/{id}  add or change a fix that is a script; DELETE removes
//	                        it. Phones can run one, but not see or change it
//	POST /v1/fixes/allow    have Windows ask for an administrator, so that the agent
//	                        may do what it can't yet: everything, or only what key is
func (s Services) registerFixes(handle, local, here func(string, http.HandlerFunc)) {
	if s.Fixes == nil {
		return
	}
	// Finding out takes a while, since other machines are asked as well.
	list := func(w http.ResponseWriter, r *http.Request, first func(context.Context) error) {
		slow(w)
		ctx, cancel := context.WithTimeout(r.Context(), slowTimeout-10*time.Second)
		defer cancel()
		if err := first(ctx); err != nil {
			slog.Error("fixes", "err", err)
			fail(w, http.StatusInternalServerError, "that could not be saved; see the agent's log")
			return
		}
		writeJSON(w, http.StatusOK, s.Fixes.List())
	}
	local("GET /v1/fixes", func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, http.StatusOK, s.Fixes.List()) })
	local("PUT /v1/fixes", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ On bool }
		if readJSON(w, r, &in) {
			list(w, r, func(ctx context.Context) error { return s.Fixes.Switch(ctx, in.On) })
		}
	})
	local("POST /v1/fixes/find", func(w http.ResponseWriter, r *http.Request) {
		list(w, r, func(ctx context.Context) error { s.Fixes.Find(ctx); return nil })
	})

	here("POST /v1/fixes/allow", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Key string }
		if readJSON(w, r, &in) {
			answer(w, r, func(ctx context.Context) (map[string]string, error) {
				text, err := s.Fixes.Allow(ctx, in.Key)
				return map[string]string{"text": text}, err
			})
		}
	})

	custom := func(w http.ResponseWriter, err error) {
		switch {
		case errors.Is(err, fix.ErrNoCustom):
			fail(w, http.StatusNotFound, err.Error())
		case err != nil:
			fail(w, http.StatusBadRequest, err.Error())
		default:
			writeJSON(w, http.StatusOK, s.Fixes.List())
		}
	}
	local("PUT /v1/fixes/custom/{id}", func(w http.ResponseWriter, r *http.Request) {
		var c fix.Custom
		if readJSON(w, r, &c) {
			c.ID = r.PathValue("id")
			custom(w, s.Fixes.PutCustom(c))
		}
	})
	local("DELETE /v1/fixes/custom/{id}", func(w http.ResponseWriter, r *http.Request) {
		custom(w, s.Fixes.DeleteCustom(r.PathValue("id")))
	})

	asked := newChallenges(time.Now)
	s.registerControls(handle, local, asked)
	handle("POST /v1/fix/challenge", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"challenge": asked.next()})
	})
	handle("POST /v1/fix", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Key       string
			Do        string
			Challenge string
			Proof     []byte
		}
		if !readJSON(w, r, &in) {
			return
		}
		from := ""
		if v := who(r); !v.manages() {
			from = fix.FromPhone
			if !proven(in.Proof, s.Access.Secret(v.Login), in.Challenge, asking(in.Key, in.Do)) || !asked.use(in.Challenge) {
				fail(w, http.StatusForbidden, "only a phone that was paired with the agent's code may do that; pair it again")
				return
			}
		}
		slow(w)
		ctx, cancel := context.WithTimeout(r.Context(), slowTimeout-10*time.Second)
		defer cancel()
		text, err := s.do(ctx, in.Key, in.Do, from)
		switch {
		case errors.Is(err, fix.ErrOff):
			fail(w, http.StatusForbidden, err.Error())
		case errors.Is(err, fix.ErrUnknown):
			fail(w, http.StatusNotFound, err.Error())
		case err != nil:
			fail(w, http.StatusConflict, err.Error())
		default:
			writeJSON(w, http.StatusOK, map[string]string{"text": text})
		}
	})
}

// fixInfo ties the derived key to this one purpose.
const fixInfo = "argus-agent fix v1"

// fixProof shows that whoever asks to fix key has the pairing secret, which is
// only ever in the pairing code. The connection is not encrypted, so the token
// may have been overheard, and so may an earlier proof.
func fixProof(secret []byte, challenge, key string) []byte {
	k, err := hkdf.Key(sha256.New, secret, nil, fixInfo, sha256.Size)
	if err != nil {
		panic(err) // only for a length that is too large
	}
	h := hmac.New(sha256.New, k)
	_, _ = h.Write([]byte(challenge + "\x00" + key)) // never fails
	return h.Sum(nil)
}

func proven(proof, secret []byte, challenge, key string) bool {
	return len(secret) > 0 && hmac.Equal(proof, fixProof(secret, challenge, key))
}

const challengeFor = time.Minute

// challenges are the words that phones have to sign. Each can be used once.
//
// They carry their own time and are signed by the agent, so nothing is kept for
// those that were only asked for: someone who has the token could ask for any
// number of them, and must not push out the one that a phone is about to use.
type challenges struct {
	now func() time.Time
	key []byte

	mu   sync.Mutex
	used map[string]time.Time // until when each could be tried again
}

func newChallenges(now func() time.Time) *challenges {
	return &challenges{now: now, key: []byte(rand.Text()), used: map[string]time.Time{}}
}

func (c *challenges) sign(text string) string {
	h := hmac.New(sha256.New, c.key)
	_, _ = h.Write([]byte(text)) // never fails
	return hex.EncodeToString(h.Sum(nil))
}

func (c *challenges) next() string {
	text := strconv.FormatInt(c.now().Add(challengeFor).UnixMilli(), 10) + "." + rand.Text()
	return text + "." + c.sign(text)
}

// use reports whether k is one of these, still good and not used before. Call it
// only for a request that was proven, so that nobody else can fill the list.
func (c *challenges) use(k string) bool {
	i := strings.LastIndexByte(k, '.')
	if i < 0 || !hmac.Equal([]byte(k[i+1:]), []byte(c.sign(k[:i]))) {
		return false
	}
	at, _, _ := strings.Cut(k, ".")
	ms, err := strconv.ParseInt(at, 10, 64)
	now, until := c.now(), time.UnixMilli(ms)
	if err != nil || now.After(until) {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	maps.DeleteFunc(c.used, func(_ string, end time.Time) bool { return now.After(end) })
	if _, again := c.used[k]; again {
		return false
	}
	c.used[k] = until
	return true
}
