package book

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/joacoague15/mate-literario-server/internal/account"
)

const (
	testCover  = "https://covers.example.com/rayuela.jpg"
	otherCover = "https://img.example.org/b/12.png?size=L"
)

// withAdmin stands in for account.RequireAuth with an admin caller.
func withAdmin(userID int64) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := account.WithIdentity(r.Context(), account.Identity{SessionID: 1, UserID: userID, IsAdmin: true})
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// storeWithBook returns a fake store holding book 1.
func storeWithBook(t *testing.T) *fakeStore {
	t.Helper()
	store := newFakeStore()
	if _, _, err := NewService(store).Create(context.Background(), 7, "Rayuela", "Cortázar"); err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	return store
}

func TestValidateCoverURL(t *testing.T) {
	const prefix = "https://example.com/"
	atLimit := prefix + strings.Repeat("a", maxCoverURLRunes-len(prefix))

	tests := []struct {
		name  string
		value string
		want  string // the stored value; empty means invalid
	}{
		{name: "valid", value: testCover, want: testCover},
		{name: "query and port", value: "https://example.com:8443/c.png?w=200&h=300", want: "https://example.com:8443/c.png?w=200&h=300"},
		{name: "trimmed", value: " \t" + testCover + "\n", want: testCover},
		{name: "uppercase scheme kept as sent", value: "HTTPS://example.com/c.png", want: "HTTPS://example.com/c.png"},
		{name: "at limit", value: atLimit, want: atLimit},
		{name: "over limit", value: atLimit + "a"},
		{name: "empty"},
		{name: "whitespace only", value: "  \n"},
		{name: "http", value: "http://example.com/c.png"},
		{name: "javascript", value: "javascript:alert(1)"},
		{name: "data", value: "data:image/png;base64,AAAA"},
		{name: "no scheme", value: "example.com/c.png"},
		{name: "scheme relative", value: "//example.com/c.png"},
		{name: "path only", value: "/covers/c.png"},
		{name: "no host", value: "https:///c.png"},
		{name: "port without host", value: "https://:443/c.png"},
		{name: "user info", value: "https://user:pass@example.com/c.png"},
		{name: "user only", value: "https://user@example.com/c.png"},
		{name: "space inside", value: "https://example.com/my cover.png"},
		{name: "newline inside", value: "https://example.com/a\nb.png"},
		{name: "NUL inside", value: "https://example.com/a\x00b.png"},
		{name: "unparseable", value: "https://exa%zzmple.com/c.png"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := validateCoverURL(tt.value)

			if tt.want != "" {
				if err != nil || got != tt.want {
					t.Fatalf("validateCoverURL() = %q, %v; want %q, nil", got, err, tt.want)
				}
				return
			}
			var verr *ValidationError
			if !errors.As(err, &verr) {
				t.Fatalf("validateCoverURL() = %q, %v; want a ValidationError", got, err)
			}
			if verr.Field != "cover_url" || verr.Message != "cover_url must be an https URL of at most 2000 characters" {
				t.Errorf("ValidationError = %+v, want the cover_url message", verr)
			}
		})
	}
}

func TestServiceCoverRequiresAdmin(t *testing.T) {
	store := storeWithBook(t)
	svc := NewService(store)
	member := account.Identity{UserID: 9}
	before := store.calls

	if _, err := svc.SetCover(context.Background(), member, 1, testCover); !errors.Is(err, ErrForbidden) {
		t.Errorf("SetCover() error = %v, want ErrForbidden", err)
	}
	if _, err := svc.RemoveCover(context.Background(), member, 1); !errors.Is(err, ErrForbidden) {
		t.Errorf("RemoveCover() error = %v, want ErrForbidden", err)
	}
	if store.calls != before {
		t.Errorf("store called %d times for a non-admin", store.calls-before)
	}
}

func TestCoverRoutes(t *testing.T) {
	store := storeWithBook(t)
	mux := newTestMux(t, store, withAdmin(2))

	steps := []struct {
		name, method, path, body string
		wantCover                string // JSON value of cover_url
	}{
		{name: "no cover yet", method: "GET", path: "/v1/books/1", wantCover: `null`},
		{name: "set", method: "PUT", path: "/v1/books/1/cover", body: `{"cover_url":" ` + testCover + ` "}`, wantCover: `"` + testCover + `"`},
		{name: "get shows it", method: "GET", path: "/v1/books/1", wantCover: `"` + testCover + `"`},
		{name: "set replaces", method: "PUT", path: "/v1/books/1/cover", body: `{"cover_url":"` + otherCover + `"}`, wantCover: `"` + otherCover + `"`},
		{name: "remove", method: "DELETE", path: "/v1/books/1/cover", wantCover: `null`},
		{name: "remove again", method: "DELETE", path: "/v1/books/1/cover", wantCover: `null`},
		{name: "get shows none", method: "GET", path: "/v1/books/1", wantCover: `null`},
	}
	for _, st := range steps {
		w := serve(mux, st.method, st.path, st.body)
		if w.Code != http.StatusOK {
			t.Fatalf("%s: status = %d, want 200; body = %s", st.name, w.Code, w.Body.String())
		}
		for _, s := range []string{`"id":"1"`, `"title":"Rayuela"`, `"author":"Cortázar","cover_url":` + st.wantCover + `,"created_by":"7"`} {
			if !strings.Contains(w.Body.String(), s) {
				t.Errorf("%s: body = %s, want it to contain %s", st.name, w.Body.String(), s)
			}
		}
	}
}

