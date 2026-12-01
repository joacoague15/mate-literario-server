package account

import (
	"context"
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
	mux.Handle("GET /v1/users/me", h.RequireAuth(http.HandlerFunc(h.currentMember)))

	mux.Handle("GET /v1/users", h.RequireAuth(http.HandlerFunc(h.listMembers)))
	mux.Handle("PUT /v1/users/{id}/admin", h.RequireAuth(http.HandlerFunc(h.grantAdmin)))
	mux.Handle("DELETE /v1/users/{id}/admin", h.RequireAuth(http.HandlerFunc(h.revokeAdmin)))
	mux.Handle("DELETE /v1/users/{id}", h.RequireAuth(http.HandlerFunc(h.removeMember)))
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

type memberPageResponse struct {
	Users      []userResponse `json:"users"`
	NextCursor *string        `json:"next_cursor"` // null on the last page
}

func (h *Handler) signUp(w http.ResponseWriter, r *http.Request) {
	var req signUpRequest
	if err := api.DecodeJSON(w, r, &req); err != nil {
		api.WriteInvalidJSON(w)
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
		api.WriteInvalidJSON(w)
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
	id, ok := h.identity(w, r)
	if !ok {
		return
	}
	if err := h.svc.LogOut(r.Context(), id); err != nil {
		h.internalError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) currentMember(w http.ResponseWriter, r *http.Request) {
	id, ok := h.identity(w, r)
	if !ok {
		return
	}
	user, err := h.svc.CurrentMember(r.Context(), id)
	if errors.Is(err, ErrUnauthenticated) {
		writeUnauthenticated(w)
		return
	}
	if err != nil {
		h.internalError(w, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, toUserResponse(user))
}

func (h *Handler) listMembers(w http.ResponseWriter, r *http.Request) {
	id, ok := h.identity(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	page, err := h.svc.ListMembers(r.Context(), id, q.Get("limit"), q.Get("cursor"))
	if err != nil {
		h.writeServiceError(w, err)
		return
	}
	resp := memberPageResponse{Users: make([]userResponse, 0, len(page.Users))}
	for _, u := range page.Users {
		resp.Users = append(resp.Users, toUserResponse(u))
	}
	if page.NextCursor != "" {
		resp.NextCursor = &page.NextCursor
	}
	api.WriteJSON(w, http.StatusOK, resp)
}

func (h *Handler) grantAdmin(w http.ResponseWriter, r *http.Request) {
	h.changeAdmin(w, r, h.svc.GrantAdmin)
}

func (h *Handler) revokeAdmin(w http.ResponseWriter, r *http.Request) {
	h.changeAdmin(w, r, h.svc.RevokeAdmin)
}

func (h *Handler) changeAdmin(w http.ResponseWriter, r *http.Request, change func(context.Context, Identity, int64) (User, error)) {
	id, ok := h.identity(w, r)
	if !ok {
		return
	}
	targetID, ok := pathUserID(r)
	if !ok {
		writeUserNotFound(w)
		return
	}
	user, err := change(r.Context(), id, targetID)
	if err != nil {
		h.writeServiceError(w, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, toUserResponse(user))
}

func (h *Handler) removeMember(w http.ResponseWriter, r *http.Request) {
	id, ok := h.identity(w, r)
	if !ok {
		return
	}
	targetID, ok := pathUserID(r)
	if !ok {
		writeUserNotFound(w)
		return
	}
	if err := h.svc.RemoveMember(r.Context(), id, targetID); err != nil {
		h.writeServiceError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// identity returns the caller set by RequireAuth. A route registered without
// RequireAuth is a programming error, answered with a 500.
func (h *Handler) identity(w http.ResponseWriter, r *http.Request) (Identity, bool) {
	id, ok := IdentityFrom(r.Context())
	if !ok {
		h.internalError(w, errors.New(r.Pattern+" reached without an identity"))
	}
	return id, ok
}

// pathUserID parses the {id} path value; anything but a positive integer is
// treated as an unknown user.
func pathUserID(r *http.Request) (int64, bool) {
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
	case errors.Is(err, ErrEmailTaken):
		api.WriteError(w, http.StatusConflict, "email_taken", ErrEmailTaken.Error())
	case errors.Is(err, ErrInvalidCredentials):
		api.WriteError(w, http.StatusUnauthorized, "invalid_credentials", ErrInvalidCredentials.Error())
	case errors.Is(err, ErrForbidden):
		api.WriteError(w, http.StatusForbidden, "forbidden", ErrForbidden.Error())
	case errors.Is(err, ErrNotFound):
		writeUserNotFound(w)
	case errors.Is(err, ErrLastAdmin):
		api.WriteError(w, http.StatusConflict, "last_admin", ErrLastAdmin.Error())
	default:
		h.internalError(w, err)
	}
}

func (h *Handler) internalError(w http.ResponseWriter, err error) {
	h.logger.Error("account request failed", "error", err.Error(), "request_id", w.Header().Get(api.RequestIDHeader))
	api.WriteError(w, http.StatusInternalServerError, "internal", "internal server error")
}

func writeUserNotFound(w http.ResponseWriter) {
	api.WriteError(w, http.StatusNotFound, "not_found", "user not found")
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
	return sessionResponse{Token: s.Token, User: toUserResponse(s.User)}
}

func toUserResponse(u User) userResponse {
	return userResponse{
		ID:          strconv.FormatInt(u.ID, 10),
		Email:       u.Email,
		DisplayName: u.DisplayName,
		IsAdmin:     u.IsAdmin,
		CreatedAt:   u.CreatedAt.UTC().Format(time.RFC3339),
	}
}
