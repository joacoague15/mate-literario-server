package comment

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/joacoague15/mate-literario-server/internal/account"
	"github.com/joacoague15/mate-literario-server/internal/api"
)

// Handler exposes the comment endpoints over HTTP.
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

// Register adds the comment routes to mux.
func (h *Handler) Register(mux *http.ServeMux) {
	mux.Handle("POST /v1/books/{id}/comments", h.requireAuth(http.HandlerFunc(h.create)))
	mux.Handle("GET /v1/books/{id}/comments", h.requireAuth(http.HandlerFunc(h.list)))
	mux.Handle("PUT /v1/comments/{id}", h.requireAuth(http.HandlerFunc(h.update)))
	mux.Handle("DELETE /v1/comments/{id}", h.requireAuth(http.HandlerFunc(h.delete)))
}

// commentRequest is the body of a create and of an edit.
type commentRequest struct {
	Body string `json:"body"`
}

type commentResponse struct {
	ID                string  `json:"id"`
	BookID            string  `json:"book_id"`
	UserID            string  `json:"user_id"`
	AuthorDisplayName string  `json:"author_display_name"`
	Body              string  `json:"body"`
	CreatedAt         string  `json:"created_at"`
	EditedAt          *string `json:"edited_at"` // null, never omitted, until the first edit
}

type commentPageResponse struct {
	Comments   []commentResponse `json:"comments"`    // [] when empty, never null
	NextCursor *string           `json:"next_cursor"` // null on the last page
}

func (h *Handler) create(w http.ResponseWriter, r *http.Request) {
	caller, ok := account.IdentityFrom(r.Context())
	if !ok {
		h.internalError(w, errors.New(r.Pattern+" reached without an identity"))
		return
	}
	bookID, ok := pathID(r)
	if !ok {
		writeNotFound(w, ErrBookNotFound)
		return
	}
	var req commentRequest
	if err := api.DecodeJSON(w, r, &req); err != nil {
		api.WriteInvalidJSON(w)
		return
	}
	c, err := h.svc.Create(r.Context(), caller, bookID, req.Body)
	if err != nil {
		h.writeServiceError(w, err)
		return
	}
	api.WriteJSON(w, http.StatusCreated, toCommentResponse(c))
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	if _, ok := account.IdentityFrom(r.Context()); !ok {
		h.internalError(w, errors.New(r.Pattern+" reached without an identity"))
		return
	}
	bookID, ok := pathID(r)
	if !ok {
		writeNotFound(w, ErrBookNotFound)
		return
	}
	q := r.URL.Query()
	page, err := h.svc.List(r.Context(), bookID, q.Get("limit"), q.Get("cursor"))
	if err != nil {
		h.writeServiceError(w, err)
		return
	}
	resp := commentPageResponse{Comments: make([]commentResponse, len(page.Comments))}
	for i, c := range page.Comments {
		resp.Comments[i] = toCommentResponse(c)
	}
	if page.NextCursor != "" {
		resp.NextCursor = &page.NextCursor
	}
	api.WriteJSON(w, http.StatusOK, resp)
}

func (h *Handler) update(w http.ResponseWriter, r *http.Request) {
	caller, ok := account.IdentityFrom(r.Context())
	if !ok {
		h.internalError(w, errors.New(r.Pattern+" reached without an identity"))
		return
	}
	id, ok := pathID(r)
	if !ok {
		writeNotFound(w, ErrNotFound)
		return
	}
	var req commentRequest
	if err := api.DecodeJSON(w, r, &req); err != nil {
		api.WriteInvalidJSON(w)
		return
	}
	c, err := h.svc.Update(r.Context(), caller, id, req.Body)
	if err != nil {
		h.writeServiceError(w, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, toCommentResponse(c))
}

func (h *Handler) delete(w http.ResponseWriter, r *http.Request) {
	caller, ok := account.IdentityFrom(r.Context())
	if !ok {
		h.internalError(w, errors.New(r.Pattern+" reached without an identity"))
		return
	}
	id, ok := pathID(r)
	if !ok {
		writeNotFound(w, ErrNotFound)
		return
	}
	if err := h.svc.Delete(r.Context(), caller, id); err != nil {
		h.writeServiceError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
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
	case errors.Is(err, ErrForbidden):
		api.WriteError(w, http.StatusForbidden, "forbidden", ErrForbidden.Error())
	case errors.Is(err, ErrNotFound):
		writeNotFound(w, ErrNotFound)
	case errors.Is(err, ErrBookNotFound):
		writeNotFound(w, ErrBookNotFound)
	case errors.Is(err, ErrBookNotRead):
		api.WriteError(w, http.StatusConflict, "book_not_read", ErrBookNotRead.Error())
	case errors.Is(err, ErrAlreadyCommented):
		api.WriteError(w, http.StatusConflict, "already_commented", ErrAlreadyCommented.Error())
	default:
		h.internalError(w, err)
	}
}

func (h *Handler) internalError(w http.ResponseWriter, err error) {
	h.logger.Error("comment request failed", "error", err.Error(), "request_id", w.Header().Get(api.RequestIDHeader))
	api.WriteError(w, http.StatusInternalServerError, "internal", "internal server error")
}

// writeNotFound sends a 404 whose message is err's text.
func writeNotFound(w http.ResponseWriter, err error) {
	api.WriteError(w, http.StatusNotFound, "not_found", err.Error())
}

func toCommentResponse(c Comment) commentResponse {
	resp := commentResponse{
		ID:                strconv.FormatInt(c.ID, 10),
		BookID:            strconv.FormatInt(c.BookID, 10),
		UserID:            strconv.FormatInt(c.UserID, 10),
		AuthorDisplayName: c.AuthorName,
		Body:              c.Body,
		CreatedAt:         c.CreatedAt.UTC().Format(time.RFC3339),
	}
	if c.EditedAt != nil {
		editedAt := c.EditedAt.UTC().Format(time.RFC3339)
		resp.EditedAt = &editedAt
	}
	return resp
}
