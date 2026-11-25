package account

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/joacoague15/mate-literario-server/internal/api"
)

// Handler exposes the account endpoints over HTTP.
type Handler struct {
	svc    *Service
	logger *slog.Logger
}

// NewHandler returns a Handler for svc.
func NewHandler(svc *Service, logger *slog.Logger) *Handler {
	return &Handler{svc: svc, logger: logger}
}

// Register adds the account routes to mux.
func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/users", h.signUp)
	mux.HandleFunc("POST /v1/sessions", h.logIn)
	mux.Handle("DELETE /v1/sessions/current", h.RequireAuth(http.HandlerFunc(h.logOut)))
}

// RequireAuth lets a request through only with a valid bearer token, and
// puts the caller's Identity in its context.
func (h *Handler) RequireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token, ok := bearerToken(r.Header.Get("Authorization"))
		if !ok {
			writeUnauthenticated(w)
			return
		}
		id, err := h.svc.Authenticate(r.Context(), token)
		if errors.Is(err, ErrUnauthenticated) {
			writeUnauthenticated(w)
			return
		}
		if err != nil {
			h.internalError(w, err)
			return
		}
		next.ServeHTTP(w, r.WithContext(WithIdentity(r.Context(), id)))
	})
}

type signUpRequest struct {
	Email       string `json:"email"`
	Password    string `json:"password"`
	DisplayName string `json:"display_name"`
}

type logInRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type userResponse struct {
	ID          string `json:"id"`
	Email       string `json:"email"`
	DisplayName string `json:"display_name"`
	IsAdmin     bool   `json:"is_admin"`
	CreatedAt   string `json:"created_at"`
}

type sessionResponse struct {
	Token string       `json:"token"`
	User  userResponse `json:"user"`
}

func (h *Handler) signUp(w http.ResponseWriter, r *http.Request) {
	var req signUpRequest
	if err := api.DecodeJSON(w, r, &req); err != nil {
		writeInvalidJSON(w)
		return
	}
	session, err := h.svc.SignUp(r.Context(), SignUpInput{
		Email:       req.Email,
		Password:    req.Password,
		DisplayName: req.DisplayName,
	})
	if err != nil {
		h.writeServiceError(w, err)
		return
	}
	api.WriteJSON(w, http.StatusCreated, toSessionResponse(session))
}

func (h *Handler) logIn(w http.ResponseWriter, r *http.Request) {
	var req logInRequest
	if err := api.DecodeJSON(w, r, &req); err != nil {
		writeInvalidJSON(w)
		return
	}
	session, err := h.svc.LogIn(r.Context(), req.Email, req.Password)
	if err != nil {
		h.writeServiceError(w, err)
		return
	}
	api.WriteJSON(w, http.StatusCreated, toSessionResponse(session))
}

func (h *Handler) logOut(w http.ResponseWriter, r *http.Request) {
	id, ok := IdentityFrom(r.Context())
	if !ok {
		h.internalError(w, errors.New("logout reached without an identity"))
		return
	}
	if err := h.svc.LogOut(r.Context(), id); err != nil {
		h.internalError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// writeServiceError maps the service's known errors to statuses; anything
// else is unexpected.
func (h *Handler) writeServiceError(w http.ResponseWriter, err error) {
	var verr *ValidationError
	switch {
	case errors.As(err, &verr):
		api.WriteError(w, http.StatusUnprocessableEntity, "validation_failed", verr.Message)
	case errors.Is(err, ErrEmailTaken):
		api.WriteError(w, http.StatusConflict, "email_taken", ErrEmailTaken.Error())
	case errors.Is(err, ErrInvalidCredentials):
		api.WriteError(w, http.StatusUnauthorized, "invalid_credentials", ErrInvalidCredentials.Error())
	default:
		h.internalError(w, err)
	}
}

func (h *Handler) internalError(w http.ResponseWriter, err error) {
	h.logger.Error("account request failed", "error", err.Error(), "request_id", w.Header().Get(api.RequestIDHeader))
	api.WriteError(w, http.StatusInternalServerError, "internal", "internal server error")
}

func writeInvalidJSON(w http.ResponseWriter) {
	api.WriteError(w, http.StatusBadRequest, "invalid_json", "request body must be a single JSON object with only the documented fields")
}

func writeUnauthenticated(w http.ResponseWriter) {
	w.Header().Set("WWW-Authenticate", "Bearer")
	api.WriteError(w, http.StatusUnauthorized, "unauthenticated", ErrUnauthenticated.Error())
}

// bearerToken extracts the token from an "Authorization: Bearer <token>" value.
func bearerToken(header string) (string, bool) {
	scheme, token, found := strings.Cut(header, " ")
	if !found || !strings.EqualFold(scheme, "Bearer") {
		return "", false
	}
	token = strings.TrimSpace(token)
	return token, token != ""
}

func toSessionResponse(s Session) sessionResponse {
	return sessionResponse{
		Token: s.Token,
		User: userResponse{
			ID:          strconv.FormatInt(s.User.ID, 10),
			Email:       s.User.Email,
			DisplayName: s.User.DisplayName,
			IsAdmin:     s.User.IsAdmin,
			CreatedAt:   s.User.CreatedAt.UTC().Format(time.RFC3339),
		},
	}
}
