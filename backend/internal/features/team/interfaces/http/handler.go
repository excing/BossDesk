package http

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"bossdesk/internal/features/team/application"
	"bossdesk/internal/shared/httpkit"
)

type Handler struct {
	svc *application.Service
}

func NewHandler(svc *application.Service) *Handler {
	return &Handler{svc: svc}
}

func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	teams, err := h.svc.List(r.Context())
	if err != nil {
		httpkit.WriteError(w, r, err, true)
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, teams)
}

func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	var cmd application.SaveTeamCommand
	if err := httpkit.DecodeJSON(r, &cmd); err != nil {
		httpkit.WriteError(w, r, err, true)
		return
	}
	team, err := h.svc.Create(r.Context(), cmd)
	if err != nil {
		httpkit.WriteError(w, r, err, true)
		return
	}
	httpkit.WriteJSON(w, http.StatusCreated, team)
}

func (h *Handler) Update(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var cmd application.SaveTeamCommand
	if err := httpkit.DecodeJSON(r, &cmd); err != nil {
		httpkit.WriteError(w, r, err, true)
		return
	}
	team, err := h.svc.Update(r.Context(), id, cmd)
	if err != nil {
		httpkit.WriteError(w, r, err, true)
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, team)
}

type setMembersRequest struct {
	MemberIDs []string `json:"member_ids"`
}

func (h *Handler) SetMembers(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var req setMembersRequest
	if err := httpkit.DecodeJSON(r, &req); err != nil {
		httpkit.WriteError(w, r, err, true)
		return
	}
	team, err := h.svc.SetMembers(r.Context(), id, req.MemberIDs)
	if err != nil {
		httpkit.WriteError(w, r, err, true)
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, team)
}

func (h *Handler) Delete(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := h.svc.Delete(r.Context(), id); err != nil {
		httpkit.WriteError(w, r, err, true)
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}
