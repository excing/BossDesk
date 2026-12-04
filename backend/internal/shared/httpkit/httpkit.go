package httpkit

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	apperr "bossdesk/internal/shared/errors"
	"bossdesk/internal/shared/i18n"
)

// AdminActorID is the canonical actor and event recipient identifier for the single administrator.
const AdminActorID = "admin"

// Principal identifies the authenticated caller ("admin" or an Agent ID).
type Principal struct {
	IsAdmin     bool
	ActorID     string // "admin" or agent UUID
	Permissions map[string]struct{}
}

// EffectiveActorID returns the canonical actor/recipient identifier for this caller.
func (p Principal) EffectiveActorID() string {
	if p.IsAdmin {
		return AdminActorID
	}
	return p.ActorID
}

type principalCtxKey struct{}

// WithPrincipal attaches Principal to the request context.
func WithPrincipal(ctx context.Context, p Principal) context.Context {
	return context.WithValue(ctx, principalCtxKey{}, p)
}

// GetPrincipal extracts Principal from context.
func GetPrincipal(ctx context.Context) (Principal, bool) {
	p, ok := ctx.Value(principalCtxKey{}).(Principal)
	return p, ok
}

// HasPermission checks whether the caller holds a permission (Admin holds all).
func (p Principal) HasPermission(perm string) bool {
	if p.IsAdmin {
		return true
	}
	_, ok := p.Permissions[perm]
	return ok
}

// Response is the uniform JSON envelope for REST responses.
type Response struct {
	OK    bool   `json:"ok"`
	Data  any    `json:"data,omitempty"`
	Error *Error `json:"error,omitempty"`
}

// Error is the uniform error payload inside Response.
type Error struct {
	Code    apperr.Code `json:"code"`
	Message string      `json:"message"`
	Detail  string      `json:"detail,omitempty"`
	Details any         `json:"details,omitempty"`
}

// WriteJSON writes a JSON response with status code.
func WriteJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(Response{OK: true, Data: data})
}

// WriteError writes a localized error response for human-facing endpoints or English-only for AI endpoints.
func WriteError(w http.ResponseWriter, r *http.Request, err error, localizeForHuman bool) {
	appErr := apperr.AsAppError(err)
	msg := appErr.Message
	detail := ""
	if localizeForHuman {
		lang := i18n.ParseAcceptLanguage(r.Header.Get("Accept-Language"))
		localized := i18n.TranslateErrorCode(lang, appErr.Code, appErr.Message)
		if localized != appErr.Message {
			detail = appErr.Message
			msg = localized
		}
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(appErr.HTTPStatus)
	_ = json.NewEncoder(w).Encode(Response{
		OK: false,
		Error: &Error{
			Code:    appErr.Code,
			Message: msg,
			Detail:  detail,
			Details: appErr.Details,
		},
	})
}

// DecodeJSON decodes a JSON request body into dst with strict error handling.
func DecodeJSON(r *http.Request, dst any) error {
	if r.Body == nil {
		return apperr.InvalidInput("empty request body")
	}
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(dst); err != nil {
		return apperr.Wrap(apperr.CodeInvalidInput, http.StatusBadRequest, "invalid JSON payload", err)
	}
	return nil
}

// ParseLimitOffset parses standard limit/offset pagination query params with safe bounds.
func ParseLimitOffset(r *http.Request, defaultLimit, maxLimit int) (limit, offset int) {
	limit = defaultLimit
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v > 0 {
			limit = v
		}
	}
	if limit > maxLimit {
		limit = maxLimit
	}
	if raw := strings.TrimSpace(r.URL.Query().Get("offset")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v >= 0 {
			offset = v
		}
	}
	return limit, offset
}

// ExtractBearerToken parses "Authorization: Bearer <token>".
func ExtractBearerToken(r *http.Request) string {
	auth := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(auth) > 7 && strings.EqualFold(auth[:7], "Bearer ") {
		return strings.TrimSpace(auth[7:])
	}
	return ""
}

// DedupeStrings trims whitespace, removes empty strings, and preserves order without duplicates.
func DedupeStrings(in []string) []string {
	if len(in) == 0 {
		return []string{}
	}
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		v := strings.TrimSpace(s)
		if v == "" {
			continue
		}
		if _, ok := seen[v]; !ok {
			seen[v] = struct{}{}
			out = append(out, v)
		}
	}
	return out
}
