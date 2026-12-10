package attendance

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

func serve(mux *http.ServeMux, method, path string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(method, path, nil))
	return w
}

const attendance7JSON = `{"id":"1","proposal_id":"4","user_id":"7","user_display_name":"Member 7","confirmed_by":"1","confirmed_at":"2026-12-10T23:30:00Z"}`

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

func TestConfirmRoute(t *testing.T) {
	mux := newTestMux(t, &fakeStore{}, withCaller(admin))

	wantBody(t, serve(mux, "PUT", "/v1/proposals/4/attendances/7"), http.StatusOK, attendance7JSON)
	// Repeating the confirm answers the same attendance.
	wantBody(t, serve(mux, "PUT", "/v1/proposals/4/attendances/7"), http.StatusOK, attendance7JSON)
}

func TestUnconfirmRoute(t *testing.T) {
	store := &fakeStore{}
	mux := newTestMux(t, store, withCaller(admin))

	// Nothing confirmed yet: still 204.
	wantBody(t, serve(mux, "DELETE", "/v1/proposals/4/attendances/7"), http.StatusNoContent, "")

	serve(mux, "PUT", "/v1/proposals/4/attendances/7")
	wantBody(t, serve(mux, "DELETE", "/v1/proposals/4/attendances/7"), http.StatusNoContent, "")
	if len(store.attendances) != 0 {
		t.Errorf("attendances after DELETE = %+v, want none", store.attendances)
	}
	// A user id that names no member is still a no-op, not a 404.
	wantBody(t, serve(mux, "DELETE", "/v1/proposals/4/attendances/99"), http.StatusNoContent, "")
}

func TestListRoute(t *testing.T) {
	store := &fakeStore{}
	if _, err := NewService(store).Confirm(context.Background(), admin, pickedProposal, 7); err != nil {
		t.Fatalf("seed: %v", err)
	}
	// A non-admin member can read.
	mux := newTestMux(t, store, withCaller(member))

	wantBody(t, serve(mux, "GET", "/v1/proposals/4/attendances"), http.StatusOK, `{"attendances":[`+attendance7JSON+`]}`)
}

func TestListRouteEmpty(t *testing.T) {
	mux := newTestMux(t, &fakeStore{}, withCaller(member))

	wantBody(t, serve(mux, "GET", "/v1/proposals/4/attendances"), http.StatusOK, `{"attendances":[]}`)
}

