package reading

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/joacoague15/mate-literario-server/internal/account"
)

var (
	admin  = account.Identity{SessionID: 1, UserID: 7, IsAdmin: true}
	member = account.Identity{SessionID: 2, UserID: 8}
)

// fakeStore keeps readings in memory. A start records which method ran and
// with what, then answers with startErr, the existing reading, or a new one.
// Finish follows the real store's rules, including the date check.
type fakeStore struct {
	readings map[int64]Reading
	nextID   int64

	startErr error    // returned by both start methods when set
	existing *Reading // returned with created false when set

	proposalCalls, bookCalls, finishCalls, getCalls int
	lastSourceID, lastAdminID                       int64
	lastStartsOn, lastEndsOn                        *time.Time
}

func newFakeStore() *fakeStore {
	return &fakeStore{readings: map[int64]Reading{}}
}

func (f *fakeStore) start(proposalID, bookID, adminID int64, startsOn, endsOn *time.Time) (Reading, bool, error) {
	f.lastAdminID, f.lastStartsOn, f.lastEndsOn = adminID, startsOn, endsOn
	if f.startErr != nil {
		return Reading{}, false, f.startErr
	}
	if f.existing != nil {
		return *f.existing, false, nil
	}
	f.nextID++
	r := Reading{
		ID:         f.nextID,
		ProposalID: proposalID,
		BookID:     bookID,
		Status:     "currently_reading",
		StartsOn:   startsOn,
		EndsOn:     endsOn,
		CreatedBy:  adminID,
		CreatedAt:  time.Date(2026, 11, 27, 18, 0, 0, 0, time.UTC),
	}
	f.readings[r.ID] = r
	return r, true, nil
}

func (f *fakeStore) StartFromProposal(_ context.Context, proposalID, adminID int64, startsOn, endsOn *time.Time) (Reading, bool, error) {
	f.proposalCalls++
	f.lastSourceID = proposalID
	return f.start(proposalID, 12, adminID, startsOn, endsOn)
}

func (f *fakeStore) StartFromBook(_ context.Context, bookID, adminID int64, startsOn, endsOn *time.Time) (Reading, bool, error) {
	f.bookCalls++
	f.lastSourceID = bookID
	return f.start(5, bookID, adminID, startsOn, endsOn)
}

func (f *fakeStore) Finish(_ context.Context, id int64, endsOn *time.Time) (Reading, error) {
	f.finishCalls++
	r, ok := f.readings[id]
	if !ok {
		return Reading{}, ErrNotFound
	}
	if r.Status == "already_read" {
		return r, nil
	}
	if endsOn != nil {
		if err := checkDateRange(r.StartsOn, endsOn); err != nil {
			return Reading{}, err
		}
		r.EndsOn = endsOn
	}
	r.Status = "already_read"
	f.readings[id] = r
	return r, nil
}

func (f *fakeStore) Get(_ context.Context, id int64) (Reading, error) {
	f.getCalls++
	r, ok := f.readings[id]
	if !ok {
		return Reading{}, ErrNotFound
	}
	return r, nil
}

func ptr(s string) *string { return &s }

func date(t *testing.T, s string) *time.Time {
	t.Helper()
	d, err := time.Parse(time.DateOnly, s)
	if err != nil {
		t.Fatalf("bad test date %q: %v", s, err)
	}
	return &d
}

func sameDate(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Equal(*b)
}

func TestStartRoutesEachSource(t *testing.T) {
	t.Run("proposal", func(t *testing.T) {
		store := newFakeStore()
		r, created, err := NewService(store).Start(context.Background(), admin, StartInput{
			ProposalID: ptr("31"), StartsOn: ptr("2026-12-01"), EndsOn: ptr("2026-12-31"),
		})
		if err != nil || !created {
			t.Fatalf("Start = created %v, err %v; want created, no error", created, err)
		}
		if store.proposalCalls != 1 || store.bookCalls != 0 || store.lastSourceID != 31 {
			t.Errorf("store calls: proposal %d, book %d, id %d; want 1, 0, 31", store.proposalCalls, store.bookCalls, store.lastSourceID)
		}
		if store.lastAdminID != admin.UserID || r.CreatedBy != admin.UserID {
			t.Errorf("admin id = %d, created_by = %d; want the caller %d", store.lastAdminID, r.CreatedBy, admin.UserID)
		}
		if !sameDate(store.lastStartsOn, date(t, "2026-12-01")) || !sameDate(store.lastEndsOn, date(t, "2026-12-31")) {
			t.Errorf("dates = %v, %v; want 2026-12-01, 2026-12-31", store.lastStartsOn, store.lastEndsOn)
		}
	})

	t.Run("book, no dates", func(t *testing.T) {
		store := newFakeStore()
		_, created, err := NewService(store).Start(context.Background(), admin, StartInput{BookID: ptr("12")})
		if err != nil || !created {
			t.Fatalf("Start = created %v, err %v; want created, no error", created, err)
		}
		if store.proposalCalls != 0 || store.bookCalls != 1 || store.lastSourceID != 12 {
			t.Errorf("store calls: proposal %d, book %d, id %d; want 0, 1, 12", store.proposalCalls, store.bookCalls, store.lastSourceID)
		}
		if store.lastStartsOn != nil || store.lastEndsOn != nil {
			t.Errorf("dates = %v, %v; want nil, nil", store.lastStartsOn, store.lastEndsOn)
		}
	})

	t.Run("already the current reading", func(t *testing.T) {
		store := newFakeStore()
		store.existing = &Reading{ID: 4, ProposalID: 31, BookID: 12, Status: "currently_reading"}
		r, created, err := NewService(store).Start(context.Background(), admin, StartInput{ProposalID: ptr("31")})
		if err != nil || created || r.ID != 4 {
			t.Errorf("Start = reading %d, created %v, err %v; want reading 4, not created", r.ID, created, err)
		}
	})
}

