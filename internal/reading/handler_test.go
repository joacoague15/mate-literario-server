package reading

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
func withCaller(id account.Identity) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(w, r.WithContext(account.WithIdentity(r.Context(), id)))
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

func checkResponse(t *testing.T, w *httptest.ResponseRecorder, wantStatus int, wantBody []string) {
	t.Helper()
	if w.Code != wantStatus {
		t.Errorf("status = %d; want %d (body %s)", w.Code, wantStatus, w.Body.String())
	}
	for _, want := range wantBody {
		if !strings.Contains(w.Body.String(), want) {
			t.Errorf("body %s does not contain %s", w.Body.String(), want)
		}
	}
}

const readingNotFound = `"code":"not_found","message":"reading not found"`

func TestStartRoute(t *testing.T) {
	tests := []struct {
		name       string
		caller     account.Identity // defaults to admin
		body       string
		startErr   error
		existing   *Reading
		wantStatus int
		wantBody   []string // substrings of the body
	}{
		{
			name: "pick with dates", body: `{"proposal_id":"31","starts_on":"2026-12-01","ends_on":"2026-12-31"}`,
			wantStatus: http.StatusCreated,
			wantBody: []string{
				`"id":"1"`, `"proposal_id":"31"`, `"book_id":"12"`, `"status":"currently_reading"`,
				`"starts_on":"2026-12-01"`, `"ends_on":"2026-12-31"`, `"created_by":"7"`,
				`"created_at":"2026-11-27T18:00:00Z"`,
			},
		},
		{
			name: "add a book, no dates", body: `{"book_id":"12"}`,
			wantStatus: http.StatusCreated,
			wantBody:   []string{`"proposal_id":"5"`, `"book_id":"12"`, `"starts_on":null`, `"ends_on":null`},
		},
		{name: "null dates", body: `{"book_id":"12","starts_on":null,"ends_on":null}`, wantStatus: http.StatusCreated, wantBody: []string{`"starts_on":null`, `"ends_on":null`}},
		{
			name: "already the current reading", body: `{"proposal_id":"31"}`,
			existing:   &Reading{ID: 4, ProposalID: 31, BookID: 12, Status: "currently_reading"},
			wantStatus: http.StatusOK, wantBody: []string{`"id":"4"`, `"status":"currently_reading"`},
		},
		{
			name: "book already the current reading", body: `{"book_id":"12"}`,
			existing:   &Reading{ID: 4, ProposalID: 31, BookID: 12, Status: "currently_reading"},
			wantStatus: http.StatusOK, wantBody: []string{`"id":"4"`},
		},
		{name: "not an admin", caller: member, body: `{"proposal_id":"31"}`, wantStatus: http.StatusForbidden, wantBody: []string{`"code":"forbidden","message":"admin access required"`}},
		{name: "unknown proposal", body: `{"proposal_id":"31"}`, startErr: ErrProposalNotFound, wantStatus: http.StatusNotFound, wantBody: []string{`"code":"not_found","message":"proposal not found"`}},
		{name: "unknown book", body: `{"book_id":"12"}`, startErr: ErrBookNotFound, wantStatus: http.StatusNotFound, wantBody: []string{`"code":"not_found","message":"book not found"`}},
		{name: "proposal already read", body: `{"proposal_id":"31"}`, startErr: ErrProposalNotOpen, wantStatus: http.StatusConflict, wantBody: []string{`"code":"proposal_not_open"`}},
		{name: "another reading in progress", body: `{"book_id":"12"}`, startErr: ErrReadingInProgress, wantStatus: http.StatusConflict, wantBody: []string{`"code":"reading_in_progress"`}},
		{name: "no source", body: `{}`, wantStatus: http.StatusUnprocessableEntity, wantBody: []string{`"code":"validation_failed","message":"send exactly one of proposal_id and book_id"`}},
		{name: "both sources", body: `{"proposal_id":"31","book_id":"12"}`, wantStatus: http.StatusUnprocessableEntity, wantBody: []string{`"code":"validation_failed"`}},
		{name: "malformed id", body: `{"proposal_id":"abc"}`, wantStatus: http.StatusUnprocessableEntity, wantBody: []string{`"message":"proposal_id must be a positive integer id"`}},
		{name: "malformed date", body: `{"book_id":"12","starts_on":"december"}`, wantStatus: http.StatusUnprocessableEntity, wantBody: []string{`"message":"starts_on must be a date in YYYY-MM-DD format"`}},
		{name: "ends before it starts", body: `{"book_id":"12","starts_on":"2026-12-02","ends_on":"2026-12-01"}`, wantStatus: http.StatusUnprocessableEntity, wantBody: []string{`"message":"ends_on must not be before starts_on"`}},
		{name: "id as a JSON number", body: `{"proposal_id":31}`, wantStatus: http.StatusBadRequest, wantBody: []string{`"code":"invalid_json"`}},
		{name: "unknown field", body: `{"book_id":"12","created_by":"1"}`, wantStatus: http.StatusBadRequest, wantBody: []string{`"code":"invalid_json"`}},
		{name: "trailing data", body: `{"book_id":"12"} {}`, wantStatus: http.StatusBadRequest, wantBody: []string{`"code":"invalid_json"`}},
		{name: "empty body", body: "", wantStatus: http.StatusBadRequest, wantBody: []string{`"code":"invalid_json"`}},
		{name: "unexpected store error", body: `{"book_id":"12"}`, startErr: errors.New("connection reset"), wantStatus: http.StatusInternalServerError, wantBody: []string{`"code":"internal","message":"internal server error"`}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			caller := tt.caller
			if caller == (account.Identity{}) {
				caller = admin
			}
			store := newFakeStore()
			store.startErr, store.existing = tt.startErr, tt.existing
			w := serve(newTestMux(t, store, withCaller(caller)), http.MethodPost, "/v1/readings", tt.body)
			checkResponse(t, w, tt.wantStatus, tt.wantBody)
			if strings.Contains(w.Body.String(), "connection reset") {
				t.Errorf("body leaks the internal error: %s", w.Body.String())
			}
		})
	}
}

