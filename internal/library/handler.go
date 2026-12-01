package library

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/joacoague15/mate-literario-server/internal/account"
	"github.com/joacoague15/mate-literario-server/internal/api"
)

// Handler exposes the library endpoint over HTTP.
type Handler struct {
	svc         *Service
	logger      *slog.Logger
	requireAuth func(http.Handler) http.Handler
}

// NewHandler returns a Handler for svc. requireAuth must reject requests
// without a valid session and put the caller's account.Identity in the context.
func NewHandler(svc *Service, logger *slog.Logger, requireAuth func(http.Handler) http.Handler) *Handler {
	return &Handler{svc: svc, logger: logger, requireAuth: requireAuth}
}

// Register adds the library route to mux.
func (h *Handler) Register(mux *http.ServeMux) {
	mux.Handle("GET /v1/library", h.requireAuth(http.HandlerFunc(h.list)))
}

// The three nested objects have the fields of the Book, Proposal, and Reading
// schemas in openapi.yaml, as the book, proposal, and reading endpoints return
// them.

type bookResponse struct {
	ID        string  `json:"id"`
	Title     string  `json:"title"`
	Author    string  `json:"author"`
	CoverURL  *string `json:"cover_url"` // null, never omitted, when there is no cover
	CreatedBy string  `json:"created_by"`
	CreatedAt string  `json:"created_at"`
}

type proposalResponse struct {
	ID             string  `json:"id"`
	BookID         string  `json:"book_id"`
	ProposedBy     string  `json:"proposed_by"`
	ProposedByName string  `json:"proposed_by_display_name"`
	Status         string  `json:"status"`
	Pitch          *string `json:"pitch"` // null, never omitted, when there is no pitch
	CreatedAt      string  `json:"created_at"`
	VoteCount      int64   `json:"vote_count"`
	Voted          bool    `json:"voted"`
}

type readingResponse struct {
	ID         string  `json:"id"`
	ProposalID string  `json:"proposal_id"`
	BookID     string  `json:"book_id"`
	Status     string  `json:"status"`
	StartsOn   *string `json:"starts_on"` // null, never omitted, when unset
	EndsOn     *string `json:"ends_on"`   // null, never omitted, when unset
	CreatedBy  string  `json:"created_by"`
	CreatedAt  string  `json:"created_at"`
}

type entryResponse struct {
	Book     bookResponse     `json:"book"`
	Proposal proposalResponse `json:"proposal"`
	Reading  *readingResponse `json:"reading"` // null when the proposal has no reading
}

type pageResponse struct {
	Entries    []entryResponse `json:"entries"`     // [] when empty, never null
	NextCursor *string         `json:"next_cursor"` // null on the last page
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	id, ok := account.IdentityFrom(r.Context())
	if !ok {
		h.internalError(w, errors.New(r.Pattern+" reached without an identity"))
		return
	}
	q := r.URL.Query()
	page, err := h.svc.List(r.Context(), id.UserID, q.Get("status"), q.Get("limit"), q.Get("cursor"))
	if err != nil {
		h.writeServiceError(w, err)
		return
	}
	resp := pageResponse{Entries: make([]entryResponse, len(page.Entries))}
	for i, e := range page.Entries {
		resp.Entries[i] = toEntryResponse(e)
	}
	if page.NextCursor != "" {
		resp.NextCursor = &page.NextCursor
	}
	api.WriteJSON(w, http.StatusOK, resp)
}

// writeServiceError maps the service's known errors to statuses; anything
// else is unexpected.
func (h *Handler) writeServiceError(w http.ResponseWriter, err error) {
	var verr *ValidationError
	if errors.As(err, &verr) {
		api.WriteError(w, http.StatusUnprocessableEntity, "validation_failed", verr.Message)
		return
	}
	h.internalError(w, err)
}

func (h *Handler) internalError(w http.ResponseWriter, err error) {
	h.logger.Error("library request failed", "error", err.Error(), "request_id", w.Header().Get(api.RequestIDHeader))
	api.WriteError(w, http.StatusInternalServerError, "internal", "internal server error")
}

func toEntryResponse(e Entry) entryResponse {
	bookID := strconv.FormatInt(e.Book.ID, 10)
	proposalID := strconv.FormatInt(e.Proposal.ID, 10)
	resp := entryResponse{
		Book: bookResponse{
			ID:        bookID,
			Title:     e.Book.Title,
			Author:    e.Book.Author,
			CoverURL:  e.Book.CoverURL,
			CreatedBy: strconv.FormatInt(e.Book.CreatedBy, 10),
			CreatedAt: formatTime(e.Book.CreatedAt),
		},
		Proposal: proposalResponse{
			ID:             proposalID,
			BookID:         bookID,
			ProposedBy:     strconv.FormatInt(e.Proposal.ProposedBy, 10),
			ProposedByName: e.Proposal.ProposedByName,
			Status:         e.Proposal.Status,
			Pitch:          e.Proposal.Pitch,
			CreatedAt:      formatTime(e.Proposal.CreatedAt),
			VoteCount:      e.Proposal.VoteCount,
			Voted:          e.Proposal.Voted,
		},
	}
	if e.Reading != nil {
		resp.Reading = &readingResponse{
			ID:         strconv.FormatInt(e.Reading.ID, 10),
			ProposalID: proposalID,
			BookID:     bookID,
			Status:     e.Proposal.Status, // a reading has no status of its own
			StartsOn:   formatDate(e.Reading.StartsOn),
			EndsOn:     formatDate(e.Reading.EndsOn),
			CreatedBy:  strconv.FormatInt(e.Reading.CreatedBy, 10),
			CreatedAt:  formatTime(e.Reading.CreatedAt),
		}
	}
	return resp
}

func formatTime(t time.Time) string {
	return t.UTC().Format(time.RFC3339)
}

func formatDate(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := t.Format(time.DateOnly)
	return &s
}
