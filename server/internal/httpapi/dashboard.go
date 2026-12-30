package httpapi

import (
	"bytes"
	_ "embed"
	"io"
	"net/http"
	"os"
	"path/filepath"
)

//go:embed dashboard/index.html
var dashboardHTML []byte

//go:embed dashboard/style.css
var dashboardCSS []byte

//go:embed dashboard/app.js
var dashboardJS []byte

//go:embed dashboard/favicon.svg
var dashboardFavicon []byte

func registerDashboard(mux *http.ServeMux) {
	registerDashboardWithBrand(mux, "brand")
}

// Brand assets are optional local deployment files; never committed to public Git.
func registerDashboardWithBrand(mux *http.ServeMux, dir string) {
	registerDashboardWithBrandMode(mux, dir, "")
}

func registerDashboardWithBrandMode(mux *http.ServeMux, dir, mode string) {
	page := dashboardHTML
	mark := []byte(`<span class="brand-fallback">Луч</span>`)
	logo := readBrandAsset(filepath.Join(dir, "logo.webp"), "image/webp", 512*1024)
	logoType := "image/webp"
	if logo == nil {
		logo = readBrandAsset(filepath.Join(dir, "logo.png"), "image/png", 512*1024)
		logoType = "image/png"
	}
	if logo != nil {
		mux.HandleFunc("GET /assets/brand-logo", staticAsset(logoType, logo))
		mark = []byte(`<img class="brand-logo" src="/assets/brand-logo" alt="Луч">`)
	}
	page = bytes.Replace(page, []byte("<!-- brand-logo -->"), mark, 1)
	if background := readBrandAsset(filepath.Join(dir, "background.jpg"), "image/jpeg", 2*1024*1024); background != nil {
		mux.HandleFunc("GET /assets/background.jpg", staticAsset("image/jpeg", background))
		page = bytes.Replace(page, []byte("<body>"), []byte(`<body class="has-background">`), 1)
	}
	if mode == "admin" || mode == "readonly" {
		page = bytes.Replace(page, []byte("<body"), []byte(`<body data-auth="`+mode+`"`), 1)
	}
	if mode == "readonly" {
		start := bytes.Index(page, []byte(`<dialog id="auth-dialog"`))
		if start >= 0 {
			end := bytes.Index(page[start:], []byte("</dialog>"))
			if end >= 0 {
				page = bytes.Replace(page, page[start:start+end+len("</dialog>")], nil, 1)
			}
		}
		page = bytes.Replace(page, []byte(`id="limits-open"`), []byte(`id="limits-open" hidden`), 1)
	}
	mux.HandleFunc("GET /{$}", dashboardPage(page, mode))
	for _, id := range []string{"clock-1", "clock-2", "clock-3", "clock-4"} {
		detailPage := bytes.Replace(page, []byte("<body"), []byte(`<body data-device="`+id+`"`), 1)
		mux.HandleFunc("GET /devices/"+id, dashboardPage(detailPage, mode))
	}
	mux.HandleFunc("GET /assets/dashboard.css", staticAsset("text/css; charset=utf-8", dashboardCSS))
	mux.HandleFunc("GET /assets/dashboard.js", staticAsset("application/javascript; charset=utf-8", dashboardJS))
	mux.HandleFunc("GET /assets/favicon.svg", staticAsset("image/svg+xml", dashboardFavicon))
}

// On a fresh HTTPS sign-in navigation, the actual password form is visible
// from the initial HTML. Password managers can recognize and fill it as a
// normal login page; JS upgrades it to the existing modal immediately.
func dashboardPage(page []byte, mode string) http.HandlerFunc {
	normal := staticAsset("text/html; charset=utf-8", page)
	if mode != "admin" {
		return normal
	}
	loginPage := bytes.Replace(page, []byte(`<dialog id="auth-dialog"`), []byte(`<dialog open id="auth-dialog"`), 1)
	login := staticAsset("text/html; charset=utf-8", loginPage)
	return func(w http.ResponseWriter, req *http.Request) {
		intent := req.URL.Query().Get("login")
		if intent == "admin" || intent == "limits" {
			login(w, req)
			return
		}
		normal(w, req)
	}
}

func readBrandAsset(path, mediaType string, limit int64) []byte {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > limit {
		return nil
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || int64(len(data)) > limit || http.DetectContentType(data) != mediaType {
		return nil
	}
	return data
}

func staticAsset(contentType string, data []byte) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", contentType)
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self'; connect-src 'self'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'")
		_, _ = w.Write(data)
	}
}
