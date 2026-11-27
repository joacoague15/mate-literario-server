package proposal

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// fakeStore keeps proposals in memory, with one open proposal per book like
// proposals_one_open_per_book. Only books in the books set exist.
type fakeStore struct {
	books     map[int64]bool
	open      map[int64]Proposal // by book id
	byID      map[int64]Proposal
	nextID    int64
	calls     int
	lastPitch *string
	err       error // returned by every call when set
}

func newFakeStore(bookIDs ...int64) *fakeStore {
	f := &fakeStore{books: map[int64]bool{}, open: map[int64]Proposal{}, byID: map[int64]Proposal{}}
	for _, id := range bookIDs {
		f.books[id] = true
	}
	return f
}

func (f *fakeStore) FindOrCreate(_ context.Context, bookID, proposedBy int64, pitch *string) (Proposal, bool, error) {
	f.calls++
	f.lastPitch = pitch
	if f.err != nil {
		return Proposal{}, false, f.err
	}
	if !f.books[bookID] {
		return Proposal{}, false, ErrBookNotFound
	}
	if p, ok := f.open[bookID]; ok {
		return p, false, nil
	}
	f.nextID++
	p := Proposal{
		ID:         f.nextID,
		BookID:     bookID,
		ProposedBy: proposedBy,
		Status:     "reading_proposal",
		Pitch:      pitch,
		CreatedAt:  time.Date(2026, 11, 26, 18, 0, 0, 0, time.UTC),
	}
	f.open[bookID] = p
	f.byID[p.ID] = p
	return p, true, nil
}

func (f *fakeStore) Get(_ context.Context, id int64) (Proposal, error) {
	f.calls++
	if f.err != nil {
		return Proposal{}, f.err
	}
	p, ok := f.byID[id]
	if !ok {
		return Proposal{}, ErrNotFound
	}
	return p, nil
}

func TestCreatePitch(t *testing.T) {
	atLimit := strings.Repeat("a", maxPitchRunes)
	multibyteAtLimit := strings.Repeat("ñ", maxPitchRunes)

	tests := []struct {
		name      string
		pitch     string
		wantPitch *string // stored pitch when valid
		wantMsg   string  // non-empty means a ValidationError
	}{
		{name: "empty", pitch: "", wantPitch: nil},
		{name: "whitespace only", pitch: " \t\n ", wantPitch: nil},
		{name: "trimmed", pitch: "  Read it in any order.\n", wantPitch: ptr("Read it in any order.")},
		{name: "at limit", pitch: atLimit, wantPitch: &atLimit},
		{name: "multibyte at limit", pitch: multibyteAtLimit, wantPitch: &multibyteAtLimit},
		{name: "limit counts after trimming", pitch: "  " + atLimit + "  ", wantPitch: &atLimit},
		{name: "over limit", pitch: atLimit + "a", wantMsg: "pitch must be at most 1000 characters"},
		{name: "multibyte over limit", pitch: multibyteAtLimit + "ñ", wantMsg: "pitch must be at most 1000 characters"},
		{name: "NUL", pitch: "Ray\x00uela", wantMsg: "pitch must not contain NUL characters"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := newFakeStore(1)
			svc := NewService(store)

			p, created, err := svc.Create(context.Background(), 7, 1, tt.pitch)

			if tt.wantMsg != "" {
				var verr *ValidationError
				if !errors.As(err, &verr) {
					t.Fatalf("Create() error = %v, want a ValidationError", err)
				}
				if verr.Field != "pitch" || verr.Message != tt.wantMsg {
					t.Errorf("ValidationError = %+v, want pitch / %q", verr, tt.wantMsg)
				}
				if store.calls != 0 {
					t.Errorf("store called %d times for invalid input", store.calls)
				}
				return
			}
			if err != nil {
				t.Fatalf("Create() error = %v, want nil", err)
			}
			if !created {
				t.Error("created = false for a new proposal, want true")
			}
			if !equalPitch(store.lastPitch, tt.wantPitch) {
				t.Errorf("store got pitch %v, want %v", deref(store.lastPitch), deref(tt.wantPitch))
			}
			if p.ProposedBy != 7 || p.BookID != 1 || p.Status != "reading_proposal" {
				t.Errorf("proposal = %+v, want book 1 proposed by caller 7 in reading_proposal", p)
			}
		})
	}
}

func TestCreateDuplicateKeepsOriginal(t *testing.T) {
	store := newFakeStore(1)
	svc := NewService(store)
	ctx := context.Background()

	first, created, err := svc.Create(ctx, 7, 1, "First pitch")
	if err != nil || !created {
		t.Fatalf("Create() = created %v, error %v; want created, nil", created, err)
	}

	again, created, err := svc.Create(ctx, 9, 1, "Another pitch")
	if err != nil {
		t.Fatalf("Create() duplicate error = %v", err)
	}
	if created {
		t.Error("created = true for a duplicate, want false")
	}
	if again.ID != first.ID || again.ProposedBy != 7 || deref(again.Pitch) != "First pitch" {
		t.Errorf("duplicate returned %+v, want the original proposal by 7 with its pitch", again)
	}
}

func TestCreateErrors(t *testing.T) {
	ctx := context.Background()

	if _, _, err := NewService(newFakeStore()).Create(ctx, 7, 1, ""); !errors.Is(err, ErrBookNotFound) {
		t.Errorf("Create(unknown book) error = %v, want ErrBookNotFound", err)
	}

	store := newFakeStore(1)
	store.err = errors.New("boom")
	_, _, err := NewService(store).Create(ctx, 7, 1, "")
	var verr *ValidationError
	if err == nil || errors.As(err, &verr) || !errors.Is(err, store.err) {
		t.Errorf("Create() error = %v, want the wrapped store error", err)
	}
}

func TestGet(t *testing.T) {
	store := newFakeStore(1)
	svc := NewService(store)
	ctx := context.Background()
	p, _, err := svc.Create(ctx, 7, 1, "")
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}

	got, err := svc.Get(ctx, p.ID)
	if err != nil || got.ID != p.ID {
		t.Fatalf("Get(%d) = %+v, %v; want %+v, nil", p.ID, got, err, p)
	}
	if _, err := svc.Get(ctx, p.ID+1); !errors.Is(err, ErrNotFound) {
		t.Errorf("Get(unknown) error = %v, want ErrNotFound", err)
	}
}

func ptr(s string) *string { return &s }

func deref(s *string) string {
	if s == nil {
		return "<nil>"
	}
	return *s
}

func equalPitch(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}
