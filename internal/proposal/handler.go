package proposal

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/joacoague15/mate-literario-server/internal/account"
	"github.com/joacoague15/mate-literario-server/internal/api"
)

// Handler exposes the proposal endpoints over HTTP.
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

// Register adds the proposal routes to mux.
func (h *Handler) Register(mux *http.ServeMux) {
	mux.Handle("POST /v1/books/{id}/proposals", h.requireAuth(http.HandlerFunc(h.create)))
	mux.Handle("GET /v1/proposals/{id}", h.requireAuth(http.HandlerFunc(h.get)))
}

type createRequest struct {
	Pitch string `json:"pitch"`
}

type proposalResponse struct {
	ID         string  `json:"id"`
	BookID     string  `json:"book_id"`
	ProposedBy string  `json:"proposed_by"`
	Status     string  `json:"status"`
	Pitch      *string `json:"pitch"` // null, never omitted, when there is no pitch
	CreatedAt  string  `json:"created_at"`
}

func (h *Handler) create(w http.ResponseWriter, r *http.Request) {
	id, ok := account.IdentityFrom(r.Context())
	if !ok {
		h.internalError(w, errors.New(r.Pattern+" reached without an identity"))
		return
	}
	bookID, ok := pathID(r)
	if !ok {
		writeNotFound(w, ErrBookNotFound)
		return
	}
	var req createRequest
	if err := api.DecodeJSON(w, r, &req); err != nil {
		api.WriteInvalidJSON(w)
		return
	}
	p, created, err := h.svc.Create(r.Context(), id.UserID, bookID, req.Pitch)
	if err != nil {
		h.writeServiceError(w, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	api.WriteJSON(w, status, toProposalResponse(p))
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	if _, ok := account.IdentityFrom(r.Context()); !ok {
		h.internalError(w, errors.New(r.Pattern+" reached without an identity"))
		return
	}
	proposalID, ok := pathID(r)
	if !ok {
		writeNotFound(w, ErrNotFound)
		return
	}
	p, err := h.svc.Get(r.Context(), proposalID)
	if err != nil {
		h.writeServiceError(w, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, toProposalResponse(p))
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
		writeNotFound(w, ErrBookNotFound)
	case errors.Is(err, ErrNotFound):
		writeNotFound(w, ErrNotFound)
	default:
		h.internalError(w, err)
	}
}

func (h *Handler) internalError(w http.ResponseWriter, err error) {
	h.logger.Error("proposal request failed", "error", err.Error(), "request_id", w.Header().Get(api.RequestIDHeader))
	api.WriteError(w, http.StatusInternalServerError, "internal", "internal server error")
}

// writeNotFound sends a 404 whose message is err's text.
func writeNotFound(w http.ResponseWriter, err error) {
	api.WriteError(w, http.StatusNotFound, "not_found", err.Error())
}

func toProposalResponse(p Proposal) proposalResponse {
	return proposalResponse{
		ID:         strconv.FormatInt(p.ID, 10),
		BookID:     strconv.FormatInt(p.BookID, 10),
		ProposedBy: strconv.FormatInt(p.ProposedBy, 10),
		Status:     p.Status,
		Pitch:      p.Pitch,
		CreatedAt:  p.CreatedAt.UTC().Format(time.RFC3339),
	}
}
