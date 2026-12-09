package comment

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/joacoague15/mate-literario-server/internal/account"
)

var (
	ana   = account.Identity{SessionID: 1, UserID: 7}
	beto  = account.Identity{SessionID: 2, UserID: 8}
	admin = account.Identity{SessionID: 3, UserID: 1, IsAdmin: true}

	createdAt = time.Date(2026, 11, 30, 18, 0, 0, 0, time.UTC)
	editedAt  = time.Date(2026, 11, 30, 19, 0, 0, 0, time.UTC)
)

// knownBook is a book the club is reading or has read; proposedBook exists but
// is only proposed, so it cannot get new comments. The fake store has no
// other book.
const (
	knownBook    = 3
	proposedBook = 4
)

// fakeStore keeps comments in memory, with soft delete. writes counts the
// calls that change a row. err, when set, fails every call.
type fakeStore struct {
	comments []Comment
	deleted  map[int64]bool
	err      error
	writes   int

	afterID int64 // the last List arguments
	limit   int32
}

var names = map[int64]string{1: "Admin", 7: "Ana", 8: "Beto"}

func (f *fakeStore) Create(_ context.Context, bookID, userID int64, body string) (Comment, error) {
	if f.err != nil {
		return Comment{}, f.err
	}
	if bookID == proposedBook {
		return Comment{}, ErrBookNotRead
	}
	if bookID != knownBook {
		return Comment{}, ErrBookNotFound
	}
	// Mirrors comments_one_live_per_member: only live comments count.
	for _, c := range f.comments {
		if c.BookID == bookID && c.UserID == userID && !f.deleted[c.ID] {
			return Comment{}, ErrAlreadyCommented
		}
	}
	f.writes++
	c := Comment{ID: int64(len(f.comments) + 1), BookID: bookID, UserID: userID, AuthorName: names[userID], Body: body, CreatedAt: createdAt}
	f.comments = append(f.comments, c)
	return c, nil
}

func (f *fakeStore) List(_ context.Context, bookID, afterID int64, limit int32) ([]Comment, error) {
	f.afterID, f.limit = afterID, limit
	if f.err != nil {
		return nil, f.err
	}
	if bookID != knownBook && bookID != proposedBook {
		return nil, ErrBookNotFound
	}
	var out []Comment
	for _, c := range f.comments {
		if c.BookID == bookID && c.ID > afterID && !f.deleted[c.ID] && int32(len(out)) < limit {
			out = append(out, c)
		}
	}
	return out, nil
}

func (f *fakeStore) Owner(_ context.Context, id int64) (int64, bool, error) {
	if f.err != nil {
		return 0, false, f.err
	}
	for _, c := range f.comments {
		if c.ID == id {
			return c.UserID, f.deleted[id], nil
		}
	}
	return 0, false, ErrNotFound
}

func (f *fakeStore) Update(_ context.Context, id, userID int64, body string) (Comment, error) {
	if f.err != nil {
		return Comment{}, f.err
	}
	for i := range f.comments {
		if c := &f.comments[i]; c.ID == id && c.UserID == userID && !f.deleted[id] {
			f.writes++
			c.Body = body
			c.EditedAt = &editedAt
			return *c, nil
		}
	}
	return Comment{}, ErrNotFound
}

func (f *fakeStore) Delete(_ context.Context, id, userID int64) error {
	if f.err != nil {
		return f.err
	}
	for _, c := range f.comments {
		if c.ID == id && c.UserID == userID && !f.deleted[id] {
			f.writes++
			f.deleted[id] = true
		}
	}
	return nil
}

