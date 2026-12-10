package attendance

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"testing"
	"time"

	"github.com/joacoague15/mate-literario-server/internal/account"
)

var (
	admin  = account.Identity{SessionID: 1, UserID: 1, IsAdmin: true}
	member = account.Identity{SessionID: 2, UserID: 7}

	confirmedAt = time.Date(2026, 12, 10, 23, 30, 0, 0, time.UTC)
)

// fakeStore keeps attendances in memory. Proposal 4 is picked and proposal 5
// is still reading_proposal; users 1, 7 and 8 are active members; anything
// else is missing. err, when set, fails every call. It does not model XP.
type fakeStore struct {
	attendances []Attendance
	nextID      int64
	err         error
	calls       int
}

const (
	pickedProposal   = 4
	unpickedProposal = 5
)

func proposalExists(id int64) bool { return id == pickedProposal || id == unpickedProposal }

// memberName is the display name the fake gives member id.
func memberName(id int64) string { return fmt.Sprintf("Member %d", id) }

func activeMember(userID int64) bool { return userID == 1 || userID == 7 || userID == 8 }

func (f *fakeStore) Confirm(_ context.Context, proposalID, userID, adminID int64) (Attendance, error) {
	f.calls++
	if f.err != nil {
		return Attendance{}, f.err
	}
	if !proposalExists(proposalID) {
		return Attendance{}, ErrProposalNotFound
	}
	if !activeMember(userID) {
		return Attendance{}, ErrMemberNotFound
	}
	if proposalID == unpickedProposal {
		return Attendance{}, ErrProposalNotPicked
	}
	for _, a := range f.attendances {
		if a.UserID == userID {
			return a, nil
		}
	}
	f.nextID++
	a := Attendance{ID: f.nextID, ProposalID: proposalID, UserID: userID, UserName: memberName(userID), ConfirmedBy: adminID, ConfirmedAt: confirmedAt}
	f.attendances = append(f.attendances, a)
	return a, nil
}

func (f *fakeStore) Unconfirm(_ context.Context, proposalID, userID int64) error {
	f.calls++
	if f.err != nil {
		return f.err
	}
	if !proposalExists(proposalID) {
		return ErrProposalNotFound
	}
	for i, a := range f.attendances {
		if a.UserID == userID {
			f.attendances = append(f.attendances[:i], f.attendances[i+1:]...)
			break
		}
	}
	return nil
}

func (f *fakeStore) List(_ context.Context, proposalID int64) ([]Attendance, error) {
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	if !proposalExists(proposalID) {
		return nil, ErrProposalNotFound
	}
	out := []Attendance{}
	for _, a := range f.attendances {
		if a.ProposalID == proposalID {
			out = append(out, a)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].UserID < out[j].UserID })
	return out, nil
}

func TestWritesRequireAdmin(t *testing.T) {
	store := &fakeStore{}
	svc := NewService(store)

	if _, err := svc.Confirm(context.Background(), member, pickedProposal, 7); !errors.Is(err, ErrForbidden) {
		t.Errorf("Confirm() error = %v, want ErrForbidden", err)
	}
	if err := svc.Unconfirm(context.Background(), member, pickedProposal, 7); !errors.Is(err, ErrForbidden) {
		t.Errorf("Unconfirm() error = %v, want ErrForbidden", err)
	}
	if store.calls != 0 {
		t.Errorf("store called %d times for a non-admin", store.calls)
	}
}

func TestConfirm(t *testing.T) {
	ctx := context.Background()
	svc := NewService(&fakeStore{})

	first, err := svc.Confirm(ctx, admin, pickedProposal, 7)
	if err != nil {
		t.Fatalf("Confirm() error = %v", err)
	}
	if first.ProposalID != pickedProposal || first.UserID != 7 || first.ConfirmedBy != admin.UserID {
		t.Errorf("attendance = %+v, want proposal %d, user 7, confirmed by %d", first, pickedProposal, admin.UserID)
	}

	// A second admin confirming again changes nothing.
	other := account.Identity{SessionID: 3, UserID: 8, IsAdmin: true}
	again, err := svc.Confirm(ctx, other, pickedProposal, 7)
	if err != nil {
		t.Fatalf("second Confirm() error = %v", err)
	}
	if again != first {
		t.Errorf("second Confirm() = %+v, want the first attendance %+v unchanged", again, first)
	}

	// An admin may confirm themselves.
	if self, err := svc.Confirm(ctx, admin, pickedProposal, admin.UserID); err != nil || self.UserID != admin.UserID {
		t.Errorf("self Confirm() = %+v, %v, want the admin's own attendance", self, err)
	}
}

