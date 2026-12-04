package http

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"bossdesk/internal/features/agent/application"
	apperr "bossdesk/internal/shared/errors"
	"bossdesk/internal/shared/httpkit"
)

type Handler struct {
	svc *application.Service
}

func NewHandler(svc *application.Service) *Handler {
	return &Handler{svc: svc}
}

func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	items, err := h.svc.List(r.Context())
	if err != nil {
		httpkit.WriteError(w, r, err, true)
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, items)
}

func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	var cmd application.SaveCommand
	if err := httpkit.DecodeJSON(r, &cmd); err != nil {
		httpkit.WriteError(w, r, err, true)
		return
	}
	res, err := h.svc.Create(r.Context(), cmd)
	if err != nil {
		httpkit.WriteError(w, r, err, true)
		return
	}
	httpkit.WriteJSON(w, http.StatusCreated, res)
}

func (h *Handler) Update(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var cmd application.SaveCommand
	if err := httpkit.DecodeJSON(r, &cmd); err != nil {
		httpkit.WriteError(w, r, err, true)
		return
	}
	res, err := h.svc.Update(r.Context(), id, cmd)
	if err != nil {
		httpkit.WriteError(w, r, err, true)
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, res)
}

func (h *Handler) RotateCredentials(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	res, err := h.svc.RotateCredentials(r.Context(), id)
	if err != nil {
		httpkit.WriteError(w, r, err, true)
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, res)
}

type setStatusRequest struct {
	Status string `json:"status"`
}

func (h *Handler) SetStatus(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var req setStatusRequest
	if err := httpkit.DecodeJSON(r, &req); err != nil {
		httpkit.WriteError(w, r, err, true)
		return
	}
	res, err := h.svc.SetStatus(r.Context(), id, req.Status)
	if err != nil {
		httpkit.WriteError(w, r, err, true)
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, res)
}

func (h *Handler) Delete(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := h.svc.Delete(r.Context(), id); err != nil {
		httpkit.WriteError(w, r, err, true)
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

// GetHandbook serves the AI-facing Employee Handbook Markdown at GET /api/v1/init/{token}.
func (h *Handler) GetHandbook(w http.ResponseWriter, r *http.Request) {
	tok := chi.URLParam(r, "token")
	md, err := h.svc.GetHandbookMarkdown(r.Context(), tok)
	if err != nil {
		httpkit.WriteError(w, r, err, false)
		return
	}
	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(md))
}

// RequireAgent authenticates an Agent Bearer API Key, triggers onboarding activation on first call, and attaches Principal.
func (h *Handler) RequireAgent(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rawKey := httpkit.ExtractBearerToken(r)
		principal, err := h.svc.AuthenticateAndActivate(r.Context(), rawKey)
		if err != nil {
			httpkit.WriteError(w, r, err, false)
			return
		}
		next.ServeHTTP(w, r.WithContext(httpkit.WithPrincipal(r.Context(), principal)))
	})
}

func (h *Handler) Activate(w http.ResponseWriter, r *http.Request) {
	p, ok := httpkit.GetPrincipal(r.Context())
	if !ok || p.IsAdmin {
		httpkit.WriteError(w, r, apperr.Unauthorized("agent authentication required"), false)
		return
	}
	profile, err := h.svc.GetProfile(r.Context(), p.ActorID)
	if err != nil {
		httpkit.WriteError(w, r, err, false)
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, map[string]any{
		"activated": true,
		"agent":     profile,
	})
}

func (h *Handler) Profile(w http.ResponseWriter, r *http.Request) {
	p, ok := httpkit.GetPrincipal(r.Context())
	if !ok || p.IsAdmin {
		httpkit.WriteError(w, r, apperr.Unauthorized("agent authentication required"), false)
		return
	}
	profile, err := h.svc.GetProfile(r.Context(), p.ActorID)
	if err != nil {
		httpkit.WriteError(w, r, err, false)
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, profile)
}
