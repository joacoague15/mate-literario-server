package server

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const (
	uiOrigin    = "http://localhost:5173"
	otherOrigin = "https://evil.example.com"
)

// corsHeaders are all the Access-Control response headers the middleware can set.
var corsHeaders = []string{
	"Access-Control-Allow-Origin",
	"Access-Control-Allow-Methods",
	"Access-Control-Allow-Headers",
	"Access-Control-Max-Age",
	"Access-Control-Expose-Headers",
	"Access-Control-Allow-Credentials",
}

func TestCORS(t *testing.T) {
	tests := []struct {
		name          string
		method        string
		origin        string
		requestMethod string // Access-Control-Request-Method
		wantStatus    int
		wantPassedOn  bool
		want          map[string]string // CORS headers expected; every other one must be absent
	}{
		{
			name: "no origin is passed on without CORS headers", method: http.MethodGet,
			wantStatus: http.StatusTeapot, wantPassedOn: true,
		},
		{
			name: "another origin is passed on without CORS headers", method: http.MethodGet, origin: otherOrigin,
			wantStatus: http.StatusTeapot, wantPassedOn: true,
		},
		{
			name: "another origin's preflight is passed on without CORS headers", method: http.MethodOptions,
			origin: otherOrigin, requestMethod: http.MethodPut,
			wantStatus: http.StatusTeapot, wantPassedOn: true,
		},
		{
			name: "the null origin is not allowed", method: http.MethodGet, origin: "null",
			wantStatus: http.StatusTeapot, wantPassedOn: true,
		},
		{
			name: "an origin differing only in case is not allowed", method: http.MethodGet, origin: "http://LOCALHOST:5173",
			wantStatus: http.StatusTeapot, wantPassedOn: true,
		},
		{
			name: "an origin that only starts with an allowed one is not allowed", method: http.MethodGet, origin: uiOrigin + ".evil.example.com",
			wantStatus: http.StatusTeapot, wantPassedOn: true,
		},
		{
			name: "an allowed origin's request is passed on with CORS headers", method: http.MethodGet, origin: uiOrigin,
			wantStatus: http.StatusTeapot, wantPassedOn: true,
			want: map[string]string{
				"Access-Control-Allow-Origin":   uiOrigin,
				"Access-Control-Expose-Headers": "X-Request-Id",
			},
		},
		{
			name: "the second allowed origin gets its own origin back", method: http.MethodPost, origin: "https://club.example.com",
			wantStatus: http.StatusTeapot, wantPassedOn: true,
			want: map[string]string{
				"Access-Control-Allow-Origin":   "https://club.example.com",
				"Access-Control-Expose-Headers": "X-Request-Id",
			},
		},
		{
			name: "an allowed origin's preflight is answered with 204", method: http.MethodOptions,
			origin: uiOrigin, requestMethod: http.MethodPut,
			wantStatus: http.StatusNoContent, wantPassedOn: false,
			want: map[string]string{
				"Access-Control-Allow-Origin":  uiOrigin,
				"Access-Control-Allow-Methods": "GET, POST, PUT, DELETE",
				"Access-Control-Allow-Headers": "Authorization, Content-Type",
				"Access-Control-Max-Age":       "600",
			},
		},
		{
			name: "OPTIONS without a requested method is not a preflight", method: http.MethodOptions, origin: uiOrigin,
			wantStatus: http.StatusTeapot, wantPassedOn: true,
			want: map[string]string{
				"Access-Control-Allow-Origin":   uiOrigin,
				"Access-Control-Expose-Headers": "X-Request-Id",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			passedOn := false
			next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				passedOn = true
				w.WriteHeader(http.StatusTeapot)
			})
			handler := cors([]string{uiOrigin, "https://club.example.com"}, next)

			req := httptest.NewRequest(tt.method, "/v1/anything", nil)
			if tt.origin != "" {
				req.Header.Set("Origin", tt.origin)
			}
			if tt.requestMethod != "" {
				req.Header.Set("Access-Control-Request-Method", tt.requestMethod)
			}
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			if rec.Code != tt.wantStatus {
				t.Errorf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
			if passedOn != tt.wantPassedOn {
				t.Errorf("passed on = %v, want %v", passedOn, tt.wantPassedOn)
			}
			if got := rec.Header().Values("Vary"); len(got) != 1 || got[0] != "Origin" {
				t.Errorf("Vary = %q, want exactly Origin", got)
			}
			for _, name := range corsHeaders {
				if got, want := rec.Header().Get(name), tt.want[name]; got != want {
					t.Errorf("%s = %q, want %q", name, got, want)
				}
			}
			if !tt.wantPassedOn && rec.Body.Len() != 0 {
				t.Errorf("body = %q, want it empty", rec.Body.String())
			}
		})
	}
}

