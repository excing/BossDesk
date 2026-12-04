package http

import (
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"bossdesk/internal/features/task/application"
	"bossdesk/internal/features/task/domain"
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
	p, ok := httpkit.GetPrincipal(r.Context())
	if !ok {
		httpkit.WriteError(w, r, apperr.Unauthorized("authentication required"), true)
		return
	}
	limit, offset := httpkit.ParseLimitOffset(r, 50, 200)
	var hasUnread *bool
	if raw := strings.TrimSpace(strings.ToLower(r.URL.Query().Get("has_unread_events"))); raw != "" {
		switch raw {
		case "true", "1":
			v := true
			hasUnread = &v
		case "false", "0":
			v := false
			hasUnread = &v
		default:
			httpkit.WriteError(w, r, apperr.InvalidInput("has_unread_events must be true or false"), p.IsAdmin)
			return
		}
	}
	filter := domain.ListFilter{
		Scope:           r.URL.Query().Get("scope"),
		AssigneeID:      r.URL.Query().Get("assignee_id"),
		RootTaskID:      r.URL.Query().Get("root_task_id"),
		Status:          r.URL.Query().Get("status"),
		ParentTaskID:    r.URL.Query().Get("parent_task_id"),
		HasUnreadEvents: hasUnread,
		SortBy:          r.URL.Query().Get("sort_by"),
		Limit:           limit,
		Offset:          offset,
	}
	items, err := h.svc.ListTasks(r.Context(), p, filter)
	if err != nil {
		httpkit.WriteError(w, r, err, p.IsAdmin)
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, items)
}

func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	p, ok := httpkit.GetPrincipal(r.Context())
	if !ok {
		httpkit.WriteError(w, r, apperr.Unauthorized("authentication required"), true)
		return
	}
	var cmd application.CreateCommand
	if err := httpkit.DecodeJSON(r, &cmd); err != nil {
		httpkit.WriteError(w, r, err, p.IsAdmin)
		return
	}
	res, err := h.svc.CreateTask(r.Context(), p, cmd)
	if err != nil {
		httpkit.WriteError(w, r, err, p.IsAdmin)
		return
	}
	httpkit.WriteJSON(w, http.StatusCreated, res)
}

func (h *Handler) Detail(w http.ResponseWriter, r *http.Request) {
	p, ok := httpkit.GetPrincipal(r.Context())
	if !ok {
		httpkit.WriteError(w, r, apperr.Unauthorized("authentication required"), true)
		return
	}
	res, err := h.svc.GetTaskDetail(r.Context(), p, chi.URLParam(r, "id"))
	if err != nil {
		httpkit.WriteError(w, r, err, p.IsAdmin)
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, res)
}

func (h *Handler) Split(w http.ResponseWriter, r *http.Request) {
	p, ok := httpkit.GetPrincipal(r.Context())
	if !ok {
		httpkit.WriteError(w, r, apperr.Unauthorized("authentication required"), true)
		return
	}
	var cmd application.SplitCommand
	if err := httpkit.DecodeJSON(r, &cmd); err != nil {
		httpkit.WriteError(w, r, err, p.IsAdmin)
		return
	}
	res, err := h.svc.SplitTask(r.Context(), p, chi.URLParam(r, "id"), cmd)
	if err != nil {
		httpkit.WriteError(w, r, err, p.IsAdmin)
		return
	}
	httpkit.WriteJSON(w, http.StatusCreated, res)
}

func (h *Handler) Claim(w http.ResponseWriter, r *http.Request) {
	p, ok := httpkit.GetPrincipal(r.Context())
	if !ok {
		httpkit.WriteError(w, r, apperr.Unauthorized("authentication required"), false)
		return
	}
	res, err := h.svc.ClaimTask(r.Context(), p, chi.URLParam(r, "id"))
	if err != nil {
		httpkit.WriteError(w, r, err, p.IsAdmin)
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, res)
}

type updateProgressRequest struct {
	Progress int    `json:"progress"`
	Note     string `json:"progress_note"`
}

