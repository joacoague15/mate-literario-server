package book

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/joacoague15/mate-literario-server/internal/account"
	"github.com/joacoague15/mate-literario-server/internal/api"
)

// Handler exposes the catalog endpoints over HTTP.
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

// Register adds the catalog routes to mux.
func (h *Handler) Register(mux *http.ServeMux) {
	mux.Handle("POST /v1/books", h.requireAuth(http.HandlerFunc(h.create)))
	mux.Handle("GET /v1/books/{id}", h.requireAuth(http.HandlerFunc(h.get)))
	mux.Handle("PUT /v1/books/{id}", h.requireAuth(http.HandlerFunc(h.update)))
	mux.Handle("PUT /v1/books/{id}/cover", h.requireAuth(http.HandlerFunc(h.setCover)))
	mux.Handle("DELETE /v1/books/{id}/cover", h.requireAuth(http.HandlerFunc(h.removeCover)))
}

type createRequest struct {
	Title  string `json:"title"`
	Author string `json:"author"`
}

// updateRequest fields that are missing or null keep their stored value.
type updateRequest struct {
	Title  *string `json:"title"`
	Author *string `json:"author"`
}

type setCoverRequest struct {
	CoverURL *string `json:"cover_url"` // missing or null fails validation
}

type bookResponse struct {
	ID        string  `json:"id"`
	Title     string  `json:"title"`
	Author    string  `json:"author"`
	CoverURL  *string `json:"cover_url"` // null, never omitted, when there is no cover
	CreatedBy string  `json:"created_by"`
	CreatedAt string  `json:"created_at"`
}

func (h *Handler) create(w http.ResponseWriter, r *http.Request) {
	id, ok := account.IdentityFrom(r.Context())
	if !ok {
		h.internalError(w, errors.New(r.Pattern+" reached without an identity"))
		return
	}
	var req createRequest
	if err := api.DecodeJSON(w, r, &req); err != nil {
		api.WriteInvalidJSON(w)
		return
	}
	b, created, err := h.svc.Create(r.Context(), id.UserID, req.Title, req.Author)
	if err != nil {
		h.writeServiceError(w, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	api.WriteJSON(w, status, toBookResponse(b))
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	if _, ok := account.IdentityFrom(r.Context()); !ok {
		h.internalError(w, errors.New(r.Pattern+" reached without an identity"))
		return
	}
	bookID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || bookID <= 0 {
		writeBookNotFound(w)
		return
	}
	b, err := h.svc.Get(r.Context(), bookID)
	if err != nil {
		h.writeServiceError(w, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, toBookResponse(b))
}

func (h *Handler) update(w http.ResponseWriter, r *http.Request) {
	caller, bookID, ok := h.adminBook(w, r)
	if !ok {
		return
	}
	var req updateRequest
	if err := api.DecodeJSON(w, r, &req); err != nil {
		api.WriteInvalidJSON(w)
		return
	}
	b, err := h.svc.Update(r.Context(), caller, bookID, req.Title, req.Author)
	if err != nil {
		h.writeServiceError(w, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, toBookResponse(b))
}

func (h *Handler) setCover(w http.ResponseWriter, r *http.Request) {
	caller, bookID, ok := h.adminBook(w, r)
	if !ok {
		return
	}
	var req setCoverRequest
	if err := api.DecodeJSON(w, r, &req); err != nil {
		api.WriteInvalidJSON(w)
		return
	}
	var coverURL string
	if req.CoverURL != nil {
		coverURL = *req.CoverURL
	}
	b, err := h.svc.SetCover(r.Context(), caller, bookID, coverURL)
	if err != nil {
		h.writeServiceError(w, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, toBookResponse(b))
}

func (h *Handler) removeCover(w http.ResponseWriter, r *http.Request) {
	caller, bookID, ok := h.adminBook(w, r)
	if !ok {
		return
	}
	b, err := h.svc.RemoveCover(r.Context(), caller, bookID)
	if err != nil {
		h.writeServiceError(w, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, toBookResponse(b))
}

// adminBook returns the caller and the book id of an admin's edit. It
// answers 403 to a non-admin before looking at the id or the body, so a
// non-admin gets the same answer whatever they send; the service checks
// admin again. ok is false when a response was already written.
func (h *Handler) adminBook(w http.ResponseWriter, r *http.Request) (caller account.Identity, bookID int64, ok bool) {
	caller, ok = account.IdentityFrom(r.Context())
	if !ok {
		h.internalError(w, errors.New(r.Pattern+" reached without an identity"))
		return account.Identity{}, 0, false
	}
	if !caller.IsAdmin {
		h.writeServiceError(w, ErrForbidden)
		return account.Identity{}, 0, false
	}
	bookID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || bookID <= 0 {
		writeBookNotFound(w)
		return account.Identity{}, 0, false
	}
	return caller, bookID, true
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
		writeBookNotFound(w)
	case errors.Is(err, ErrDuplicate):
		api.WriteError(w, http.StatusConflict, "book_already_exists", ErrDuplicate.Error())
	default:
		h.internalError(w, err)
	}
}

func (h *Handler) internalError(w http.ResponseWriter, err error) {
	h.logger.Error("book request failed", "error", err.Error(), "request_id", w.Header().Get(api.RequestIDHeader))
	api.WriteError(w, http.StatusInternalServerError, "internal", "internal server error")
}

func writeBookNotFound(w http.ResponseWriter) {
	api.WriteError(w, http.StatusNotFound, "not_found", ErrNotFound.Error())
}

func toBookResponse(b Book) bookResponse {
	return bookResponse{
		ID:        strconv.FormatInt(b.ID, 10),
		Title:     b.Title,
		Author:    b.Author,
		CoverURL:  b.CoverURL,
		CreatedBy: strconv.FormatInt(b.CreatedBy, 10),
		CreatedAt: b.CreatedAt.UTC().Format(time.RFC3339),
	}
}
