package http

import (
	"net/http"

	"bossdesk/internal/features/settings/application"
	"bossdesk/internal/shared/httpkit"
)

type Handler struct {
	svc *application.Service
}

func NewHandler(svc *application.Service) *Handler {
	return &Handler{svc: svc}
}

func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	view, err := h.svc.GetView(r.Context())
	if err != nil {
		httpkit.WriteError(w, r, err, true)
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, view)
}

func (h *Handler) Update(w http.ResponseWriter, r *http.Request) {
	var cmd application.UpdateCommand
	if err := httpkit.DecodeJSON(r, &cmd); err != nil {
		httpkit.WriteError(w, r, err, true)
		return
	}
	view, err := h.svc.Update(r.Context(), cmd)
	if err != nil {
		httpkit.WriteError(w, r, err, true)
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, view)
}
