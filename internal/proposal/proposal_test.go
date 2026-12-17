package proposal

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

// fakeStore keeps proposals in memory, with one open proposal per book like
// proposals_one_open_per_book. Only books in the books set exist. Votes are a
// set of (proposal, user) pairs; the fake has no removed members, so every
// vote counts.
type fakeStore struct {
	books     map[int64]bool
	open      map[int64]Proposal // by book id
	byID      map[int64]Proposal
	votes     map[[2]int64]bool // {proposal id, user id}
	nextID    int64
	calls     int
	lastPitch *string
	err       error // returned by every call when set

	// Reading starts record which method ran and with what, then answer with
	// startErr, the existing proposal, or a newly picked one. Finish follows
	// the real store's rules on byID, including the date check.
	startErr                                error     // returned by both start methods when set
	existing                                *Proposal // returned with created false when set
	proposalCalls, bookCalls, finishCalls   int
	lastSourceID, lastAdminID, lastFinishBy int64
	lastStartsOn, lastEndsOn                *time.Time

	datesCalls int
}

func newFakeStore(bookIDs ...int64) *fakeStore {
	f := &fakeStore{
		books: map[int64]bool{},
		open:  map[int64]Proposal{},
		byID:  map[int64]Proposal{},
		votes: map[[2]int64]bool{},
	}
	for _, id := range bookIDs {
		f.books[id] = true
	}
	return f
}

// memberName is the display name the fake gives member id.
func memberName(id int64) string { return fmt.Sprintf("Member %d", id) }

// readFor fills the proposer's name and the vote fields the way
// GetProposalWithVotes does.
func (f *fakeStore) readFor(p Proposal, callerID int64) Proposal {
	p.ProposedByName = memberName(p.ProposedBy)
	p.VoteCount = 0
	for k := range f.votes {
		if k[0] == p.ID {
			p.VoteCount++
		}
	}
	p.Voted = f.votes[[2]int64{p.ID, callerID}]
	return p
}

// setStatus moves a proposal to status, as Feature 7 will.
func (f *fakeStore) setStatus(id int64, status string) {
	p := f.byID[id]
	delete(f.open, p.BookID)
	p.Status = status
	f.byID[id] = p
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
		f.votes[[2]int64{p.ID, proposedBy}] = true
		return f.readFor(p, proposedBy), false, nil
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
	f.votes[[2]int64{p.ID, proposedBy}] = true
	return f.readFor(p, proposedBy), true, nil
}

func (f *fakeStore) Get(_ context.Context, id, callerID int64) (Proposal, error) {
	f.calls++
	if f.err != nil {
		return Proposal{}, f.err
	}
	p, ok := f.byID[id]
	if !ok {
		return Proposal{}, ErrNotFound
	}
	return f.readFor(p, callerID), nil
}

func (f *fakeStore) Vote(_ context.Context, proposalID, userID int64) (Proposal, error) {
	return f.setVote(proposalID, userID, true)
}

func (f *fakeStore) Unvote(_ context.Context, proposalID, userID int64) (Proposal, error) {
	return f.setVote(proposalID, userID, false)
}

func (f *fakeStore) setVote(proposalID, userID int64, voted bool) (Proposal, error) {
	f.calls++
	if f.err != nil {
		return Proposal{}, f.err
	}
	p, ok := f.byID[proposalID]
	if !ok {
		return Proposal{}, ErrNotFound
	}
	if p.Status != "reading_proposal" {
		return Proposal{}, ErrVotingClosed
	}
	key := [2]int64{proposalID, userID}
	if voted {
		f.votes[key] = true
	} else {
		delete(f.votes, key)
	}
	return f.readFor(p, userID), nil
}

// Delete follows the real store's rules on byID.
func (f *fakeStore) Delete(_ context.Context, id int64) error {
	f.calls++
	if f.err != nil {
		return f.err
	}
	p, ok := f.byID[id]
	if !ok {
		return ErrNotFound
	}
	if p.Status != "reading_proposal" {
		return ErrAlreadyPicked
	}
	for k := range f.votes {
		if k[0] == id {
			delete(f.votes, k)
		}
	}
	delete(f.open, p.BookID)
	delete(f.byID, id)
	for _, other := range f.byID {
		if other.BookID == p.BookID {
			return nil
		}
	}
	delete(f.books, p.BookID)
	return nil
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
	if again.VoteCount != 2 || !again.Voted {
		t.Errorf("duplicate votes = %d, voted %v; want 2, true (the duplicate counts as a vote)", again.VoteCount, again.Voted)
	}
}