func TestCORSKeepsAnExistingVary(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {})
	rec := httptest.NewRecorder()
	rec.Header().Set("Vary", "Accept-Encoding")
	cors([]string{uiOrigin}, next).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

	if got := strings.Join(rec.Header().Values("Vary"), ", "); got != "Accept-Encoding, Origin" {
		t.Errorf("Vary = %q, want Accept-Encoding, Origin", got)
	}
}

// newTestHandler returns the full middleware chain of a server with no
// domain routes. The database is never reached by these tests.
func newTestHandler(allowedOrigins []string) http.Handler {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	return New(8080, logger, nil, allowedOrigins, nil).httpServer.Handler
}

func TestServerCORS(t *testing.T) {
	handler := newTestHandler([]string{uiOrigin})

	t.Run("preflight gets 204 with a request id", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodOptions, "/v1/books/1/files/epub", nil)
		req.Header.Set("Origin", uiOrigin)
		req.Header.Set("Access-Control-Request-Method", http.MethodPut)
		req.Header.Set("Access-Control-Request-Headers", "authorization, content-type")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusNoContent {
			t.Errorf("status = %d, want 204", rec.Code)
		}
		if got := rec.Header().Get("Access-Control-Allow-Origin"); got != uiOrigin {
			t.Errorf("Access-Control-Allow-Origin = %q, want %q", got, uiOrigin)
		}
		if got := rec.Header().Get("Access-Control-Allow-Methods"); got != "GET, POST, PUT, DELETE" {
			t.Errorf("Access-Control-Allow-Methods = %q", got)
		}
		if got := rec.Header().Get("Access-Control-Allow-Headers"); got != "Authorization, Content-Type" {
			t.Errorf("Access-Control-Allow-Headers = %q", got)
		}
		if rec.Header().Get("X-Request-Id") == "" {
			t.Error("preflight has no X-Request-Id")
		}
	})

	t.Run("health check from the allowed origin", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
		req.Header.Set("Origin", uiOrigin)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Errorf("status = %d, want 200", rec.Code)
		}
		if got := rec.Header().Get("Access-Control-Allow-Origin"); got != uiOrigin {
			t.Errorf("Access-Control-Allow-Origin = %q, want %q", got, uiOrigin)
		}
		if got := rec.Header().Get("Access-Control-Expose-Headers"); got != "X-Request-Id" {
			t.Errorf("Access-Control-Expose-Headers = %q, want X-Request-Id", got)
		}
	})

	t.Run("unknown path from the allowed origin keeps the 404 error", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/nope", nil)
		req.Header.Set("Origin", uiOrigin)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusNotFound {
			t.Errorf("status = %d, want 404", rec.Code)
		}
		if !strings.Contains(rec.Body.String(), `"not_found"`) {
			t.Errorf("body = %q, want the not_found error", rec.Body.String())
		}
		if got := rec.Header().Get("Access-Control-Allow-Origin"); got != uiOrigin {
			t.Errorf("Access-Control-Allow-Origin = %q, want %q", got, uiOrigin)
		}
	})

	t.Run("preflight from another origin gets the usual 404", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodOptions, "/healthz", nil)
		req.Header.Set("Origin", otherOrigin)
		req.Header.Set("Access-Control-Request-Method", http.MethodGet)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusNotFound {
			t.Errorf("status = %d, want 404", rec.Code)
		}
		for _, name := range corsHeaders {
			if got := rec.Header().Get(name); got != "" {
				t.Errorf("%s = %q, want it absent", name, got)
			}
		}
	})
}

func TestServerWithoutCORS(t *testing.T) {
	handler := newTestHandler(nil)

	for _, method := range []string{http.MethodGet, http.MethodOptions} {
		req := httptest.NewRequest(method, "/healthz", nil)
		req.Header.Set("Origin", uiOrigin)
		req.Header.Set("Access-Control-Request-Method", http.MethodGet)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		want := http.StatusOK
		if method == http.MethodOptions {
			want = http.StatusNotFound
		}
		if rec.Code != want {
			t.Errorf("%s status = %d, want %d", method, rec.Code, want)
		}
		if got := rec.Header().Values("Vary"); len(got) != 0 {
			t.Errorf("%s Vary = %q, want it absent", method, got)
		}
		for _, name := range corsHeaders {
			if got := rec.Header().Get(name); got != "" {
				t.Errorf("%s %s = %q, want it absent", method, name, got)
			}
		}
	}
}
