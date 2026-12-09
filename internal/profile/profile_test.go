package profile

import (
	"context"
	"errors"
	"testing"
)

// fakeStore serves fixed profiles by user id. err, when set, fails every call.
type fakeStore struct {
	profiles map[int64]Profile
	err      error
	calls    int
}

func (f *fakeStore) Get(_ context.Context, userID int64) (Profile, error) {
	f.calls++
	if f.err != nil {
		return Profile{}, f.err
	}
	p, ok := f.profiles[userID]
	if !ok {
		return Profile{}, ErrNotFound
	}
	return p, nil
}

func newFakeStore() *fakeStore {
	return &fakeStore{profiles: map[int64]Profile{
		7: {UserID: 7, DisplayName: "Ana", MeetingsAttended: 3, BooksRated: 5, TotalXP: 34},
		8: {UserID: 8, DisplayName: "Beto"},
	}}
}

func TestGetDerivesLevel(t *testing.T) {
	tests := []struct {
		name      string
		userID    int64
		wantXP    int64
		wantLevel int64
	}{
		{name: "no xp is level 1", userID: 8, wantXP: 0, wantLevel: 1},
		{name: "34 xp is level 3", userID: 7, wantXP: 34, wantLevel: 3},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, err := NewService(newFakeStore()).Get(context.Background(), tt.userID)
			if err != nil {
				t.Fatalf("Get() error = %v", err)
			}
			if p.TotalXP != tt.wantXP || p.Level != tt.wantLevel {
				t.Errorf("Get() xp = %d level = %d, want xp %d level %d", p.TotalXP, p.Level, tt.wantXP, tt.wantLevel)
			}
		})
	}
}

func TestGetKeepsStoreFields(t *testing.T) {
	p, err := NewService(newFakeStore()).Get(context.Background(), 7)
	if err != nil {
		t.Fatalf("Get() error = %v", err)
	}
	if p.UserID != 7 || p.DisplayName != "Ana" || p.MeetingsAttended != 3 || p.BooksRated != 5 {
		t.Errorf("Get() = %+v, want user 7, Ana, 3 meetings, 5 books rated", p)
	}
}

func TestGetErrors(t *testing.T) {
	if _, err := NewService(newFakeStore()).Get(context.Background(), 99); !errors.Is(err, ErrNotFound) {
		t.Errorf("Get() unknown member error = %v, want ErrNotFound", err)
	}

	store := newFakeStore()
	store.err = context.DeadlineExceeded
	_, err := NewService(store).Get(context.Background(), 7)
	if !errors.Is(err, context.DeadlineExceeded) || errors.Is(err, ErrNotFound) {
		t.Errorf("Get() store failure error = %v, want it to wrap the store error", err)
	}
}
