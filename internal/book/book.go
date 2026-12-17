// Package book holds the club's catalog: adding books, reading a book's
// details, and an admin's edits to its title, author, and cover.
package book

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/joacoague15/mate-literario-server/internal/account"
)

// maxFieldRunes caps title and author. It keeps both well under the size
// limit of a Postgres btree entry in books_title_author_key, so a long value
// is a validation error instead of an insert failure.
const maxFieldRunes = 200

// maxCoverURLRunes caps a cover address; books_cover_url_check has the same limit.
const maxCoverURLRunes = 2000

var (
	// ErrNotFound is returned when no book has the requested id.
	ErrNotFound = errors.New("book not found")
	// ErrForbidden means the caller is authenticated but is not an admin.
	ErrForbidden = errors.New("admin access required")
	// ErrDuplicate is returned when an edit would give a book the title and
	// author of another one.
	ErrDuplicate = errors.New("another book already has this title and author")
)

// ValidationError reports a request field that breaks an input rule.
type ValidationError struct {
	Field   string
	Message string
}

func (e *ValidationError) Error() string { return e.Message }

// Book is a catalog entry.
type Book struct {
	ID        int64
	Title     string
	Author    string
	CreatedBy int64
	CreatedAt time.Time
	// CoverURL is an https address of a cover image hosted elsewhere; nil
	// when the book has no cover.
	CoverURL *string
}

// Store persists books.
type Store interface {
	// FindOrCreate inserts the book, or returns the existing one with the same
	// trimmed, case-insensitive title and author. created reports an insert.
	FindOrCreate(ctx context.Context, title, author string, createdBy int64) (b Book, created bool, err error)
	// Get returns ErrNotFound for an unknown id.
	Get(ctx context.Context, id int64) (Book, error)
	// Update changes the title and author that are not nil and returns the
	// book. It returns ErrNotFound for an unknown id, or ErrDuplicate when
	// another book has the resulting title and author, compared as in
	// FindOrCreate.
	Update(ctx context.Context, id int64, title, author *string) (Book, error)
	// SetCover stores coverURL on the book, or removes the cover when it is
	// nil, and returns the book. It returns ErrNotFound for an unknown id.
	SetCover(ctx context.Context, id int64, coverURL *string) (Book, error)
}

// Service holds the catalog rules.
type Service struct {
	store Store
}

// NewService returns a Service backed by store.
func NewService(store Store) *Service {
	return &Service{store: store}
}

// Create validates title and author and adds the book for callerID, or
// returns the existing book with the same title and author (created false).
func (s *Service) Create(ctx context.Context, callerID int64, title, author string) (Book, bool, error) {
	title, err := validateField("title", title)
	if err != nil {
		return Book{}, false, err
	}
	author, err = validateField("author", author)
	if err != nil {
		return Book{}, false, err
	}
	b, created, err := s.store.FindOrCreate(ctx, title, author, callerID)
	if err != nil {
		return Book{}, false, fmt.Errorf("find or create book: %w", err)
	}
	return b, created, nil
}

// Get returns the book with the given id.
func (s *Service) Get(ctx context.Context, id int64) (Book, error) {
	b, err := s.store.Get(ctx, id)
	if err != nil {
		return Book{}, fmt.Errorf("get book: %w", err)
	}
	return b, nil
}

// Update changes the book's title, author, or both; nil keeps the stored
// value. Only admins may call it.
func (s *Service) Update(ctx context.Context, caller account.Identity, id int64, title, author *string) (Book, error) {
	if !caller.IsAdmin {
		return Book{}, ErrForbidden
	}
	if title == nil && author == nil {
		return Book{}, &ValidationError{Field: "title", Message: "send title, author, or both"}
	}
	title, err := validateOptionalField("title", title)
	if err != nil {
		return Book{}, err
	}
	author, err = validateOptionalField("author", author)
	if err != nil {
		return Book{}, err
	}
	b, err := s.store.Update(ctx, id, title, author)
	if err != nil {
		return Book{}, fmt.Errorf("update book: %w", err)
	}
	return b, nil
}

// SetCover validates coverURL and stores it as the book's cover, replacing
// any existing one. Only admins may call it.
func (s *Service) SetCover(ctx context.Context, caller account.Identity, id int64, coverURL string) (Book, error) {
	if !caller.IsAdmin {
		return Book{}, ErrForbidden
	}
	coverURL, err := validateCoverURL(coverURL)
	if err != nil {
		return Book{}, err
	}
	b, err := s.store.SetCover(ctx, id, &coverURL)
	if err != nil {
		return Book{}, fmt.Errorf("set book cover: %w", err)
	}
	return b, nil
}

// RemoveCover removes the book's cover; removing one that is not there
// changes nothing. Only admins may call it.
func (s *Service) RemoveCover(ctx context.Context, caller account.Identity, id int64) (Book, error) {
	if !caller.IsAdmin {
		return Book{}, ErrForbidden
	}
	b, err := s.store.SetCover(ctx, id, nil)
	if err != nil {
		return Book{}, fmt.Errorf("remove book cover: %w", err)
	}
	return b, nil
}

// validateCoverURL returns value trimmed, or a ValidationError unless it is
// an absolute https URL with a host, no user info, no whitespace or control
// characters, and at most maxCoverURLRunes characters. The address is only
// stored and returned; the server never requests it.
func validateCoverURL(value string) (string, error) {
	invalid := &ValidationError{Field: "cover_url", Message: "cover_url must be an https URL of at most 2000 characters"}
	value = strings.TrimSpace(value)
	if n := utf8.RuneCountInString(value); n < 1 || n > maxCoverURLRunes {
		return "", invalid
	}
	if strings.ContainsFunc(value, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
		return "", invalid
	}
	u, err := url.Parse(value)
	if err != nil || !strings.EqualFold(u.Scheme, "https") || u.Hostname() == "" || u.User != nil {
		return "", invalid
	}
	return value, nil
}

// validateOptionalField is validateField for a field that may be nil.
func validateOptionalField(field string, value *string) (*string, error) {
	if value == nil {
		return nil, nil
	}
	v, err := validateField(field, *value)
	if err != nil {
		return nil, err
	}
	return &v, nil
}

// validateField returns value trimmed, or a ValidationError naming field.
func validateField(field, value string) (string, error) {
	value = strings.TrimSpace(value)
	if n := utf8.RuneCountInString(value); n < 1 || n > maxFieldRunes {
		return "", &ValidationError{Field: field, Message: field + " must be 1 to 200 characters"}
	}
	// Postgres text cannot hold a NUL byte; the write would fail with a 500.
	if strings.ContainsRune(value, 0) {
		return "", &ValidationError{Field: field, Message: field + " must not contain NUL characters"}
	}
	return value, nil
}