// seededStore holds Ana's comment 1, Beto's comment 2, and Ana's deleted
// comment 3, all on the known book.
func seededStore(t *testing.T) *fakeStore {
	t.Helper()
	store := &fakeStore{deleted: map[int64]bool{}}
	svc := NewService(store)
	for _, in := range []struct {
		caller account.Identity
		body   string
	}{{ana, "Loved the ending."}, {beto, "Too long."}} {
		if _, err := svc.Create(context.Background(), in.caller, knownBook, in.body); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	// Comment 3 is put in directly: the service refuses it while comment 1 is
	// live, and only its deleted state matters here.
	store.comments = append(store.comments, Comment{ID: 3, BookID: knownBook, UserID: ana.UserID, AuthorName: names[ana.UserID], Body: "Oops.", CreatedAt: createdAt})
	store.deleted[3] = true
	store.writes = 0
	return store
}

func TestCreate(t *testing.T) {
	store := &fakeStore{deleted: map[int64]bool{}}
	c, err := NewService(store).Create(context.Background(), ana, knownBook, "  Loved the ending.\n")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if c.Body != "Loved the ending." || c.UserID != ana.UserID || c.BookID != knownBook || c.EditedAt != nil {
		t.Errorf("Create = %+v, want the trimmed body, Ana as author, and no edit time", c)
	}
}

func TestCreateBodyValidation(t *testing.T) {
	tests := []struct {
		name    string
		body    string
		wantErr string // empty: the body is accepted
	}{
		{name: "one character", body: "a"},
		{name: "5000 characters", body: strings.Repeat("a", 5000)},
		{name: "5000 multi-byte characters", body: strings.Repeat("ñ", 5000)},
		{name: "5000 after trimming", body: " " + strings.Repeat("a", 5000) + " "},
		{name: "empty", body: "", wantErr: "body must be 1 to 5000 characters"},
		{name: "only whitespace", body: " \t\n", wantErr: "body must be 1 to 5000 characters"},
		{name: "5001 characters", body: strings.Repeat("a", 5001), wantErr: "body must be 1 to 5000 characters"},
		{name: "NUL", body: "a\x00b", wantErr: "body must not contain NUL characters"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := &fakeStore{deleted: map[int64]bool{}}
			_, err := NewService(store).Create(context.Background(), ana, knownBook, tt.body)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("Create: %v", err)
				}
				return
			}
			var verr *ValidationError
			if !errors.As(err, &verr) || verr.Field != "body" || verr.Message != tt.wantErr {
				t.Fatalf("Create error = %v, want a body ValidationError %q", err, tt.wantErr)
			}
			if store.writes != 0 {
				t.Errorf("store writes = %d, want 0", store.writes)
			}
		})
	}
}

func TestCreateOnePerBook(t *testing.T) {
	ctx := context.Background()
	store := seededStore(t) // Ana has live comment 1 on the known book
	svc := NewService(store)

	if _, err := svc.Create(ctx, ana, knownBook, "Second thoughts."); !errors.Is(err, ErrAlreadyCommented) {
		t.Fatalf("second Create error = %v, want ErrAlreadyCommented", err)
	}
	if store.writes != 0 {
		t.Errorf("store writes = %d, want 0", store.writes)
	}
	// Validation still comes first.
	var verr *ValidationError
	if _, err := svc.Create(ctx, ana, knownBook, " "); !errors.As(err, &verr) {
		t.Errorf("second Create with an empty body error = %v, want a ValidationError", err)
	}
	// Another member may comment on the same book.
	if _, err := svc.Create(ctx, admin, knownBook, "Classic."); err != nil {
		t.Errorf("Create by another member: %v", err)
	}
	// Deleting the comment frees the slot.
	if err := svc.Delete(ctx, ana, 1); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	c, err := svc.Create(ctx, ana, knownBook, "Second thoughts.")
	if err != nil {
		t.Fatalf("Create after Delete: %v", err)
	}
	if c.UserID != ana.UserID || c.Body != "Second thoughts." {
		t.Errorf("Create after Delete = %+v, want Ana's new comment", c)
	}
}

func TestCreateUnknownBook(t *testing.T) {
	store := &fakeStore{deleted: map[int64]bool{}}
	if _, err := NewService(store).Create(context.Background(), ana, 99, "Hi"); !errors.Is(err, ErrBookNotFound) {
		t.Errorf("Create(unknown book) error = %v, want ErrBookNotFound", err)
	}
	// Validation comes first: no lookup for an invalid body.
	var verr *ValidationError
	if _, err := NewService(store).Create(context.Background(), ana, 99, ""); !errors.As(err, &verr) {
		t.Errorf("Create(unknown book, empty body) error = %v, want a ValidationError", err)
	}
}

// proposedStore holds Ana's comment 1 on the proposed book, written before
// comments needed a book the club is reading or has read.
func proposedStore() *fakeStore {
	store := &fakeStore{deleted: map[int64]bool{}}
	store.comments = append(store.comments, Comment{ID: 1, BookID: proposedBook, UserID: ana.UserID, AuthorName: names[ana.UserID], Body: "Can't wait.", CreatedAt: createdAt})
	return store
}

