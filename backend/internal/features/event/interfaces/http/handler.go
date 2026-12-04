package http

import (
	"net/http"
	"strings"

	"bossdesk/internal/features/event/application"
	apperr "bossdesk/internal/shared/errors"
	"bossdesk/internal/shared/httpkit"
)

type Handler struct {
	svc *application.Service
}

func NewHandler(svc *application.Service) *Handler {
	return &Handler{svc: svc}
}

func (h *Handler) ListInbox(w http.ResponseWriter, r *http.Request) {
	p, ok := httpkit.GetPrincipal(r.Context())
	if !ok {
		httpkit.WriteError(w, r, apperr.Unauthorized("authentication required"), true)
		return
	}
	unreadOnly := strings.EqualFold(r.URL.Query().Get("unread_only"), "true") || r.URL.Query().Get("unread_only") == "1"
	taskID := r.URL.Query().Get("task_id")
	limit, offset := httpkit.ParseLimitOffset(r, 50, 200)

	events, err := h.svc.ListInbox(r.Context(), p.EffectiveActorID(), unreadOnly, taskID, limit, offset)
	if err != nil {
		httpkit.WriteError(w, r, err, p.IsAdmin)
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, events)
}

type ackRequest struct {
	EventIDs []string `json:"event_ids"`
}

func (h *Handler) Ack(w http.ResponseWriter, r *http.Request) {
	p, ok := httpkit.GetPrincipal(r.Context())
	if !ok {
		httpkit.WriteError(w, r, apperr.Unauthorized("authentication required"), true)
		return
	}
	var req ackRequest
	if err := httpkit.DecodeJSON(r, &req); err != nil {
		httpkit.WriteError(w, r, err, p.IsAdmin)
		return
	}
	count, err := h.svc.MarkRead(r.Context(), p.EffectiveActorID(), req.EventIDs)
	if err != nil {
		httpkit.WriteError(w, r, err, p.IsAdmin)
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, map[string]int64{"marked_read": count})
}
