package book

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// fakeStore keeps books in memory, keyed like books_title_author_key.
type fakeStore struct {
	books    map[string]Book
	byID     map[int64]Book
	nextID   int64
	calls    int
	lastArgs [2]string
	err      error // returned by every call when set
}

func newFakeStore() *fakeStore {
	return &fakeStore{books: map[string]Book{}, byID: map[int64]Book{}}
}

func bookKey(title, author string) string {
	return strings.ToLower(strings.TrimSpace(title)) + "\x00" + strings.ToLower(strings.TrimSpace(author))
}

func (f *fakeStore) FindOrCreate(_ context.Context, title, author string, createdBy int64) (Book, bool, error) {
	f.calls++
	f.lastArgs = [2]string{title, author}
	if f.err != nil {
		return Book{}, false, f.err
	}
	if b, ok := f.books[bookKey(title, author)]; ok {
		return b, false, nil
	}
	f.nextID++
	b := Book{ID: f.nextID, Title: title, Author: author, CreatedBy: createdBy, CreatedAt: time.Date(2026, 11, 26, 18, 0, 0, 0, time.UTC)}
	f.books[bookKey(title, author)] = b
	f.byID[b.ID] = b
	return b, true, nil
}

func (f *fakeStore) Get(_ context.Context, id int64) (Book, error) {
	if f.err != nil {
		return Book{}, f.err
	}
	b, ok := f.byID[id]
	if !ok {
		return Book{}, ErrNotFound
	}
	return b, nil
}

// Update follows the real store's rules, including the unique title and
// author.
func (f *fakeStore) Update(_ context.Context, id int64, title, author *string) (Book, error) {
	f.calls++
	if f.err != nil {
		return Book{}, f.err
	}
	b, ok := f.byID[id]
	if !ok {
		return Book{}, ErrNotFound
	}
	oldKey := bookKey(b.Title, b.Author)
	if title != nil {
		b.Title = *title
	}
	if author != nil {
		b.Author = *author
	}
	if other, taken := f.books[bookKey(b.Title, b.Author)]; taken && other.ID != id {
		return Book{}, ErrDuplicate
	}
	delete(f.books, oldKey)
	f.books[bookKey(b.Title, b.Author)] = b
	f.byID[id] = b
	return b, nil
}

func (f *fakeStore) SetCover(_ context.Context, id int64, coverURL *string) (Book, error) {
	f.calls++
	if f.err != nil {
		return Book{}, f.err
	}
	b, ok := f.byID[id]
	if !ok {
		return Book{}, ErrNotFound
	}
	b.CoverURL = coverURL
	f.byID[id] = b
	f.books[bookKey(b.Title, b.Author)] = b
	return b, nil
}

func TestCreateValidation(t *testing.T) {
	long := strings.Repeat("a", maxFieldRunes+1)
	atLimit := strings.Repeat("a", maxFieldRunes)
	multibyteAtLimit := strings.Repeat("ñ", maxFieldRunes)

	tests := []struct {
		name      string
		title     string
		author    string
		wantField string // empty means valid
		wantMsg   string // defaults to the length message
	}{
		{name: "NUL in title", title: "Ray\x00uela", author: "Cortázar", wantField: "title", wantMsg: "title must not contain NUL characters"},
		{name: "NUL in author", title: "Rayuela", author: "Cor\x00tázar", wantField: "author", wantMsg: "author must not contain NUL characters"},
		{name: "valid", title: "Rayuela", author: "Julio Cortázar"},
		{name: "blank title", title: "", author: "Cortázar", wantField: "title"},
		{name: "whitespace title", title: " \t\n ", author: "Cortázar", wantField: "title"},
		{name: "long title", title: long, author: "Cortázar", wantField: "title"},
		{name: "blank author", title: "Rayuela", author: "", wantField: "author"},
		{name: "whitespace author", title: "Rayuela", author: "   ", wantField: "author"},
		{name: "long author", title: "Rayuela", author: long, wantField: "author"},
		{name: "both blank reports title first", title: "", author: "", wantField: "title"},
		{name: "title at limit", title: atLimit, author: "Cortázar"},
		{name: "multibyte at limit", title: multibyteAtLimit, author: multibyteAtLimit},
		{name: "limit counts after trimming", title: "  " + atLimit + "  ", author: "Cortázar"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := newFakeStore()
			svc := NewService(store)

			_, _, err := svc.Create(context.Background(), 1, tt.title, tt.author)

			if tt.wantField == "" {
				if err != nil {
					t.Fatalf("Create() error = %v, want nil", err)
				}
				return
			}
			var verr *ValidationError
			if !errors.As(err, &verr) {
				t.Fatalf("Create() error = %v, want a ValidationError", err)
			}
			if verr.Field != tt.wantField {
				t.Errorf("Field = %q, want %q", verr.Field, tt.wantField)
			}
			want := tt.wantMsg
			if want == "" {
				want = tt.wantField + " must be 1 to 200 characters"
			}
			if verr.Message != want {
				t.Errorf("Message = %q, want %q", verr.Message, want)
			}
			if store.calls != 0 {
				t.Errorf("store called %d times for invalid input", store.calls)
			}
		})
	}
}

func TestCreateTrimsAndFindsExisting(t *testing.T) {
	store := newFakeStore()
	svc := NewService(store)
	ctx := context.Background()

	first, created, err := svc.Create(ctx, 3, "  Rayuela ", "\tJulio Cortázar\n")
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if !created {
		t.Error("created = false for a new book, want true")
	}
	if store.lastArgs != [2]string{"Rayuela", "Julio Cortázar"} {
		t.Errorf("store got %q, want trimmed values", store.lastArgs)
	}
	if first.CreatedBy != 3 {
		t.Errorf("CreatedBy = %d, want the caller 3", first.CreatedBy)
	}

	again, created, err := svc.Create(ctx, 4, "RAYUELA", "julio cortázar")
	if err != nil {
		t.Fatalf("Create() duplicate error = %v", err)
	}
	if created {
		t.Error("created = true for a duplicate, want false")
	}
	if again != first {
		t.Errorf("duplicate returned %+v, want the existing %+v", again, first)
	}
}

func TestCreateStoreError(t *testing.T) {
	store := newFakeStore()
	store.err = errors.New("boom")
	svc := NewService(store)

	_, _, err := svc.Create(context.Background(), 1, "Rayuela", "Cortázar")

	var verr *ValidationError
	if err == nil || errors.As(err, &verr) || !errors.Is(err, store.err) {
		t.Fatalf("Create() error = %v, want the wrapped store error", err)
	}
}

func TestGet(t *testing.T) {
	store := newFakeStore()
	svc := NewService(store)
	ctx := context.Background()
	b, _, err := svc.Create(ctx, 1, "Rayuela", "Cortázar")
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}

	got, err := svc.Get(ctx, b.ID)
	if err != nil || got != b {
		t.Fatalf("Get(%d) = %+v, %v; want %+v, nil", b.ID, got, err, b)
	}
	if _, err := svc.Get(ctx, b.ID+1); !errors.Is(err, ErrNotFound) {
		t.Errorf("Get(unknown) error = %v, want ErrNotFound", err)
	}
}
