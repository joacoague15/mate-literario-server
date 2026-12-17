package comment

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/joacoague15/mate-literario-server/internal/comment/commentdb"
)

const (
	uniqueViolation = "23505"
	// oneLivePerMember is the partial unique index from
	// 00004_one_comment_per_book.sql.
	oneLivePerMember = "comments_one_live_per_member"
)

// PgStore is the PostgreSQL Store, built on the sqlc queries.
type PgStore struct {
	q *commentdb.Queries
}

// NewStore returns a Store backed by pool.
func NewStore(pool *pgxpool.Pool) *PgStore {
	return &PgStore{q: commentdb.New(pool)}
}

// Create inserts a comment on a reviewable book. A picked
// proposal and its book are never deleted and a proposal's status only moves
// forward, so the check and the insert need no transaction. A second live comment by the same member on
// the same book is rejected by oneLivePerMember.
func (s *PgStore) Create(ctx context.Context, bookID, userID int64, body string) (Comment, error) {
	book, err := s.q.GetBookReviewability(ctx, bookID)
	if err != nil {
		return Comment{}, fmt.Errorf("select book reviewability: %w", err)
	}
	if !book.BookExists {
		return Comment{}, ErrBookNotFound
	}
	if !book.Reviewable {
		return Comment{}, ErrBookNotRead
	}
	row, err := s.q.CreateComment(ctx, commentdb.CreateCommentParams{BookID: bookID, UserID: userID, Body: body})
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == uniqueViolation && pgErr.ConstraintName == oneLivePerMember {
			return Comment{}, ErrAlreadyCommented
		}
		return Comment{}, fmt.Errorf("insert comment: %w", err)
	}
	return toComment(commentdb.ListCommentsByBookRow(row)), nil
}

// List returns one keyset page of a book's live comments.
func (s *PgStore) List(ctx context.Context, bookID, afterID int64, limit int32) ([]Comment, error) {
	if err := s.requireBook(ctx, bookID); err != nil {
		return nil, err
	}
	rows, err := s.q.ListCommentsByBook(ctx, commentdb.ListCommentsByBookParams{BookID: bookID, AfterID: afterID, RowLimit: limit})
	if err != nil {
		return nil, fmt.Errorf("select comments: %w", err)
	}
	comments := make([]Comment, len(rows))
	for i, r := range rows {
		comments[i] = toComment(r)
	}
	return comments, nil
}

// Owner returns the comment's author and whether it is deleted.
func (s *PgStore) Owner(ctx context.Context, id int64) (int64, bool, error) {
	row, err := s.q.GetCommentOwner(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, false, ErrNotFound
	}
	if err != nil {
		return 0, false, fmt.Errorf("select comment owner: %w", err)
	}
	return row.UserID, row.DeletedAt.Valid, nil
}

// Update replaces the body of userID's live comment.
func (s *PgStore) Update(ctx context.Context, id, userID int64, body string) (Comment, error) {
	row, err := s.q.UpdateComment(ctx, commentdb.UpdateCommentParams{ID: id, UserID: userID, Body: body})
	if errors.Is(err, pgx.ErrNoRows) {
		return Comment{}, ErrNotFound
	}
	if err != nil {
		return Comment{}, fmt.Errorf("update comment: %w", err)
	}
	return toComment(commentdb.ListCommentsByBookRow(row)), nil
}

// Delete soft-deletes userID's live comment.
func (s *PgStore) Delete(ctx context.Context, id, userID int64) error {
	if err := s.q.DeleteComment(ctx, commentdb.DeleteCommentParams{ID: id, UserID: userID}); err != nil {
		return fmt.Errorf("soft-delete comment: %w", err)
	}
	return nil
}

func (s *PgStore) requireBook(ctx context.Context, bookID int64) error {
	exists, err := s.q.BookExists(ctx, bookID)
	if err != nil {
		return fmt.Errorf("select book: %w", err)
	}
	if !exists {
		return ErrBookNotFound
	}
	return nil
}

// toComment maps a row. The create and update rows have the same fields and
// are converted to the list row by their callers.
func toComment(r commentdb.ListCommentsByBookRow) Comment {
	c := Comment{
		ID:         r.ID,
		BookID:     r.BookID,
		UserID:     r.UserID,
		AuthorName: r.DisplayName,
		Body:       r.Body,
		CreatedAt:  r.CreatedAt,
	}
	if r.EditedAt.Valid {
		editedAt := r.EditedAt.Time
		c.EditedAt = &editedAt
	}
	return c
}
