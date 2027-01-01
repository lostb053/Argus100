// Package web serves the agent's built-in status page. The page itself holds no
// data: it asks for the token and reads /v1/status like any other client.
package web

import (
	"embed"
	"net/http"

	"github.com/lostb053/Argus100/agent/internal/licences"
)

//go:embed static/index.html static/style.css static/app.js static/services.js static/access.js static/watch.js static/loglook.js static/machines.js static/past.js static/icon.svg
var static embed.FS

// Register adds the page's routes to mux.
// plainly tells what to do with a visitor whose connection isn't encrypted: see
// access.Keeper.
func Register(mux *http.ServeMux, plainly func(http.Handler) http.Handler) {
	mux.Handle("GET /{$}", plainly(file("static/index.html", "text/html; charset=utf-8")))
	mux.Handle("GET /style.css", file("static/style.css", "text/css; charset=utf-8"))
	mux.Handle("GET /app.js", file("static/app.js", "text/javascript; charset=utf-8"))
	mux.Handle("GET /services.js", file("static/services.js", "text/javascript; charset=utf-8"))
	mux.Handle("GET /access.js", file("static/access.js", "text/javascript; charset=utf-8"))
	mux.Handle("GET /watch.js", file("static/watch.js", "text/javascript; charset=utf-8"))
	mux.Handle("GET /loglook.js", file("static/loglook.js", "text/javascript; charset=utf-8"))
	mux.Handle("GET /machines.js", file("static/machines.js", "text/javascript; charset=utf-8"))
	mux.Handle("GET /past.js", file("static/past.js", "text/javascript; charset=utf-8"))
	mux.Handle("GET /licences.txt", serve([]byte(licences.Text), "text/plain; charset=utf-8"))
	mux.Handle("GET /icon.svg", file("static/icon.svg", "image/svg+xml"))
}

func file(name, contentType string) http.Handler {
	body, err := static.ReadFile(name)
	if err != nil {
		panic(err) // embedded at build time; missing means a broken build
	}
	return serve(body, contentType)
}

func serve(body []byte, contentType string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		h := w.Header()
		h.Set("Content-Type", contentType)
		h.Set("Cache-Control", "no-cache")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy",
			"default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; img-src 'self' data:; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
		_, _ = w.Write(body)
	})
}
