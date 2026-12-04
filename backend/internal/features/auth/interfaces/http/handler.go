package http

import (
	"net/http"

	"bossdesk/internal/features/auth/application"
	apperr "bossdesk/internal/shared/errors"
	"bossdesk/internal/shared/httpkit"
)

// Handler exposes Admin authentication HTTP endpoints and middleware.
type Handler struct {
	svc *application.Service
}

// NewHandler creates an auth HTTP handler.
func NewHandler(svc *application.Service) *Handler {
	return &Handler{svc: svc}
}

type loginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

func (h *Handler) Login(w http.ResponseWriter, r *http.Request) {
	var req loginRequest
	if err := httpkit.DecodeJSON(r, &req); err != nil {
		httpkit.WriteError(w, r, err, true)
		return
	}
	res, err := h.svc.Login(r.Context(), req.Username, req.Password)
	if err != nil {
		httpkit.WriteError(w, r, err, true)
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, res)
}

type changePasswordRequest struct {
	OldPassword string `json:"old_password"`
	NewPassword string `json:"new_password"`
}

func (h *Handler) ChangePassword(w http.ResponseWriter, r *http.Request) {
	p, ok := httpkit.GetPrincipal(r.Context())
	if !ok || !p.IsAdmin {
		httpkit.WriteError(w, r, apperr.Unauthorized("admin authentication required"), true)
		return
	}
	var req changePasswordRequest
	if err := httpkit.DecodeJSON(r, &req); err != nil {
		httpkit.WriteError(w, r, err, true)
		return
	}
	if err := h.svc.ChangePassword(r.Context(), p.ActorID, req.OldPassword, req.NewPassword); err != nil {
		httpkit.WriteError(w, r, err, true)
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, map[string]bool{"changed": true})
}

func (h *Handler) Me(w http.ResponseWriter, r *http.Request) {
	p, ok := httpkit.GetPrincipal(r.Context())
	if !ok || !p.IsAdmin {
		httpkit.WriteError(w, r, apperr.Unauthorized("admin authentication required"), true)
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, map[string]any{
		"actor_id": p.ActorID,
		"is_admin": true,
	})
}

// RequireAdmin verifies the Admin JWT Bearer token and attaches an Admin Principal.
func (h *Handler) RequireAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tok := httpkit.ExtractBearerToken(r)
		user, err := h.svc.VerifyToken(r.Context(), tok)
		if err != nil {
			httpkit.WriteError(w, r, err, true)
			return
		}
		ctx := httpkit.WithPrincipal(r.Context(), httpkit.Principal{
			IsAdmin: true,
			ActorID: user.ID,
		})
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}
