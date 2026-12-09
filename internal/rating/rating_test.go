package rating

import (
	"context"
	"errors"
	"sort"
	"testing"
	"time"

	"github.com/joacoague15/mate-literario-server/internal/account"
)

var (
	ana  = account.Identity{SessionID: 1, UserID: 7}
	beto = account.Identity{SessionID: 2, UserID: 8}
)

// knownBook is a book the club is reading or has read; proposedBook exists but
// is only proposed, so it cannot be rated. The fake store has no other book.
const (
	knownBook    = 3
	proposedBook = 4
)

// fakeStore keeps one score and at most one live comment per (book, user) in
// memory, like the ratings primary key and comments_one_live_per_member.
// Every user is active: leaving removed members out is the SQL's job. writes
// counts the calls that change a row. err, when set, fails every call.
type fakeStore struct {
	scores   map[[2]int64]int
	comments map[[2]int64]Comment
	err      error
	writes   int
}

var names = map[int64]string{7: "Ana", 8: "Beto", 9: "Caro"}

func newFakeStore() *fakeStore {
	return &fakeStore{scores: map[[2]int64]int{}, comments: map[[2]int64]Comment{}}
}

func (f *fakeStore) Rate(_ context.Context, bookID, userID int64, score int) error {
	if f.err != nil {
		return f.err
	}
	if bookID == proposedBook {
		return ErrBookNotRead
	}
	if bookID != knownBook {
		return ErrBookNotFound
	}
	f.writes++
	f.scores[[2]int64{bookID, userID}] = score
	return nil
}

// Reviews returns one entry per user with a score or a comment on the book,
// ordered by user id, as ListBookReviews does.
func (f *fakeStore) Reviews(_ context.Context, bookID int64) ([]Review, error) {
	if f.err != nil {
		return nil, f.err
	}
	if bookID != knownBook && bookID != proposedBook {
		return nil, ErrBookNotFound
	}
	byUser := map[int64]*Review{}
	entry := func(userID int64) *Review {
		if byUser[userID] == nil {
			byUser[userID] = &Review{UserID: userID, DisplayName: names[userID]}
		}
		return byUser[userID]
	}
	for key, score := range f.scores {
		if key[0] == bookID {
			s := score
			entry(key[1]).Score = &s
		}
	}
	for key, c := range f.comments {
		if key[0] == bookID {
			c := c
			entry(key[1]).Comment = &c
		}
	}
	reviews := make([]Review, 0, len(byUser))
	for _, r := range byUser {
		reviews = append(reviews, *r)
	}
	sort.Slice(reviews, func(i, j int) bool { return reviews[i].UserID < reviews[j].UserID })
	return reviews, nil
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

var caro = account.Identity{SessionID: 3, UserID: 9}

func TestReviews(t *testing.T) {
	ctx := context.Background()
	store := newFakeStore()
	svc := NewService(store)

	// An unrated, uncommented book: an empty list, no average.
	got, err := svc.Get(ctx, ana, knownBook)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.Reviews == nil || len(got.Reviews) != 0 {
		t.Errorf("reviews = %#v, want an empty, non-nil list", got.Reviews)
	}

	// Beto rates without commenting, Ana rates and comments, Caro only
	// comments. Comments are written by the comment package; here they are
	// put straight into the fake, as the shared table would hold them.
	created := time.Date(2026, 12, 7, 21, 0, 0, 0, time.UTC)
	edited := created.Add(time.Hour)
	if _, err := svc.Rate(ctx, beto, knownBook, ptr(6)); err != nil {
		t.Fatalf("Rate: %v", err)
	}
	if _, err := svc.Rate(ctx, ana, knownBook, ptr(8)); err != nil {
		t.Fatalf("Rate: %v", err)
	}
	store.comments[[2]int64{knownBook, ana.UserID}] = Comment{ID: 41, Body: "Slow start.", CreatedAt: created, EditedAt: &edited}
	store.comments[[2]int64{knownBook, caro.UserID}] = Comment{ID: 44, Body: "Loved it.", CreatedAt: created}

	// Caro's comment without a score is listed but not counted.
	got, err = svc.Get(ctx, caro, knownBook)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	wantSummary(t, got, 7, 2, 0)
	if len(got.Reviews) != 3 {
		t.Fatalf("reviews = %+v, want 3 entries", got.Reviews)
	}
	ana7, beto8, caro9 := got.Reviews[0], got.Reviews[1], got.Reviews[2]
	if ana7.UserID != 7 || beto8.UserID != 8 || caro9.UserID != 9 {
		t.Errorf("order = %d, %d, %d; want 7, 8, 9 (by user id)", ana7.UserID, beto8.UserID, caro9.UserID)
	}
	if ana7.DisplayName != "Ana" || ana7.Score == nil || *ana7.Score != 8 || ana7.Comment == nil || ana7.Comment.ID != 41 || ana7.Comment.EditedAt == nil {
		t.Errorf("Ana's review = %+v, want score 8 and edited comment 41", ana7)
	}
	if beto8.Score == nil || *beto8.Score != 6 || beto8.Comment != nil {
		t.Errorf("Beto's review = %+v, want score 6 and no comment", beto8)
	}
	if caro9.Score != nil || caro9.Comment == nil || caro9.Comment.Body != "Loved it." {
		t.Errorf("Caro's review = %+v, want no score and her comment", caro9)
	}

	// your_score is the caller's own entry.
	if got, err = svc.Get(ctx, ana, knownBook); err != nil {
		t.Fatalf("Get: %v", err)
	}
	wantSummary(t, got, 7, 2, 8)

	// Rate answers with the same summary, list included.
	if got, err = svc.Rate(ctx, caro, knownBook, ptr(10)); err != nil {
		t.Fatalf("Rate: %v", err)
	}
	wantSummary(t, got, 8, 3, 10)
	if len(got.Reviews) != 3 || got.Reviews[2].Score == nil || *got.Reviews[2].Score != 10 || got.Reviews[2].Comment == nil {
		t.Errorf("reviews after Caro rates = %+v, want her score 10 and her comment", got.Reviews)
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

func TestBookNotRead(t *testing.T) {
	ctx := context.Background()
	store := newFakeStore()
	// A score given before this rule existed stays.
	store.scores[[2]int64{proposedBook, beto.UserID}] = 6
	svc := NewService(store)

	if _, err := svc.Rate(ctx, ana, proposedBook, ptr(5)); !errors.Is(err, ErrBookNotRead) {
		t.Errorf("Rate(proposed book) error = %v, want ErrBookNotRead", err)
	}
	// An existing score cannot be changed either: it is the same write.
	if _, err := svc.Rate(ctx, beto, proposedBook, ptr(9)); !errors.Is(err, ErrBookNotRead) {
		t.Errorf("Rate(proposed book, change) error = %v, want ErrBookNotRead", err)
	}
	// Validation still comes first.
	var verr *ValidationError
	if _, err := svc.Rate(ctx, ana, proposedBook, ptr(0)); !errors.As(err, &verr) {
		t.Errorf("Rate(proposed book, invalid score) error = %v, want a ValidationError", err)
	}
	if store.writes != 0 {
		t.Errorf("store writes = %d, want 0", store.writes)
	}

	// Reading the summary is still allowed, with the old score in it.
	got, err := svc.Get(ctx, ana, proposedBook)
	if err != nil {
		t.Fatalf("Get(proposed book): %v", err)
	}
	if got.BookID != proposedBook || got.Count != 1 || got.Average == nil || *got.Average != 6 || len(got.Reviews) != 1 || *got.Reviews[0].Score != 6 {
		t.Errorf("summary = %+v, want Beto's old score 6", got)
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
