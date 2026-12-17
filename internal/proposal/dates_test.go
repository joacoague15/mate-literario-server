package proposal

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/joacoague15/mate-literario-server/internal/account"
)

// sent is a date edit with a value; cleared is one with null.
func sent(s string) Edit[string] { return Edit[string]{Sent: true, Value: &s} }

var (
	notSent = Edit[string]{}
	cleared = Edit[string]{Sent: true}
)

// withDates returns a store with proposal 31 being read from 2026-12-01 to
// 2026-12-20, 32 already read with the same dates, and 40 still open.
func withDates(t *testing.T) *fakeStore {
	t.Helper()
	store := withPicked(t, newFakeStore(), "2026-12-01", "2026-12-20")
	read := store.byID[31]
	read.ID, read.Status = 32, "already_read"
	store.byID[32] = read
	store.byID[40] = Proposal{ID: 40, BookID: 9, ProposedBy: 3, Status: "reading_proposal"}
	return store
}

func TestSetDates(t *testing.T) {
	boom := errors.New("boom")
	const reversed = "ends_on must not be before starts_on"
	tests := []struct {
		name               string
		caller             account.Identity // defaults to admin
		id                 int64            // defaults to 31
		startsOn, endsOn   Edit[string]
		storeErr           error
		wantStart, wantEnd string // "" for no date; checked on success
		wantErr            error
		wantMessage        string // of the ValidationError
		wantCalls          int
	}{
		{name: "both", startsOn: sent("2027-01-01"), endsOn: sent("2027-01-31"), wantStart: "2027-01-01", wantEnd: "2027-01-31", wantCalls: 1},
		{name: "end only keeps the start", startsOn: notSent, endsOn: sent("2026-12-31"), wantStart: "2026-12-01", wantEnd: "2026-12-31", wantCalls: 1},
		{name: "start only keeps the end", startsOn: sent("2026-12-05"), endsOn: notSent, wantStart: "2026-12-05", wantEnd: "2026-12-20", wantCalls: 1},
		{name: "clear the end", startsOn: notSent, endsOn: cleared, wantStart: "2026-12-01", wantCalls: 1},
		{name: "clear the start", startsOn: cleared, endsOn: notSent, wantEnd: "2026-12-20", wantCalls: 1},
		{name: "clear both", startsOn: cleared, endsOn: cleared, wantCalls: 1},
		{name: "clear the start, earlier end", startsOn: cleared, endsOn: sent("2026-11-01"), wantEnd: "2026-11-01", wantCalls: 1},
		{name: "same day", startsOn: sent("2026-12-20"), endsOn: notSent, wantStart: "2026-12-20", wantEnd: "2026-12-20", wantCalls: 1},
		{name: "already read", id: 32, startsOn: notSent, endsOn: sent("2026-12-31"), wantStart: "2026-12-01", wantEnd: "2026-12-31", wantCalls: 1},
		{name: "end before the stored start", startsOn: notSent, endsOn: sent("2026-11-30"), wantMessage: reversed, wantCalls: 1},
		{name: "start after the stored end", startsOn: sent("2026-12-21"), endsOn: notSent, wantMessage: reversed, wantCalls: 1},
		{name: "reversed pair", startsOn: sent("2027-01-02"), endsOn: sent("2027-01-01"), wantMessage: reversed},
		{name: "neither date", wantMessage: "send starts_on, ends_on, or both"},
		{name: "impossible start", startsOn: sent("2026-02-30"), wantMessage: "starts_on must be a date in YYYY-MM-DD format"},
		{name: "empty end", endsOn: sent(""), wantMessage: "ends_on must be a date in YYYY-MM-DD format"},
		{name: "not an admin", caller: member, endsOn: sent("2026-12-31"), wantErr: ErrForbidden},
		{name: "open proposal", id: 40, endsOn: sent("2026-12-31"), wantErr: ErrNotPicked, wantCalls: 1},
		{name: "unknown proposal", id: 99, endsOn: sent("2026-12-31"), wantErr: ErrNotFound, wantCalls: 1},
		{name: "store failure", endsOn: sent("2026-12-31"), storeErr: boom, wantErr: boom, wantCalls: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			caller, id := tt.caller, tt.id
			if caller == (account.Identity{}) {
				caller = admin
			}
			if id == 0 {
				id = 31
			}
			store := withDates(t)
			store.err = tt.storeErr
			before := store.byID[id]

			got, err := NewService(store).SetDates(context.Background(), caller, id, tt.startsOn, tt.endsOn)

			if store.datesCalls != tt.wantCalls {
				t.Errorf("store called %d times, want %d", store.datesCalls, tt.wantCalls)
			}
			if tt.wantErr != nil || tt.wantMessage != "" {
				var verr *ValidationError
				if tt.wantMessage != "" && (!errors.As(err, &verr) || verr.Message != tt.wantMessage) {
					t.Errorf("SetDates() error = %v, want validation error %q", err, tt.wantMessage)
				}
				if tt.wantErr != nil && !errors.Is(err, tt.wantErr) {
					t.Errorf("SetDates() error = %v, want %v", err, tt.wantErr)
				}
				if store.byID[id] != before {
					t.Errorf("proposal changed by a refused edit: %+v", store.byID[id])
				}
				return
			}
			if err != nil {
				t.Fatalf("SetDates() error = %v", err)
			}
			want := before
			want.StartsOn, want.EndsOn = got.StartsOn, got.EndsOn
			if store.byID[id] != want {
				t.Errorf("stored proposal = %+v, want only the dates changed: %+v", store.byID[id], want)
			}
			if start, end := deref(formatDate(got.StartsOn)), deref(formatDate(got.EndsOn)); start != cmp.Or(tt.wantStart, "<nil>") || end != cmp.Or(tt.wantEnd, "<nil>") {
				t.Errorf("dates = %q to %q, want %q to %q", start, end, tt.wantStart, tt.wantEnd)
			}
		})
	}
}

