package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	agentapp "bossdesk/internal/features/agent/application"
	agentinfra "bossdesk/internal/features/agent/infrastructure"
	agenthttp "bossdesk/internal/features/agent/interfaces/http"
	authapp "bossdesk/internal/features/auth/application"
	authinfra "bossdesk/internal/features/auth/infrastructure"
	authhttp "bossdesk/internal/features/auth/interfaces/http"
	eventapp "bossdesk/internal/features/event/application"
	eventinfra "bossdesk/internal/features/event/infrastructure"
	eventhttp "bossdesk/internal/features/event/interfaces/http"
	fileapp "bossdesk/internal/features/file/application"
	fileinfra "bossdesk/internal/features/file/infrastructure"
	filehttp "bossdesk/internal/features/file/interfaces/http"
	mcpadapter "bossdesk/internal/features/mcp"
	rbacapp "bossdesk/internal/features/rbac/application"
	rbacinfra "bossdesk/internal/features/rbac/infrastructure"
	rbachttp "bossdesk/internal/features/rbac/interfaces/http"
	settingsapp "bossdesk/internal/features/settings/application"
	settingsinfra "bossdesk/internal/features/settings/infrastructure"
	settingshttp "bossdesk/internal/features/settings/interfaces/http"
	taskapp "bossdesk/internal/features/task/application"
	taskinfra "bossdesk/internal/features/task/infrastructure"
	taskhttp "bossdesk/internal/features/task/interfaces/http"
	teamapp "bossdesk/internal/features/team/application"
	teaminfra "bossdesk/internal/features/team/infrastructure"
	teamhttp "bossdesk/internal/features/team/interfaces/http"
	"bossdesk/internal/shared/config"
	"bossdesk/internal/shared/db"
	apperr "bossdesk/internal/shared/errors"
	"bossdesk/internal/shared/httpkit"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("load config: %v", err)
	}

	database, err := db.Open(cfg.DBDriver, cfg.DBDSN)
	if err != nil {
		log.Fatalf("open database: %v", err)
	}
	defer database.Close()

	if err := database.Migrate(); err != nil {
		log.Fatalf("migrate database: %v", err)
	}

	// Repositories
	authRepo := authinfra.NewSQLRepository(database)
	settingsRepo := settingsinfra.NewSQLRepository(database)
	rbacRepo := rbacinfra.NewSQLRepository(database)
	teamRepo := teaminfra.NewSQLRepository(database)
	agentRepo := agentinfra.NewSQLRepository(database)
	fileRepo := fileinfra.NewSQLRepository(database)
	eventRepo := eventinfra.NewSQLRepository(database)
	taskRepo := taskinfra.NewSQLRepository(database)

	// Services
	authSvc := authapp.NewService(authRepo, cfg.JWTSecret)
	settingsSvc := settingsapp.NewService(settingsRepo, cfg.MasterKey)
	rbacSvc := rbacapp.NewService(database, rbacRepo)
	teamSvc := teamapp.NewService(database, teamRepo)
	agentSvc := agentapp.NewService(database, agentRepo, rbacRepo, teamRepo, settingsSvc, cfg.MasterKey)
	fileSvc, err := fileapp.NewService(fileRepo, cfg.StorageDir, cfg.MaxUploadBytes)
	if err != nil {
		log.Fatalf("init file service: %v", err)
	}
	eventSvc := eventapp.NewService(eventRepo, agentSvc)
	defer eventSvc.Shutdown()
	jevClient := taskinfra.NewOpenAIJevClient()
	taskSvc := taskapp.NewService(database, taskRepo, agentRepo, rbacRepo, teamRepo, fileRepo, settingsSvc, eventSvc, jevClient)

	// Bootstrap singleton defaults
	ctx := context.Background()
	if err := authSvc.Bootstrap(ctx, cfg.DefaultAdminUser, cfg.DefaultAdminPass); err != nil {
		log.Fatalf("bootstrap admin: %v", err)
	}
	if err := settingsSvc.Bootstrap(ctx, cfg.PublicBaseURL); err != nil {
		log.Fatalf("bootstrap settings: %v", err)
	}
	if err := rbacSvc.Bootstrap(ctx); err != nil {
		log.Fatalf("bootstrap rbac roles: %v", err)
	}

	// HTTP & MCP Handlers
	authH := authhttp.NewHandler(authSvc)
	settingsH := settingshttp.NewHandler(settingsSvc)
	rbacH := rbachttp.NewHandler(rbacSvc)
	teamH := teamhttp.NewHandler(teamSvc)
	agentH := agenthttp.NewHandler(agentSvc)
	fileH := filehttp.NewHandler(fileSvc)
	eventH := eventhttp.NewHandler(eventSvc)
	taskH := taskhttp.NewHandler(taskSvc)
	mcpBundle := mcpadapter.NewServerBundle(agentSvc, taskSvc, eventSvc)

	router := buildRouter(cfg, authSvc, agentSvc, authH, settingsH, rbacH, teamH, agentH, fileH, eventH, taskH, mcpBundle)

	srv := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           router,
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		log.Printf("BossDesk backend listening on %s (db=%s)", cfg.ListenAddr, cfg.DBDriver)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("http server error: %v", err)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdownCtx)
}

