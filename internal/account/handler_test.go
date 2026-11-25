package account

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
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
