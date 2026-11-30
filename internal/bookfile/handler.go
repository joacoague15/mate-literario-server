package bookfile

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/joacoague15/mate-literario-server/internal/account"
	"github.com/joacoague15/mate-literario-server/internal/api"
)

// Handler exposes the book file endpoints over HTTP.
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

// Register adds the book file routes to mux.
func (h *Handler) Register(mux *http.ServeMux) {
	mux.Handle("PUT /v1/books/{id}/files/{format}", h.requireAuth(http.HandlerFunc(h.upload)))
	mux.Handle("GET /v1/books/{id}/files", h.requireAuth(http.HandlerFunc(h.list)))
	mux.Handle("GET /v1/books/{id}/files/{format}/download", h.requireAuth(http.HandlerFunc(h.download)))
}

type fileResponse struct {
	ID         string `json:"id"`
	BookID     string `json:"book_id"`
	Format     string `json:"format"`
	SizeBytes  int64  `json:"size_bytes"`
	UploadedBy string `json:"uploaded_by"`
	CreatedAt  string `json:"created_at"`
}

type fileListResponse struct {
	Files []fileResponse `json:"files"`
}

type linkResponse struct {
	URL       string `json:"url"`
	ExpiresAt string `json:"expires_at"`
}

// upload reads the raw request body as the file. The service decides who may
// upload and what size is allowed before any of the body is read.
func (h *Handler) upload(w http.ResponseWriter, r *http.Request) {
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

	// The server's read and write timeouts are sized for small JSON requests
	// and would cut a large upload, so this request gets its own deadlines.
	// A writer that cannot set them (as in tests) keeps the server's.
	deadline := time.Now().Add(uploadTimeout)
	rc := http.NewResponseController(w)
	_ = rc.SetReadDeadline(deadline)
	_ = rc.SetWriteDeadline(deadline)

	body := http.MaxBytesReader(w, r.Body, MaxFileBytes)
	// r.ContentLength is -1 when the client did not declare a length.
	file, err := h.svc.Upload(r.Context(), caller, bookID, r.PathValue("format"), r.ContentLength, body)
	if err != nil {
		h.writeServiceError(w, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, toFileResponse(file))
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
	files, err := h.svc.List(r.Context(), bookID)
	if err != nil {
		h.writeServiceError(w, err)
		return
	}
	resp := fileListResponse{Files: make([]fileResponse, 0, len(files))}
	for _, f := range files {
		resp.Files = append(resp.Files, toFileResponse(f))
	}
	api.WriteJSON(w, http.StatusOK, resp)
}

func (h *Handler) download(w http.ResponseWriter, r *http.Request) {
	if _, ok := account.IdentityFrom(r.Context()); !ok {
		h.internalError(w, errors.New(r.Pattern+" reached without an identity"))
		return
	}
	bookID, ok := pathID(r)
	if !ok {
		writeNotFound(w, ErrBookNotFound)
		return
	}
	link, err := h.svc.DownloadLink(r.Context(), bookID, r.PathValue("format"))
	if err != nil {
		h.writeServiceError(w, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, linkResponse{
		URL:       link.URL,
		ExpiresAt: link.ExpiresAt.UTC().Format(time.RFC3339),
	})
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
	var serr *StorageError
	switch {
	case errors.As(err, &verr):
		api.WriteError(w, http.StatusUnprocessableEntity, "validation_failed", verr.Message)
	case errors.Is(err, ErrForbidden):
		api.WriteError(w, http.StatusForbidden, "forbidden", ErrForbidden.Error())
	case errors.Is(err, ErrBookNotFound):
		writeNotFound(w, ErrBookNotFound)
	case errors.Is(err, ErrFormatNotFound):
		writeNotFound(w, ErrFormatNotFound)
	case errors.Is(err, ErrFileNotFound):
		writeNotFound(w, ErrFileNotFound)
	case errors.Is(err, ErrLengthRequired):
		api.WriteError(w, http.StatusLengthRequired, "length_required", ErrLengthRequired.Error())
	case errors.Is(err, ErrTooLarge):
		api.WriteError(w, http.StatusRequestEntityTooLarge, "file_too_large", ErrTooLarge.Error())
	case errors.Is(err, ErrBodyMismatch):
		api.WriteError(w, http.StatusBadRequest, "invalid_body", ErrBodyMismatch.Error())
	case errors.As(err, &serr):
		// The error names the upstream status or the network failure; it
		// never holds the service key or a signed link.
		h.logger.Error("file storage request failed", "error", err.Error(), "request_id", w.Header().Get(api.RequestIDHeader))
		api.WriteError(w, http.StatusBadGateway, "storage_unavailable", "file storage is unavailable")
	default:
		h.internalError(w, err)
	}
}

func (h *Handler) internalError(w http.ResponseWriter, err error) {
	h.logger.Error("book file request failed", "error", err.Error(), "request_id", w.Header().Get(api.RequestIDHeader))
	api.WriteError(w, http.StatusInternalServerError, "internal", "internal server error")
}

func writeNotFound(w http.ResponseWriter, err error) {
	api.WriteError(w, http.StatusNotFound, "not_found", err.Error())
}

func toFileResponse(f File) fileResponse {
	return fileResponse{
		ID:         strconv.FormatInt(f.ID, 10),
		BookID:     strconv.FormatInt(f.BookID, 10),
		Format:     f.Format,
		SizeBytes:  f.SizeBytes,
		UploadedBy: strconv.FormatInt(f.UploadedBy, 10),
		CreatedAt:  f.CreatedAt.UTC().Format(time.RFC3339),
	}
}
