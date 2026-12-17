package proposal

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

// pickedAt is the time the fake gives every pick.
var pickedAt = time.Date(2026, 11, 27, 18, 0, 0, 0, time.UTC)

func (f *fakeStore) start(proposalID, bookID, adminID int64, startsOn, endsOn *time.Time) (Proposal, bool, error) {
	f.lastAdminID, f.lastStartsOn, f.lastEndsOn = adminID, startsOn, endsOn
	if f.startErr != nil {
		return Proposal{}, false, f.startErr
	}
	if f.existing != nil {
		return f.readFor(*f.existing, adminID), false, nil
	}
	at := pickedAt
	p := Proposal{
		ID:         proposalID,
		BookID:     bookID,
		ProposedBy: 3,
		Status:     "currently_reading",
		CreatedAt:  time.Date(2026, 11, 26, 18, 0, 0, 0, time.UTC),
		PickedBy:   &adminID,
		PickedAt:   &at,
		StartsOn:   startsOn,
		EndsOn:     endsOn,
	}
	f.byID[p.ID] = p
	return f.readFor(p, adminID), true, nil
}

func (f *fakeStore) StartFromProposal(_ context.Context, proposalID, adminID int64, startsOn, endsOn *time.Time) (Proposal, bool, error) {
	f.proposalCalls++
	f.lastSourceID = proposalID
	return f.start(proposalID, 12, adminID, startsOn, endsOn)
}

func (f *fakeStore) StartFromBook(_ context.Context, bookID, adminID int64, startsOn, endsOn *time.Time) (Proposal, bool, error) {
	f.bookCalls++
	f.lastSourceID = bookID
	return f.start(5, bookID, adminID, startsOn, endsOn)
}

func (f *fakeStore) Finish(_ context.Context, id, callerID int64, endsOn *time.Time) (Proposal, error) {
	f.finishCalls++
	f.lastFinishBy = callerID
	if f.err != nil {
		return Proposal{}, f.err
	}
	p, ok := f.byID[id]
	if !ok {
		return Proposal{}, ErrNotFound
	}
	switch p.Status {
	case "reading_proposal":
		return Proposal{}, ErrNotPicked
	case "already_read":
		return f.readFor(p, callerID), nil
	}
	if err := checkDateRange(p.StartsOn, endsOn); err != nil {
		return Proposal{}, err
	}
	if endsOn != nil {
		p.EndsOn = endsOn
	}
	p.Status = "already_read"
	f.byID[id] = p
	return f.readFor(p, callerID), nil
}

// SetDates follows the real store's rules on byID.
func (f *fakeStore) SetDates(_ context.Context, id, callerID int64, startsOn, endsOn Edit[time.Time]) (Proposal, error) {
	f.datesCalls++
	if f.err != nil {
		return Proposal{}, f.err
	}
	p, ok := f.byID[id]
	if !ok {
		return Proposal{}, ErrNotFound
	}
	if p.Status == "reading_proposal" {
		return Proposal{}, ErrNotPicked
	}
	start, end, err := editDates(p.StartsOn, p.EndsOn, startsOn, endsOn)
	if err != nil {
		return Proposal{}, err
	}
	p.StartsOn, p.EndsOn = start, end
	f.byID[id] = p
	return f.readFor(p, callerID), nil
}