func TestCreateBookNotRead(t *testing.T) {
	ctx := context.Background()
	store := proposedStore()
	svc := NewService(store)

	if _, err := svc.Create(ctx, beto, proposedBook, "Looks good."); !errors.Is(err, ErrBookNotRead) {
		t.Errorf("Create(proposed book) error = %v, want ErrBookNotRead", err)
	}
	// Checked before the one-comment rule: Ana already has a live comment.
	if _, err := svc.Create(ctx, ana, proposedBook, "Again."); !errors.Is(err, ErrBookNotRead) {
		t.Errorf("Create(proposed book, second comment) error = %v, want ErrBookNotRead", err)
	}
	// Validation still comes first.
	var verr *ValidationError
	if _, err := svc.Create(ctx, beto, proposedBook, " "); !errors.As(err, &verr) {
		t.Errorf("Create(proposed book, blank body) error = %v, want a ValidationError", err)
	}
	if store.writes != 0 {
		t.Errorf("store writes = %d, want 0", store.writes)
	}

	// The existing comment is still listed, and its author can still edit
	// and delete it.
	page, err := svc.List(ctx, proposedBook, "", "")
	if err != nil || len(page.Comments) != 1 {
		t.Fatalf("List(proposed book) = %+v, %v; want Ana's comment", page, err)
	}
	if c, err := svc.Update(ctx, ana, 1, "Started it."); err != nil || c.Body != "Started it." {
		t.Errorf("Update(comment on proposed book) = %+v, %v; want it edited", c, err)
	}
	if err := svc.Delete(ctx, ana, 1); err != nil || !store.deleted[1] {
		t.Errorf("Delete(comment on proposed book) error = %v, deleted = %v; want it deleted", err, store.deleted[1])
	}
}

func TestListParams(t *testing.T) {
	tests := []struct {
		name        string
		limit       string
		cursor      string
		wantAfterID int64
		wantLimit   int32 // what the store is asked for: the page limit + 1
		wantField   string
	}{
		{name: "defaults", wantLimit: 51},
		{name: "smallest limit", limit: "1", wantLimit: 2},
		{name: "largest limit", limit: "100", wantLimit: 101},
		{name: "cursor", cursor: "57", wantAfterID: 57, wantLimit: 51},
		{name: "limit zero", limit: "0", wantField: "limit"},
		{name: "limit above max", limit: "101", wantField: "limit"},
		{name: "limit not a number", limit: "ten", wantField: "limit"},
		{name: "cursor zero", cursor: "0", wantField: "cursor"},
		{name: "cursor negative", cursor: "-5", wantField: "cursor"},
		{name: "cursor not a number", cursor: "abc", wantField: "cursor"},
		{name: "cursor overflows int64", cursor: "99999999999999999999", wantField: "cursor"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := &fakeStore{deleted: map[int64]bool{}}
			_, err := NewService(store).List(context.Background(), knownBook, tt.limit, tt.cursor)
			if tt.wantField != "" {
				var verr *ValidationError
				if !errors.As(err, &verr) || verr.Field != tt.wantField {
					t.Fatalf("List error = %v, want a ValidationError on %s", err, tt.wantField)
				}
				return
			}
			if err != nil {
				t.Fatalf("List: %v", err)
			}
			if store.afterID != tt.wantAfterID || store.limit != tt.wantLimit {
				t.Errorf("store got after=%d limit=%d, want after=%d limit=%d", store.afterID, store.limit, tt.wantAfterID, tt.wantLimit)
			}
		})
	}
}

func TestListPages(t *testing.T) {
	svc := NewService(seededStore(t))

	// Live comments are 1 and 2; comment 3 is deleted.
	page, err := svc.List(context.Background(), knownBook, "1", "")
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(page.Comments) != 1 || page.Comments[0].ID != 1 || page.NextCursor != "1" {
		t.Errorf("first page = %+v, want comment 1 and cursor 1", page)
	}
	page, err = svc.List(context.Background(), knownBook, "1", page.NextCursor)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(page.Comments) != 1 || page.Comments[0].ID != 2 || page.NextCursor != "" {
		t.Errorf("second page = %+v, want comment 2 and no cursor", page)
	}

	if _, err := svc.List(context.Background(), 99, "", ""); !errors.Is(err, ErrBookNotFound) {
		t.Errorf("List(unknown book) error = %v, want ErrBookNotFound", err)
	}
}

