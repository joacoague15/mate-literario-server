package reading

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/joacoague15/mate-literario-server/internal/account"
	"github.com/joacoague15/mate-literario-server/internal/api"
)

// Handler exposes the reading endpoints over HTTP.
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

// Register adds the reading routes to mux.
func (h *Handler) Register(mux *http.ServeMux) {
	mux.Handle("POST /v1/readings", h.requireAuth(http.HandlerFunc(h.start)))
	mux.Handle("GET /v1/readings/{id}", h.requireAuth(http.HandlerFunc(h.get)))
	mux.Handle("PUT /v1/readings/{id}/finished", h.requireAuth(http.HandlerFunc(h.finish)))
}

type startRequest struct {
	ProposalID *string `json:"proposal_id"`
	BookID     *string `json:"book_id"`
	StartsOn   *string `json:"starts_on"`
	EndsOn     *string `json:"ends_on"`
}

type finishRequest struct {
	EndsOn *string `json:"ends_on"`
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

func (h *Handler) start(w http.ResponseWriter, r *http.Request) {
	caller, ok := account.IdentityFrom(r.Context())
	if !ok {
		h.internalError(w, errors.New(r.Pattern+" reached without an identity"))
		return
	}
	var req startRequest
	if err := api.DecodeJSON(w, r, &req); err != nil {
		api.WriteInvalidJSON(w)
		return
	}
	reading, created, err := h.svc.Start(r.Context(), caller, StartInput{
		ProposalID: req.ProposalID,
		BookID:     req.BookID,
		StartsOn:   req.StartsOn,
		EndsOn:     req.EndsOn,
	})
	if err != nil {
		h.writeServiceError(w, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	api.WriteJSON(w, status, toReadingResponse(reading))
}

func (h *Handler) finish(w http.ResponseWriter, r *http.Request) {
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
	var req finishRequest
	if err := api.DecodeJSON(w, r, &req); err != nil {
		api.WriteInvalidJSON(w)
		return
	}
	reading, err := h.svc.Finish(r.Context(), caller, id, req.EndsOn)
	if err != nil {
		h.writeServiceError(w, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, toReadingResponse(reading))
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		writeNotFound(w, ErrNotFound)
		return
	}
	reading, err := h.svc.Get(r.Context(), id)
	if err != nil {
		h.writeServiceError(w, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, toReadingResponse(reading))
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
	case errors.Is(err, ErrProposalNotFound):
		writeNotFound(w, ErrProposalNotFound)
	case errors.Is(err, ErrBookNotFound):
		writeNotFound(w, ErrBookNotFound)
	case errors.Is(err, ErrProposalNotOpen):
		api.WriteError(w, http.StatusConflict, "proposal_not_open", ErrProposalNotOpen.Error())
	case errors.Is(err, ErrReadingInProgress):
		api.WriteError(w, http.StatusConflict, "reading_in_progress", ErrReadingInProgress.Error())
	default:
		h.internalError(w, err)
	}
}

func (h *Handler) internalError(w http.ResponseWriter, err error) {
	h.logger.Error("reading request failed", "error", err.Error(), "request_id", w.Header().Get(api.RequestIDHeader))
	api.WriteError(w, http.StatusInternalServerError, "internal", "internal server error")
}

// writeNotFound sends a 404 whose message is err's text.
func writeNotFound(w http.ResponseWriter, err error) {
	api.WriteError(w, http.StatusNotFound, "not_found", err.Error())
}

func toReadingResponse(r Reading) readingResponse {
	return readingResponse{
		ID:         strconv.FormatInt(r.ID, 10),
		ProposalID: strconv.FormatInt(r.ProposalID, 10),
		BookID:     strconv.FormatInt(r.BookID, 10),
		Status:     r.Status,
		StartsOn:   formatDate(r.StartsOn),
		EndsOn:     formatDate(r.EndsOn),
		CreatedBy:  strconv.FormatInt(r.CreatedBy, 10),
		CreatedAt:  r.CreatedAt.UTC().Format(time.RFC3339),
	}
}

func formatDate(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := t.Format(time.DateOnly)
	return &s
}