func TestCoverRoutesForbidden(t *testing.T) {
	store := storeWithBook(t)
	cover := testCover
	if _, err := store.SetCover(context.Background(), 1, &cover); err != nil {
		t.Fatalf("SetCover() error = %v", err)
	}
	mux := newTestMux(t, store, withCaller(9))
	before := store.calls

	// A non-admin gets 403 whatever the id or the body.
	for _, req := range []struct{ method, path, body string }{
		{"PUT", "/v1/books/1/cover", `{"cover_url":"` + otherCover + `"}`},
		{"PUT", "/v1/books/99/cover", `{"cover_url":"` + otherCover + `"}`},
		{"PUT", "/v1/books/abc/cover", `not json`},
		{"PUT", "/v1/books/1/cover", `{"cover_url":"http://example.com/c.png"}`},
		{"DELETE", "/v1/books/1/cover", ""},
		{"DELETE", "/v1/books/99/cover", ""},
	} {
		w := serve(mux, req.method, req.path, req.body)
		if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), `"code":"forbidden","message":"admin access required"`) {
			t.Errorf("%s %s = %d %s, want 403 forbidden", req.method, req.path, w.Code, w.Body.String())
		}
	}
	if store.calls != before {
		t.Errorf("store called %d times for a non-admin", store.calls-before)
	}
	if got := store.byID[1].CoverURL; got == nil || *got != testCover {
		t.Errorf("cover changed by a non-admin: %v", got)
	}
}

func TestCoverRoutesNotFound(t *testing.T) {
	mux := newTestMux(t, storeWithBook(t), withAdmin(2))

	for _, id := range []string{"2", "0", "-1", "abc", "99999999999999999999"} {
		for _, req := range []struct{ method, body string }{
			{"PUT", `{"cover_url":"` + testCover + `"}`},
			{"DELETE", ""},
		} {
			w := serve(mux, req.method, "/v1/books/"+id+"/cover", req.body)
			if w.Code != http.StatusNotFound || !strings.Contains(w.Body.String(), `"code":"not_found","message":"book not found"`) {
				t.Errorf("%s cover of %s = %d %s, want 404 book not found", req.method, id, w.Code, w.Body.String())
			}
		}
	}
}

func TestSetCoverRouteBadInput(t *testing.T) {
	tests := []struct {
		name       string
		body       string
		wantStatus int
		wantCode   string
	}{
		{name: "not JSON", body: `cover_url=x`, wantStatus: http.StatusBadRequest, wantCode: "invalid_json"},
		{name: "empty body", body: "", wantStatus: http.StatusBadRequest, wantCode: "invalid_json"},
		{name: "unknown field", body: `{"cover_url":"` + testCover + `","title":"x"}`, wantStatus: http.StatusBadRequest, wantCode: "invalid_json"},
		{name: "trailing data", body: `{"cover_url":"` + testCover + `"} {}`, wantStatus: http.StatusBadRequest, wantCode: "invalid_json"},
		{name: "wrong type", body: `{"cover_url":12}`, wantStatus: http.StatusBadRequest, wantCode: "invalid_json"},
		{name: "missing field", body: `{}`, wantStatus: http.StatusUnprocessableEntity, wantCode: "validation_failed"},
		{name: "null", body: `{"cover_url":null}`, wantStatus: http.StatusUnprocessableEntity, wantCode: "validation_failed"},
		{name: "empty string", body: `{"cover_url":""}`, wantStatus: http.StatusUnprocessableEntity, wantCode: "validation_failed"},
		{name: "http", body: `{"cover_url":"http://example.com/c.png"}`, wantStatus: http.StatusUnprocessableEntity, wantCode: "validation_failed"},
		{name: "javascript", body: `{"cover_url":"javascript:alert(1)"}`, wantStatus: http.StatusUnprocessableEntity, wantCode: "validation_failed"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := storeWithBook(t)
			mux := newTestMux(t, store, withAdmin(2))

			w := serve(mux, "PUT", "/v1/books/1/cover", tt.body)

			if w.Code != tt.wantStatus || !strings.Contains(w.Body.String(), `"code":"`+tt.wantCode+`"`) {
				t.Fatalf("got %d %s, want %d %s", w.Code, w.Body.String(), tt.wantStatus, tt.wantCode)
			}
			if store.byID[1].CoverURL != nil {
				t.Errorf("cover stored for invalid input: %q", *store.byID[1].CoverURL)
			}
		})
	}
}

func TestCoverRoutesUnexpected(t *testing.T) {
	reqs := []struct{ method, path, body string }{
		{"PUT", "/v1/books/1/cover", `{"cover_url":"` + testCover + `"}`},
		{"DELETE", "/v1/books/1/cover", ""},
	}

	failing := storeWithBook(t)
	failing.err = context.DeadlineExceeded
	mux := newTestMux(t, failing, withAdmin(2))
	for _, req := range reqs {
		w := serve(mux, req.method, req.path, req.body)
		if w.Code != http.StatusInternalServerError || !strings.Contains(w.Body.String(), `"code":"internal"`) {
			t.Errorf("store error: %s %s = %d %s, want 500 internal", req.method, req.path, w.Code, w.Body.String())
		}
	}

	store := storeWithBook(t)
	before := store.calls
	mux = newTestMux(t, store, passThrough)
	for _, req := range reqs {
		if w := serve(mux, req.method, req.path, req.body); w.Code != http.StatusInternalServerError {
			t.Errorf("no identity: %s %s status = %d, want 500", req.method, req.path, w.Code)
		}
	}
	if store.calls != before {
		t.Errorf("store called %d times without an identity", store.calls-before)
	}
}
