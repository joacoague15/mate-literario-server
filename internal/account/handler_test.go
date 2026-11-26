package account

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

func TestRequireAuth(t *testing.T) {
	store := newFakeStore()
	svc := NewService(store)
	session, err := svc.SignUp(context.Background(), SignUpInput{Email: "ana@example.com", Password: "secret", DisplayName: "Ana"})
	if err != nil {
		t.Fatalf("SignUp() error = %v", err)
	}
	h := NewHandler(svc, slog.New(slog.NewTextHandler(io.Discard, nil)))

	var gotID Identity
	var reached bool
	protected := h.RequireAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached = true
		gotID, _ = IdentityFrom(r.Context())
		w.WriteHeader(http.StatusNoContent)
	}))

	tests := []struct {
		name       string
		header     string
		wantStatus int
	}{
		{name: "valid token", header: "Bearer " + session.Token, wantStatus: http.StatusNoContent},
		{name: "scheme is case-insensitive", header: "bearer " + session.Token, wantStatus: http.StatusNoContent},
		{name: "missing header", header: "", wantStatus: http.StatusUnauthorized},
		{name: "non-Bearer scheme", header: "Basic " + session.Token, wantStatus: http.StatusUnauthorized},
		{name: "empty token", header: "Bearer ", wantStatus: http.StatusUnauthorized},
		{name: "unknown token", header: "Bearer not-a-real-token", wantStatus: http.StatusUnauthorized},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reached, gotID = false, Identity{}
			r := httptest.NewRequest("DELETE", "/v1/sessions/current", nil)
			if tt.header != "" {
				r.Header.Set("Authorization", tt.header)
			}
			w := httptest.NewRecorder()

			protected.ServeHTTP(w, r)

			if w.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d", w.Code, tt.wantStatus)
			}
			if tt.wantStatus == http.StatusUnauthorized {
				if reached {
					t.Error("protected handler ran for an unauthenticated request")
				}
				if got := w.Header().Get("WWW-Authenticate"); got != "Bearer" {
					t.Errorf("WWW-Authenticate = %q, want %q", got, "Bearer")
				}
				if !strings.Contains(w.Body.String(), `"code":"unauthenticated"`) {
					t.Errorf("body = %s, want the unauthenticated error", w.Body.String())
				}
				return
			}
			if gotID.UserID != session.User.ID || gotID.SessionID == 0 {
				t.Errorf("identity in context = %+v, want user %d with a session", gotID, session.User.ID)
			}
		})
	}
}

