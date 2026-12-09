package rating

import (
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/joacoague15/mate-literario-server/internal/account"
)

// withCaller stands in for account.RequireAuth: it injects a fixed caller.
func withCaller(caller account.Identity) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(w, r.WithContext(account.WithIdentity(r.Context(), caller)))
		})
	}
}

// passThrough is a broken auth middleware that sets no identity.
func passThrough(next http.Handler) http.Handler { return next }

func newTestMux(t *testing.T, store *fakeStore, auth func(http.Handler) http.Handler) *http.ServeMux {
	t.Helper()
	h := NewHandler(NewService(store), slog.New(slog.NewTextHandler(io.Discard, nil)), auth)
	mux := http.NewServeMux()
	h.Register(mux)
	return mux
}

func serve(mux *http.ServeMux, method, path, body string) *httptest.ResponseRecorder {
	var r *http.Request
	if body == "" {
		r = httptest.NewRequest(method, path, nil)
	} else {
		r = httptest.NewRequest(method, path, strings.NewReader(body))
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	return w
}

func wantBody(t *testing.T, w *httptest.ResponseRecorder, status int, body string) {
	t.Helper()
	if w.Code != status {
		t.Fatalf("status = %d, want %d; body = %s", w.Code, status, w.Body.String())
	}
	if got := strings.TrimSpace(w.Body.String()); got != body {
		t.Errorf("body =\n%s\nwant\n%s", got, body)
	}
}

func wantError(t *testing.T, w *httptest.ResponseRecorder, status int, code, message string) {
	t.Helper()
	if w.Code != status {
		t.Fatalf("status = %d, want %d; body = %s", w.Code, status, w.Body.String())
	}
	if want := `"code":"` + code + `","message":"` + message + `"`; !strings.Contains(w.Body.String(), want) {
		t.Errorf("body = %s, want it to contain %s", w.Body.String(), want)
	}
}

const (
	ana7  = `{"user_id":"7","display_name":"Ana","score":7,"comment":null}`
	ana10 = `{"user_id":"7","display_name":"Ana","score":10,"comment":null}`
	beto8 = `{"user_id":"8","display_name":"Beto","score":8,"comment":null}`
)

func TestRatingRoutes(t *testing.T) {
	store := newFakeStore()
	anaMux := newTestMux(t, store, withCaller(ana))
	betoMux := newTestMux(t, store, withCaller(beto))

	w := serve(anaMux, "GET", "/v1/books/3/rating", "")
	wantBody(t, w, http.StatusOK, `{"book_id":"3","average":null,"count":0,"your_score":null,"reviews":[]}`)
	if ct := w.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}

	w = serve(anaMux, "PUT", "/v1/books/3/rating", `{"score":7}`)
	wantBody(t, w, http.StatusOK, `{"book_id":"3","average":7,"count":1,"your_score":7,"reviews":[`+ana7+`]}`)

	w = serve(betoMux, "GET", "/v1/books/3/rating", "")
	wantBody(t, w, http.StatusOK, `{"book_id":"3","average":7,"count":1,"your_score":null,"reviews":[`+ana7+`]}`)

	w = serve(betoMux, "PUT", "/v1/books/3/rating", `{"score":8}`)
	wantBody(t, w, http.StatusOK, `{"book_id":"3","average":7.5,"count":2,"your_score":8,"reviews":[`+ana7+`,`+beto8+`]}`)

	// A change, then the same request again as a retry.
	for i := 0; i < 2; i++ {
		w = serve(anaMux, "PUT", "/v1/books/3/rating", `{"score":10}`)
		wantBody(t, w, http.StatusOK, `{"book_id":"3","average":9,"count":2,"your_score":10,"reviews":[`+ana10+`,`+beto8+`]}`)
	}

	w = serve(anaMux, "GET", "/v1/books/3/rating", "")
	wantBody(t, w, http.StatusOK, `{"book_id":"3","average":9,"count":2,"your_score":10,"reviews":[`+ana10+`,`+beto8+`]}`)
}

func TestRatingRouteWithComments(t *testing.T) {
	store := newFakeStore()
	store.scores[[2]int64{knownBook, beto.UserID}] = 8
	created := time.Date(2026, 12, 7, 21, 0, 0, 0, time.FixedZone("ART", -3*60*60))
	edited := created.Add(time.Hour)
	store.comments[[2]int64{knownBook, beto.UserID}] = Comment{ID: 41, Body: "Slow start.", CreatedAt: created}
	store.comments[[2]int64{knownBook, caro.UserID}] = Comment{ID: 44, Body: "Loved it.", CreatedAt: created, EditedAt: &edited}

	beto8WithComment := `{"user_id":"8","display_name":"Beto","score":8,"comment":{"id":"41","body":"Slow start.","created_at":"2026-12-08T00:00:00Z","edited_at":null}}`
	caroCommentOnly := `{"user_id":"9","display_name":"Caro","score":null,"comment":{"id":"44","body":"Loved it.","created_at":"2026-12-08T00:00:00Z","edited_at":"2026-12-08T01:00:00Z"}}`

	// Caro commented but has not rated: listed, not counted.
	w := serve(newTestMux(t, store, withCaller(caro)), "GET", "/v1/books/3/rating", "")
	wantBody(t, w, http.StatusOK, `{"book_id":"3","average":8,"count":1,"your_score":null,"reviews":[`+beto8WithComment+`,`+caroCommentOnly+`]}`)

	// PUT answers with the same shape, Caro's comment kept next to her score.
	w = serve(newTestMux(t, store, withCaller(caro)), "PUT", "/v1/books/3/rating", `{"score":6}`)
	caroBoth := `{"user_id":"9","display_name":"Caro","score":6,"comment":{"id":"44","body":"Loved it.","created_at":"2026-12-08T00:00:00Z","edited_at":"2026-12-08T01:00:00Z"}}`
	wantBody(t, w, http.StatusOK, `{"book_id":"3","average":7,"count":2,"your_score":6,"reviews":[`+beto8WithComment+`,`+caroBoth+`]}`)
}

