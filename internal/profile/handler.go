package profile

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/joacoague15/mate-literario-server/internal/account"
	"github.com/joacoague15/mate-literario-server/internal/api"
)

// Handler exposes the profile endpoint over HTTP.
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

// Register adds the profile route to mux.
func (h *Handler) Register(mux *http.ServeMux) {
	mux.Handle("GET /v1/users/{id}/profile", h.requireAuth(http.HandlerFunc(h.get)))
}

type profileResponse struct {
	UserID           string `json:"user_id"`
	DisplayName      string `json:"display_name"`
	MeetingsAttended int64  `json:"meetings_attended"`
	BooksRated       int64  `json:"books_rated"`
	TotalXP          int64  `json:"total_xp"`
	Level            int64  `json:"level"`
}

// get serves any member's profile to any signed-in member; the caller's
// identity only proves they are signed in.
func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	if _, ok := account.IdentityFrom(r.Context()); !ok {
		h.internalError(w, errors.New(r.Pattern+" reached without an identity"))
		return
	}
	userID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || userID <= 0 {
		writeNotFound(w)
		return
	}
	p, err := h.svc.Get(r.Context(), userID)
	if errors.Is(err, ErrNotFound) {
		writeNotFound(w)
		return
	}
	if err != nil {
		h.internalError(w, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, profileResponse{
		UserID:           strconv.FormatInt(p.UserID, 10),
		DisplayName:      p.DisplayName,
		MeetingsAttended: p.MeetingsAttended,
		BooksRated:       p.BooksRated,
		TotalXP:          p.TotalXP,
		Level:            p.Level,
	})
}

func (h *Handler) internalError(w http.ResponseWriter, err error) {
	h.logger.Error("profile request failed", "error", err.Error(), "request_id", w.Header().Get(api.RequestIDHeader))
	api.WriteError(w, http.StatusInternalServerError, "internal", "internal server error")
}

func writeNotFound(w http.ResponseWriter) {
	api.WriteError(w, http.StatusNotFound, "not_found", ErrNotFound.Error())
}
