package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/user00265/signalbook/internal/config"
	"github.com/user00265/signalbook/internal/lease"
	"github.com/user00265/signalbook/internal/queue"
	"github.com/user00265/signalbook/internal/session"
	"github.com/user00265/signalbook/internal/store/model"
	"github.com/user00265/signalbook/internal/webui"
)

const (
	sessionCookieName    = "signalbook_session"
	reverseProxyDocsPath = "documentation/reverse-proxy.md"
	defaultJobsListLimit = 50
	defaultSessionTTL    = 24 * 7 * time.Hour
)

type sessionContextKey struct{}

// Deps holds all runtime dependencies for the HTTP frontend router.
type Deps struct {
	Config     *config.Config
	Sessions   session.Store
	Leases     lease.Store
	Queue      queue.Queue
	Version    string
	InstanceID string
	Logger     *slog.Logger
}

// SessionFromContext returns the authenticated session attached by the auth middleware.
func SessionFromContext(ctx context.Context) (model.Session, bool) {
	sess, ok := ctx.Value(sessionContextKey{}).(model.Session)
	return sess, ok
}

// NewRouter builds the HTTP handler serving /api and the embedded web UI.
func NewRouter(deps Deps) (http.Handler, error) {
	if deps.Config == nil {
		return nil, errors.New("web: config is required")
	}
	if deps.Logger == nil {
		deps.Logger = slog.Default()
	}

	proxyGuard, err := NewProxyGuard(deps.Config.Proxy.TrustedProxies)
	if err != nil {
		return nil, fmt.Errorf("web: configure proxy guard: %w", err)
	}

	webFS, err := webui.FS()
	if err != nil {
		return nil, fmt.Errorf("web: load embedded webui assets: %w", err)
	}

	rateLimiter := NewRateLimiter(defaultRateLimit, defaultRateBurst, defaultRateTTL)
	csrf := http.NewCrossOriginProtection()
	csrf.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusForbidden, "cross-origin request rejected")
	}))

	s := &server{
		deps:       deps,
		proxyGuard: proxyGuard,
		webFS:      webFS,
		fileServer: http.FileServerFS(webFS),
	}

	r := chi.NewRouter()
	r.Use(middleware.Recoverer)
	r.Use(proxyGuard.Middleware)

	r.Route("/api", func(api chi.Router) {
		api.Use(rateLimiter.Middleware)
		api.Use(csrf.Handler)

		api.NotFound(func(w http.ResponseWriter, _ *http.Request) {
			writeError(w, http.StatusNotFound, "endpoint not found")
		})
		api.MethodNotAllowed(func(w http.ResponseWriter, _ *http.Request) {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		})

		api.Get("/health", s.handleHealth)
		api.Post("/auth/login", s.handleLogin)
		api.Post("/auth/logout", s.handleLogout)
		api.Get("/auth/callback", s.handleNotImplemented)
		api.Post("/setup", s.handleSetup)

		api.Group(func(authed chi.Router) {
			authed.Use(s.requireAuth)
			authed.Get("/system/status", s.handleSystemStatus)
			authed.Get("/jobs", s.handleListJobs)

			authed.Route("/demo", s.mountDemoRoutes)
		})
	})

	r.NotFound(s.handleSPA)

	return r, nil
}

type server struct {
	deps       Deps
	proxyGuard *ProxyGuard
	webFS      fs.FS
	fileServer http.Handler
}

func (s *server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":  "ok",
		"version": s.deps.Version,
	})
}

func (s *server) handleNotImplemented(w http.ResponseWriter, _ *http.Request) {
	writeError(w, http.StatusNotImplemented, "not implemented yet")
}

func (s *server) handleLogout(w http.ResponseWriter, r *http.Request) {
	token := extractAuthToken(r)
	if token != "" && s.deps.Sessions != nil {
		if err := s.deps.Sessions.Delete(r.Context(), token); err != nil && !errors.Is(err, session.ErrNotFound) {
			s.deps.Logger.ErrorContext(r.Context(), "failed to delete session on logout", "error", err)
			writeError(w, http.StatusInternalServerError, "failed to clear session")
			return
		}
	}

	s.setSessionCookie(w, r, "", -1)

	writeJSON(w, http.StatusOK, map[string]any{"status": "ok"})
}

func (s *server) setSessionCookie(w http.ResponseWriter, r *http.Request, token string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    token,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   r.TLS != nil || strings.HasPrefix(strings.ToLower(s.deps.Config.Server.BaseURL), "https://"),
		SameSite: http.SameSiteLaxMode,
	})
}

func (s *server) requireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := extractAuthToken(r)
		if token == "" || s.deps.Sessions == nil {
			writeError(w, http.StatusUnauthorized, "authentication required")
			return
		}

		sess, err := s.deps.Sessions.Get(r.Context(), token)
		if err != nil {
			if errors.Is(err, session.ErrNotFound) {
				writeError(w, http.StatusUnauthorized, "authentication required")
				return
			}
			s.deps.Logger.ErrorContext(r.Context(), "failed to validate session", "error", err)
			writeError(w, http.StatusInternalServerError, "failed to validate session")
			return
		}

		ctx := context.WithValue(r.Context(), sessionContextKey{}, sess)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (s *server) handleSystemStatus(w http.ResponseWriter, r *http.Request) {
	instances := make([]model.InstanceHeartbeat, 0)
	if s.deps.Leases != nil {
		list, err := s.deps.Leases.ListInstances(r.Context())
		if err != nil {
			s.deps.Logger.ErrorContext(r.Context(), "failed to list live instances", "error", err)
			writeError(w, http.StatusInternalServerError, "failed to load instance status")
			return
		}
		if list != nil {
			instances = list
		}
	}

	warning := s.proxyGuard.UntrustedProxySeen() || UntrustedProxyWarning(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"instance_id":             s.deps.InstanceID,
		"version":                 s.deps.Version,
		"instances":               instances,
		"untrusted_proxy_warning": warning,
		"docs_url":                reverseProxyDocsPath,
	})
}

func (s *server) handleListJobs(w http.ResponseWriter, r *http.Request) {
	jobs := make([]queue.Job, 0)
	if s.deps.Queue != nil {
		list, err := s.deps.Queue.List(r.Context(), defaultJobsListLimit)
		if err != nil {
			s.deps.Logger.ErrorContext(r.Context(), "failed to list background jobs", "error", err)
			writeError(w, http.StatusInternalServerError, "failed to load background jobs")
			return
		}
		if list != nil {
			jobs = list
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"jobs": jobs,
	})
}

func (s *server) handleSPA(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/api" || strings.HasPrefix(r.URL.Path, "/api/") {
		writeError(w, http.StatusNotFound, "endpoint not found")
		return
	}

	cleaned := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	if cleaned != "" && cleaned != "." {
		if info, err := fs.Stat(s.webFS, cleaned); err == nil && !info.IsDir() {
			s.fileServer.ServeHTTP(w, r)
			return
		}
	}

	data, err := fs.ReadFile(s.webFS, "index.html")
	if err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to read embedded index.html", "error", err)
		http.Error(w, "web interface unavailable", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func extractAuthToken(r *http.Request) string {
	if cookie, err := r.Cookie(sessionCookieName); err == nil && strings.TrimSpace(cookie.Value) != "" {
		return strings.TrimSpace(cookie.Value)
	}
	authz := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(authz) > 7 && strings.EqualFold(authz[:7], "Bearer ") {
		return strings.TrimSpace(authz[7:])
	}
	return ""
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}