func TestUpdate(t *testing.T) {
	store := seededStore(t)
	c, err := NewService(store).Update(context.Background(), ana, 1, " Loved it. ")
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if c.Body != "Loved it." || c.EditedAt == nil || !c.EditedAt.Equal(editedAt) {
		t.Errorf("Update = %+v, want the trimmed body and an edit time", c)
	}
}

func TestUpdateRefused(t *testing.T) {
	tests := []struct {
		name   string
		caller account.Identity
		id     int64
		body   string
		want   error // nil: a ValidationError
	}{
		{name: "another member", caller: beto, id: 1, body: "x", want: ErrForbidden},
		{name: "admin who is not the author", caller: admin, id: 1, body: "x", want: ErrForbidden},
		{name: "unknown id", caller: ana, id: 99, body: "x", want: ErrNotFound},
		{name: "own deleted comment", caller: ana, id: 3, body: "x", want: ErrNotFound},
		{name: "another member's deleted comment", caller: beto, id: 3, body: "x", want: ErrNotFound},
		{name: "invalid body on own comment", caller: ana, id: 1, body: " "},
		// Ownership is checked before the body.
		{name: "invalid body on another's comment", caller: beto, id: 1, body: " ", want: ErrForbidden},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := seededStore(t)
			_, err := NewService(store).Update(context.Background(), tt.caller, tt.id, tt.body)
			if tt.want == nil {
				var verr *ValidationError
				if !errors.As(err, &verr) {
					t.Fatalf("Update error = %v, want a ValidationError", err)
				}
			} else if !errors.Is(err, tt.want) {
				t.Fatalf("Update error = %v, want %v", err, tt.want)
			}
			if store.writes != 0 {
				t.Errorf("store writes = %d, want 0", store.writes)
			}
		})
	}
}

func TestDelete(t *testing.T) {
	store := seededStore(t)
	svc := NewService(store)

	if err := svc.Delete(context.Background(), ana, 1); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if !store.deleted[1] || store.writes != 1 {
		t.Fatalf("deleted = %v, writes = %d; want comment 1 deleted with one write", store.deleted[1], store.writes)
	}
	// A retry succeeds and writes nothing.
	if err := svc.Delete(context.Background(), ana, 1); err != nil {
		t.Fatalf("repeated Delete: %v", err)
	}
	if store.writes != 1 {
		t.Errorf("writes after a repeated Delete = %d, want 1", store.writes)
	}
	// The deleted comment can no longer be edited or listed.
	if _, err := svc.Update(context.Background(), ana, 1, "x"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Update(deleted) error = %v, want ErrNotFound", err)
	}
	page, err := svc.List(context.Background(), knownBook, "", "")
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(page.Comments) != 1 || page.Comments[0].ID != 2 {
		t.Errorf("List after delete = %+v, want only comment 2", page.Comments)
	}
}

func TestDeleteRefused(t *testing.T) {
	tests := []struct {
		name   string
		caller account.Identity
		id     int64
		want   error
	}{
		{name: "another member", caller: beto, id: 1, want: ErrForbidden},
		{name: "admin who is not the author", caller: admin, id: 2, want: ErrForbidden},
		{name: "unknown id", caller: ana, id: 99, want: ErrNotFound},
		{name: "another member's deleted comment", caller: beto, id: 3, want: ErrNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := seededStore(t)
			if err := NewService(store).Delete(context.Background(), tt.caller, tt.id); !errors.Is(err, tt.want) {
				t.Fatalf("Delete error = %v, want %v", err, tt.want)
			}
			if store.writes != 0 || store.deleted[1] || store.deleted[2] {
				t.Errorf("store changed: writes = %d, deleted = %v", store.writes, store.deleted)
			}
		})
	}
}

func TestStoreErrorsAreWrapped(t *testing.T) {
	boom := errors.New("boom")
	svc := NewService(&fakeStore{err: boom})
	ctx := context.Background()

	_, createErr := svc.Create(ctx, ana, knownBook, "x")
	_, listErr := svc.List(ctx, knownBook, "", "")
	_, updateErr := svc.Update(ctx, ana, 1, "x")
	deleteErr := svc.Delete(ctx, ana, 1)
	for name, err := range map[string]error{"Create": createErr, "List": listErr, "Update": updateErr, "Delete": deleteErr} {
		if !errors.Is(err, boom) {
			t.Errorf("%s error = %v, want it to wrap the store error", name, err)
		}
	}
}