func TestUnconfirm(t *testing.T) {
	ctx := context.Background()
	store := &fakeStore{}
	svc := NewService(store)

	if err := svc.Unconfirm(ctx, admin, pickedProposal, 7); err != nil {
		t.Errorf("Unconfirm() without an attendance error = %v, want nil", err)
	}

	first, err := svc.Confirm(ctx, admin, pickedProposal, 7)
	if err != nil {
		t.Fatalf("Confirm() error = %v", err)
	}
	if err := svc.Unconfirm(ctx, admin, pickedProposal, 7); err != nil {
		t.Fatalf("Unconfirm() error = %v", err)
	}
	if list, err := svc.List(ctx, pickedProposal); err != nil || len(list) != 0 {
		t.Errorf("List() after Unconfirm = %+v, %v, want empty", list, err)
	}
	if err := svc.Unconfirm(ctx, admin, pickedProposal, 7); err != nil {
		t.Errorf("repeated Unconfirm() error = %v, want nil", err)
	}

	second, err := svc.Confirm(ctx, admin, pickedProposal, 7)
	if err != nil {
		t.Fatalf("Confirm() after Unconfirm error = %v", err)
	}
	if second.ID == first.ID {
		t.Errorf("re-confirmed attendance id = %d, want a new id", second.ID)
	}
}

func TestListOrder(t *testing.T) {
	ctx := context.Background()
	svc := NewService(&fakeStore{})
	for _, userID := range []int64{8, 1, 7} {
		if _, err := svc.Confirm(ctx, admin, pickedProposal, userID); err != nil {
			t.Fatalf("Confirm(%d) error = %v", userID, err)
		}
	}

	list, err := svc.List(ctx, pickedProposal)
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if len(list) != 3 || list[0].UserID != 1 || list[1].UserID != 7 || list[2].UserID != 8 {
		t.Errorf("List() = %+v, want users 1, 7, 8 in order", list)
	}
}

func TestStoreErrorsPassThrough(t *testing.T) {
	ctx := context.Background()
	store := &fakeStore{}
	svc := NewService(store)

	tests := []struct {
		name string
		call func() error
		want error
	}{
		{"confirm on unknown proposal", func() error { _, err := svc.Confirm(ctx, admin, 99, 7); return err }, ErrProposalNotFound},
		{"confirm on unpicked proposal", func() error { _, err := svc.Confirm(ctx, admin, unpickedProposal, 7); return err }, ErrProposalNotPicked},
		{"confirm unknown member", func() error { _, err := svc.Confirm(ctx, admin, pickedProposal, 99); return err }, ErrMemberNotFound},
		{"unconfirm on unknown proposal", func() error { return svc.Unconfirm(ctx, admin, 99, 7) }, ErrProposalNotFound},
		{"list unknown proposal", func() error { _, err := svc.List(ctx, 99); return err }, ErrProposalNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.call(); !errors.Is(err, tt.want) {
				t.Errorf("error = %v, want %v", err, tt.want)
			}
		})
	}

	t.Run("unexpected error", func(t *testing.T) {
		store.err = context.DeadlineExceeded
		for name, call := range map[string]func() error{
			"Confirm":   func() error { _, err := svc.Confirm(ctx, admin, pickedProposal, 7); return err },
			"Unconfirm": func() error { return svc.Unconfirm(ctx, admin, pickedProposal, 7) },
			"List":      func() error { _, err := svc.List(ctx, pickedProposal); return err },
		} {
			if err := call(); !errors.Is(err, context.DeadlineExceeded) {
				t.Errorf("%s() error = %v, want it to wrap the store error", name, err)
			}
		}
	})
}

func TestListAnyMemberAndUnpicked(t *testing.T) {
	ctx := context.Background()
	store := &fakeStore{}
	svc := NewService(store)
	if _, err := svc.Confirm(ctx, admin, pickedProposal, 7); err != nil {
		t.Fatalf("Confirm() error = %v", err)
	}

	if list, err := svc.List(ctx, pickedProposal); err != nil || len(list) != 1 {
		t.Errorf("List() as any caller = %+v, %v, want one attendance", list, err)
	}
	if list, err := svc.List(ctx, unpickedProposal); err != nil || len(list) != 0 {
		t.Errorf("List() of an unpicked proposal = %+v, %v, want empty", list, err)
	}
	if err := svc.Unconfirm(ctx, admin, unpickedProposal, 7); err != nil {
		t.Errorf("Unconfirm() on an unpicked proposal error = %v, want nil", err)
	}
}
