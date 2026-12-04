package http

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"bossdesk/internal/features/rbac/application"
	"bossdesk/internal/shared/httpkit"
	"bossdesk/internal/shared/i18n"
)

type Handler struct {
	svc *application.Service
}

func NewHandler(svc *application.Service) *Handler {
	return &Handler{svc: svc}
}

func (h *Handler) ListPermissions(w http.ResponseWriter, r *http.Request) {
	lang := i18n.ParseAcceptLanguage(r.Header.Get("Accept-Language"))
	httpkit.WriteJSON(w, http.StatusOK, h.svc.ListPermissions(lang))
}

func (h *Handler) ListRoles(w http.ResponseWriter, r *http.Request) {
	roles, err := h.svc.ListRoles(r.Context())
	if err != nil {
		httpkit.WriteError(w, r, err, true)
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, roles)
}

func (h *Handler) CreateRole(w http.ResponseWriter, r *http.Request) {
	var cmd application.SaveRoleCommand
	if err := httpkit.DecodeJSON(r, &cmd); err != nil {
		httpkit.WriteError(w, r, err, true)
		return
	}
	role, err := h.svc.CreateRole(r.Context(), cmd)
	if err != nil {
		httpkit.WriteError(w, r, err, true)
		return
	}
	httpkit.WriteJSON(w, http.StatusCreated, role)
}

func (h *Handler) UpdateRole(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var cmd application.SaveRoleCommand
	if err := httpkit.DecodeJSON(r, &cmd); err != nil {
		httpkit.WriteError(w, r, err, true)
		return
	}
	role, err := h.svc.UpdateRole(r.Context(), id, cmd)
	if err != nil {
		httpkit.WriteError(w, r, err, true)
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, role)
}

func (h *Handler) DeleteRole(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := h.svc.DeleteRole(r.Context(), id); err != nil {
		httpkit.WriteError(w, r, err, true)
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}
