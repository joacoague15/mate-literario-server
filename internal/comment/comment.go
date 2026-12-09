// Package comment holds members' comments on books: any member can comment on
// a book the club is reading or has read and read any book's comments, and
// only the author can edit or delete a comment.
package comment

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/joacoague15/mate-literario-server/internal/account"
)

const (
	// maxBodyRunes mirrors the check on comments.body, which counts characters
	// the way utf8.RuneCountInString does.
	maxBodyRunes = 5000

	defaultPageLimit = 50
	maxPageLimit     = 100
)

var (
	// ErrNotFound is returned when no live comment has the requested id.
	ErrNotFound = errors.New("comment not found")
	// ErrBookNotFound is returned when no book has the requested id.
	ErrBookNotFound = errors.New("book not found")
	// ErrForbidden means the caller is not the comment's author.
	ErrForbidden = errors.New("you can only change your own comments")
	// ErrBookNotRead is returned when commenting on a book that none of its
	// proposals has taken to currently_reading or already_read. Its text is
	// sent to clients.
	ErrBookNotRead = errors.New("this book can be reviewed only once the club is reading it or has read it")
	// ErrAlreadyCommented is returned when the caller already has a live
	// comment on the book. Its text is sent to clients.
	ErrAlreadyCommented = errors.New("you have already commented on this book")
)

// ValidationError reports a request field that breaks an input rule.
type ValidationError struct {
	Field   string
	Message string
}

func (e *ValidationError) Error() string { return e.Message }

// Comment is a member's comment on a book.
type Comment struct {
	ID         int64
	BookID     int64
	UserID     int64
	AuthorName string // the author's current display name, also once removed
	Body       string
	CreatedAt  time.Time
	EditedAt   *time.Time // nil until the first edit
}

// Page is one page of comments. NextCursor is empty on the last page.
type Page struct {
	Comments   []Comment
	NextCursor string
}

// Store persists comments.
type Store interface {
	// Create inserts userID's comment on bookID. It returns ErrBookNotFound
	// for an unknown book, ErrBookNotRead when the club is not reading the
	// book and has not read it, and ErrAlreadyCommented when userID already
	// has a live comment on bookID, in that order.
	Create(ctx context.Context, bookID, userID int64, body string) (Comment, error)
	// List returns up to limit live comments of bookID with an id above
	// afterID, ordered by id, or ErrBookNotFound.
	List(ctx context.Context, bookID, afterID int64, limit int32) ([]Comment, error)
	// Owner returns the author of the comment and whether it is deleted, or
	// ErrNotFound when no comment, live or deleted, has the id.
	Owner(ctx context.Context, id int64) (userID int64, deleted bool, err error)
	// Update replaces the body of userID's live comment and marks it edited.
	// It returns ErrNotFound when no live comment of userID has the id.
	Update(ctx context.Context, id, userID int64, body string) (Comment, error)
	// Delete soft-deletes userID's live comment. Matching none is not an error.
	Delete(ctx context.Context, id, userID int64) error
}

// Service holds the comment rules.
type Service struct {
	store Store
}

// NewService returns a Service backed by store.
func NewService(store Store) *Service {
	return &Service{store: store}
}

// Create adds the caller's comment to a book.
func (s *Service) Create(ctx context.Context, caller account.Identity, bookID int64, body string) (Comment, error) {
	body, err := validateBody(body)
	if err != nil {
		return Comment{}, err
	}
	c, err := s.store.Create(ctx, bookID, caller.UserID, body)
	if err != nil {
		return Comment{}, fmt.Errorf("create comment: %w", err)
	}
	return c, nil
}

// List validates the raw query parameters and returns one page of a book's
// live comments, oldest first.
func (s *Service) List(ctx context.Context, bookID int64, limitParam, cursorParam string) (Page, error) {
	limit := defaultPageLimit
	if limitParam != "" {
		n, err := strconv.Atoi(limitParam)
		if err != nil || n < 1 || n > maxPageLimit {
			return Page{}, &ValidationError{Field: "limit", Message: "limit must be an integer from 1 to 100"}
		}
		limit = n
	}

	var afterID int64
	if cursorParam != "" {
		n, err := strconv.ParseInt(cursorParam, 10, 64)
		if err != nil || n < 1 {
			return Page{}, &ValidationError{Field: "cursor", Message: "cursor is not a value returned as next_cursor"}
		}
		afterID = n
	}

	// One extra row tells whether another page exists.
	comments, err := s.store.List(ctx, bookID, afterID, int32(limit+1))
	if err != nil {
		return Page{}, fmt.Errorf("list comments: %w", err)
	}
	page := Page{Comments: comments}
	if len(comments) > limit {
		page.Comments = comments[:limit]
		page.NextCursor = strconv.FormatInt(page.Comments[limit-1].ID, 10)
	}
	return page, nil
}

// Update replaces the body of the caller's own comment.
func (s *Service) Update(ctx context.Context, caller account.Identity, id int64, body string) (Comment, error) {
	deleted, err := s.authorize(ctx, caller, id)
	if err != nil {
		return Comment{}, fmt.Errorf("update comment: %w", err)
	}
	if deleted {
		return Comment{}, ErrNotFound
	}
	body, err = validateBody(body)
	if err != nil {
		return Comment{}, err
	}
	c, err := s.store.Update(ctx, id, caller.UserID, body)
	if err != nil {
		return Comment{}, fmt.Errorf("update comment: %w", err)
	}
	return c, nil
}

// Delete soft-deletes the caller's own comment. Deleting it again succeeds
// and writes nothing, so a retry is safe.
func (s *Service) Delete(ctx context.Context, caller account.Identity, id int64) error {
	deleted, err := s.authorize(ctx, caller, id)
	if err != nil {
		return fmt.Errorf("delete comment: %w", err)
	}
	if deleted {
		return nil
	}
	if err := s.store.Delete(ctx, id, caller.UserID); err != nil {
		return fmt.Errorf("delete comment: %w", err)
	}
	return nil
}

// authorize checks that the caller wrote the comment and reports whether the
// comment is already deleted. Being an admin grants nothing here. A deleted
// comment does not exist for anyone but its author.
func (s *Service) authorize(ctx context.Context, caller account.Identity, id int64) (deleted bool, err error) {
	ownerID, deleted, err := s.store.Owner(ctx, id)
	if err != nil {
		return false, err
	}
	if ownerID != caller.UserID {
		if deleted {
			return false, ErrNotFound
		}
		return false, ErrForbidden
	}
	return deleted, nil
}

// validateBody returns body trimmed, or a ValidationError.
func validateBody(body string) (string, error) {
	body = strings.TrimSpace(body)
	if n := utf8.RuneCountInString(body); n < 1 || n > maxBodyRunes {
		return "", &ValidationError{Field: "body", Message: "body must be 1 to 5000 characters"}
	}
	// Postgres text cannot hold a NUL byte; the insert would fail with a 500.
	if strings.ContainsRune(body, 0) {
		return "", &ValidationError{Field: "body", Message: "body must not contain NUL characters"}
	}
	return body, nil
}
