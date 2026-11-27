package library

import (
	"context"
	"errors"
	"testing"
)

// fakeStore returns a fixed list and records the last call.
type fakeStore struct {
	entries []Entry
	err     error

	calls    int
	status   string
	callerID int64
	beforeID int64
	limit    int32
}

func (f *fakeStore) List(_ context.Context, status string, callerID, beforeID int64, limit int32) ([]Entry, error) {
	f.calls++
	f.status, f.callerID, f.beforeID, f.limit = status, callerID, beforeID, limit
	if f.err != nil {
		return nil, f.err
	}
	if int(limit) < len(f.entries) {
		return f.entries[:limit], nil
	}
	return f.entries, nil
}

// entriesDesc returns n proposed entries with proposal ids n..1, newest first.
func entriesDesc(n int) []Entry {
	entries := make([]Entry, n)
	for i := range entries {
		id := int64(n - i)
		entries[i] = Entry{
			Book:     Book{ID: id + 100},
			Proposal: Proposal{ID: id, Status: StatusReadingProposal},
		}
	}
	return entries
}

func TestListPassesParameters(t *testing.T) {
	tests := []struct {
		name         string
		status       string
		limit        string
		cursor       string
		wantBeforeID int64
		wantLimit    int32 // what the store is asked for: the page limit + 1
	}{
		{name: "proposed, defaults", status: StatusReadingProposal, wantLimit: 51},
		{name: "currently reading", status: StatusCurrentlyReading, wantLimit: 51},
		{name: "already read", status: StatusAlreadyRead, wantLimit: 51},
		{name: "smallest limit", status: StatusAlreadyRead, limit: "1", wantLimit: 2},
		{name: "largest limit", status: StatusAlreadyRead, limit: "100", wantLimit: 101},
		{name: "cursor", status: StatusAlreadyRead, cursor: "57", wantBeforeID: 57, wantLimit: 51},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := &fakeStore{}

			if _, err := NewService(store).List(context.Background(), 7, tt.status, tt.limit, tt.cursor); err != nil {
				t.Fatalf("List() error = %v", err)
			}

			if store.status != tt.status || store.callerID != 7 || store.beforeID != tt.wantBeforeID || store.limit != tt.wantLimit {
				t.Errorf("store got status=%q caller=%d before=%d limit=%d, want status=%q caller=7 before=%d limit=%d",
					store.status, store.callerID, store.beforeID, store.limit, tt.status, tt.wantBeforeID, tt.wantLimit)
			}
		})
	}
}

func TestListRejectsBadParameters(t *testing.T) {
	tests := []struct {
		name      string
		status    string
		limit     string
		cursor    string
		wantField string
	}{
		{name: "missing status", wantField: "status"},
		{name: "unknown status", status: "read", wantField: "status"},
		{name: "status in another case", status: "Already_Read", wantField: "status"},
		{name: "limit zero", status: StatusAlreadyRead, limit: "0", wantField: "limit"},
		{name: "limit above max", status: StatusAlreadyRead, limit: "101", wantField: "limit"},
		{name: "limit negative", status: StatusAlreadyRead, limit: "-1", wantField: "limit"},
		{name: "limit not a number", status: StatusAlreadyRead, limit: "ten", wantField: "limit"},
		{name: "cursor zero", status: StatusAlreadyRead, cursor: "0", wantField: "cursor"},
		{name: "cursor negative", status: StatusAlreadyRead, cursor: "-5", wantField: "cursor"},
		{name: "cursor not a number", status: StatusAlreadyRead, cursor: "abc", wantField: "cursor"},
		{name: "cursor overflows int64", status: StatusAlreadyRead, cursor: "99999999999999999999", wantField: "cursor"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := &fakeStore{}

			_, err := NewService(store).List(context.Background(), 7, tt.status, tt.limit, tt.cursor)

			var verr *ValidationError
			if !errors.As(err, &verr) {
				t.Fatalf("List() error = %v, want a ValidationError", err)
			}
			if verr.Field != tt.wantField {
				t.Errorf("Field = %q, want %q", verr.Field, tt.wantField)
			}
			if store.calls != 0 {
				t.Errorf("store called %d times for invalid input", store.calls)
			}
		})
	}
}

func TestListPaging(t *testing.T) {
	tests := []struct {
		name       string
		stored     int
		limit      string
		wantLen    int
		wantCursor string
	}{
		{name: "empty", stored: 0, limit: "2", wantLen: 0},
		{name: "fewer than limit", stored: 1, limit: "2", wantLen: 1},
		{name: "exactly limit", stored: 2, limit: "2", wantLen: 2},
		// Ids are 3, 2, 1; the page holds 3 and 2, so the cursor is 2.
		{name: "one more than limit", stored: 3, limit: "2", wantLen: 2, wantCursor: "2"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := &fakeStore{entries: entriesDesc(tt.stored)}

			page, err := NewService(store).List(context.Background(), 7, StatusReadingProposal, tt.limit, "")
			if err != nil {
				t.Fatalf("List() error = %v", err)
			}

			if len(page.Entries) != tt.wantLen {
				t.Errorf("len(Entries) = %d, want %d", len(page.Entries), tt.wantLen)
			}
			if page.NextCursor != tt.wantCursor {
				t.Errorf("NextCursor = %q, want %q", page.NextCursor, tt.wantCursor)
			}
		})
	}
}

func TestListStoreError(t *testing.T) {
	store := &fakeStore{err: context.DeadlineExceeded}

	_, err := NewService(store).List(context.Background(), 7, StatusAlreadyRead, "", "")

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("List() error = %v, want it to wrap the store error", err)
	}
	var verr *ValidationError
	if errors.As(err, &verr) {
		t.Errorf("List() error = %v, want no ValidationError for a store failure", err)
	}
}
