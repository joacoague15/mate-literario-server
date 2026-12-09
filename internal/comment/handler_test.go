package comment

import (
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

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

const (
	comment1JSON = `{"id":"1","book_id":"3","user_id":"7","author_display_name":"Ana","body":"Loved the ending.","created_at":"2026-11-30T18:00:00Z","edited_at":null}`
	comment2JSON = `{"id":"2","book_id":"3","user_id":"8","author_display_name":"Beto","body":"Too long.","created_at":"2026-11-30T18:00:00Z","edited_at":null}`
)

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

func TestCreateRoute(t *testing.T) {
	mux := newTestMux(t, &fakeStore{deleted: map[int64]bool{}}, withCaller(ana))

	w := serve(mux, "POST", "/v1/books/3/comments", `{"body":" Loved the ending. "}`)
	wantBody(t, w, http.StatusCreated, comment1JSON)
	if ct := w.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}
}

func TestCreateRouteErrors(t *testing.T) {
	tests := []struct {
		name        string
		path        string
		body        string
		wantStatus  int
		wantCode    string
		wantMessage string
	}{
		{name: "unknown field", path: "/v1/books/3/comments", body: `{"body":"x","user_id":"8"}`, wantStatus: 400, wantCode: "invalid_json", wantMessage: "request body must be a single JSON object with only the documented fields"},
		{name: "not JSON", path: "/v1/books/3/comments", body: `body=x`, wantStatus: 400, wantCode: "invalid_json", wantMessage: "request body must be a single JSON object with only the documented fields"},
		{name: "missing body field", path: "/v1/books/3/comments", body: `{}`, wantStatus: 422, wantCode: "validation_failed", wantMessage: "body must be 1 to 5000 characters"},
		{name: "null body field", path: "/v1/books/3/comments", body: `{"body":null}`, wantStatus: 422, wantCode: "validation_failed", wantMessage: "body must be 1 to 5000 characters"},
		{name: "unknown book", path: "/v1/books/99/comments", body: `{"body":"x"}`, wantStatus: 404, wantCode: "not_found", wantMessage: "book not found"},
		{name: "invalid body on an unknown book", path: "/v1/books/99/comments", body: `{"body":""}`, wantStatus: 422, wantCode: "validation_failed", wantMessage: "body must be 1 to 5000 characters"},
		{name: "non-numeric book id", path: "/v1/books/abc/comments", body: `{"body":"x"}`, wantStatus: 404, wantCode: "not_found", wantMessage: "book not found"},
		{name: "zero book id", path: "/v1/books/0/comments", body: `{"body":"x"}`, wantStatus: 404, wantCode: "not_found", wantMessage: "book not found"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := &fakeStore{deleted: map[int64]bool{}}
			w := serve(newTestMux(t, store, withCaller(ana)), "POST", tt.path, tt.body)
			wantError(t, w, tt.wantStatus, tt.wantCode, tt.wantMessage)
			if store.writes != 0 {
				t.Errorf("store writes = %d, want 0", store.writes)
			}
		})
	}
}

func TestCreateRouteAlreadyCommented(t *testing.T) {
	tests := []struct {
		name        string
		path        string
		body        string
		wantStatus  int
		wantCode    string
		wantMessage string
	}{
		{name: "second comment", path: "/v1/books/3/comments", body: `{"body":"Second thoughts."}`, wantStatus: 409, wantCode: "already_commented", wantMessage: "you have already commented on this book"},
		{name: "invalid body wins", path: "/v1/books/3/comments", body: `{"body":""}`, wantStatus: 422, wantCode: "validation_failed", wantMessage: "body must be 1 to 5000 characters"},
		{name: "unknown book wins", path: "/v1/books/99/comments", body: `{"body":"x"}`, wantStatus: 404, wantCode: "not_found", wantMessage: "book not found"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := seededStore(t) // Ana has live comment 1 on book 3
			w := serve(newTestMux(t, store, withCaller(ana)), "POST", tt.path, tt.body)
			wantError(t, w, tt.wantStatus, tt.wantCode, tt.wantMessage)
			if store.writes != 0 {
				t.Errorf("store writes = %d, want 0", store.writes)
			}
		})
	}
}

