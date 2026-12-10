package proposal

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/joacoague15/mate-literario-server/internal/account"
)

// withIdentity stands in for account.RequireAuth with a full identity, so a
// test can choose an admin or a member.
func withIdentity(id account.Identity) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(w, r.WithContext(account.WithIdentity(r.Context(), id)))
		})
	}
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

func TestStartReadingRoute(t *testing.T) {
	tests := []struct {
		name       string
		caller     account.Identity // defaults to admin
		body       string
		startErr   error
		existing   *Proposal
		wantStatus int
		wantBody   []string // substrings of the body
	}{
		{
			name: "pick with dates", body: `{"proposal_id":"31","starts_on":"2026-12-01","ends_on":"2026-12-31"}`,
			wantStatus: http.StatusCreated,
			wantBody: []string{
				`"id":"31"`, `"book_id":"12"`, `"proposed_by":"3"`, `"status":"currently_reading"`,
				`"picked_by":"7"`, `"picked_at":"2026-11-27T18:00:00Z"`,
				`"starts_on":"2026-12-01"`, `"ends_on":"2026-12-31"`,
			},
		},
		{
			name: "add a book, no dates", body: `{"book_id":"12"}`,
			wantStatus: http.StatusCreated,
			wantBody:   []string{`"id":"5"`, `"book_id":"12"`, `"picked_by":"7"`, `"starts_on":null`, `"ends_on":null`},
		},
		{name: "null dates", body: `{"book_id":"12","starts_on":null,"ends_on":null}`, wantStatus: http.StatusCreated, wantBody: []string{`"starts_on":null`, `"ends_on":null`}},
		{
			name: "already the current reading", body: `{"proposal_id":"31"}`,
			existing:   &Proposal{ID: 31, BookID: 12, Status: "currently_reading"},
			wantStatus: http.StatusOK, wantBody: []string{`"id":"31"`, `"status":"currently_reading"`},
		},
		{
			name: "book already the current reading", body: `{"book_id":"12"}`,
			existing:   &Proposal{ID: 31, BookID: 12, Status: "currently_reading"},
			wantStatus: http.StatusOK, wantBody: []string{`"id":"31"`},
		},
		{name: "not an admin", caller: member, body: `{"proposal_id":"31"}`, wantStatus: http.StatusForbidden, wantBody: []string{`"code":"forbidden","message":"admin access required"`}},
		{name: "unknown proposal", body: `{"proposal_id":"31"}`, startErr: ErrNotFound, wantStatus: http.StatusNotFound, wantBody: []string{proposalNotFound}},
		{name: "unknown book", body: `{"book_id":"12"}`, startErr: ErrBookNotFound, wantStatus: http.StatusNotFound, wantBody: []string{bookNotFound}},
		{name: "proposal already read", body: `{"proposal_id":"31"}`, startErr: ErrProposalNotOpen, wantStatus: http.StatusConflict, wantBody: []string{`"code":"proposal_not_open"`}},
		{name: "another reading in progress", body: `{"book_id":"12"}`, startErr: ErrReadingInProgress, wantStatus: http.StatusConflict, wantBody: []string{`"code":"reading_in_progress"`}},
		{name: "no source", body: `{}`, wantStatus: http.StatusUnprocessableEntity, wantBody: []string{`"code":"validation_failed","message":"send exactly one of proposal_id and book_id"`}},
		{name: "both sources", body: `{"proposal_id":"31","book_id":"12"}`, wantStatus: http.StatusUnprocessableEntity, wantBody: []string{`"code":"validation_failed"`}},
		{name: "malformed id", body: `{"proposal_id":"abc"}`, wantStatus: http.StatusUnprocessableEntity, wantBody: []string{`"message":"proposal_id must be a positive integer id"`}},
		{name: "malformed date", body: `{"book_id":"12","starts_on":"december"}`, wantStatus: http.StatusUnprocessableEntity, wantBody: []string{`"message":"starts_on must be a date in YYYY-MM-DD format"`}},
		{name: "ends before it starts", body: `{"book_id":"12","starts_on":"2026-12-02","ends_on":"2026-12-01"}`, wantStatus: http.StatusUnprocessableEntity, wantBody: []string{`"message":"ends_on must not be before starts_on"`}},
		{name: "id as a JSON number", body: `{"proposal_id":31}`, wantStatus: http.StatusBadRequest, wantBody: []string{`"code":"invalid_json"`}},
		{name: "unknown field", body: `{"book_id":"12","picked_by":"1"}`, wantStatus: http.StatusBadRequest, wantBody: []string{`"code":"invalid_json"`}},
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
			w := serve(newTestMux(t, store, withIdentity(caller)), http.MethodPost, "/v1/readings", tt.body)
			checkResponse(t, w, tt.wantStatus, tt.wantBody)
			if strings.Contains(w.Body.String(), "connection reset") {
				t.Errorf("body leaks the internal error: %s", w.Body.String())
			}
		})
	}
}

