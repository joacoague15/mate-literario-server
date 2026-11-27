package meeting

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

// seededStore holds meeting 1 on the current reading (with a location) and
// meeting 2 on the finished reading (without one).
func seededStore(t *testing.T) *fakeStore {
	t.Helper()
	store := &fakeStore{}
	if _, err := NewService(store).Create(context.Background(), admin, currentReading, Input{ScheduledAt: ptr("2026-12-10T19:00:00-03:00"), Location: ptr("Café Tortoni")}); err != nil {
		t.Fatalf("seed: %v", err)
	}
	store.meetings = append(store.meetings, Meeting{ID: 2, ReadingID: finishedReading, ScheduledAt: createdAt, CreatedBy: 1, CreatedAt: createdAt})
	store.calls = 0
	return store
}

const (
	meeting1JSON = `{"id":"1","reading_id":"2","scheduled_at":"2026-12-10T22:00:00Z","location":"Café Tortoni","created_by":"1","created_at":"2026-11-27T18:00:00Z"}`
	meeting2JSON = `{"id":"2","reading_id":"3","scheduled_at":"2026-11-27T18:00:00Z","location":null,"created_by":"1","created_at":"2026-11-27T18:00:00Z"}`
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
	mux := newTestMux(t, &fakeStore{}, withCaller(admin))

	w := serve(mux, "POST", "/v1/readings/2/meetings", `{"scheduled_at":"2026-12-10T19:00:00-03:00","location":" Café Tortoni "}`)
	wantBody(t, w, http.StatusCreated, meeting1JSON)

	// The same request again creates a second meeting.
	again := serve(mux, "POST", "/v1/readings/2/meetings", `{"scheduled_at":"2026-12-10T19:00:00-03:00"}`)
	wantBody(t, again, http.StatusCreated, `{"id":"2","reading_id":"2","scheduled_at":"2026-12-10T22:00:00Z","location":null,"created_by":"1","created_at":"2026-11-27T18:00:00Z"}`)
}

func TestUpdateRoute(t *testing.T) {
	mux := newTestMux(t, seededStore(t), withCaller(admin))

	w := serve(mux, "PUT", "/v1/meetings/1", `{"scheduled_at":"2026-12-17T22:00:00Z","location":null}`)
	wantBody(t, w, http.StatusOK, `{"id":"1","reading_id":"2","scheduled_at":"2026-12-17T22:00:00Z","location":null,"created_by":"1","created_at":"2026-11-27T18:00:00Z"}`)
}

func TestReadRoutes(t *testing.T) {
	// A non-admin member can read.
	mux := newTestMux(t, seededStore(t), withCaller(member))

	wantBody(t, serve(mux, "GET", "/v1/meetings/1", ""), http.StatusOK, meeting1JSON)
	wantBody(t, serve(mux, "GET", "/v1/meetings/2", ""), http.StatusOK, meeting2JSON)
	wantBody(t, serve(mux, "GET", "/v1/readings/2/meetings", ""), http.StatusOK, `{"meetings":[`+meeting1JSON+`]}`)
	wantBody(t, serve(mux, "GET", "/v1/readings/3/meetings", ""), http.StatusOK, `{"meetings":[`+meeting2JSON+`]}`)
}

func TestListRouteEmpty(t *testing.T) {
	mux := newTestMux(t, &fakeStore{}, withCaller(member))

	wantBody(t, serve(mux, "GET", "/v1/readings/2/meetings", ""), http.StatusOK, `{"meetings":[]}`)
}

