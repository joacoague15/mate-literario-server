package attendance

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/joacoague15/mate-literario-server/internal/account"
	"github.com/joacoague15/mate-literario-server/internal/api"
)

// Handler exposes the attendance endpoints over HTTP.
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

// Register adds the attendance routes to mux.
func (h *Handler) Register(mux *http.ServeMux) {
	mux.Handle("PUT /v1/proposals/{id}/attendances/{user_id}", h.requireAuth(http.HandlerFunc(h.confirm)))
	mux.Handle("DELETE /v1/proposals/{id}/attendances/{user_id}", h.requireAuth(http.HandlerFunc(h.unconfirm)))
	mux.Handle("GET /v1/proposals/{id}/attendances", h.requireAuth(http.HandlerFunc(h.list)))
}

type attendanceResponse struct {
	ID          string `json:"id"`
	ProposalID  string `json:"proposal_id"`
	UserID      string `json:"user_id"`
	UserName    string `json:"user_display_name"`
	ConfirmedBy string `json:"confirmed_by"`
	ConfirmedAt string `json:"confirmed_at"`
}

type attendanceListResponse struct {
	Attendances []attendanceResponse `json:"attendances"` // [] when empty, never null
}

// confirm and unconfirm read no body, like PUT/DELETE /v1/proposals/{id}/vote.
func (h *Handler) confirm(w http.ResponseWriter, r *http.Request) {
	caller, proposalID, userID, ok := h.writeTarget(w, r)
	if !ok {
		return
	}
	a, err := h.svc.Confirm(r.Context(), caller, proposalID, userID)
	if err != nil {
		h.writeServiceError(w, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, toAttendanceResponse(a))
}

func (h *Handler) unconfirm(w http.ResponseWriter, r *http.Request) {
	caller, proposalID, userID, ok := h.writeTarget(w, r)
	if !ok {
		return
	}
	if err := h.svc.Unconfirm(r.Context(), caller, proposalID, userID); err != nil {
		h.writeServiceError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// writeTarget reads the caller and both path ids of a write route. When it
// reports false it has already written the response.
func (h *Handler) writeTarget(w http.ResponseWriter, r *http.Request) (caller account.Identity, proposalID, userID int64, ok bool) {
	caller, ok = account.IdentityFrom(r.Context())
	if !ok {
		h.internalError(w, errors.New(r.Pattern+" reached without an identity"))
		return caller, 0, 0, false
	}
	if proposalID, ok = pathID(r, "id"); !ok {
		writeNotFound(w, ErrProposalNotFound)
		return caller, 0, 0, false
	}
	if userID, ok = pathID(r, "user_id"); !ok {
		writeNotFound(w, ErrMemberNotFound)
		return caller, 0, 0, false
	}
	return caller, proposalID, userID, true
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	if _, ok := account.IdentityFrom(r.Context()); !ok {
		h.internalError(w, errors.New(r.Pattern+" reached without an identity"))
		return
	}
	proposalID, ok := pathID(r, "id")
	if !ok {
		writeNotFound(w, ErrProposalNotFound)
		return
	}
	attendances, err := h.svc.List(r.Context(), proposalID)
	if err != nil {
		h.writeServiceError(w, err)
		return
	}
	resp := attendanceListResponse{Attendances: make([]attendanceResponse, len(attendances))}
	for i, a := range attendances {
		resp.Attendances[i] = toAttendanceResponse(a)
	}
	api.WriteJSON(w, http.StatusOK, resp)
}

// pathID parses the named path value; only a positive int64 is valid.
func pathID(r *http.Request, name string) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue(name), 10, 64)
	return id, err == nil && id > 0
}

// writeServiceError maps the service's known errors to statuses; anything
// else is unexpected.
func (h *Handler) writeServiceError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrForbidden):
		api.WriteError(w, http.StatusForbidden, "forbidden", ErrForbidden.Error())
	case errors.Is(err, ErrProposalNotFound):
		writeNotFound(w, ErrProposalNotFound)
	case errors.Is(err, ErrProposalNotPicked):
		api.WriteError(w, http.StatusConflict, "proposal_not_picked", ErrProposalNotPicked.Error())
	case errors.Is(err, ErrMemberNotFound):
		writeNotFound(w, ErrMemberNotFound)
	default:
		h.internalError(w, err)
	}
}

func (h *Handler) internalError(w http.ResponseWriter, err error) {
	h.logger.Error("attendance request failed", "error", err.Error(), "request_id", w.Header().Get(api.RequestIDHeader))
	api.WriteError(w, http.StatusInternalServerError, "internal", "internal server error")
}

// writeNotFound sends a 404 whose message is err's text.
func writeNotFound(w http.ResponseWriter, err error) {
	api.WriteError(w, http.StatusNotFound, "not_found", err.Error())
}

func toAttendanceResponse(a Attendance) attendanceResponse {
	return attendanceResponse{
		ID:          strconv.FormatInt(a.ID, 10),
		ProposalID:  strconv.FormatInt(a.ProposalID, 10),
		UserID:      strconv.FormatInt(a.UserID, 10),
		UserName:    a.UserName,
		ConfirmedBy: strconv.FormatInt(a.ConfirmedBy, 10),
		ConfirmedAt: a.ConfirmedAt.UTC().Format(time.RFC3339),
	}
}
