package profile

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

func get(mux *http.ServeMux, path string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
	return w
}

func TestProfileRoute(t *testing.T) {
	const ana = `{"user_id":"7","display_name":"Ana","meetings_attended":3,"books_rated":5,"total_xp":34,"level":3}`
	tests := []struct {
		name     string
		callerID int64 // a non-admin member
		path     string
		want     string
	}{
		{name: "another member's profile", callerID: 8, path: "/v1/users/7/profile", want: ana},
		{name: "own profile", callerID: 7, path: "/v1/users/7/profile", want: ana},
		{name: "member with nothing yet", callerID: 7, path: "/v1/users/8/profile", want: `{"user_id":"8","display_name":"Beto","meetings_attended":0,"books_rated":0,"total_xp":0,"level":1}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mux := newTestMux(t, newFakeStore(), withCaller(tt.callerID))

			w := get(mux, tt.path)

			if w.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200; body = %s", w.Code, w.Body.String())
			}
			if got := strings.TrimSpace(w.Body.String()); got != tt.want {
				t.Errorf("body =\n%s\nwant\n%s", got, tt.want)
			}
		})
	}
}

func TestProfileRouteNotFound(t *testing.T) {
	mux := newTestMux(t, newFakeStore(), withCaller(7))

	for _, id := range []string{"99", "0", "-1", "abc", "99999999999999999999"} {
		t.Run(id, func(t *testing.T) {
			w := get(mux, "/v1/users/"+id+"/profile")
			if w.Code != http.StatusNotFound {
				t.Fatalf("status = %d, want 404", w.Code)
			}
			if !strings.Contains(w.Body.String(), `"code":"not_found","message":"member not found"`) {
				t.Errorf("body = %s, want the member not_found error", w.Body.String())
			}
		})
	}
}

func TestProfileRouteStoreError(t *testing.T) {
	store := newFakeStore()
	store.err = context.DeadlineExceeded
	mux := newTestMux(t, store, withCaller(7))

	w := get(mux, "/v1/users/7/profile")

	if w.Code != http.StatusInternalServerError || !strings.Contains(w.Body.String(), `"code":"internal","message":"internal server error"`) {
		t.Errorf("response = %d %s, want 500 internal", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), "deadline") {
		t.Errorf("body = %s, want no error detail", w.Body.String())
	}
}

func TestProfileRouteWithoutIdentity(t *testing.T) {
	store := newFakeStore()
	mux := newTestMux(t, store, passThrough)

	if w := get(mux, "/v1/users/7/profile"); w.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want 500", w.Code)
	}
	if store.calls != 0 {
		t.Errorf("store called %d times without an identity", store.calls)
	}
}

// TestRouteDoesNotConflictWithAccountRoutes registers the profile route next
// to the account routes' patterns; ServeMux panics on a conflicting pattern.
func TestRouteDoesNotConflictWithAccountRoutes(t *testing.T) {
	mux := newTestMux(t, newFakeStore(), withCaller(7))
	other := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) })
	for _, pattern := range []string{
		"POST /v1/users",
		"GET /v1/users",
		"PUT /v1/users/{id}/admin",
		"DELETE /v1/users/{id}/admin",
		"DELETE /v1/users/{id}",
	} {
		mux.Handle(pattern, other)
	}

	if w := get(mux, "/v1/users/7/profile"); w.Code != http.StatusOK {
		t.Errorf("profile status = %d, want 200", w.Code)
	}
	if w := get(mux, "/v1/users"); w.Code != http.StatusTeapot {
		t.Errorf("GET /v1/users status = %d, want the account handler", w.Code)
	}
}
