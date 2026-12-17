package proposal

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/joacoague15/mate-literario-server/internal/account"
)

// withCaller stands in for account.RequireAuth: it injects a fixed caller.
func withCaller(userID int64) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := account.WithIdentity(r.Context(), account.Identity{SessionID: 1, UserID: userID})
			next.ServeHTTP(w, r.WithContext(ctx))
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
	bookNotFound     = `"code":"not_found","message":"book not found"`
	proposalNotFound = `"code":"not_found","message":"proposal not found"`
)

func TestCreateRoute(t *testing.T) {
	long := strings.Repeat("a", maxPitchRunes+1)

	tests := []struct {
		name       string
		path       string // defaults to /v1/books/12/proposals
		body       string
		wantStatus int
		wantBody   []string // substrings of the body
	}{
		{
			name: "with pitch", body: `{"pitch":" Read it in any order. "}`,
			wantStatus: http.StatusCreated,
			wantBody: []string{
				`"id":"1"`, `"book_id":"12"`, `"proposed_by":"7","proposed_by_display_name":"Member 7"`, `"status":"reading_proposal"`,
				`"pitch":"Read it in any order."`, `"created_at":"2026-11-26T18:00:00Z"`,
				`"vote_count":1`, `"voted":true`,
			},
		},
		{name: "empty object", body: `{}`, wantStatus: http.StatusCreated, wantBody: []string{`"pitch":null`}},
		{name: "null pitch", body: `{"pitch":null}`, wantStatus: http.StatusCreated, wantBody: []string{`"pitch":null`}},
		{name: "blank pitch", body: `{"pitch":"   "}`, wantStatus: http.StatusCreated, wantBody: []string{`"pitch":null`}},
		{name: "unknown field", body: `{"pitch":"x","proposed_by":"1"}`, wantStatus: http.StatusBadRequest, wantBody: []string{`"code":"invalid_json"`}},
		{name: "trailing data", body: `{"pitch":"x"} {}`, wantStatus: http.StatusBadRequest, wantBody: []string{`"code":"invalid_json"`}},
		{name: "not JSON", body: `pitch=x`, wantStatus: http.StatusBadRequest, wantBody: []string{`"code":"invalid_json"`}},
		{name: "empty body", body: "", wantStatus: http.StatusBadRequest, wantBody: []string{`"code":"invalid_json"`}},
		{name: "pitch too long", body: `{"pitch":"` + long + `"}`, wantStatus: http.StatusUnprocessableEntity, wantBody: []string{`"code":"validation_failed","message":"pitch must be at most 1000 characters"`}},
		{name: "NUL escape in pitch", body: `{"pitch":"Ray\u0000uela"}`, wantStatus: http.StatusUnprocessableEntity, wantBody: []string{`"code":"validation_failed","message":"pitch must not contain NUL characters"`}},
		{name: "unknown book", path: "/v1/books/13/proposals", body: `{}`, wantStatus: http.StatusNotFound, wantBody: []string{bookNotFound}},
		{name: "book id zero", path: "/v1/books/0/proposals", body: `{}`, wantStatus: http.StatusNotFound, wantBody: []string{bookNotFound}},
		{name: "book id negative", path: "/v1/books/-1/proposals", body: `{}`, wantStatus: http.StatusNotFound, wantBody: []string{bookNotFound}},
		{name: "book id not a number", path: "/v1/books/abc/proposals", body: `{}`, wantStatus: http.StatusNotFound, wantBody: []string{bookNotFound}},
		{name: "book id overflow", path: "/v1/books/99999999999999999999/proposals", body: `{}`, wantStatus: http.StatusNotFound, wantBody: []string{bookNotFound}},
		{name: "bad book id checked before body", path: "/v1/books/abc/proposals", body: `not json`, wantStatus: http.StatusNotFound, wantBody: []string{bookNotFound}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mux := newTestMux(t, newFakeStore(12), withCaller(7))
			path := tt.path
			if path == "" {
				path = "/v1/books/12/proposals"
			}

			w := serve(mux, "POST", path, tt.body)

			if w.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d; body = %s", w.Code, tt.wantStatus, w.Body.String())
			}
			for _, s := range tt.wantBody {
				if !strings.Contains(w.Body.String(), s) {
					t.Errorf("body = %s, want it to contain %s", w.Body.String(), s)
				}
			}
		})
	}
}