func TestMemberRoutes(t *testing.T) {
	type env struct {
		f   *memberFixture
		mux *http.ServeMux
	}
	id := func(u User) string { return strconv.FormatInt(u.ID, 10) }

	tests := []struct {
		name       string
		method     string
		path       func(e env) string
		token      func(e env) string // empty means no Authorization header
		before     func(t *testing.T, e env)
		wantStatus int
		wantCode   string   // error code, for error responses
		wantBody   []string // substrings of a success body
	}{
		{
			name: "list as admin", method: "GET",
			path:       func(env) string { return "/v1/users" },
			token:      func(e env) string { return e.f.admin.Token },
			wantStatus: http.StatusOK,
			wantBody:   []string{`"users":[`, `"email":"ana@example.com"`, `"is_admin":true`, `"next_cursor":null`},
		},
		{
			name: "list with a next page", method: "GET",
			path:       func(env) string { return "/v1/users?limit=1" },
			token:      func(e env) string { return e.f.admin.Token },
			wantStatus: http.StatusOK,
			wantBody:   []string{`"next_cursor":"`},
		},
		{
			name: "list without a token", method: "GET",
			path:       func(env) string { return "/v1/users" },
			token:      func(env) string { return "" },
			wantStatus: http.StatusUnauthorized, wantCode: "unauthenticated",
		},
		{
			name: "list as a member", method: "GET",
			path:       func(env) string { return "/v1/users" },
			token:      func(e env) string { return e.f.ana.Token },
			wantStatus: http.StatusForbidden, wantCode: "forbidden",
		},
		{
			name: "list with a bad limit", method: "GET",
			path:       func(env) string { return "/v1/users?limit=0" },
			token:      func(e env) string { return e.f.admin.Token },
			wantStatus: http.StatusUnprocessableEntity, wantCode: "validation_failed",
		},
		{
			name: "grant", method: "PUT",
			path:       func(e env) string { return "/v1/users/" + id(e.f.ana.User) + "/admin" },
			token:      func(e env) string { return e.f.admin.Token },
			wantStatus: http.StatusOK,
			wantBody:   []string{`"id":"`, `"email":"ana@example.com"`, `"is_admin":true`, `"created_at":"`},
		},
		{
			name: "grant as a member", method: "PUT",
			path:       func(e env) string { return "/v1/users/" + id(e.f.beto.User) + "/admin" },
			token:      func(e env) string { return e.f.ana.Token },
			wantStatus: http.StatusForbidden, wantCode: "forbidden",
		},
		{
			name: "grant to an unknown id", method: "PUT",
			path:       func(env) string { return "/v1/users/9999/admin" },
			token:      func(e env) string { return e.f.admin.Token },
			wantStatus: http.StatusNotFound, wantCode: "not_found",
		},
		{
			name: "grant to a non-numeric id", method: "PUT",
			path:       func(env) string { return "/v1/users/abc/admin" },
			token:      func(e env) string { return e.f.admin.Token },
			wantStatus: http.StatusNotFound, wantCode: "not_found",
		},
		{
			name: "revoke", method: "DELETE",
			path:  func(e env) string { return "/v1/users/" + id(e.f.ana.User) + "/admin" },
			token: func(e env) string { return e.f.admin.Token },
			before: func(t *testing.T, e env) {
				e.f.store.makeAdmin(t, e.f.ana.User.ID)
			},
			wantStatus: http.StatusOK,
			wantBody:   []string{`"is_admin":false`},
		},
		{
			name: "revoke the last admin", method: "DELETE",
			path:       func(e env) string { return "/v1/users/" + id(e.f.admin.User) + "/admin" },
			token:      func(e env) string { return e.f.admin.Token },
			wantStatus: http.StatusConflict, wantCode: "last_admin",
		},
		{
			name: "remove", method: "DELETE",
			path:       func(e env) string { return "/v1/users/" + id(e.f.beto.User) },
			token:      func(e env) string { return e.f.admin.Token },
			wantStatus: http.StatusNoContent,
		},
		{
			name: "remove an already removed member", method: "DELETE",
			path:  func(e env) string { return "/v1/users/" + id(e.f.beto.User) },
			token: func(e env) string { return e.f.admin.Token },
			before: func(t *testing.T, e env) {
				if err := e.f.svc.RemoveMember(context.Background(), e.f.adminID, e.f.beto.User.ID); err != nil {
					t.Fatalf("RemoveMember() error = %v", err)
				}
			},
			wantStatus: http.StatusNotFound, wantCode: "not_found",
		},
		{
			name: "remove as a member", method: "DELETE",
			path:       func(e env) string { return "/v1/users/" + id(e.f.beto.User) },
			token:      func(e env) string { return e.f.ana.Token },
			wantStatus: http.StatusForbidden, wantCode: "forbidden",
		},
		{
			name: "remove the last admin", method: "DELETE",
			path:       func(e env) string { return "/v1/users/" + id(e.f.admin.User) },
			token:      func(e env) string { return e.f.admin.Token },
			wantStatus: http.StatusConflict, wantCode: "last_admin",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newMemberFixture(t)
			mux := http.NewServeMux()
			NewHandler(f.svc, slog.New(slog.NewTextHandler(io.Discard, nil))).Register(mux)
			e := env{f: f, mux: mux}
			if tt.before != nil {
				tt.before(t, e)
			}

			r := httptest.NewRequest(tt.method, tt.path(e), nil)
			if tok := tt.token(e); tok != "" {
				r.Header.Set("Authorization", "Bearer "+tok)
			}
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, r)

			if w.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d (body %s)", w.Code, tt.wantStatus, w.Body.String())
			}
			body := w.Body.String()
			if tt.wantStatus == http.StatusNoContent && body != "" {
				t.Errorf("204 body = %q, want empty", body)
			}
			if tt.wantCode != "" && !strings.Contains(body, `"code":"`+tt.wantCode+`"`) {
				t.Errorf("body = %s, want error code %q", body, tt.wantCode)
			}
			for _, want := range tt.wantBody {
				if !strings.Contains(body, want) {
					t.Errorf("body = %s, want it to contain %s", body, want)
				}
			}
		})
	}
}