// withPicked adds proposal 31 of book 12, picked by admin 7, to store.
func withPicked(t *testing.T, store *fakeStore, startsOn, endsOn string) *fakeStore {
	t.Helper()
	by, at := admin.UserID, pickedAt
	p := Proposal{ID: 31, BookID: 12, ProposedBy: 3, Status: "currently_reading", PickedBy: &by, PickedAt: &at}
	if startsOn != "" {
		p.StartsOn = date(t, startsOn)
	}
	if endsOn != "" {
		p.EndsOn = date(t, endsOn)
	}
	store.byID[p.ID] = p
	return store
}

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
		p, created, err := NewService(store).Start(context.Background(), admin, StartInput{
			ProposalID: ptr("31"), StartsOn: ptr("2026-12-01"), EndsOn: ptr("2026-12-31"),
		})
		if err != nil || !created {
			t.Fatalf("Start = created %v, err %v; want created, no error", created, err)
		}
		if store.proposalCalls != 1 || store.bookCalls != 0 || store.lastSourceID != 31 {
			t.Errorf("store calls: proposal %d, book %d, id %d; want 1, 0, 31", store.proposalCalls, store.bookCalls, store.lastSourceID)
		}
		if store.lastAdminID != admin.UserID || p.PickedBy == nil || *p.PickedBy != admin.UserID {
			t.Errorf("admin id = %d, picked_by = %v; want the caller %d", store.lastAdminID, p.PickedBy, admin.UserID)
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
		store.existing = &Proposal{ID: 31, BookID: 12, Status: "currently_reading"}
		p, created, err := NewService(store).Start(context.Background(), admin, StartInput{ProposalID: ptr("31")})
		if err != nil || created || p.ID != 31 {
			t.Errorf("Start = proposal %d, created %v, err %v; want proposal 31, not created", p.ID, created, err)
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
	for _, want := range []error{ErrNotFound, ErrBookNotFound, ErrProposalNotOpen, ErrReadingInProgress} {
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
		return withPicked(t, newFakeStore(), "2026-12-01", "2026-12-31")
	}

	t.Run("not an admin", func(t *testing.T) {
		store := newStore(t)
		_, err := NewService(store).Finish(context.Background(), member, 31, nil)
		if !errors.Is(err, ErrForbidden) || store.finishCalls != 0 {
			t.Errorf("err = %v, store calls = %d; want ErrForbidden and no call", err, store.finishCalls)
		}
	})

	t.Run("malformed ends_on", func(t *testing.T) {
		store := newStore(t)
		_, err := NewService(store).Finish(context.Background(), admin, 31, ptr("tomorrow"))
		var verr *ValidationError
		if !errors.As(err, &verr) || store.finishCalls != 0 {
			t.Errorf("err = %v, store calls = %d; want a validation error and no call", err, store.finishCalls)
		}
	})

	t.Run("without ends_on keeps the stored date", func(t *testing.T) {
		store := newStore(t)
		p, err := NewService(store).Finish(context.Background(), admin, 31, nil)
		if err != nil || p.Status != "already_read" || !sameDate(p.EndsOn, date(t, "2026-12-31")) {
			t.Errorf("Finish = status %q, ends_on %v, err %v; want already_read, 2026-12-31", p.Status, p.EndsOn, err)
		}
		if store.lastFinishBy != admin.UserID {
			t.Errorf("store read the proposal for %d; want the caller %d", store.lastFinishBy, admin.UserID)
		}
	})

	t.Run("with ends_on stores it", func(t *testing.T) {
		store := newStore(t)
		p, err := NewService(store).Finish(context.Background(), admin, 31, ptr("2026-12-20"))
		if err != nil || p.Status != "already_read" || !sameDate(p.EndsOn, date(t, "2026-12-20")) {
			t.Errorf("Finish = status %q, ends_on %v, err %v; want already_read, 2026-12-20", p.Status, p.EndsOn, err)
		}
	})

	t.Run("ends before it starts changes nothing", func(t *testing.T) {
		store := newStore(t)
		_, err := NewService(store).Finish(context.Background(), admin, 31, ptr("2026-11-30"))
		var verr *ValidationError
		if !errors.As(err, &verr) || verr.Message != "ends_on must not be before starts_on" {
			t.Errorf("err = %v; want the date-range validation error", err)
		}
		if got := store.byID[31]; got.Status != "currently_reading" || !sameDate(got.EndsOn, date(t, "2026-12-31")) {
			t.Errorf("proposal changed to status %q, ends_on %v", got.Status, got.EndsOn)
		}
	})

	t.Run("finishing again changes nothing", func(t *testing.T) {
		store := newStore(t)
		svc := NewService(store)
		if _, err := svc.Finish(context.Background(), admin, 31, ptr("2026-12-20")); err != nil {
			t.Fatalf("first Finish: %v", err)
		}
		p, err := svc.Finish(context.Background(), admin, 31, ptr("2026-12-25"))
		if err != nil || p.Status != "already_read" || !sameDate(p.EndsOn, date(t, "2026-12-20")) {
			t.Errorf("second Finish = status %q, ends_on %v, err %v; want already_read, 2026-12-20", p.Status, p.EndsOn, err)
		}
	})

	t.Run("not picked yet", func(t *testing.T) {
		store := newStore(t)
		store.byID[40] = Proposal{ID: 40, BookID: 9, ProposedBy: 3, Status: "reading_proposal"}
		_, err := NewService(store).Finish(context.Background(), admin, 40, nil)
		if !errors.Is(err, ErrNotPicked) {
			t.Errorf("err = %v; want ErrNotPicked", err)
		}
	})

	t.Run("unknown proposal", func(t *testing.T) {
		_, err := NewService(newStore(t)).Finish(context.Background(), admin, 99, nil)
		if !errors.Is(err, ErrNotFound) {
			t.Errorf("err = %v; want ErrNotFound", err)
		}
	})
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