func TestWriteRoutesErrors(t *testing.T) {
	const valid = `{"scheduled_at":"2026-12-10T22:00:00Z"}`
	tests := []struct {
		name        string
		caller      account.Identity
		method      string
		path        string
		body        string
		wantStatus  int
		wantCode    string
		wantMessage string
	}{
		{"create: unknown field", admin, "POST", "/v1/readings/2/meetings", `{"scheduled_at":"2026-12-10T22:00:00Z","created_by":"9"}`, 400, "invalid_json", "request body must be a single JSON object with only the documented fields"},
		{"create: not JSON", admin, "POST", "/v1/readings/2/meetings", `scheduled_at=now`, 400, "invalid_json", ""},
		{"create: empty body", admin, "POST", "/v1/readings/2/meetings", ``, 400, "invalid_json", ""},
		{"create: wrong type", admin, "POST", "/v1/readings/2/meetings", `{"scheduled_at":1765400400}`, 400, "invalid_json", ""},
		{"create: invalid JSON from a member", member, "POST", "/v1/readings/2/meetings", `{`, 400, "invalid_json", ""},
		{"create: member", member, "POST", "/v1/readings/2/meetings", valid, 403, "forbidden", "admin access required"},
		{"create: member with invalid input", member, "POST", "/v1/readings/2/meetings", `{}`, 403, "forbidden", "admin access required"},
		{"create: missing scheduled_at", admin, "POST", "/v1/readings/2/meetings", `{}`, 422, "validation_failed", "scheduled_at must be an RFC 3339 date-time with an offset"},
		{"create: null scheduled_at", admin, "POST", "/v1/readings/2/meetings", `{"scheduled_at":null}`, 422, "validation_failed", "scheduled_at must be an RFC 3339 date-time with an offset"},
		{"create: long location", admin, "POST", "/v1/readings/2/meetings", `{"scheduled_at":"2026-12-10T22:00:00Z","location":"` + strings.Repeat("a", 201) + `"}`, 422, "validation_failed", "location must be at most 200 characters"},
		{"create: NUL in location", admin, "POST", "/v1/readings/2/meetings", `{"scheduled_at":"2026-12-10T22:00:00Z","location":"a\u0000b"}`, 422, "validation_failed", "location must not contain NUL characters"},
		{"create: unknown reading", admin, "POST", "/v1/readings/99/meetings", valid, 404, "not_found", "reading not found"},
		{"create: reading id 0", admin, "POST", "/v1/readings/0/meetings", valid, 404, "not_found", "reading not found"},
		{"create: reading id -1", admin, "POST", "/v1/readings/-1/meetings", valid, 404, "not_found", "reading not found"},
		{"create: reading id abc", admin, "POST", "/v1/readings/abc/meetings", valid, 404, "not_found", "reading not found"},
		{"create: finished reading", admin, "POST", "/v1/readings/3/meetings", valid, 409, "reading_finished", "the reading is already finished"},

		{"update: unknown field", admin, "PUT", "/v1/meetings/1", `{"scheduled_at":"2026-12-10T22:00:00Z","reading_id":"3"}`, 400, "invalid_json", ""},
		{"update: empty body", admin, "PUT", "/v1/meetings/1", ``, 400, "invalid_json", ""},
		{"update: member", member, "PUT", "/v1/meetings/1", valid, 403, "forbidden", "admin access required"},
		{"update: missing scheduled_at", admin, "PUT", "/v1/meetings/1", `{"location":"Bar"}`, 422, "validation_failed", "scheduled_at must be an RFC 3339 date-time with an offset"},
		{"update: unknown meeting", admin, "PUT", "/v1/meetings/99", valid, 404, "not_found", "meeting not found"},
		{"update: meeting id 0", admin, "PUT", "/v1/meetings/0", valid, 404, "not_found", "meeting not found"},
		{"update: meeting id abc", admin, "PUT", "/v1/meetings/abc", valid, 404, "not_found", "meeting not found"},
		{"update: meeting of finished reading", admin, "PUT", "/v1/meetings/2", valid, 409, "reading_finished", "the reading is already finished"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := seededStore(t)
			mux := newTestMux(t, store, withCaller(tt.caller))

			w := serve(mux, tt.method, tt.path, tt.body)

			if tt.wantMessage == "" {
				if w.Code != tt.wantStatus || !strings.Contains(w.Body.String(), `"code":"`+tt.wantCode+`"`) {
					t.Fatalf("response = %d %s, want %d %s", w.Code, w.Body.String(), tt.wantStatus, tt.wantCode)
				}
			} else {
				wantError(t, w, tt.wantStatus, tt.wantCode, tt.wantMessage)
			}
			if tt.wantStatus < 404 && store.calls != 0 {
				t.Errorf("store called %d times for a request refused before it", store.calls)
			}
		})
	}
}

func TestReadRoutesNotFound(t *testing.T) {
	mux := newTestMux(t, seededStore(t), withCaller(member))

	for _, id := range []string{"99", "0", "-1", "abc", "99999999999999999999"} {
		wantError(t, serve(mux, "GET", "/v1/meetings/"+id, ""), http.StatusNotFound, "not_found", "meeting not found")
		wantError(t, serve(mux, "GET", "/v1/readings/"+id+"/meetings", ""), http.StatusNotFound, "not_found", "reading not found")
	}
}

var allRoutes = []struct{ method, path, body string }{
	{"POST", "/v1/readings/2/meetings", `{"scheduled_at":"2026-12-10T22:00:00Z"}`},
	{"PUT", "/v1/meetings/1", `{"scheduled_at":"2026-12-10T22:00:00Z"}`},
	{"GET", "/v1/meetings/1", ""},
	{"GET", "/v1/readings/2/meetings", ""},
}

func TestRoutesStoreError(t *testing.T) {
	store := seededStore(t)
	store.err = context.DeadlineExceeded
	mux := newTestMux(t, store, withCaller(admin))

	for _, req := range allRoutes {
		w := serve(mux, req.method, req.path, req.body)
		wantError(t, w, http.StatusInternalServerError, "internal", "internal server error")
		if strings.Contains(w.Body.String(), "deadline") {
			t.Errorf("%s %s body = %s, want no error detail", req.method, req.path, w.Body.String())
		}
	}
}

func TestRoutesWithoutIdentity(t *testing.T) {
	store := seededStore(t)
	mux := newTestMux(t, store, passThrough)

	for _, req := range allRoutes {
		if w := serve(mux, req.method, req.path, req.body); w.Code != http.StatusInternalServerError {
			t.Errorf("%s %s status = %d, want 500", req.method, req.path, w.Code)
		}
	}
	if store.calls != 0 {
		t.Errorf("store called %d times without an identity", store.calls)
	}
}
