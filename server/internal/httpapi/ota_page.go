package httpapi

import (
 _ "embed"
 "net/http"
)
//go:embed dashboard/ota.html
var otaHTML []byte
//go:embed dashboard/ota.js
var otaJS []byte
func registerOTAPage(mux *http.ServeMux){
 mux.HandleFunc("GET /ota",staticAsset("text/html; charset=utf-8",otaHTML))
 mux.HandleFunc("GET /assets/ota.js",staticAsset("application/javascript; charset=utf-8",otaJS))
}