func TestStartRejectsBeforeTheStore(t *testing.T) {
	tests := []struct {
		name    string
		caller  account.Identity
		in      StartInput
		wantErr error  // matched with errors.Is when set
		wantMsg string // the ValidationError message otherwise
	}{
		{name: "not an admin", caller: member, in: StartInput{ProposalID: ptr("31")}, wantErr: ErrForbidden},
		{name: "not an admin, invalid body", caller: member, in: StartInput{}, wantErr: ErrForbidden},
		{name: "no source", caller: admin, in: StartInput{}, wantMsg: "send exactly one of proposal_id and book_id"},
		{name: "both sources", caller: admin, in: StartInput{ProposalID: ptr("31"), BookID: ptr("12")}, wantMsg: "send exactly one of proposal_id and book_id"},
		{name: "proposal id not a number", caller: admin, in: StartInput{ProposalID: ptr("abc")}, wantMsg: "proposal_id must be a positive integer id"},
		{name: "proposal id zero", caller: admin, in: StartInput{ProposalID: ptr("0")}, wantMsg: "proposal_id must be a positive integer id"},
		{name: "book id negative", caller: admin, in: StartInput{BookID: ptr("-3")}, wantMsg: "book_id must be a positive integer id"},
		{name: "book id empty", caller: admin, in: StartInput{BookID: ptr("")}, wantMsg: "book_id must be a positive integer id"},
		{name: "starts_on not a date", caller: admin, in: StartInput{BookID: ptr("12"), StartsOn: ptr("01/12/2026")}, wantMsg: "starts_on must be a date in YYYY-MM-DD format"},
		{name: "starts_on impossible day", caller: admin, in: StartInput{BookID: ptr("12"), StartsOn: ptr("2026-02-30")}, wantMsg: "starts_on must be a date in YYYY-MM-DD format"},
		{name: "starts_on year zero", caller: admin, in: StartInput{BookID: ptr("12"), StartsOn: ptr("0000-01-01")}, wantMsg: "starts_on must be a date in YYYY-MM-DD format"},
		{name: "ends_on empty", caller: admin, in: StartInput{BookID: ptr("12"), EndsOn: ptr("")}, wantMsg: "ends_on must be a date in YYYY-MM-DD format"},
		{name: "ends_on with a time", caller: admin, in: StartInput{BookID: ptr("12"), EndsOn: ptr("2026-12-01T00:00:00Z")}, wantMsg: "ends_on must be a date in YYYY-MM-DD format"},
		{name: "ends before it starts", caller: admin, in: StartInput{BookID: ptr("12"), StartsOn: ptr("2026-12-02"), EndsOn: ptr("2026-12-01")}, wantMsg: "ends_on must not be before starts_on"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := newFakeStore()
			_, _, err := NewService(store).Start(context.Background(), tt.caller, tt.in)
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Errorf("err = %v; want %v", err, tt.wantErr)
				}
			} else {
				var verr *ValidationError
				if !errors.As(err, &verr) || verr.Message != tt.wantMsg {
					t.Errorf("err = %v; want validation error %q", err, tt.wantMsg)
				}
			}
			if store.proposalCalls+store.bookCalls != 0 {
				t.Errorf("the store was called for a rejected request")
			}
		})
	}
}

func TestStartKeepsStoreErrors(t *testing.T) {
	for _, want := range []error{ErrProposalNotFound, ErrBookNotFound, ErrProposalNotOpen, ErrReadingInProgress} {
		store := newFakeStore()
		store.startErr = want
		_, _, err := NewService(store).Start(context.Background(), admin, StartInput{ProposalID: ptr("31")})
		if !errors.Is(err, want) {
			t.Errorf("err = %v; want it to wrap %v", err, want)
		}
	}
}