func TestRoutesErrors(t *testing.T) {
	tests := []struct {
		name        string
		caller      account.Identity
		method      string
		path        string
		wantStatus  int
		wantCode    string
		wantMessage string
	}{
		{"confirm: member", member, "PUT", "/v1/proposals/4/attendances/7", 403, "forbidden", "admin access required"},
		{"confirm: member on unknown proposal", member, "PUT", "/v1/proposals/99/attendances/7", 403, "forbidden", "admin access required"},
		{"confirm: unknown proposal", admin, "PUT", "/v1/proposals/99/attendances/7", 404, "not_found", "proposal not found"},
		{"confirm: proposal id 0", admin, "PUT", "/v1/proposals/0/attendances/7", 404, "not_found", "proposal not found"},
		{"confirm: proposal id -1", admin, "PUT", "/v1/proposals/-1/attendances/7", 404, "not_found", "proposal not found"},
		{"confirm: proposal id abc", admin, "PUT", "/v1/proposals/abc/attendances/7", 404, "not_found", "proposal not found"},
		{"confirm: unknown member", admin, "PUT", "/v1/proposals/4/attendances/99", 404, "not_found", "member not found"},
		{"confirm: member id 0", admin, "PUT", "/v1/proposals/4/attendances/0", 404, "not_found", "member not found"},
		{"confirm: member id abc", admin, "PUT", "/v1/proposals/4/attendances/abc", 404, "not_found", "member not found"},

		{"unconfirm: member", member, "DELETE", "/v1/proposals/4/attendances/7", 403, "forbidden", "admin access required"},
		{"unconfirm: unknown proposal", admin, "DELETE", "/v1/proposals/99/attendances/7", 404, "not_found", "proposal not found"},
		{"unconfirm: proposal id abc", admin, "DELETE", "/v1/proposals/abc/attendances/7", 404, "not_found", "proposal not found"},
		{"unconfirm: member id -1", admin, "DELETE", "/v1/proposals/4/attendances/-1", 404, "not_found", "member not found"},
		{"unconfirm: member id abc", admin, "DELETE", "/v1/proposals/4/attendances/abc", 404, "not_found", "member not found"},

		{"confirm: unknown member on unpicked proposal", admin, "PUT", "/v1/proposals/5/attendances/99", 404, "not_found", "member not found"},
		{"confirm: unpicked proposal", admin, "PUT", "/v1/proposals/5/attendances/7", 409, "proposal_not_picked", "attendance can be confirmed only once the club is reading this book or has read it"},
		{"unconfirm: member on unknown proposal", member, "DELETE", "/v1/proposals/99/attendances/7", 403, "forbidden", "admin access required"},

		{"list: unknown proposal", member, "GET", "/v1/proposals/99/attendances", 404, "not_found", "proposal not found"},
		{"list: proposal id 0", member, "GET", "/v1/proposals/0/attendances", 404, "not_found", "proposal not found"},
		{"list: proposal id -1", member, "GET", "/v1/proposals/-1/attendances", 404, "not_found", "proposal not found"},
		{"list: proposal id abc", member, "GET", "/v1/proposals/abc/attendances", 404, "not_found", "proposal not found"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := &fakeStore{}
			mux := newTestMux(t, store, withCaller(tt.caller))

			wantError(t, serve(mux, tt.method, tt.path), tt.wantStatus, tt.wantCode, tt.wantMessage)

			if tt.wantStatus == http.StatusForbidden && store.calls != 0 {
				t.Errorf("store called %d times for a non-admin", store.calls)
			}
		})
	}
}

var allRoutes = []struct{ method, path string }{
	{"PUT", "/v1/proposals/4/attendances/7"},
	{"DELETE", "/v1/proposals/4/attendances/7"},
	{"GET", "/v1/proposals/4/attendances"},
}

func TestRoutesStoreError(t *testing.T) {
	store := &fakeStore{err: context.DeadlineExceeded}
	mux := newTestMux(t, store, withCaller(admin))

	for _, req := range allRoutes {
		w := serve(mux, req.method, req.path)
		wantError(t, w, http.StatusInternalServerError, "internal", "internal server error")
		if strings.Contains(w.Body.String(), "deadline") {
			t.Errorf("%s %s body = %s, want no error detail", req.method, req.path, w.Body.String())
		}
	}
}

func TestRoutesWithoutIdentity(t *testing.T) {
	store := &fakeStore{}
	mux := newTestMux(t, store, passThrough)

	for _, req := range allRoutes {
		if w := serve(mux, req.method, req.path); w.Code != http.StatusInternalServerError {
			t.Errorf("%s %s status = %d, want 500", req.method, req.path, w.Code)
		}
	}
	if store.calls != 0 {
		t.Errorf("store called %d times without an identity", store.calls)
	}
}

func TestUnpickedProposalRoutes(t *testing.T) {
	mux := newTestMux(t, &fakeStore{}, withCaller(admin))

	wantBody(t, serve(mux, "GET", "/v1/proposals/5/attendances"), http.StatusOK, `{"attendances":[]}`)
	wantBody(t, serve(mux, "DELETE", "/v1/proposals/5/attendances/7"), http.StatusNoContent, "")
}

func TestOldMeetingPathsAreGone(t *testing.T) {
	mux := newTestMux(t, &fakeStore{}, withCaller(admin))

	for _, req := range []struct{ method, path string }{
		{"PUT", "/v1/meetings/4/attendances/7"},
		{"DELETE", "/v1/meetings/4/attendances/7"},
		{"GET", "/v1/meetings/4/attendances"},
	} {
		if w := serve(mux, req.method, req.path); w.Code != http.StatusNotFound {
			t.Errorf("%s %s status = %d, want 404", req.method, req.path, w.Code)
		}
	}
}
