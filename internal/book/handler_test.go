package book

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

func TestCreateRoute(t *testing.T) {
	tests := []struct {
		name       string
		body       string
		wantStatus int
		wantCode   string   // error code, for error responses
		wantBody   []string // substrings of a success body
	}{
		{
			name: "new book", body: `{"title":" Rayuela ","author":"Julio Cortázar"}`,
			wantStatus: http.StatusCreated,
			wantBody:   []string{`"id":"1"`, `"title":"Rayuela"`, `"author":"Julio Cortázar","cover_url":null,"created_by":"7"`, `"created_at":"2026-11-26T18:00:00Z"`},
		},
		{name: "unknown field", body: `{"title":"Rayuela","author":"Cortázar","created_by":"1"}`, wantStatus: http.StatusBadRequest, wantCode: "invalid_json"},
		{name: "trailing data", body: `{"title":"Rayuela","author":"Cortázar"} {}`, wantStatus: http.StatusBadRequest, wantCode: "invalid_json"},
		{name: "not JSON", body: `title=Rayuela`, wantStatus: http.StatusBadRequest, wantCode: "invalid_json"},
		{name: "empty body", body: "", wantStatus: http.StatusBadRequest, wantCode: "invalid_json"},
		{name: "blank title", body: `{"title":"  ","author":"Cortázar"}`, wantStatus: http.StatusUnprocessableEntity, wantCode: "validation_failed"},
		{name: "missing author", body: `{"title":"Rayuela"}`, wantStatus: http.StatusUnprocessableEntity, wantCode: "validation_failed"},
		{name: "NUL escape in title", body: `{"title":"Ray\u0000uela","author":"Cortázar"}`, wantStatus: http.StatusUnprocessableEntity, wantCode: "validation_failed"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mux := newTestMux(t, newFakeStore(), withCaller(7))

			w := serve(mux, "POST", "/v1/books", tt.body)

			if w.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d; body = %s", w.Code, tt.wantStatus, w.Body.String())
			}
			if tt.wantCode != "" && !strings.Contains(w.Body.String(), `"code":"`+tt.wantCode+`"`) {
				t.Errorf("body = %s, want error code %q", w.Body.String(), tt.wantCode)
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
	mux := newTestMux(t, newFakeStore(), withCaller(7))
	first := serve(mux, "POST", "/v1/books", `{"title":"Rayuela","author":"Julio Cortázar"}`)
	if first.Code != http.StatusCreated {
		t.Fatalf("first status = %d, want 201", first.Code)
	}

	again := serve(mux, "POST", "/v1/books", `{"title":"  rayuela","author":"JULIO CORTÁZAR "}`)

	if again.Code != http.StatusOK {
		t.Fatalf("duplicate status = %d, want 200", again.Code)
	}
	if !strings.Contains(again.Body.String(), `"cover_url":null`) {
		t.Errorf("duplicate body = %s, want a null cover_url", again.Body.String())
	}
	if again.Body.String() != first.Body.String() {
		t.Errorf("duplicate body = %s, want the existing book %s", again.Body.String(), first.Body.String())
	}
}

func TestGetRoute(t *testing.T) {
	store := newFakeStore()
	if _, _, err := NewService(store).Create(context.Background(), 7, "Rayuela", "Cortázar"); err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	mux := newTestMux(t, store, withCaller(9))

	ok := serve(mux, "GET", "/v1/books/1", "")
	if ok.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", ok.Code)
	}
	for _, s := range []string{`"id":"1"`, `"title":"Rayuela"`, `"author":"Cortázar","cover_url":null,"created_by":"7"`} {
		if !strings.Contains(ok.Body.String(), s) {
			t.Errorf("body = %s, want it to contain %s", ok.Body.String(), s)
		}
	}

	for _, id := range []string{"2", "0", "-1", "abc", "99999999999999999999"} {
		t.Run("not found "+id, func(t *testing.T) {
			w := serve(mux, "GET", "/v1/books/"+id, "")
			if w.Code != http.StatusNotFound {
				t.Fatalf("status = %d, want 404", w.Code)
			}
			if !strings.Contains(w.Body.String(), `"code":"not_found","message":"book not found"`) {
				t.Errorf("body = %s, want the book not_found error", w.Body.String())
			}
		})
	}
}

func TestRoutesStoreError(t *testing.T) {
	store := newFakeStore()
	store.err = context.DeadlineExceeded
	mux := newTestMux(t, store, withCaller(7))

	for _, req := range []struct{ method, path, body string }{
		{"POST", "/v1/books", `{"title":"Rayuela","author":"Cortázar"}`},
		{"GET", "/v1/books/1", ""},
	} {
		w := serve(mux, req.method, req.path, req.body)
		if w.Code != http.StatusInternalServerError || !strings.Contains(w.Body.String(), `"code":"internal"`) {
			t.Errorf("%s %s = %d %s, want 500 internal", req.method, req.path, w.Code, w.Body.String())
		}
	}
}

func TestRoutesWithoutIdentity(t *testing.T) {
	store := newFakeStore()
	mux := newTestMux(t, store, passThrough)

	for _, req := range []struct{ method, path, body string }{
		{"POST", "/v1/books", `{"title":"Rayuela","author":"Cortázar"}`},
		{"GET", "/v1/books/1", ""},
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
