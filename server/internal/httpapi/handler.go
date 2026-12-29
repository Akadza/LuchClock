package httpapi

import "net/http"

// NewHandler assembles the HTTP routes.
func NewHandler() http.Handler {
	return http.NewServeMux()
}