func TestCreateRouteDuplicate(t *testing.T) {
	store := newFakeStore(12)
	first := serve(newTestMux(t, store, withCaller(7)), "POST", "/v1/books/12/proposals", `{"pitch":"First pitch"}`)
	if first.Code != http.StatusCreated {
		t.Fatalf("first status = %d, want 201", first.Code)
	}

	again := serve(newTestMux(t, store, withCaller(9)), "POST", "/v1/books/12/proposals", `{"pitch":"Another pitch"}`)

	if again.Code != http.StatusOK {
		t.Fatalf("duplicate status = %d, want 200", again.Code)
	}
	// The existing proposal unchanged, except that the duplicate counts as a vote.
	want := strings.Replace(first.Body.String(), `"vote_count":1`, `"vote_count":2`, 1)
	if !strings.Contains(first.Body.String(), `"vote_count":1,"voted":true`) || again.Body.String() != want {
		t.Errorf("duplicate body = %s, want %s", again.Body.String(), want)
	}
}

func TestGetRoute(t *testing.T) {
	store := newFakeStore(12)
	if _, _, err := NewService(store).Create(context.Background(), 7, 12, "First pitch"); err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	mux := newTestMux(t, store, withCaller(9))

	ok := serve(mux, "GET", "/v1/proposals/1", "")
	if ok.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", ok.Code)
	}
	for _, s := range []string{`"id":"1"`, `"book_id":"12"`, `"proposed_by":"7"`, `"status":"reading_proposal"`, `"pitch":"First pitch"`, `"vote_count":1`, `"voted":false`} {
		if !strings.Contains(ok.Body.String(), s) {
			t.Errorf("body = %s, want it to contain %s", ok.Body.String(), s)
		}
	}

	for _, id := range []string{"2", "0", "-1", "abc", "99999999999999999999"} {
		t.Run("not found "+id, func(t *testing.T) {
			w := serve(mux, "GET", "/v1/proposals/"+id, "")
			if w.Code != http.StatusNotFound {
				t.Fatalf("status = %d, want 404", w.Code)
			}
			if !strings.Contains(w.Body.String(), proposalNotFound) {
				t.Errorf("body = %s, want the proposal not_found error", w.Body.String())
			}
		})
	}
}

func TestVoteRoutes(t *testing.T) {
	store := newFakeStore(12, 13)
	svc := NewService(store)
	ctx := context.Background()
	if _, _, err := svc.Create(ctx, 7, 12, ""); err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	closed, _, err := svc.Create(ctx, 7, 13, "")
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	store.setStatus(closed.ID, "currently_reading")
	mux := newTestMux(t, store, withCaller(9))

	steps := []struct {
		method   string
		wantBody string
	}{
		{"PUT", `"vote_count":2,"voted":true`},
		{"PUT", `"vote_count":2,"voted":true`},
		{"DELETE", `"vote_count":1,"voted":false`},
		{"DELETE", `"vote_count":1,"voted":false`},
	}
	for i, st := range steps {
		w := serve(mux, st.method, "/v1/proposals/1/vote", "")
		if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), st.wantBody) || !strings.Contains(w.Body.String(), `"id":"1"`) {
			t.Errorf("step %d: %s = %d %s, want 200 with %s", i, st.method, w.Code, w.Body.String(), st.wantBody)
		}
	}

	for _, method := range []string{"PUT", "DELETE"} {
		t.Run(method+" closed", func(t *testing.T) {
			w := serve(mux, method, "/v1/proposals/2/vote", "")
			if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), `"code":"voting_closed","message":"voting is closed for this proposal"`) {
				t.Errorf("status = %d %s, want 409 voting_closed", w.Code, w.Body.String())
			}
		})
		t.Run(method+" unknown", func(t *testing.T) {
			w := serve(mux, method, "/v1/proposals/3/vote", "")
			if w.Code != http.StatusNotFound || !strings.Contains(w.Body.String(), proposalNotFound) {
				t.Errorf("status = %d %s, want 404 proposal not found", w.Code, w.Body.String())
			}
		})
		for _, id := range []string{"0", "-1", "abc", "99999999999999999999"} {
			t.Run(method+" bad id "+id, func(t *testing.T) {
				before := store.calls
				w := serve(mux, method, "/v1/proposals/"+id+"/vote", "")
				if w.Code != http.StatusNotFound || !strings.Contains(w.Body.String(), proposalNotFound) {
					t.Errorf("status = %d %s, want 404 proposal not found", w.Code, w.Body.String())
				}
				if store.calls != before {
					t.Errorf("store called for an invalid id")
				}
			})
		}
	}
}

