package httpapi

import (
	_ "embed"
	"net/http"
)

//go:embed dashboard/index.html
var dashboardHTML []byte

//go:embed dashboard/style.css
var dashboardCSS []byte

//go:embed dashboard/app.js
var dashboardJS []byte

func registerDashboard(mux *http.ServeMux) {
	mux.HandleFunc("GET /{$}", staticAsset("text/html; charset=utf-8", dashboardHTML))
	mux.HandleFunc("GET /assets/dashboard.css", staticAsset("text/css; charset=utf-8", dashboardCSS))
	mux.HandleFunc("GET /assets/dashboard.js", staticAsset("application/javascript; charset=utf-8", dashboardJS))
}

func staticAsset(contentType string, data []byte) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", contentType)
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'")
		_, _ = w.Write(data)
	}
}
