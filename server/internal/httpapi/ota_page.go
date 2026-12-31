package httpapi

import (
	_ "embed"
	"net/http"
)

//go:embed dashboard/ota.js
var otaJS []byte

func registerOTAPage(mux *http.ServeMux, dashboard http.Handler, protect func(http.HandlerFunc) http.HandlerFunc) {
	// A direct visit uses the exact branded dashboard shell, after the
	// same server-side session guard as the OTA metadata and module.
	mux.HandleFunc("GET /ota", protect(func(w http.ResponseWriter, req *http.Request) {
		page := req.Clone(req.Context())
		page.URL.Path, page.URL.RawPath, page.URL.RawQuery = "/", "", ""
		dashboard.ServeHTTP(w, page)
	}))
	mux.HandleFunc("GET /assets/ota.js", protect(staticAsset("application/javascript; charset=utf-8", otaJS)))
}