func TestCreateVotes(t *testing.T) {
	store := newFakeStore(1)
	svc := NewService(store)
	ctx := context.Background()

	p, _, err := svc.Create(ctx, 7, 1, "")
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if p.VoteCount != 1 || !p.Voted {
		t.Errorf("new proposal votes = %d, voted %v; want 1, true (the proposer's vote)", p.VoteCount, p.Voted)
	}

	again, created, err := svc.Create(ctx, 7, 1, "")
	if err != nil || created {
		t.Fatalf("proposer re-posting = created %v, error %v; want false, nil", created, err)
	}
	if again.VoteCount != 1 || !again.Voted {
		t.Errorf("proposer re-posting votes = %d, voted %v; want 1, true", again.VoteCount, again.Voted)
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

	got, err := svc.Get(ctx, 7, p.ID)
	if err != nil || got.ID != p.ID {
		t.Fatalf("Get(%d) = %+v, %v; want %+v, nil", p.ID, got, err, p)
	}
	if got.VoteCount != 1 || !got.Voted {
		t.Errorf("Get as proposer: votes = %d, voted %v; want 1, true", got.VoteCount, got.Voted)
	}
	other, err := svc.Get(ctx, 9, p.ID)
	if err != nil || other.VoteCount != 1 || other.Voted {
		t.Errorf("Get as non-voter = %+v, %v; want 1 vote, voted false", other, err)
	}
	if _, err := svc.Get(ctx, 7, p.ID+1); !errors.Is(err, ErrNotFound) {
		t.Errorf("Get(unknown) error = %v, want ErrNotFound", err)
	}
}

func TestVoteAndUnvote(t *testing.T) {
	type step struct {
		unvote    bool
		caller    int64
		wantCount int64
		wantVoted bool
	}
	tests := []struct {
		name  string
		steps []step
	}{
		{name: "vote adds", steps: []step{{caller: 9, wantCount: 2, wantVoted: true}}},
		{name: "vote twice is idempotent", steps: []step{
			{caller: 9, wantCount: 2, wantVoted: true},
			{caller: 9, wantCount: 2, wantVoted: true},
		}},
		{name: "unvote removes", steps: []step{
			{caller: 9, wantCount: 2, wantVoted: true},
			{unvote: true, caller: 9, wantCount: 1, wantVoted: false},
		}},
		{name: "unvote without a vote is idempotent", steps: []step{
			{unvote: true, caller: 9, wantCount: 1, wantVoted: false},
			{unvote: true, caller: 9, wantCount: 1, wantVoted: false},
		}},
		{name: "proposer can unvote to zero", steps: []step{
			{unvote: true, caller: 7, wantCount: 0, wantVoted: false},
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := NewService(newFakeStore(1))
			ctx := context.Background()
			p, _, err := svc.Create(ctx, 7, 1, "")
			if err != nil {
				t.Fatalf("Create() error = %v", err)
			}
			for i, st := range tt.steps {
				op := svc.Vote
				if st.unvote {
					op = svc.Unvote
				}
				got, err := op(ctx, st.caller, p.ID)
				if err != nil {
					t.Fatalf("step %d error = %v", i, err)
				}
				if got.VoteCount != st.wantCount || got.Voted != st.wantVoted {
					t.Errorf("step %d: votes = %d, voted %v; want %d, %v", i, got.VoteCount, got.Voted, st.wantCount, st.wantVoted)
				}
			}
		})
	}
}

func TestVoteErrors(t *testing.T) {
	ctx := context.Background()

	for _, unvote := range []bool{false, true} {
		name := "vote"
		if unvote {
			name = "unvote"
		}
		op := func(svc *Service) func(context.Context, int64, int64) (Proposal, error) {
			if unvote {
				return svc.Unvote
			}
			return svc.Vote
		}
		t.Run(name, func(t *testing.T) {
			store := newFakeStore(1)
			svc := NewService(store)
			p, _, err := svc.Create(ctx, 7, 1, "")
			if err != nil {
				t.Fatalf("Create() error = %v", err)
			}
			store.setStatus(p.ID, "already_read")

			if _, err := op(svc)(ctx, 9, p.ID+1); !errors.Is(err, ErrNotFound) {
				t.Errorf("unknown proposal error = %v, want ErrNotFound", err)
			}
			if _, err := op(svc)(ctx, 7, p.ID); !errors.Is(err, ErrVotingClosed) {
				t.Errorf("closed proposal error = %v, want ErrVotingClosed", err)
			}
			if got, _ := svc.Get(ctx, 7, p.ID); got.VoteCount != 1 || !got.Voted {
				t.Errorf("closed proposal = %d votes, voted %v; want the frozen 1, true", got.VoteCount, got.Voted)
			}

			failing := newFakeStore(1)
			failing.err = errors.New("boom")
			if _, err := op(NewService(failing))(ctx, 7, 1); !errors.Is(err, failing.err) {
				t.Errorf("store failure error = %v, want the wrapped store error", err)
			}
		})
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
