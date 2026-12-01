package server

import (
	"net/http"
	"slices"
)

// What an allowed origin's pages may do. The methods are every method the
// API uses; the request headers are the ones the API reads that a browser
// does not send on its own.
const (
	corsAllowMethods  = "GET, POST, PUT, DELETE"
	corsAllowHeaders  = "Authorization, Content-Type"
	corsExposeHeaders = "X-Request-Id"
	corsMaxAge        = "600" // seconds a browser may cache a preflight answer
)

// cors lets browser pages served from the allowed origins call the API. It
// adds the CORS headers for a request whose Origin is in the list and answers
// that origin's preflight requests itself. A request from any other origin is
// passed on untouched: CORS tells a browser what a page may read, it is not
// access control. With no origins the handler chain is left as it is.
func cors(allowed []string, next http.Handler) http.Handler {
	if len(allowed) == 0 {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		// The response depends on Origin, so caches must key on it.
		h.Add("Vary", "Origin")

		origin := r.Header.Get("Origin")
		if origin == "" || !slices.Contains(allowed, origin) {
			next.ServeHTTP(w, r)
			return
		}
		h.Set("Access-Control-Allow-Origin", origin)

		if r.Method == http.MethodOptions && r.Header.Get("Access-Control-Request-Method") != "" {
			h.Set("Access-Control-Allow-Methods", corsAllowMethods)
			h.Set("Access-Control-Allow-Headers", corsAllowHeaders)
			h.Set("Access-Control-Max-Age", corsMaxAge)
			w.WriteHeader(http.StatusNoContent)
			return
		}

		h.Set("Access-Control-Expose-Headers", corsExposeHeaders)
		next.ServeHTTP(w, r)
	})
}