func TestStartRouteWithoutIdentity(t *testing.T) {
	w := serve(newTestMux(t, newFakeStore(), passThrough), http.MethodPost, "/v1/readings", `{"book_id":"12"}`)
	checkResponse(t, w, http.StatusInternalServerError, []string{`"code":"internal"`})
}

func TestFinishRoute(t *testing.T) {
	tests := []struct {
		name       string
		caller     account.Identity // defaults to admin
		path       string           // defaults to /v1/readings/4/finished
		body       string
		wantStatus int
		wantBody   []string
	}{
		{name: "empty object keeps the date", body: `{}`, wantStatus: http.StatusOK, wantBody: []string{`"id":"4"`, `"status":"already_read"`, `"starts_on":"2026-12-01"`, `"ends_on":null`}},
		{name: "with ends_on", body: `{"ends_on":"2026-12-20"}`, wantStatus: http.StatusOK, wantBody: []string{`"status":"already_read"`, `"ends_on":"2026-12-20"`}},
		{name: "null ends_on", body: `{"ends_on":null}`, wantStatus: http.StatusOK, wantBody: []string{`"ends_on":null`}},
		{name: "not an admin", caller: member, body: `{}`, wantStatus: http.StatusForbidden, wantBody: []string{`"code":"forbidden"`}},
		{name: "unknown reading", path: "/v1/readings/99/finished", body: `{}`, wantStatus: http.StatusNotFound, wantBody: []string{readingNotFound}},
		{name: "id not a number", path: "/v1/readings/abc/finished", body: `{}`, wantStatus: http.StatusNotFound, wantBody: []string{readingNotFound}},
		{name: "id zero", path: "/v1/readings/0/finished", body: `{}`, wantStatus: http.StatusNotFound, wantBody: []string{readingNotFound}},
		{name: "malformed date", body: `{"ends_on":"20-12-2026"}`, wantStatus: http.StatusUnprocessableEntity, wantBody: []string{`"message":"ends_on must be a date in YYYY-MM-DD format"`}},
		{name: "ends before it starts", body: `{"ends_on":"2026-11-30"}`, wantStatus: http.StatusUnprocessableEntity, wantBody: []string{`"message":"ends_on must not be before starts_on"`}},
		{name: "unknown field", body: `{"status":"already_read"}`, wantStatus: http.StatusBadRequest, wantBody: []string{`"code":"invalid_json"`}},
		{name: "empty body", body: "", wantStatus: http.StatusBadRequest, wantBody: []string{`"code":"invalid_json"`}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			caller := tt.caller
			if caller == (account.Identity{}) {
				caller = admin
			}
			path := tt.path
			if path == "" {
				path = "/v1/readings/4/finished"
			}
			store := newFakeStore()
			store.readings[4] = Reading{ID: 4, ProposalID: 31, BookID: 12, Status: "currently_reading", StartsOn: date(t, "2026-12-01")}
			w := serve(newTestMux(t, store, withCaller(caller)), http.MethodPut, path, tt.body)
			checkResponse(t, w, tt.wantStatus, tt.wantBody)
		})
	}
}

func TestFinishRouteRepeated(t *testing.T) {
	store := newFakeStore()
	store.readings[4] = Reading{ID: 4, ProposalID: 31, BookID: 12, Status: "currently_reading", StartsOn: date(t, "2026-12-01")}
	mux := newTestMux(t, store, withCaller(admin))

	first := serve(mux, http.MethodPut, "/v1/readings/4/finished", `{"ends_on":"2026-12-20"}`)
	second := serve(mux, http.MethodPut, "/v1/readings/4/finished", `{"ends_on":"2026-12-25"}`)
	checkResponse(t, first, http.StatusOK, []string{`"ends_on":"2026-12-20"`})
	if second.Code != http.StatusOK || second.Body.String() != first.Body.String() {
		t.Errorf("second finish = %d %s; want 200 and the first body %s", second.Code, second.Body.String(), first.Body.String())
	}
}

func TestGetRoute(t *testing.T) {
	store := newFakeStore()
	store.readings[4] = Reading{ID: 4, ProposalID: 31, BookID: 12, Status: "already_read", StartsOn: date(t, "2026-12-01"), CreatedBy: 7}
	mux := newTestMux(t, store, withCaller(member))

	tests := []struct {
		name       string
		path       string
		wantStatus int
		wantBody   []string
	}{
		{name: "a member reads it", path: "/v1/readings/4", wantStatus: http.StatusOK, wantBody: []string{`"id":"4"`, `"proposal_id":"31"`, `"book_id":"12"`, `"status":"already_read"`, `"starts_on":"2026-12-01"`, `"ends_on":null`, `"created_by":"7"`}},
		{name: "unknown reading", path: "/v1/readings/99", wantStatus: http.StatusNotFound, wantBody: []string{readingNotFound}},
		{name: "id not a number", path: "/v1/readings/abc", wantStatus: http.StatusNotFound, wantBody: []string{readingNotFound}},
		{name: "negative id", path: "/v1/readings/-4", wantStatus: http.StatusNotFound, wantBody: []string{readingNotFound}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			checkResponse(t, serve(mux, http.MethodGet, tt.path, ""), tt.wantStatus, tt.wantBody)
		})
	}
}