func buildRouter(
	cfg *config.Config,
	authSvc *authapp.Service,
	agentSvc *agentapp.Service,
	authH *authhttp.Handler,
	settingsH *settingshttp.Handler,
	rbacH *rbachttp.Handler,
	teamH *teamhttp.Handler,
	agentH *agenthttp.Handler,
	fileH *filehttp.Handler,
	eventH *eventhttp.Handler,
	taskH *taskhttp.Handler,
	mcpBundle *mcpadapter.ServerBundle,
) http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	r.Use(middleware.RealIP)
	r.Use(middleware.Recoverer)
	r.Use(corsMiddleware(cfg.CORSOrigins))

	r.Get("/healthz", func(w http.ResponseWriter, r *http.Request) {
		httpkit.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})

	// Public onboarding handbook endpoint (expires immediately on first activation)
	r.Get("/api/v1/init/{token}", agentH.GetHandbook)

	// Dual-authenticated unified file endpoints (Admin JWT or Agent API Key)
	r.Route("/api/v1/files", func(r chi.Router) {
		r.Use(dualAuthMiddleware(authSvc, agentSvc))
		r.Post("/", fileH.Upload)
		r.Get("/{id}/download", fileH.Download)
	})

	// Admin endpoints
	r.Post("/api/v1/admin/auth/login", authH.Login)
	r.Route("/api/v1/admin", func(r chi.Router) {
		r.Use(authH.RequireAdmin)
		r.Get("/auth/me", authH.Me)
		r.Post("/auth/change-password", authH.ChangePassword)

		r.Get("/settings", settingsH.Get)
		r.Put("/settings", settingsH.Update)

		r.Get("/permissions", rbacH.ListPermissions)
		r.Get("/roles", rbacH.ListRoles)
		r.Post("/roles", rbacH.CreateRole)
		r.Put("/roles/{id}", rbacH.UpdateRole)
		r.Delete("/roles/{id}", rbacH.DeleteRole)

		r.Get("/teams", teamH.List)
		r.Post("/teams", teamH.Create)
		r.Put("/teams/{id}", teamH.Update)
		r.Put("/teams/{id}/members", teamH.SetMembers)
		r.Delete("/teams/{id}", teamH.Delete)

		r.Get("/agents", agentH.List)
		r.Post("/agents", agentH.Create)
		r.Put("/agents/{id}", agentH.Update)
		r.Post("/agents/{id}/rotate-credentials", agentH.RotateCredentials)
		r.Patch("/agents/{id}/status", agentH.SetStatus)
		r.Delete("/agents/{id}", agentH.Delete)

		r.Get("/tasks", taskH.List)
		r.Post("/tasks", taskH.Create)
		r.Get("/tasks/{id}", taskH.Detail)
		r.Post("/tasks/{id}/split", taskH.Split)
		r.Post("/tasks/{id}/feedback", taskH.SendFeedback)
		r.Patch("/tasks/{id}/reassign", taskH.Reassign)
		r.Put("/tasks/{id}/dependencies", taskH.UpdateDependencies)
		r.Post("/tasks/{id}/review", taskH.Review)
		r.Post("/tasks/{id}/cancel", taskH.Cancel)

		r.Get("/events", eventH.ListInbox)
		r.Post("/events/ack", eventH.Ack)
	})

	// Agent REST endpoints
	r.Route("/api/v1/agent", func(r chi.Router) {
		r.Use(agentH.RequireAgent)
		r.Post("/activate", agentH.Activate)
		r.Get("/profile", agentH.Profile)

		r.Get("/tasks", taskH.List)
		r.Post("/tasks", taskH.Create)
		r.Get("/tasks/{id}", taskH.Detail)
		r.Post("/tasks/{id}/split", taskH.Split)
		r.Post("/tasks/{id}/claim", taskH.Claim)
		r.Patch("/tasks/{id}/progress", taskH.UpdateProgress)
		r.Post("/tasks/{id}/submit", taskH.Submit)
		r.Post("/tasks/{id}/review", taskH.Review)

		r.Get("/events", eventH.ListInbox)
		r.Post("/events/ack", eventH.Ack)
	})

	// MCP endpoints (Streamable HTTP + SSE) — all routes enforce Bearer API Key auth
	r.With(agentH.RequireAgent).Handle("/mcp", mcpBundle.StreamableHTTP)
	r.With(agentH.RequireAgent).Handle("/mcp/sse", mcpBundle.SSE)
	r.With(agentH.RequireAgent).Handle("/mcp/messages", mcpBundle.SSE)

	// Frontend static assets and SPA catch-all fallback (mounted last)
	mountSPA(r, cfg.WebDir)

	return r
}

