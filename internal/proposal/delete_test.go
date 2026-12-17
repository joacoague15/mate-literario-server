package proposal

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/joacoague15/mate-literario-server/internal/account"
)

// withDeletable returns a store with proposal 1 open (book 12, by member 7,
// two votes), 31 currently_reading, and 32 already_read.
func withDeletable(t *testing.T) *fakeStore {
	t.Helper()
	store := withPicked(t, newFakeStore(12), "", "")
	store.byID[31] = Proposal{ID: 31, BookID: 13, ProposedBy: 3, Status: "currently_reading"}
	store.byID[32] = Proposal{ID: 32, BookID: 14, ProposedBy: 3, Status: "already_read"}
	svc := NewService(store)
	if _, _, err := svc.Create(context.Background(), 7, 12, ""); err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if _, err := svc.Vote(context.Background(), 9, 1); err != nil {
		t.Fatalf("Vote() error = %v", err)
	}
	store.calls = 0
	return store
}

func TestDelete(t *testing.T) {
	boom := errors.New("boom")
	tests := []struct {
		name      string
		caller    account.Identity
		id        int64
		storeErr  error
		wantErr   error
		wantCalls int
	}{
		{name: "open proposal", caller: admin, id: 1, wantCalls: 1},
		{name: "not an admin", caller: member, id: 1, wantErr: ErrForbidden, wantCalls: 0},
		{name: "unknown proposal", caller: admin, id: 99, wantErr: ErrNotFound, wantCalls: 1},
		{name: "currently reading", caller: admin, id: 31, wantErr: ErrAlreadyPicked, wantCalls: 1},
		{name: "already read", caller: admin, id: 32, wantErr: ErrAlreadyPicked, wantCalls: 1},
		{name: "store failure", caller: admin, id: 1, storeErr: boom, wantErr: boom, wantCalls: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := withDeletable(t)
			store.err = tt.storeErr

			err := NewService(store).Delete(context.Background(), tt.caller, tt.id)

			if !errors.Is(err, tt.wantErr) {
				t.Errorf("Delete() error = %v, want %v", err, tt.wantErr)
			}
			if store.calls != tt.wantCalls {
				t.Errorf("store called %d times, want %d", store.calls, tt.wantCalls)
			}
			if _, kept := store.byID[1]; kept != (tt.wantErr != nil) {
				t.Errorf("open proposal kept = %v after error %v", kept, err)
			}
		})
	}
}

func TestDeleteRoute(t *testing.T) {
	const (
		forbidden = `"code":"forbidden","message":"admin access required"`
		picked    = `"code":"proposal_already_picked","message":"the club has already picked this proposal"`
	)
	tests := []struct {
		name       string
		caller     account.Identity
		id         string
		storeErr   error
		wantStatus int
		wantBody   string
	}{
		{name: "open proposal", caller: admin, id: "1", wantStatus: http.StatusNoContent},
		{name: "not an admin", caller: member, id: "1", wantStatus: http.StatusForbidden, wantBody: forbidden},
		{name: "not an admin, unknown id", caller: member, id: "99", wantStatus: http.StatusForbidden, wantBody: forbidden},
		{name: "not an admin, malformed id", caller: member, id: "abc", wantStatus: http.StatusNotFound, wantBody: proposalNotFound},
		{name: "unknown id", caller: admin, id: "99", wantStatus: http.StatusNotFound, wantBody: proposalNotFound},
		{name: "id zero", caller: admin, id: "0", wantStatus: http.StatusNotFound, wantBody: proposalNotFound},
		{name: "id negative", caller: admin, id: "-1", wantStatus: http.StatusNotFound, wantBody: proposalNotFound},
		{name: "id overflow", caller: admin, id: "99999999999999999999", wantStatus: http.StatusNotFound, wantBody: proposalNotFound},
		{name: "currently reading", caller: admin, id: "31", wantStatus: http.StatusConflict, wantBody: picked},
		{name: "already read", caller: admin, id: "32", wantStatus: http.StatusConflict, wantBody: picked},
		{name: "unexpected store error", caller: admin, id: "1", storeErr: errors.New("connection reset"), wantStatus: http.StatusInternalServerError, wantBody: `"code":"internal","message":"internal server error"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := withDeletable(t)
			store.err = tt.storeErr

			w := serve(newTestMux(t, store, withIdentity(tt.caller)), http.MethodDelete, "/v1/proposals/"+tt.id, "")

			checkResponse(t, w, tt.wantStatus, []string{tt.wantBody})
			if tt.wantStatus == http.StatusNoContent && w.Body.Len() != 0 {
				t.Errorf("body = %s, want none", w.Body.String())
			}
			if strings.Contains(w.Body.String(), "connection reset") {
				t.Errorf("body leaks the internal error: %s", w.Body.String())
			}
		})
	}
}

// TestDeleteRouteRemovesBook checks a repeated delete and that the book went
// with its only proposal.
func TestDeleteRouteRemovesBook(t *testing.T) {
	mux := newTestMux(t, withDeletable(t), withIdentity(admin))

	checkResponse(t, serve(mux, http.MethodDelete, "/v1/proposals/1", ""), http.StatusNoContent, nil)
	checkResponse(t, serve(mux, http.MethodDelete, "/v1/proposals/1", ""), http.StatusNotFound, []string{proposalNotFound})
	checkResponse(t, serve(mux, http.MethodGet, "/v1/proposals/1", ""), http.StatusNotFound, []string{proposalNotFound})
	checkResponse(t, serve(mux, http.MethodPost, "/v1/books/12/proposals", `{}`), http.StatusNotFound, []string{bookNotFound})
}