func TestSetDatesRoute(t *testing.T) {
	const (
		invalid   = `"code":"invalid_json"`
		notPicked = `"code":"proposal_not_picked","message":"the club has not started reading this proposal"`
	)
	tests := []struct {
		name       string
		caller     account.Identity // defaults to admin
		id         string           // defaults to 31
		body       string
		storeErr   error
		wantStatus int
		wantBody   []string
	}{
		{name: "both", body: `{"starts_on":"2027-01-01","ends_on":"2027-01-31"}`, wantStatus: http.StatusOK, wantBody: []string{`"id":"31"`, `"status":"currently_reading"`, `"picked_by":"7","picked_at":"2026-11-27T18:00:00Z","starts_on":"2027-01-01","ends_on":"2027-01-31"`}},
		{name: "end only", body: `{"ends_on":"2026-12-31"}`, wantStatus: http.StatusOK, wantBody: []string{`"starts_on":"2026-12-01","ends_on":"2026-12-31"`}},
		{name: "start only", body: `{"starts_on":"2026-12-05"}`, wantStatus: http.StatusOK, wantBody: []string{`"starts_on":"2026-12-05","ends_on":"2026-12-20"`}},
		{name: "null end", body: `{"ends_on":null}`, wantStatus: http.StatusOK, wantBody: []string{`"starts_on":"2026-12-01","ends_on":null`}},
		{name: "null start", body: `{"starts_on":null}`, wantStatus: http.StatusOK, wantBody: []string{`"starts_on":null,"ends_on":"2026-12-20"`}},
		{name: "already read", id: "32", body: `{"ends_on":"2026-12-31"}`, wantStatus: http.StatusOK, wantBody: []string{`"status":"already_read"`, `"starts_on":"2026-12-01","ends_on":"2026-12-31"`}},
		{name: "already equal", body: `{"ends_on":"2026-12-20"}`, wantStatus: http.StatusOK, wantBody: []string{`"ends_on":"2026-12-20"`}},
		{name: "open proposal", id: "40", body: `{"ends_on":"2026-12-31"}`, wantStatus: http.StatusConflict, wantBody: []string{notPicked}},
		{name: "unknown proposal", id: "99", body: `{"ends_on":"2026-12-31"}`, wantStatus: http.StatusNotFound, wantBody: []string{proposalNotFound}},
		{name: "id not a number", id: "abc", body: `not json`, wantStatus: http.StatusNotFound, wantBody: []string{proposalNotFound}},
		{name: "id zero, not an admin", caller: member, id: "0", body: `{}`, wantStatus: http.StatusNotFound, wantBody: []string{proposalNotFound}},
		{name: "not an admin", caller: member, body: `{"ends_on":"2026-12-31"}`, wantStatus: http.StatusForbidden, wantBody: []string{`"code":"forbidden","message":"admin access required"`}},
		{name: "not an admin, unknown id and bad date", caller: member, id: "99", body: `{"ends_on":"x"}`, wantStatus: http.StatusForbidden, wantBody: []string{`"code":"forbidden"`}},
		{name: "not an admin, bad body", caller: member, body: `not json`, wantStatus: http.StatusBadRequest, wantBody: []string{invalid}},
		{name: "empty object", body: `{}`, wantStatus: http.StatusUnprocessableEntity, wantBody: []string{`"code":"validation_failed","message":"send starts_on, ends_on, or both"`}},
		{name: "bad date", body: `{"starts_on":"01-12-2026"}`, wantStatus: http.StatusUnprocessableEntity, wantBody: []string{`"message":"starts_on must be a date in YYYY-MM-DD format"`}},
		{name: "reversed pair, unknown id", id: "99", body: `{"starts_on":"2027-01-02","ends_on":"2027-01-01"}`, wantStatus: http.StatusUnprocessableEntity, wantBody: []string{`"message":"ends_on must not be before starts_on"`}},
		{name: "end before the stored start", body: `{"ends_on":"2026-11-30"}`, wantStatus: http.StatusUnprocessableEntity, wantBody: []string{`"message":"ends_on must not be before starts_on"`}},
		{name: "date as a number", body: `{"ends_on":20261231}`, wantStatus: http.StatusBadRequest, wantBody: []string{invalid}},
		{name: "unknown field", body: `{"ends_on":"2026-12-31","status":"already_read"}`, wantStatus: http.StatusBadRequest, wantBody: []string{invalid}},
		{name: "empty body", body: "", wantStatus: http.StatusBadRequest, wantBody: []string{invalid}},
		{name: "unexpected store error", body: `{"ends_on":null}`, storeErr: errors.New("connection reset"), wantStatus: http.StatusInternalServerError, wantBody: []string{`"code":"internal","message":"internal server error"`}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			caller, id := tt.caller, tt.id
			if caller == (account.Identity{}) {
				caller = admin
			}
			if id == "" {
				id = "31"
			}
			store := withDates(t)
			store.err = tt.storeErr

			w := serve(newTestMux(t, store, withIdentity(caller)), http.MethodPut, "/v1/proposals/"+id+"/dates", tt.body)

			checkResponse(t, w, tt.wantStatus, tt.wantBody)
			if strings.Contains(w.Body.String(), "connection reset") {
				t.Errorf("body leaks the internal error: %s", w.Body.String())
			}
		})
	}
}

func TestSetDatesRouteWithoutIdentity(t *testing.T) {
	store := withDates(t)
	w := serve(newTestMux(t, store, passThrough), http.MethodPut, "/v1/proposals/31/dates", `{"ends_on":null}`)
	checkResponse(t, w, http.StatusInternalServerError, []string{`"code":"internal"`})
	if store.datesCalls != 0 {
		t.Errorf("store called %d times without an identity", store.datesCalls)
	}
}