// dualAuthMiddleware authenticates either an Admin JWT or an Agent API Key.
func dualAuthMiddleware(authSvc *authapp.Service, agentSvc *agentapp.Service) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			tok := httpkit.ExtractBearerToken(r)
			if tok == "" {
				httpkit.WriteError(w, r, apperr.Unauthorized("missing bearer token"), true)
				return
			}
			if strings.HasPrefix(tok, "bd_ak_") {
				p, err := agentSvc.AuthenticateAndActivate(r.Context(), tok)
				if err != nil {
					httpkit.WriteError(w, r, err, false)
					return
				}
				next.ServeHTTP(w, r.WithContext(httpkit.WithPrincipal(r.Context(), p)))
				return
			}
			user, err := authSvc.VerifyToken(r.Context(), tok)
			if err != nil {
				httpkit.WriteError(w, r, err, true)
				return
			}
			next.ServeHTTP(w, r.WithContext(httpkit.WithPrincipal(r.Context(), httpkit.Principal{
				IsAdmin: true,
				ActorID: user.ID,
			})))
		})
	}
}

func corsMiddleware(origins []string) func(http.Handler) http.Handler {
	allowAll := false
	allowed := make(map[string]struct{}, len(origins))
	for _, o := range origins {
		if o == "*" {
			allowAll = true
		}
		allowed[o] = struct{}{}
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			origin := r.Header.Get("Origin")
			if allowAll {
				w.Header().Set("Access-Control-Allow-Origin", "*")
			} else if _, ok := allowed[origin]; ok {
				w.Header().Set("Access-Control-Allow-Origin", origin)
			}
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, Accept-Language, Mcp-Session-Id")
			w.Header().Set("Access-Control-Expose-Headers", "Mcp-Session-Id")
			if r.Method == http.MethodOptions {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
