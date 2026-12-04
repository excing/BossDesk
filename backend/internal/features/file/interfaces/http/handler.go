package http

import (
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/go-chi/chi/v5"

	"bossdesk/internal/features/file/application"
	apperr "bossdesk/internal/shared/errors"
	"bossdesk/internal/shared/httpkit"
)

type Handler struct {
	svc *application.Service
}

func NewHandler(svc *application.Service) *Handler {
	return &Handler{svc: svc}
}

func (h *Handler) Upload(w http.ResponseWriter, r *http.Request) {
	p, ok := httpkit.GetPrincipal(r.Context())
	if !ok {
		httpkit.WriteError(w, r, apperr.Unauthorized("authentication required"), true)
		return
	}
	// Cap raw request body before multipart parsing so oversized payloads cannot exhaust memory/disk.
	const multipartOverhead = 1 << 20
	r.Body = http.MaxBytesReader(w, r.Body, h.svc.MaxUploadBytes()+multipartOverhead)
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			httpkit.WriteError(w, r, apperr.New(apperr.CodePayloadTooLarge, http.StatusRequestEntityTooLarge, "file exceeds maximum upload limit"), p.IsAdmin)
			return
		}
		httpkit.WriteError(w, r, apperr.InvalidInput("invalid multipart form"), p.IsAdmin)
		return
	}
	f, header, err := r.FormFile("file")
	if err != nil {
		httpkit.WriteError(w, r, apperr.InvalidInput("missing multipart field 'file'"), p.IsAdmin)
		return
	}
	defer f.Close()

	saved, err := h.svc.Upload(r.Context(), p, header.Filename, header.Header.Get("Content-Type"), header.Size, f)
	if err != nil {
		httpkit.WriteError(w, r, err, p.IsAdmin)
		return
	}
	httpkit.WriteJSON(w, http.StatusCreated, saved)
}

func (h *Handler) Download(w http.ResponseWriter, r *http.Request) {
	p, ok := httpkit.GetPrincipal(r.Context())
	if !ok {
		httpkit.WriteError(w, r, apperr.Unauthorized("authentication required"), true)
		return
	}
	fileID := chi.URLParam(r, "id")
	meta, handle, err := h.svc.OpenForDownload(r.Context(), p, fileID)
	if err != nil {
		httpkit.WriteError(w, r, err, p.IsAdmin)
		return
	}
	defer handle.Close()

	w.Header().Set("Content-Type", meta.MimeType)
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", meta.OriginalName))
	w.Header().Set("Content-Length", fmt.Sprintf("%d", meta.SizeBytes))
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(w, handle)
}