func TestFinish(t *testing.T) {
	newStore := func(t *testing.T) *fakeStore {
		store := newFakeStore()
		store.readings[4] = Reading{ID: 4, ProposalID: 31, BookID: 12, Status: "currently_reading", StartsOn: date(t, "2026-12-01"), EndsOn: date(t, "2026-12-31")}
		return store
	}

	t.Run("not an admin", func(t *testing.T) {
		store := newStore(t)
		_, err := NewService(store).Finish(context.Background(), member, 4, nil)
		if !errors.Is(err, ErrForbidden) || store.finishCalls != 0 {
			t.Errorf("err = %v, store calls = %d; want ErrForbidden and no call", err, store.finishCalls)
		}
	})

	t.Run("malformed ends_on", func(t *testing.T) {
		store := newStore(t)
		_, err := NewService(store).Finish(context.Background(), admin, 4, ptr("tomorrow"))
		var verr *ValidationError
		if !errors.As(err, &verr) || store.finishCalls != 0 {
			t.Errorf("err = %v, store calls = %d; want a validation error and no call", err, store.finishCalls)
		}
	})

	t.Run("without ends_on keeps the stored date", func(t *testing.T) {
		store := newStore(t)
		r, err := NewService(store).Finish(context.Background(), admin, 4, nil)
		if err != nil || r.Status != "already_read" || !sameDate(r.EndsOn, date(t, "2026-12-31")) {
			t.Errorf("Finish = status %q, ends_on %v, err %v; want already_read, 2026-12-31", r.Status, r.EndsOn, err)
		}
	})

	t.Run("with ends_on stores it", func(t *testing.T) {
		store := newStore(t)
		r, err := NewService(store).Finish(context.Background(), admin, 4, ptr("2026-12-20"))
		if err != nil || r.Status != "already_read" || !sameDate(r.EndsOn, date(t, "2026-12-20")) {
			t.Errorf("Finish = status %q, ends_on %v, err %v; want already_read, 2026-12-20", r.Status, r.EndsOn, err)
		}
	})

	t.Run("ends before it starts changes nothing", func(t *testing.T) {
		store := newStore(t)
		_, err := NewService(store).Finish(context.Background(), admin, 4, ptr("2026-11-30"))
		var verr *ValidationError
		if !errors.As(err, &verr) || verr.Message != "ends_on must not be before starts_on" {
			t.Errorf("err = %v; want the date-range validation error", err)
		}
		if got := store.readings[4]; got.Status != "currently_reading" || !sameDate(got.EndsOn, date(t, "2026-12-31")) {
			t.Errorf("reading changed to status %q, ends_on %v", got.Status, got.EndsOn)
		}
	})

	t.Run("finishing again changes nothing", func(t *testing.T) {
		store := newStore(t)
		svc := NewService(store)
		if _, err := svc.Finish(context.Background(), admin, 4, ptr("2026-12-20")); err != nil {
			t.Fatalf("first Finish: %v", err)
		}
		r, err := svc.Finish(context.Background(), admin, 4, ptr("2026-12-25"))
		if err != nil || r.Status != "already_read" || !sameDate(r.EndsOn, date(t, "2026-12-20")) {
			t.Errorf("second Finish = status %q, ends_on %v, err %v; want already_read, 2026-12-20", r.Status, r.EndsOn, err)
		}
	})

	t.Run("unknown reading", func(t *testing.T) {
		_, err := NewService(newStore(t)).Finish(context.Background(), admin, 99, nil)
		if !errors.Is(err, ErrNotFound) {
			t.Errorf("err = %v; want ErrNotFound", err)
		}
	})
}

func TestGet(t *testing.T) {
	store := newFakeStore()
	store.readings[4] = Reading{ID: 4, ProposalID: 31, BookID: 12, Status: "currently_reading"}
	svc := NewService(store)

	if r, err := svc.Get(context.Background(), 4); err != nil || r.ProposalID != 31 {
		t.Errorf("Get(4) = proposal %d, err %v; want proposal 31", r.ProposalID, err)
	}
	if _, err := svc.Get(context.Background(), 99); !errors.Is(err, ErrNotFound) {
		t.Errorf("Get(99) err = %v; want ErrNotFound", err)
	}
}

func TestCheckDateRange(t *testing.T) {
	tests := []struct {
		name         string
		start, end   string // "" means unset
		wantRejected bool
	}{
		{name: "neither set"},
		{name: "only start", start: "2026-12-01"},
		{name: "only end", end: "2026-12-01"},
		{name: "same day", start: "2026-12-01", end: "2026-12-01"},
		{name: "end after start", start: "2026-12-01", end: "2026-12-02"},
		{name: "end before start", start: "2026-12-02", end: "2026-12-01", wantRejected: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var start, end *time.Time
			if tt.start != "" {
				start = date(t, tt.start)
			}
			if tt.end != "" {
				end = date(t, tt.end)
			}
			err := checkDateRange(start, end)
			if (err != nil) != tt.wantRejected {
				t.Errorf("checkDateRange err = %v; want rejected %v", err, tt.wantRejected)
			}
		})
	}
}