func TestCreateRouteBookNotRead(t *testing.T) {
	notRead := "this book can be reviewed only once the club is reading it or has read it"
	tests := []struct {
		name        string
		caller      account.Identity
		body        string
		wantStatus  int
		wantCode    string
		wantMessage string
	}{
		{name: "first comment", caller: beto, body: `{"body":"Looks good."}`, wantStatus: 409, wantCode: "book_not_read", wantMessage: notRead},
		{name: "wins over already commented", caller: ana, body: `{"body":"Again."}`, wantStatus: 409, wantCode: "book_not_read", wantMessage: notRead},
		{name: "invalid body wins", caller: beto, body: `{"body":""}`, wantStatus: 422, wantCode: "validation_failed", wantMessage: "body must be 1 to 5000 characters"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := proposedStore() // Ana has live comment 1 on book 4
			w := serve(newTestMux(t, store, withCaller(tt.caller)), "POST", "/v1/books/4/comments", tt.body)
			wantError(t, w, tt.wantStatus, tt.wantCode, tt.wantMessage)
			if store.writes != 0 {
				t.Errorf("store writes = %d, want 0", store.writes)
			}
		})
	}
}

func TestListRoute(t *testing.T) {
	mux := newTestMux(t, seededStore(t), withCaller(beto))

	w := serve(mux, "GET", "/v1/books/3/comments", "")
	wantBody(t, w, http.StatusOK, `{"comments":[`+comment1JSON+`,`+comment2JSON+`],"next_cursor":null}`)

	w = serve(mux, "GET", "/v1/books/3/comments?limit=1", "")
	wantBody(t, w, http.StatusOK, `{"comments":[`+comment1JSON+`],"next_cursor":"1"}`)

	w = serve(mux, "GET", "/v1/books/3/comments?limit=1&cursor=1", "")
	wantBody(t, w, http.StatusOK, `{"comments":[`+comment2JSON+`],"next_cursor":null}`)
}

func TestListRouteEmpty(t *testing.T) {
	w := serve(newTestMux(t, &fakeStore{deleted: map[int64]bool{}}, withCaller(ana)), "GET", "/v1/books/3/comments", "")
	wantBody(t, w, http.StatusOK, `{"comments":[],"next_cursor":null}`)
}

func TestListRouteErrors(t *testing.T) {
	mux := newTestMux(t, seededStore(t), withCaller(ana))
	tests := []struct {
		name        string
		path        string
		wantStatus  int
		wantCode    string
		wantMessage string
	}{
		{name: "unknown book", path: "/v1/books/99/comments", wantStatus: 404, wantCode: "not_found", wantMessage: "book not found"},
		{name: "non-numeric book id", path: "/v1/books/abc/comments", wantStatus: 404, wantCode: "not_found", wantMessage: "book not found"},
		{name: "bad limit", path: "/v1/books/3/comments?limit=101", wantStatus: 422, wantCode: "validation_failed", wantMessage: "limit must be an integer from 1 to 100"},
		{name: "bad cursor", path: "/v1/books/3/comments?cursor=abc", wantStatus: 422, wantCode: "validation_failed", wantMessage: "cursor is not a value returned as next_cursor"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			wantError(t, serve(mux, "GET", tt.path, ""), tt.wantStatus, tt.wantCode, tt.wantMessage)
		})
	}
}

func TestUpdateRoute(t *testing.T) {
	mux := newTestMux(t, seededStore(t), withCaller(ana))

	w := serve(mux, "PUT", "/v1/comments/1", `{"body":" Loved it. "}`)
	wantBody(t, w, http.StatusOK, `{"id":"1","book_id":"3","user_id":"7","author_display_name":"Ana","body":"Loved it.","created_at":"2026-11-30T18:00:00Z","edited_at":"2026-11-30T19:00:00Z"}`)
}