func (h *Handler) UpdateProgress(w http.ResponseWriter, r *http.Request) {
	p, ok := httpkit.GetPrincipal(r.Context())
	if !ok {
		httpkit.WriteError(w, r, apperr.Unauthorized("authentication required"), false)
		return
	}
	var req updateProgressRequest
	if err := httpkit.DecodeJSON(r, &req); err != nil {
		httpkit.WriteError(w, r, err, p.IsAdmin)
		return
	}
	res, err := h.svc.UpdateProgress(r.Context(), p, chi.URLParam(r, "id"), req.Progress, req.Note)
	if err != nil {
		httpkit.WriteError(w, r, err, p.IsAdmin)
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, res)
}

func (h *Handler) Submit(w http.ResponseWriter, r *http.Request) {
	p, ok := httpkit.GetPrincipal(r.Context())
	if !ok {
		httpkit.WriteError(w, r, apperr.Unauthorized("authentication required"), false)
		return
	}
	var cmd application.SubmitCommand
	if err := httpkit.DecodeJSON(r, &cmd); err != nil {
		httpkit.WriteError(w, r, err, p.IsAdmin)
		return
	}
	res, err := h.svc.SubmitResult(r.Context(), p, chi.URLParam(r, "id"), cmd)
	if err != nil {
		httpkit.WriteError(w, r, err, p.IsAdmin)
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, res)
}

func (h *Handler) SendFeedback(w http.ResponseWriter, r *http.Request) {
	p, ok := httpkit.GetPrincipal(r.Context())
	if !ok {
		httpkit.WriteError(w, r, apperr.Unauthorized("authentication required"), true)
		return
	}
	var cmd application.FeedbackCommand
	if err := httpkit.DecodeJSON(r, &cmd); err != nil {
		httpkit.WriteError(w, r, err, true)
		return
	}
	res, err := h.svc.SendUserFeedback(r.Context(), p, chi.URLParam(r, "id"), cmd)
	if err != nil {
		httpkit.WriteError(w, r, err, true)
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, res)
}

type reassignRequest struct {
	AssigneeID string `json:"assignee_id"`
}

func (h *Handler) Reassign(w http.ResponseWriter, r *http.Request) {
	p, ok := httpkit.GetPrincipal(r.Context())
	if !ok {
		httpkit.WriteError(w, r, apperr.Unauthorized("authentication required"), true)
		return
	}
	var req reassignRequest
	if err := httpkit.DecodeJSON(r, &req); err != nil {
		httpkit.WriteError(w, r, err, true)
		return
	}
	res, err := h.svc.ReassignTask(r.Context(), p, chi.URLParam(r, "id"), req.AssigneeID)
	if err != nil {
		httpkit.WriteError(w, r, err, true)
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, res)
}

type updateDepsRequest struct {
	PredecessorTaskIDs []string `json:"predecessor_task_ids"`
}

func (h *Handler) UpdateDependencies(w http.ResponseWriter, r *http.Request) {
	p, ok := httpkit.GetPrincipal(r.Context())
	if !ok {
		httpkit.WriteError(w, r, apperr.Unauthorized("authentication required"), true)
		return
	}
	var req updateDepsRequest
	if err := httpkit.DecodeJSON(r, &req); err != nil {
		httpkit.WriteError(w, r, err, true)
		return
	}
	res, err := h.svc.UpdateDependencies(r.Context(), p, chi.URLParam(r, "id"), req.PredecessorTaskIDs)
	if err != nil {
		httpkit.WriteError(w, r, err, true)
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, res)
}

func (h *Handler) Cancel(w http.ResponseWriter, r *http.Request) {
	p, ok := httpkit.GetPrincipal(r.Context())
	if !ok {
		httpkit.WriteError(w, r, apperr.Unauthorized("authentication required"), true)
		return
	}
	res, err := h.svc.CancelCascade(r.Context(), p, chi.URLParam(r, "id"))
	if err != nil {
		httpkit.WriteError(w, r, err, true)
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, res)
}

func (h *Handler) Review(w http.ResponseWriter, r *http.Request) {
	p, ok := httpkit.GetPrincipal(r.Context())
	if !ok {
		httpkit.WriteError(w, r, apperr.Unauthorized("authentication required"), true)
		return
	}
	var cmd application.ReviewCommand
	if err := httpkit.DecodeJSON(r, &cmd); err != nil {
		httpkit.WriteError(w, r, err, p.IsAdmin)
		return
	}
	res, err := h.svc.ReviewTask(r.Context(), p, chi.URLParam(r, "id"), cmd)
	if err != nil {
		httpkit.WriteError(w, r, err, p.IsAdmin)
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, res)
}