func TestRateRouteErrors(t *testing.T) {
	invalidJSON := "request body must be a single JSON object with only the documented fields"
	badScore := "score must be an integer from 1 to 10"
	tests := []struct {
		name        string
		path        string
		body        string
		wantStatus  int
		wantCode    string
		wantMessage string
	}{
		{name: "unknown field", path: "/v1/books/3/rating", body: `{"score":5,"user_id":"8"}`, wantStatus: 400, wantCode: "invalid_json", wantMessage: invalidJSON},
		{name: "string score", path: "/v1/books/3/rating", body: `{"score":"5"}`, wantStatus: 400, wantCode: "invalid_json", wantMessage: invalidJSON},
		{name: "fractional score", path: "/v1/books/3/rating", body: `{"score":7.5}`, wantStatus: 400, wantCode: "invalid_json", wantMessage: invalidJSON},
		{name: "score too large for an int", path: "/v1/books/3/rating", body: `{"score":99999999999999999999}`, wantStatus: 400, wantCode: "invalid_json", wantMessage: invalidJSON},
		{name: "malformed JSON", path: "/v1/books/3/rating", body: `{`, wantStatus: 400, wantCode: "invalid_json", wantMessage: invalidJSON},
		{name: "missing score", path: "/v1/books/3/rating", body: `{}`, wantStatus: 422, wantCode: "validation_failed", wantMessage: badScore},
		{name: "null score", path: "/v1/books/3/rating", body: `{"score":null}`, wantStatus: 422, wantCode: "validation_failed", wantMessage: badScore},
		{name: "score zero", path: "/v1/books/3/rating", body: `{"score":0}`, wantStatus: 422, wantCode: "validation_failed", wantMessage: badScore},
		{name: "score eleven", path: "/v1/books/3/rating", body: `{"score":11}`, wantStatus: 422, wantCode: "validation_failed", wantMessage: badScore},
		{name: "unknown book", path: "/v1/books/99/rating", body: `{"score":5}`, wantStatus: 404, wantCode: "not_found", wantMessage: "book not found"},
		{name: "invalid score on an unknown book", path: "/v1/books/99/rating", body: `{"score":0}`, wantStatus: 422, wantCode: "validation_failed", wantMessage: badScore},
		{name: "non-numeric book id", path: "/v1/books/abc/rating", body: `{"score":5}`, wantStatus: 404, wantCode: "not_found", wantMessage: "book not found"},
		{name: "zero book id", path: "/v1/books/0/rating", body: `{"score":5}`, wantStatus: 404, wantCode: "not_found", wantMessage: "book not found"},
		{name: "book not read", path: "/v1/books/4/rating", body: `{"score":5}`, wantStatus: 409, wantCode: "book_not_read", wantMessage: "this book can be reviewed only once the club is reading it or has read it"},
		{name: "invalid score on a book not read", path: "/v1/books/4/rating", body: `{"score":0}`, wantStatus: 422, wantCode: "validation_failed", wantMessage: badScore},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := newFakeStore()
			w := serve(newTestMux(t, store, withCaller(ana)), "PUT", tt.path, tt.body)
			wantError(t, w, tt.wantStatus, tt.wantCode, tt.wantMessage)
			if store.writes != 0 {
				t.Errorf("store writes = %d, want 0", store.writes)
			}
		})
	}
}

func TestGetRouteOnBookNotRead(t *testing.T) {
	w := serve(newTestMux(t, newFakeStore(), withCaller(ana)), "GET", "/v1/books/4/rating", "")
	wantBody(t, w, http.StatusOK, `{"book_id":"4","average":null,"count":0,"your_score":null,"reviews":[]}`)
}

func TestGetRouteErrors(t *testing.T) {
	mux := newTestMux(t, newFakeStore(), withCaller(ana))
	for _, path := range []string{"/v1/books/99/rating", "/v1/books/abc/rating", "/v1/books/-1/rating"} {
		wantError(t, serve(mux, "GET", path, ""), http.StatusNotFound, "not_found", "book not found")
	}
}

func TestUnexpectedErrorsAre500(t *testing.T) {
	store := newFakeStore()
	store.err = errors.New("connection refused: secret-host")
	mux := newTestMux(t, store, withCaller(ana))
	requests := []struct{ method, path, body string }{
		{"PUT", "/v1/books/3/rating", `{"score":5}`},
		{"GET", "/v1/books/3/rating", ""},
	}
	for _, rq := range requests {
		w := serve(mux, rq.method, rq.path, rq.body)
		wantError(t, w, http.StatusInternalServerError, "internal", "internal server error")
		if strings.Contains(w.Body.String(), "secret-host") {
			t.Errorf("%s %s leaked the internal error: %s", rq.method, rq.path, w.Body.String())
		}
	}
}

func TestRoutesWithoutIdentityAre500(t *testing.T) {
	mux := newTestMux(t, newFakeStore(), passThrough)
	requests := []struct{ method, path, body string }{
		{"PUT", "/v1/books/3/rating", `{"score":5}`},
		{"GET", "/v1/books/3/rating", ""},
	}
	for _, rq := range requests {
		wantError(t, serve(mux, rq.method, rq.path, rq.body), http.StatusInternalServerError, "internal", "internal server error")
	}
}