func TestUpdateRouteErrors(t *testing.T) {
	forbidden := "you can only change your own comments"
	tests := []struct {
		name        string
		caller      account.Identity
		path        string
		body        string
		wantStatus  int
		wantCode    string
		wantMessage string
	}{
		{name: "another member", caller: beto, path: "/v1/comments/1", body: `{"body":"x"}`, wantStatus: 403, wantCode: "forbidden", wantMessage: forbidden},
		{name: "admin who is not the author", caller: admin, path: "/v1/comments/1", body: `{"body":"x"}`, wantStatus: 403, wantCode: "forbidden", wantMessage: forbidden},
		{name: "unknown id", caller: ana, path: "/v1/comments/99", body: `{"body":"x"}`, wantStatus: 404, wantCode: "not_found", wantMessage: "comment not found"},
		{name: "deleted comment", caller: ana, path: "/v1/comments/3", body: `{"body":"x"}`, wantStatus: 404, wantCode: "not_found", wantMessage: "comment not found"},
		{name: "non-numeric id", caller: ana, path: "/v1/comments/abc", body: `{"body":"x"}`, wantStatus: 404, wantCode: "not_found", wantMessage: "comment not found"},
		{name: "negative id", caller: ana, path: "/v1/comments/-1", body: `{"body":"x"}`, wantStatus: 404, wantCode: "not_found", wantMessage: "comment not found"},
		{name: "invalid body", caller: ana, path: "/v1/comments/1", body: `{"body":"  "}`, wantStatus: 422, wantCode: "validation_failed", wantMessage: "body must be 1 to 5000 characters"},
		{name: "unknown field", caller: ana, path: "/v1/comments/1", body: `{"body":"x","extra":1}`, wantStatus: 400, wantCode: "invalid_json", wantMessage: "request body must be a single JSON object with only the documented fields"},
		{name: "malformed JSON on an unknown id", caller: ana, path: "/v1/comments/99", body: `{`, wantStatus: 400, wantCode: "invalid_json", wantMessage: "request body must be a single JSON object with only the documented fields"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := seededStore(t)
			w := serve(newTestMux(t, store, withCaller(tt.caller)), "PUT", tt.path, tt.body)
			wantError(t, w, tt.wantStatus, tt.wantCode, tt.wantMessage)
			if store.writes != 0 {
				t.Errorf("store writes = %d, want 0", store.writes)
			}
		})
	}
}

func TestDeleteRoute(t *testing.T) {
	store := seededStore(t)
	mux := newTestMux(t, store, withCaller(ana))

	// The second call is a retry: same answer, no second write.
	for i := 0; i < 2; i++ {
		w := serve(mux, "DELETE", "/v1/comments/1", "")
		if w.Code != http.StatusNoContent || w.Body.Len() != 0 {
			t.Fatalf("call %d: status = %d, body = %q; want 204 with no body", i+1, w.Code, w.Body.String())
		}
	}
	if !store.deleted[1] || store.writes != 1 {
		t.Errorf("deleted = %v, writes = %d; want comment 1 deleted with one write", store.deleted[1], store.writes)
	}
}

func TestDeleteRouteErrors(t *testing.T) {
	tests := []struct {
		name        string
		caller      account.Identity
		path        string
		wantStatus  int
		wantCode    string
		wantMessage string
	}{
		{name: "another member", caller: beto, path: "/v1/comments/1", wantStatus: 403, wantCode: "forbidden", wantMessage: "you can only change your own comments"},
		{name: "admin who is not the author", caller: admin, path: "/v1/comments/1", wantStatus: 403, wantCode: "forbidden", wantMessage: "you can only change your own comments"},
		{name: "unknown id", caller: ana, path: "/v1/comments/99", wantStatus: 404, wantCode: "not_found", wantMessage: "comment not found"},
		{name: "another member's deleted comment", caller: beto, path: "/v1/comments/3", wantStatus: 404, wantCode: "not_found", wantMessage: "comment not found"},
		{name: "non-numeric id", caller: ana, path: "/v1/comments/abc", wantStatus: 404, wantCode: "not_found", wantMessage: "comment not found"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := seededStore(t)
			w := serve(newTestMux(t, store, withCaller(tt.caller)), "DELETE", tt.path, "")
			wantError(t, w, tt.wantStatus, tt.wantCode, tt.wantMessage)
			if store.writes != 0 {
				t.Errorf("store writes = %d, want 0", store.writes)
			}
		})
	}
}

func TestUnexpectedErrorsAre500(t *testing.T) {
	mux := newTestMux(t, &fakeStore{err: errors.New("connection refused: secret-host")}, withCaller(ana))
	requests := []struct{ method, path, body string }{
		{"POST", "/v1/books/3/comments", `{"body":"x"}`},
		{"GET", "/v1/books/3/comments", ""},
		{"PUT", "/v1/comments/1", `{"body":"x"}`},
		{"DELETE", "/v1/comments/1", ""},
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
	mux := newTestMux(t, seededStore(t), passThrough)
	requests := []struct{ method, path, body string }{
		{"POST", "/v1/books/3/comments", `{"body":"x"}`},
		{"GET", "/v1/books/3/comments", ""},
		{"PUT", "/v1/comments/1", `{"body":"x"}`},
		{"DELETE", "/v1/comments/1", ""},
	}
	for _, rq := range requests {
		wantError(t, serve(mux, rq.method, rq.path, rq.body), http.StatusInternalServerError, "internal", "internal server error")
	}
}