func TestFinishReadingRoute(t *testing.T) {
	tests := []struct {
		name       string
		caller     account.Identity // defaults to admin
		path       string           // defaults to /v1/proposals/31/finished
		body       string
		storeErr   error
		wantStatus int
		wantBody   []string
	}{
		{name: "empty object keeps the date", body: `{}`, wantStatus: http.StatusOK, wantBody: []string{`"id":"31"`, `"status":"already_read"`, `"picked_by":"7"`, `"starts_on":"2026-12-01"`, `"ends_on":null`}},
		{name: "with ends_on", body: `{"ends_on":"2026-12-20"}`, wantStatus: http.StatusOK, wantBody: []string{`"status":"already_read"`, `"ends_on":"2026-12-20"`}},
		{name: "null ends_on", body: `{"ends_on":null}`, wantStatus: http.StatusOK, wantBody: []string{`"ends_on":null`}},
		{name: "not an admin", caller: member, body: `{}`, wantStatus: http.StatusForbidden, wantBody: []string{`"code":"forbidden"`}},
		{name: "not picked yet", path: "/v1/proposals/40/finished", body: `{}`, wantStatus: http.StatusConflict, wantBody: []string{`"code":"proposal_not_picked","message":"the club has not started reading this proposal"`}},
		{name: "unknown proposal", path: "/v1/proposals/99/finished", body: `{}`, wantStatus: http.StatusNotFound, wantBody: []string{proposalNotFound}},
		{name: "id not a number", path: "/v1/proposals/abc/finished", body: `{}`, wantStatus: http.StatusNotFound, wantBody: []string{proposalNotFound}},
		{name: "id zero, not an admin", caller: member, path: "/v1/proposals/0/finished", body: `{}`, wantStatus: http.StatusNotFound, wantBody: []string{proposalNotFound}},
		{name: "malformed date", body: `{"ends_on":"20-12-2026"}`, wantStatus: http.StatusUnprocessableEntity, wantBody: []string{`"message":"ends_on must be a date in YYYY-MM-DD format"`}},
		{name: "ends before it starts", body: `{"ends_on":"2026-11-30"}`, wantStatus: http.StatusUnprocessableEntity, wantBody: []string{`"message":"ends_on must not be before starts_on"`}},
		{name: "unknown field", body: `{"status":"already_read"}`, wantStatus: http.StatusBadRequest, wantBody: []string{`"code":"invalid_json"`}},
		{name: "empty body", body: "", wantStatus: http.StatusBadRequest, wantBody: []string{`"code":"invalid_json"`}},
		{name: "unexpected store error", body: `{}`, storeErr: errors.New("connection reset"), wantStatus: http.StatusInternalServerError, wantBody: []string{`"code":"internal"`}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			caller := tt.caller
			if caller == (account.Identity{}) {
				caller = admin
			}
			path := tt.path
			if path == "" {
				path = "/v1/proposals/31/finished"
			}
			store := withPicked(t, newFakeStore(), "2026-12-01", "")
			store.byID[40] = Proposal{ID: 40, BookID: 9, ProposedBy: 3, Status: "reading_proposal"}
			store.err = tt.storeErr
			w := serve(newTestMux(t, store, withIdentity(caller)), http.MethodPut, path, tt.body)
			checkResponse(t, w, tt.wantStatus, tt.wantBody)
			if strings.Contains(w.Body.String(), "connection reset") {
				t.Errorf("body leaks the internal error: %s", w.Body.String())
			}
		})
	}
}