func TestRoutesStoreError(t *testing.T) {
	store := newFakeStore(12)
	store.err = context.DeadlineExceeded
	mux := newTestMux(t, store, withCaller(7))

	for _, req := range []struct{ method, path, body string }{
		{"POST", "/v1/books/12/proposals", `{}`},
		{"GET", "/v1/proposals/1", ""},
		{"PUT", "/v1/proposals/1/vote", ""},
		{"DELETE", "/v1/proposals/1/vote", ""},
	} {
		w := serve(mux, req.method, req.path, req.body)
		if w.Code != http.StatusInternalServerError || !strings.Contains(w.Body.String(), `"code":"internal"`) {
			t.Errorf("%s %s = %d %s, want 500 internal", req.method, req.path, w.Code, w.Body.String())
		}
	}
}

func TestRoutesWithoutIdentity(t *testing.T) {
	store := newFakeStore(12)
	mux := newTestMux(t, store, passThrough)

	for _, req := range []struct{ method, path, body string }{
		{"POST", "/v1/books/12/proposals", `{}`},
		{"GET", "/v1/proposals/1", ""},
		{"DELETE", "/v1/proposals/1", ""},
		{"PUT", "/v1/proposals/1/vote", ""},
		{"DELETE", "/v1/proposals/1/vote", ""},
	} {
		w := serve(mux, req.method, req.path, req.body)
		if w.Code != http.StatusInternalServerError {
			t.Errorf("%s %s status = %d, want 500", req.method, req.path, w.Code)
		}
	}
	if store.calls != 0 {
		t.Errorf("store called %d times without an identity", store.calls)
	}
}

// TestProposerNameRoutes checks that every route that returns a proposal
// names its proposer (member 7), not the caller (member 9).
func TestProposerNameRoutes(t *testing.T) {
	store := newFakeStore(12)
	if _, _, err := NewService(store).Create(context.Background(), 7, 12, "First pitch"); err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	mux := newTestMux(t, store, withCaller(9))
	const want = `"proposed_by":"7","proposed_by_display_name":"Member 7"`

	tests := []struct {
		name       string
		method     string
		path       string
		body       string
		wantStatus int
	}{
		{name: "create returning the existing open proposal", method: "POST", path: "/v1/books/12/proposals", body: `{}`, wantStatus: http.StatusOK},
		{name: "get", method: "GET", path: "/v1/proposals/1", wantStatus: http.StatusOK},
		{name: "vote", method: "PUT", path: "/v1/proposals/1/vote", wantStatus: http.StatusOK},
		{name: "unvote", method: "DELETE", path: "/v1/proposals/1/vote", wantStatus: http.StatusOK},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := serve(mux, tt.method, tt.path, tt.body)
			if w.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d; body = %s", w.Code, tt.wantStatus, w.Body.String())
			}
			if !strings.Contains(w.Body.String(), want) {
				t.Errorf("body = %s, want it to contain %s", w.Body.String(), want)
			}
			if strings.Contains(w.Body.String(), "Member 9") {
				t.Errorf("body = %s, must not name the caller", w.Body.String())
			}
		})
	}
}
