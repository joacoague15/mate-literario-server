package rating

import (
	"context"
	"errors"
	"testing"

	"github.com/joacoague15/mate-literario-server/internal/account"
)

var (
	ana  = account.Identity{SessionID: 1, UserID: 7}
	beto = account.Identity{SessionID: 2, UserID: 8}
)

// knownBook is the only book the fake store has.
const knownBook = 3

// fakeStore keeps one score per (book, user) in memory. Every user is active:
// leaving removed members out of the totals is the SQL's job. writes counts
// the calls that change a row. err, when set, fails every call.
type fakeStore struct {
	scores map[[2]int64]int
	err    error
	writes int
}

func newFakeStore() *fakeStore {
	return &fakeStore{scores: map[[2]int64]int{}}
}

func (f *fakeStore) Rate(_ context.Context, bookID, userID int64, score int) error {
	if f.err != nil {
		return f.err
	}
	if bookID != knownBook {
		return ErrBookNotFound
	}
	f.writes++
	f.scores[[2]int64{bookID, userID}] = score
	return nil
}

func (f *fakeStore) Totals(_ context.Context, bookID, userID int64) (Totals, error) {
	if f.err != nil {
		return Totals{}, f.err
	}
	if bookID != knownBook {
		return Totals{}, ErrBookNotFound
	}
	var t Totals
	for key, score := range f.scores {
		if key[0] != bookID {
			continue
		}
		t.Count++
		t.Sum += int64(score)
		if key[1] == userID {
			own := score
			t.Own = &own
		}
	}
	return t, nil
}

func ptr(n int) *int { return &n }

// wantSummary checks every field; average < 0 means "no average".
func wantSummary(t *testing.T, got Summary, average float64, count int64, yourScore int) {
	t.Helper()
	if got.BookID != knownBook || got.Count != count {
		t.Errorf("summary = %+v, want book %d and count %d", got, knownBook, count)
	}
	switch {
	case average < 0 && got.Average != nil:
		t.Errorf("average = %v, want none", *got.Average)
	case average >= 0 && (got.Average == nil || *got.Average != average):
		t.Errorf("average = %v, want %v", got.Average, average)
	}
	switch {
	case yourScore == 0 && got.YourScore != nil:
		t.Errorf("your score = %d, want none", *got.YourScore)
	case yourScore != 0 && (got.YourScore == nil || *got.YourScore != yourScore):
		t.Errorf("your score = %v, want %d", got.YourScore, yourScore)
	}
}

func TestRate(t *testing.T) {
	ctx := context.Background()
	store := newFakeStore()
	svc := NewService(store)

	// Nobody has rated yet.
	got, err := svc.Get(ctx, ana, knownBook)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	wantSummary(t, got, -1, 0, 0)

	// A first rating.
	if got, err = svc.Rate(ctx, ana, knownBook, ptr(7)); err != nil {
		t.Fatalf("Rate: %v", err)
	}
	wantSummary(t, got, 7, 1, 7)

	// Another member sees the average but has no score of their own.
	if got, err = svc.Get(ctx, beto, knownBook); err != nil {
		t.Fatalf("Get: %v", err)
	}
	wantSummary(t, got, 7, 1, 0)

	// A second member's rating moves the average.
	if got, err = svc.Rate(ctx, beto, knownBook, ptr(8)); err != nil {
		t.Fatalf("Rate: %v", err)
	}
	wantSummary(t, got, 7.5, 2, 8)

	// Changing a score keeps the count.
	if got, err = svc.Rate(ctx, ana, knownBook, ptr(10)); err != nil {
		t.Fatalf("Rate: %v", err)
	}
	wantSummary(t, got, 9, 2, 10)

	// The same score again changes nothing a member can see.
	if got, err = svc.Rate(ctx, ana, knownBook, ptr(10)); err != nil {
		t.Fatalf("repeated Rate: %v", err)
	}
	wantSummary(t, got, 9, 2, 10)
	if len(store.scores) != 2 {
		t.Errorf("stored ratings = %d, want 2", len(store.scores))
	}
}

func TestRateScoreValidation(t *testing.T) {
	tests := []struct {
		name  string
		score *int
		valid bool
	}{
		{name: "lowest", score: ptr(1), valid: true},
		{name: "highest", score: ptr(10), valid: true},
		{name: "zero", score: ptr(0)},
		{name: "eleven", score: ptr(11)},
		{name: "negative", score: ptr(-3)},
		{name: "missing", score: nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := newFakeStore()
			_, err := NewService(store).Rate(context.Background(), ana, knownBook, tt.score)
			if tt.valid {
				if err != nil {
					t.Fatalf("Rate: %v", err)
				}
				return
			}
			var verr *ValidationError
			if !errors.As(err, &verr) || verr.Field != "score" || verr.Message != "score must be an integer from 1 to 10" {
				t.Fatalf("Rate error = %v, want the score ValidationError", err)
			}
			if store.writes != 0 {
				t.Errorf("store writes = %d, want 0", store.writes)
			}
		})
	}
}

func TestUnknownBook(t *testing.T) {
	ctx := context.Background()
	store := newFakeStore()
	svc := NewService(store)

	if _, err := svc.Rate(ctx, ana, 99, ptr(5)); !errors.Is(err, ErrBookNotFound) {
		t.Errorf("Rate(unknown book) error = %v, want ErrBookNotFound", err)
	}
	if _, err := svc.Get(ctx, ana, 99); !errors.Is(err, ErrBookNotFound) {
		t.Errorf("Get(unknown book) error = %v, want ErrBookNotFound", err)
	}
	// Validation comes first: no lookup for an invalid score.
	var verr *ValidationError
	if _, err := svc.Rate(ctx, ana, 99, ptr(0)); !errors.As(err, &verr) {
		t.Errorf("Rate(unknown book, invalid score) error = %v, want a ValidationError", err)
	}
	if store.writes != 0 {
		t.Errorf("store writes = %d, want 0", store.writes)
	}
}

func TestAverage(t *testing.T) {
	tests := []struct {
		name   string
		scores []int64
		want   float64 // negative: no average
	}{
		{name: "no ratings", want: -1},
		{name: "one rating", scores: []int64{7}, want: 7},
		{name: "exact half", scores: []int64{7, 8}, want: 7.5},
		{name: "rounds down", scores: []int64{1, 1, 2}, want: 1.3},
		{name: "rounds up", scores: []int64{2, 2, 1}, want: 1.7},
		{name: "all tens", scores: []int64{10, 10, 10, 10, 10, 10, 10, 10, 10, 10}, want: 10},
		{name: "all ones", scores: []int64{1, 1, 1}, want: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var sum int64
			for _, s := range tt.scores {
				sum += s
			}
			got := average(sum, int64(len(tt.scores)))
			if tt.want < 0 {
				if got != nil {
					t.Fatalf("average = %v, want none", *got)
				}
				return
			}
			if got == nil || *got != tt.want {
				t.Fatalf("average = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestStoreErrorsAreWrapped(t *testing.T) {
	boom := errors.New("boom")
	store := newFakeStore()
	store.err = boom
	svc := NewService(store)

	if _, err := svc.Rate(context.Background(), ana, knownBook, ptr(5)); !errors.Is(err, boom) {
		t.Errorf("Rate error = %v, want it to wrap the store error", err)
	}
	if _, err := svc.Get(context.Background(), ana, knownBook); !errors.Is(err, boom) {
		t.Errorf("Get error = %v, want it to wrap the store error", err)
	}
}