func TestFinishReadingRouteRepeated(t *testing.T) {
	store := withPicked(t, newFakeStore(), "2026-12-01", "")
	mux := newTestMux(t, store, withIdentity(admin))

	first := serve(mux, http.MethodPut, "/v1/proposals/31/finished", `{"ends_on":"2026-12-20"}`)
	second := serve(mux, http.MethodPut, "/v1/proposals/31/finished", `{"ends_on":"2026-12-25"}`)
	checkResponse(t, first, http.StatusOK, []string{`"ends_on":"2026-12-20"`})
	if second.Code != http.StatusOK || second.Body.String() != first.Body.String() {
		t.Errorf("second finish = %d %s; want 200 and the first body %s", second.Code, second.Body.String(), first.Body.String())
	}
}

func TestStartReadingRouteWithoutIdentity(t *testing.T) {
	mux := newTestMux(t, newFakeStore(), passThrough)
	checkResponse(t, serve(mux, http.MethodPost, "/v1/readings", `{"book_id":"12"}`), http.StatusInternalServerError, []string{`"code":"internal"`})
	checkResponse(t, serve(mux, http.MethodPut, "/v1/proposals/31/finished", `{}`), http.StatusInternalServerError, []string{`"code":"internal"`})
}

// TestPickedFieldsInProposalJSON checks the picked fields on GET: present and
// null while open, formatted once picked.
func TestPickedFieldsInProposalJSON(t *testing.T) {
	store := newFakeStore()
	store.byID[40] = Proposal{ID: 40, BookID: 9, ProposedBy: 3, Status: "reading_proposal"}
	by := int64(7)
	// A non-UTC zone checks that picked_at is written in UTC.
	at := time.Date(2026, 11, 27, 15, 0, 0, 0, time.FixedZone("ART", -3*60*60))
	store.byID[31] = Proposal{ID: 31, BookID: 12, ProposedBy: 3, Status: "already_read", PickedBy: &by, PickedAt: &at, StartsOn: date(t, "2026-12-01"), EndsOn: date(t, "2026-12-20")}
	mux := newTestMux(t, store, withCaller(9))

	checkResponse(t, serve(mux, http.MethodGet, "/v1/proposals/40", ""), http.StatusOK,
		[]string{`"picked_by":null,"picked_at":null,"starts_on":null,"ends_on":null`})
	checkResponse(t, serve(mux, http.MethodGet, "/v1/proposals/31", ""), http.StatusOK,
		[]string{`"picked_by":"7","picked_at":"2026-11-27T18:00:00Z","starts_on":"2026-12-01","ends_on":"2026-12-20"`})
}

// TestReadingRoutesRemoved checks the old reading-id routes are gone.
func TestReadingRoutesRemoved(t *testing.T) {
	mux := newTestMux(t, withPicked(t, newFakeStore(), "", ""), withIdentity(admin))
	for _, tt := range []struct{ method, path string }{
		{http.MethodGet, "/v1/readings/31"},
		{http.MethodPut, "/v1/readings/31/finished"},
	} {
		if w := serve(mux, tt.method, tt.path, `{}`); w.Code != http.StatusNotFound {
			t.Errorf("%s %s = %d; want 404", tt.method, tt.path, w.Code)
		}
	}
}
