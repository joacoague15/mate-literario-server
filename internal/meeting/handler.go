package meeting

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/joacoague15/mate-literario-server/internal/account"
	"github.com/joacoague15/mate-literario-server/internal/api"
)

// Handler exposes the meeting endpoints over HTTP.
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

// Register adds the meeting routes to mux.
func (h *Handler) Register(mux *http.ServeMux) {
	mux.Handle("POST /v1/readings/{id}/meetings", h.requireAuth(http.HandlerFunc(h.create)))
	mux.Handle("GET /v1/readings/{id}/meetings", h.requireAuth(http.HandlerFunc(h.list)))
	mux.Handle("GET /v1/meetings/{id}", h.requireAuth(http.HandlerFunc(h.get)))
	mux.Handle("PUT /v1/meetings/{id}", h.requireAuth(http.HandlerFunc(h.update)))
}

// meetingRequest is the body of a create and of an edit.
type meetingRequest struct {
	ScheduledAt *string `json:"scheduled_at"`
	Location    *string `json:"location"`
}

type meetingResponse struct {
	ID          string  `json:"id"`
	ReadingID   string  `json:"reading_id"`
	ScheduledAt string  `json:"scheduled_at"`
	Location    *string `json:"location"` // null, never omitted, when there is none
	CreatedBy   string  `json:"created_by"`
	CreatedAt   string  `json:"created_at"`
}

type meetingListResponse struct {
	Meetings []meetingResponse `json:"meetings"` // [] when empty, never null
}

func (h *Handler) create(w http.ResponseWriter, r *http.Request) {
	h.write(w, r, ErrReadingNotFound, http.StatusCreated, h.svc.Create)
}

func (h *Handler) update(w http.ResponseWriter, r *http.Request) {
	h.write(w, r, ErrNotFound, http.StatusOK, h.svc.Update)
}

// write runs an admin's create or edit on the {id} in the path and answers
// with the meeting and okStatus. notFound is the error for a malformed id.
func (h *Handler) write(w http.ResponseWriter, r *http.Request, notFound error, okStatus int,
	op func(ctx context.Context, caller account.Identity, id int64, in Input) (Meeting, error)) {
	caller, ok := account.IdentityFrom(r.Context())
	if !ok {
		h.internalError(w, errors.New(r.Pattern+" reached without an identity"))
		return
	}
	id, ok := pathID(r)
	if !ok {
		writeNotFound(w, notFound)
		return
	}
	var req meetingRequest
	if err := api.DecodeJSON(w, r, &req); err != nil {
		api.WriteInvalidJSON(w)
		return
	}
	m, err := op(r.Context(), caller, id, Input{ScheduledAt: req.ScheduledAt, Location: req.Location})
	if err != nil {
		h.writeServiceError(w, err)
		return
	}
	api.WriteJSON(w, okStatus, toMeetingResponse(m))
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	if _, ok := account.IdentityFrom(r.Context()); !ok {
		h.internalError(w, errors.New(r.Pattern+" reached without an identity"))
		return
	}
	id, ok := pathID(r)
	if !ok {
		writeNotFound(w, ErrNotFound)
		return
	}
	m, err := h.svc.Get(r.Context(), id)
	if err != nil {
		h.writeServiceError(w, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, toMeetingResponse(m))
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	if _, ok := account.IdentityFrom(r.Context()); !ok {
		h.internalError(w, errors.New(r.Pattern+" reached without an identity"))
		return
	}
	readingID, ok := pathID(r)
	if !ok {
		writeNotFound(w, ErrReadingNotFound)
		return
	}
	meetings, err := h.svc.List(r.Context(), readingID)
	if err != nil {
		h.writeServiceError(w, err)
		return
	}
	resp := meetingListResponse{Meetings: make([]meetingResponse, len(meetings))}
	for i, m := range meetings {
		resp.Meetings[i] = toMeetingResponse(m)
	}
	api.WriteJSON(w, http.StatusOK, resp)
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
	case errors.Is(err, ErrReadingNotFound):
		writeNotFound(w, ErrReadingNotFound)
	case errors.Is(err, ErrReadingFinished):
		api.WriteError(w, http.StatusConflict, "reading_finished", ErrReadingFinished.Error())
	default:
		h.internalError(w, err)
	}
}

func (h *Handler) internalError(w http.ResponseWriter, err error) {
	h.logger.Error("meeting request failed", "error", err.Error(), "request_id", w.Header().Get(api.RequestIDHeader))
	api.WriteError(w, http.StatusInternalServerError, "internal", "internal server error")
}

// writeNotFound sends a 404 whose message is err's text.
func writeNotFound(w http.ResponseWriter, err error) {
	api.WriteError(w, http.StatusNotFound, "not_found", err.Error())
}

func toMeetingResponse(m Meeting) meetingResponse {
	return meetingResponse{
		ID:          strconv.FormatInt(m.ID, 10),
		ReadingID:   strconv.FormatInt(m.ReadingID, 10),
		ScheduledAt: m.ScheduledAt.UTC().Format(time.RFC3339),
		Location:    m.Location,
		CreatedBy:   strconv.FormatInt(m.CreatedBy, 10),
		CreatedAt:   m.CreatedAt.UTC().Format(time.RFC3339),
	}
}
