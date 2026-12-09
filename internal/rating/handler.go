package rating

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/joacoague15/mate-literario-server/internal/account"
	"github.com/joacoague15/mate-literario-server/internal/api"
)

// Handler exposes the rating endpoints over HTTP.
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

// Register adds the rating routes to mux.
func (h *Handler) Register(mux *http.ServeMux) {
	mux.Handle("PUT /v1/books/{id}/rating", h.requireAuth(http.HandlerFunc(h.rate)))
	mux.Handle("GET /v1/books/{id}/rating", h.requireAuth(http.HandlerFunc(h.get)))
}

// ratingRequest is the body of a rating. A score that is not a JSON integer
// fails decoding; a pointer tells an absent or null score from a value.
type ratingRequest struct {
	Score *int `json:"score"`
}

type summaryResponse struct {
	BookID    string           `json:"book_id"`
	Average   *float64         `json:"average"` // null, never omitted, when nobody has rated
	Count     int64            `json:"count"`
	YourScore *int             `json:"your_score"` // null, never omitted, when the caller has not rated
	Reviews   []reviewResponse `json:"reviews"`    // [] when empty, never null
}

type reviewResponse struct {
	UserID      string           `json:"user_id"`
	DisplayName string           `json:"display_name"`
	Score       *int             `json:"score"`   // null, never omitted, when the member has not rated
	Comment     *commentResponse `json:"comment"` // null, never omitted, when the member has no comment
}

type commentResponse struct {
	ID        string  `json:"id"`
	Body      string  `json:"body"`
	CreatedAt string  `json:"created_at"`
	EditedAt  *string `json:"edited_at"` // null, never omitted, until the first edit
}

func (h *Handler) rate(w http.ResponseWriter, r *http.Request) {
	caller, ok := account.IdentityFrom(r.Context())
	if !ok {
		h.internalError(w, errors.New(r.Pattern+" reached without an identity"))
		return
	}
	bookID, ok := pathID(r)
	if !ok {
		writeBookNotFound(w)
		return
	}
	var req ratingRequest
	if err := api.DecodeJSON(w, r, &req); err != nil {
		api.WriteInvalidJSON(w)
		return
	}
	sum, err := h.svc.Rate(r.Context(), caller, bookID, req.Score)
	if err != nil {
		h.writeServiceError(w, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, toSummaryResponse(sum))
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	caller, ok := account.IdentityFrom(r.Context())
	if !ok {
		h.internalError(w, errors.New(r.Pattern+" reached without an identity"))
		return
	}
	bookID, ok := pathID(r)
	if !ok {
		writeBookNotFound(w)
		return
	}
	sum, err := h.svc.Get(r.Context(), caller, bookID)
	if err != nil {
		h.writeServiceError(w, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, toSummaryResponse(sum))
}

// pathID parses the {id} path value; only a positive int64 is valid.
func pathID(r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	return id, err == nil && id > 0
}

// writeServiceError maps the service's known errors to statuses; anything
// else is unexpected.
func (h *Handler) writeServiceError(w http.ResponseWriter, err error) {
	var verr *ValidationError
	switch {
	case errors.As(err, &verr):
		api.WriteError(w, http.StatusUnprocessableEntity, "validation_failed", verr.Message)
	case errors.Is(err, ErrBookNotFound):
		writeBookNotFound(w)
	case errors.Is(err, ErrBookNotRead):
		api.WriteError(w, http.StatusConflict, "book_not_read", ErrBookNotRead.Error())
	default:
		h.internalError(w, err)
	}
}

func (h *Handler) internalError(w http.ResponseWriter, err error) {
	h.logger.Error("rating request failed", "error", err.Error(), "request_id", w.Header().Get(api.RequestIDHeader))
	api.WriteError(w, http.StatusInternalServerError, "internal", "internal server error")
}

func writeBookNotFound(w http.ResponseWriter) {
	api.WriteError(w, http.StatusNotFound, "not_found", ErrBookNotFound.Error())
}

func toSummaryResponse(s Summary) summaryResponse {
	resp := summaryResponse{
		BookID:    strconv.FormatInt(s.BookID, 10),
		Average:   s.Average,
		Count:     s.Count,
		YourScore: s.YourScore,
		Reviews:   make([]reviewResponse, len(s.Reviews)),
	}
	for i, r := range s.Reviews {
		resp.Reviews[i] = reviewResponse{
			UserID:      strconv.FormatInt(r.UserID, 10),
			DisplayName: r.DisplayName,
			Score:       r.Score,
		}
		if r.Comment != nil {
			c := &commentResponse{
				ID:        strconv.FormatInt(r.Comment.ID, 10),
				Body:      r.Comment.Body,
				CreatedAt: r.Comment.CreatedAt.UTC().Format(time.RFC3339),
			}
			if r.Comment.EditedAt != nil {
				editedAt := r.Comment.EditedAt.UTC().Format(time.RFC3339)
				c.EditedAt = &editedAt
			}
			resp.Reviews[i].Comment = c
		}
	}
	return resp
}
