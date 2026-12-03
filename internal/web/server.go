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
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"golang.org/x/time/rate"
	"gorm.io/gorm"

	docs "github.com/user00265/signalbook/documentation"
	"github.com/user00265/signalbook/internal/analysis"
	"github.com/user00265/signalbook/internal/auth"
	"github.com/user00265/signalbook/internal/blobstore"
	"github.com/user00265/signalbook/internal/callbook"
	"github.com/user00265/signalbook/internal/config"
	"github.com/user00265/signalbook/internal/crypto"
	"github.com/user00265/signalbook/internal/lease"
	"github.com/user00265/signalbook/internal/logx"
	"github.com/user00265/signalbook/internal/lotw"
	"github.com/user00265/signalbook/internal/mailer"
	"github.com/user00265/signalbook/internal/qso"
	"github.com/user00265/signalbook/internal/queue"
	"github.com/user00265/signalbook/internal/refdata"
	"github.com/user00265/signalbook/internal/session"
	"github.com/user00265/signalbook/internal/settings"
	"github.com/user00265/signalbook/internal/store/model"
	"github.com/user00265/signalbook/internal/syncer"
	"github.com/user00265/signalbook/internal/webui"
)

const (
	sessionCookieName    = "signalbook_session"
	reverseProxyDocsPath = "/documentation/reverse-proxy.md"
	defaultJobsListLimit = 50
	defaultSessionTTL    = 24 * 7 * time.Hour
)

type (
	sessionContextKey      struct{}
	userIDContextKey       struct{}
	apiKeyScopesContextKey struct{}
)

// Deps holds all runtime dependencies for the HTTP frontend router.
type Deps struct {
	Config     *config.Config
	DB         *gorm.DB
	HTTPClient *http.Client
	Keyring    *crypto.Keyring
	Blobs      blobstore.Store
	Settings   *settings.Service
	Mailer     *mailer.Service
	QSOs       *qso.Service
	RefData    *refdata.Service
	LoTW       *lotw.Service
	Callbook   *callbook.Service
	Syncer     *syncer.Service
	Analysis   *analysis.Service
	OIDC       *auth.OIDCClient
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

func userIDFromContext(ctx context.Context) (string, bool) {
	uid, ok := ctx.Value(userIDContextKey{}).(string)
	return uid, ok && uid != ""
}

// NewRouter builds the HTTP handler serving /api and the embedded web UI.
func NewRouter(deps Deps) (http.Handler, error) {
	if deps.Config == nil {
		return nil, errors.New("web: config is required")
	}
	if deps.Logger == nil {
		deps.Logger = slog.Default()
	}

	proxyGuard, err := NewProxyGuard(deps.Config.Proxy.TrustedProxies, deps.Logger)
	if err != nil {
		return nil, fmt.Errorf("web: configure proxy guard: %w", err)
	}

	webFS, err := webui.FS()
	if err != nil {
		return nil, fmt.Errorf("web: load embedded webui assets: %w", err)
	}

	rateLimiter := NewRateLimiter(defaultRateLimit, defaultRateBurst, defaultRateTTL, deps.Logger)
	oqrsLookupLimiter := NewRateLimiter(rate.Every(time.Minute/10), 20, defaultRateTTL, deps.Logger)
	oqrsSubmitLimiter := NewRateLimiter(rate.Every(time.Minute/5), 10, defaultRateTTL, deps.Logger)
	csrf := http.NewCrossOriginProtection()
	csrf.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		deps.Logger.WarnContext(
			r.Context(),
			"cross-origin request rejected",
			"method", r.Method,
			"path", r.URL.Path,
			"origin", r.Header.Get("Origin"),
			"client_ip", ClientIP(r.Context()),
		)
		writeError(w, http.StatusForbidden, "cross-origin request rejected")
	}))

	s := &server{
		deps:              deps,
		proxyGuard:        proxyGuard,
		webFS:             webFS,
		fileServer:        http.FileServerFS(webFS),
		oqrsLookupLimiter: oqrsLookupLimiter,
		oqrsSubmitLimiter: oqrsSubmitLimiter,
	}

	r := chi.NewRouter()
	r.Use(proxyGuard.Middleware)
	r.Use(s.accessLogMiddleware)
	r.Use(s.recoverMiddleware)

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
		api.Get("/setup/status", s.handleSetupStatus)
		api.Post("/setup", s.handleSetup)
		api.Post("/auth/login", s.handleLogin)
		api.Post("/auth/logout", s.handleLogout)
		api.Post("/auth/register", s.handleRegister)
		api.Post("/auth/forgot-password", s.handleForgotPassword)
		api.Post("/auth/reset-password", s.handleResetPassword)
		api.Post("/auth/accept-invite", func(w http.ResponseWriter, r *http.Request) {
			s.handleSetPasswordFromToken(w, r, model.TokenPurposeInvite)
		})
		api.Get("/auth/oidc/login", s.handleOIDCLogin)
		api.Get("/auth/callback", s.handleOIDCCallback)

		api.Route("/public/oqrs", func(oqrs chi.Router) {
			oqrs.Get("/status", s.handlePublicOQRSStatus)
			oqrs.With(s.oqrsLookupLimiter.Middleware).Get("/lookup", s.handlePublicOQRSLookup)
			oqrs.With(s.oqrsSubmitLimiter.Middleware).Post("/requests", s.handlePublicOQRSRequest)
			oqrs.With(s.oqrsSubmitLimiter.Middleware).Post("/nil", s.handlePublicOQRSNIL)
		})
		api.With(s.oqrsLookupLimiter.Middleware).Get("/public/map", s.handlePublicMap)

		api.Group(func(authed chi.Router) {
			authed.Use(s.requireAuth)
			authed.Use(s.requireAPIKeyScope)
			authed.Post("/auth/oidc/refresh", s.handleOIDCRefresh)
			authed.Get("/dashboard", s.handleDashboard)
			authed.Get("/activity/{call}", s.handleLookupActivity)
			authed.Get("/callbook/{call}", s.handleLookupCallbook)
			authed.Get("/refdata/lookup", s.handleRefdataLookup)
			authed.Get("/refdata/awards", s.handleRefdataAwards)
			authed.Get("/refdata/vucc", s.handleRefdataVUCC)
			authed.Get("/refdata/dxcc", s.handleRefdataDXCC)
			authed.Get("/refdata/grid-lookup", s.handleRefdataGridLookup)
			authed.Get("/refdata/dxpeditions", s.handleRefdataDXpeditions)
			authed.Get("/refdata/contests", s.handleRefdataContests)
			authed.Get("/system/status", s.handleSystemStatus)
			authed.Get("/system/tasks", s.handleSystemTasks)
			authed.Post("/system/tasks/{name}/run", s.handleRunSystemTask)
			authed.Get("/jobs", s.handleListJobs)

			authed.Get("/me", s.handleGetMe)
			authed.Put("/me", s.handleUpdateMe)
			authed.Post("/me/callsigns", s.handleAddCallsign)
			authed.Put("/me/callsigns/{id}", s.handleUpdateCallsign)
			authed.Delete("/me/callsigns/{id}", s.handleDeleteCallsign)
			authed.Post("/me/onboarding", s.handleCompleteOnboarding)

			authed.Get("/api-keys", s.handleListAPIKeys)
			authed.Post("/api-keys", s.handleCreateAPIKey)
			authed.Delete("/api-keys/{id}", s.handleDeleteAPIKey)

			authed.Get("/radios", s.handleListRadios)
			authed.Post("/radios", s.handleCreateRadio)
			authed.Put("/radios/{id}", s.handleUpdateRadio)
			authed.Delete("/radios/{id}", s.handleDeleteRadio)

			authed.Get("/antennas", s.handleListAntennas)
			authed.Post("/antennas", s.handleCreateAntenna)
			authed.Put("/antennas/{id}", s.handleUpdateAntenna)
			authed.Delete("/antennas/{id}", s.handleDeleteAntenna)

			authed.Get("/logbooks", s.handleListLogbooks)
			authed.Post("/logbooks", s.handleCreateLogbook)
			authed.Put("/logbooks/{id}", s.handleUpdateLogbook)
			authed.Delete("/logbooks/{id}", s.handleDeleteLogbook)

			authed.Get("/logbooks/{id}/members", s.handleListLogbookMembers)
			authed.Post("/logbooks/{id}/members", s.handleUpsertLogbookMember)
			authed.Delete("/logbooks/{id}/members/{userId}", s.handleDeleteLogbookMember)

			authed.Get("/locations", s.handleListAllLocations)
			authed.Post("/locations", s.handleCreateTopLevelLocation)
			authed.Put("/locations/{locId}", s.handleUpdateTopLevelLocation)
			authed.Delete("/locations/{locId}", s.handleDeleteTopLevelLocation)
			authed.Get("/logbooks/{id}/locations", s.handleListLocations)
			authed.Post("/logbooks/{id}/locations", s.handleCreateLocation)
			authed.Put("/logbooks/{id}/locations/{locId}", s.handleUpdateLocation)
			authed.Post("/logbooks/{id}/locations/{locId}/reapply", s.handleReapplyLocation)
			authed.Get("/logbooks/{id}/locations/{locId}/credentials", s.handleListLocationCredentials)
			authed.Put("/logbooks/{id}/locations/{locId}/credentials", s.handleUpsertLocationCredential)
			authed.Delete("/logbooks/{id}/locations/{locId}/credentials", s.handleDeleteLocationCredential)

			authed.Get("/logbooks/{id}/qsos", s.handleListQSOs)
			authed.Post("/logbooks/{id}/qsos", s.handleCreateQSO)
			authed.Delete("/logbooks/{id}/qsos", s.handleClearLogbookQSOs)
			authed.Post("/logbooks/{id}/qsos/move", s.handleMoveQSOs)
			authed.Post("/logbooks/{id}/qsos/bulk", s.handleBulkEditQSOs)
			authed.Post("/logbooks/{id}/qsos/export-adif", s.handleExportSelectedADIF)
			authed.Get("/logbooks/{id}/qsos/{qsoId}", s.handleGetQSO)
			authed.Put("/logbooks/{id}/qsos/{qsoId}", s.handleUpdateQSO)
			authed.Delete("/logbooks/{id}/qsos/{qsoId}", s.handleDeleteQSO)
			authed.Get("/logbooks/{id}/qsos/{qsoId}/qsl-images", s.handleListQSLImages)
			authed.Post("/logbooks/{id}/qsos/{qsoId}/qsl-images", s.handleUploadQSLImage)
			authed.Post("/logbooks/{id}/qsos/{qsoId}/qsl-images/eqsl", s.handleFetchEQSLImage)
			authed.Get("/logbooks/{id}/qsos/{qsoId}/qsl-images/{imgId}", s.handleGetQSLImage)
			authed.Delete("/logbooks/{id}/qsos/{qsoId}/qsl-images/{imgId}", s.handleDeleteQSLImage)
			authed.Post("/logbooks/{id}/import/adif", s.handleImportADIF)
			authed.Post("/logbooks/{id}/import/simplefle", s.handleImportSimpleFLE)
			authed.Get("/logbooks/{id}/export/adif", s.handleExportADIF)
			authed.Post("/logbooks/{id}/export/adif", s.handleEnqueueADIFExport)
			authed.Get("/logbooks/{id}/export/adif/{exportId}", s.handleDownloadADIFExport)
			authed.Get("/logbooks/{id}/export/csv", s.handleExportCSV)
			authed.Get("/logbooks/{id}/export/kml", s.handleExportKML)
			authed.Get("/logbooks/{id}/export/qsl-labels", s.handleExportQSLLabels)
			authed.Get("/logbooks/{id}/export/cabrillo", s.handleExportCabrillo)
			authed.Get("/logbooks/{id}/schedules", s.handleListSyncSchedules)
			authed.Put("/logbooks/{id}/schedules", s.handleUpsertSyncSchedule)

			authed.Get("/logbooks/{id}/oqrs/requests", s.handleListOQRSRequests)
			authed.Get("/logbooks/{id}/oqrs/requests/{reqId}/candidates", s.handleOQRSCandidates)
			authed.Post("/logbooks/{id}/oqrs/requests/{reqId}/match", s.handleMatchOQRSRequest)
			authed.Delete("/logbooks/{id}/oqrs/requests/{reqId}/match", s.handleUnmatchOQRSRequest)
			authed.Post("/logbooks/{id}/oqrs/requests/{reqId}/upload-electronic", s.handleUploadOQRSElectronic)
			authed.Post("/logbooks/{id}/oqrs/requests/bulk", s.handleBulkOQRSRequests)

			authed.Get("/map", s.handleMap)
			authed.Get("/stats", s.handleStats)
			authed.Get("/awards", s.handleAwards)
			authed.Get("/satellites", s.handleSatellites)
			authed.Get("/tools/zone-checker", s.handleZoneChecker)
			authed.Post("/tools/zone-checker/apply", s.handleZoneCheckerApply)

			authed.Get("/provider-accounts", s.handleListProviderAccounts)
			authed.Post("/provider-accounts", s.handleCreateProviderAccount)
			authed.Put("/provider-accounts/{id}", s.handleUpdateProviderAccount)
			authed.Delete("/provider-accounts/{id}", s.handleDeleteProviderAccount)
			authed.Get("/logbooks/{id}/providers", s.handleListLogbookProviders)
			authed.Post("/logbooks/{id}/providers", s.handleLinkLogbookProvider)
			authed.Delete("/logbooks/{id}/providers/{provider}", s.handleUnlinkLogbookProvider)

			authed.Get("/lotw/certs", s.handleListLoTWCerts)
			authed.Post("/lotw/certs/p12", s.handleImportLoTWP12)
			authed.Post("/lotw/certs/request", s.handleCreateLoTWCertRequest)
			authed.Post("/lotw/certs/{id}/renew", s.handleRenewLoTWCert)
			authed.Post("/lotw/certs/tq6", s.handlePairLoTWTQ6)
			authed.Delete("/lotw/certs/{id}", s.handleDeleteLoTWCert)

			authed.Post("/logbooks/{id}/lotw/upload", s.handleLoTWUpload)
			authed.Post("/logbooks/{id}/lotw/download", s.handleLoTWDownload)
			authed.Post("/logbooks/{id}/sync/{provider}/upload", s.handleSyncUpload)
			authed.Post("/logbooks/{id}/sync/{provider}/download", s.handleSyncDownload)

			authed.Route("/admin", func(admin chi.Router) {
				admin.Put("/system/tasks/{name}", s.handleAdminUpdateSystemTask)
				admin.Get("/version-check", s.handleAdminVersionCheck)

				admin.Get("/settings", s.handleAdminGetSettings)
				admin.Put("/settings", s.handleAdminUpdateSettings)
				admin.Post("/settings/email/test", s.handleAdminTestEmail)

				admin.Get("/users", s.handleAdminListUsers)
				admin.Post("/users", s.handleAdminCreateUser)
				admin.Put("/users/{id}", s.handleAdminUpdateUser)
				admin.Delete("/users/{id}", s.handleAdminDeleteUser)
				admin.Post("/users/{id}/unlock", s.handleAdminUnlockUser)
				admin.Post("/users/{id}/invite", s.handleAdminResendInvite)

				admin.Get("/modes", s.handleAdminListModes)
				admin.Put("/modes", s.handleAdminUpdateModes)

				admin.Get("/contests", s.handleAdminListContests)
				admin.Post("/contests", s.handleAdminUpsertContest)
				admin.Put("/contests/{id}", s.handleAdminUpsertContest)
				admin.Delete("/contests/{id}", s.handleAdminDeleteContest)
			})

			if s.deps.DB == nil {
				authed.Route("/demo", s.mountDemoRoutes)
			}
		})
	})

	r.Get(reverseProxyDocsPath, s.handleReverseProxyDocs)
	r.NotFound(s.handleSPA)

	return r, nil
}

type versionCheckCache struct {
	checkedAt     time.Time
	latestVersion string
	releaseURL    string
}

type mapTileSettings struct {
	URL         string `json:"url"`
	Attribution string `json:"attribution"`
	Subdomains  string `json:"subdomains"`
}

type server struct {
	deps              Deps
	proxyGuard        *ProxyGuard
	webFS             fs.FS
	fileServer        http.Handler
	oqrsLookupLimiter *RateLimiter
	oqrsSubmitLimiter *RateLimiter
	versionMu         sync.Mutex
	versionCache      versionCheckCache
}

func (s *server) recoverMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				if rec == http.ErrAbortHandler {
					panic(rec)
				}
				s.deps.Logger.ErrorContext(
					r.Context(),
					"http handler panic recovered",
					"method", r.Method,
					"path", r.URL.Path,
					"client_ip", ClientIP(r.Context()),
					"panic", rec,
					"stack", string(debug.Stack()),
				)
				if r.URL.Path == "/api" || strings.HasPrefix(r.URL.Path, "/api/") {
					writeError(w, http.StatusInternalServerError, "internal server error")
					return
				}
				http.Error(w, "internal server error", http.StatusInternalServerError)
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func (s *server) accessLogMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
		next.ServeHTTP(ww, r)

		status := ww.Status()
		if status == 0 {
			status = http.StatusOK
		}
		duration := time.Since(start)
		if status >= http.StatusInternalServerError {
			s.deps.Logger.ErrorContext(
				r.Context(),
				"http request",
				"method", r.Method,
				"path", r.URL.Path,
				"status", status,
				"bytes", ww.BytesWritten(),
				"duration", duration,
				"client_ip", ClientIP(r.Context()),
			)
			return
		}
		if s.deps.Logger.Enabled(r.Context(), logx.LevelTrace) {
			s.deps.Logger.Log(
				r.Context(),
				logx.LevelTrace,
				"http request",
				"method", r.Method,
				"path", r.URL.Path,
				"status", status,
				"bytes", ww.BytesWritten(),
				"duration", duration,
				"client_ip", ClientIP(r.Context()),
			)
		}
	})
}

func (s *server) isHTTPS(r *http.Request) bool {
	return r.TLS != nil ||
		ClientProto(r.Context()) == "https" ||
		strings.HasPrefix(strings.ToLower(s.deps.Config.Server.BaseURL), "https://")
}

func (s *server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":  "ok",
		"version": s.deps.Version,
	})
}

func (s *server) handleLogout(w http.ResponseWriter, r *http.Request) {
	token := extractAuthToken(r)
	var userID string
	if token != "" && s.deps.Sessions != nil {
		if sess, err := s.deps.Sessions.Get(r.Context(), token); err == nil {
			userID = sess.UserID
		}
		if err := s.deps.Sessions.Delete(r.Context(), token); err != nil && !errors.Is(err, session.ErrNotFound) {
			s.deps.Logger.ErrorContext(r.Context(), "failed to delete session on logout", "error", err)
			writeError(w, http.StatusInternalServerError, "failed to clear session")
			return
		}
	}

	s.setSessionCookie(w, r, "", -1)
	s.deps.Logger.DebugContext(r.Context(), "user logged out", "user_id", userID)

	writeJSON(w, http.StatusOK, map[string]any{"status": "ok"})
}

func (s *server) setSessionCookie(w http.ResponseWriter, r *http.Request, token string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    token,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   s.isHTTPS(r),
		SameSite: http.SameSiteLaxMode,
	})
}

func (s *server) requireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()

		if cookieToken := extractCookieToken(r); cookieToken != "" {
			if s.deps.Sessions == nil {
				writeError(w, http.StatusUnauthorized, "authentication required")
				return
			}
			sess, err := s.deps.Sessions.Get(ctx, cookieToken)
			if err != nil {
				if errors.Is(err, session.ErrNotFound) {
					writeError(w, http.StatusUnauthorized, "authentication required")
					return
				}
				s.deps.Logger.ErrorContext(ctx, "failed to validate session", "error", err)
				writeError(w, http.StatusInternalServerError, "failed to validate session")
				return
			}
			ctx = context.WithValue(ctx, sessionContextKey{}, sess)
			ctx = context.WithValue(ctx, userIDContextKey{}, sess.UserID)
			next.ServeHTTP(w, r.WithContext(ctx))
			return
		}

		bearerToken := extractBearerToken(r)
		if bearerToken == "" {
			writeError(w, http.StatusUnauthorized, "authentication required")
			return
		}

		if s.deps.Sessions != nil {
			sess, err := s.deps.Sessions.Get(ctx, bearerToken)
			if err == nil {
				ctx = context.WithValue(ctx, sessionContextKey{}, sess)
				ctx = context.WithValue(ctx, userIDContextKey{}, sess.UserID)
				next.ServeHTTP(w, r.WithContext(ctx))
				return
			}
			if !errors.Is(err, session.ErrNotFound) {
				s.deps.Logger.ErrorContext(ctx, "failed to validate bearer session", "error", err)
				writeError(w, http.StatusInternalServerError, "failed to validate session")
				return
			}
		}

		if s.deps.DB == nil {
			writeError(w, http.StatusUnauthorized, "authentication required")
			return
		}

		var apiKey model.APIKey
		keyHash := auth.HashAPIKey(bearerToken)
		if err := s.deps.DB.WithContext(ctx).Where("key_hash = ?", keyHash).First(&apiKey).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				s.deps.Logger.WarnContext(
					ctx,
					"invalid API key rejected",
					"client_ip", ClientIP(ctx),
					"method", r.Method,
					"path", r.URL.Path,
				)
				writeError(w, http.StatusUnauthorized, "authentication required")
				return
			}
			s.deps.Logger.ErrorContext(ctx, "failed to validate API key", "error", err)
			writeError(w, http.StatusInternalServerError, "failed to validate API key")
			return
		}

		now := time.Now().UTC()
		if apiKey.ExpiresAt != nil && !apiKey.ExpiresAt.After(now) {
			s.deps.Logger.WarnContext(
				ctx,
				"expired API key rejected",
				"api_key_id", apiKey.ID,
				"user_id", apiKey.UserID,
				"client_ip", ClientIP(ctx),
				"method", r.Method,
				"path", r.URL.Path,
			)
			writeError(w, http.StatusUnauthorized, "API key expired")
			return
		}

		if err := s.deps.DB.WithContext(ctx).
			Model(&model.APIKey{}).
			Where("id = ?", apiKey.ID).
			Update("last_used_at", now).Error; err != nil {
			s.deps.Logger.WarnContext(ctx, "failed to update API key last_used_at", "api_key_id", apiKey.ID, "error", err)
		}

		ctx = context.WithValue(ctx, userIDContextKey{}, apiKey.UserID)
		ctx = context.WithValue(ctx, apiKeyScopesContextKey{}, parseAPIKeyScopes(apiKey.Scopes))
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (s *server) requireAPIKeyScope(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		scopes, ok := r.Context().Value(apiKeyScopesContextKey{}).(map[string]struct{})
		if !ok {
			// Session cookie or bearer session token: unrestricted.
			next.ServeHTTP(w, r)
			return
		}

		if _, all := scopes["*"]; all {
			next.ServeHTTP(w, r)
			return
		}
		if _, full := scopes["full"]; full {
			next.ServeHTTP(w, r)
			return
		}

		allowed := requiredAPIKeyScopes(r.Method, r.URL.Path)
		for _, needed := range allowed {
			if _, has := scopes[needed]; has {
				next.ServeHTTP(w, r)
				return
			}
		}

		s.deps.Logger.WarnContext(
			r.Context(),
			"API key lacks required scope",
			"client_ip", ClientIP(r.Context()),
			"method", r.Method,
			"path", r.URL.Path,
			"required_scope", allowed[0],
		)
		writeError(w, http.StatusForbidden, fmt.Sprintf("API key lacks required scope %q", allowed[0]))
	})
}

func parseAPIKeyScopes(raw string) map[string]struct{} {
	scopes := make(map[string]struct{})
	for _, part := range strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == ' ' || r == '\t' || r == '\n' || r == '\r'
	}) {
		s := strings.ToLower(strings.TrimSpace(part))
		if s != "" {
			scopes[s] = struct{}{}
		}
	}
	return scopes
}

func requiredAPIKeyScopes(method, urlPath string) []string {
	p := strings.TrimPrefix(urlPath, "/api")
	isReadMethod := method == http.MethodGet || method == http.MethodHead || method == http.MethodOptions

	if p == "/admin" || strings.HasPrefix(p, "/admin/") {
		return []string{"admin"}
	}
	if strings.HasPrefix(p, "/system/tasks/") && !isReadMethod {
		return []string{"admin"}
	}
	if strings.Contains(p, "/import/") {
		return []string{"import"}
	}
	if strings.Contains(p, "/export/") {
		return []string{"export"}
	}
	if strings.HasPrefix(p, "/lotw/") ||
		strings.Contains(p, "/lotw/") ||
		strings.Contains(p, "/sync/") ||
		strings.HasPrefix(p, "/provider-accounts") ||
		strings.HasSuffix(p, "/providers") ||
		strings.HasSuffix(p, "/schedules") {
		if isReadMethod {
			return []string{"read", "sync"}
		}
		return []string{"sync"}
	}
	if isReadMethod {
		return []string{"read"}
	}
	return []string{"write"}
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

func (s *server) handleReverseProxyDocs(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(docs.ReverseProxyDoc)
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

func extractCookieToken(r *http.Request) string {
	if cookie, err := r.Cookie(sessionCookieName); err == nil && strings.TrimSpace(cookie.Value) != "" {
		return strings.TrimSpace(cookie.Value)
	}
	return ""
}

func extractBearerToken(r *http.Request) string {
	authzHeader := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(authzHeader) > 7 && strings.EqualFold(authzHeader[:7], "Bearer ") {
		return strings.TrimSpace(authzHeader[7:])
	}
	return ""
}

func extractAuthToken(r *http.Request) string {
	if tok := extractCookieToken(r); tok != "" {
		return tok
	}
	return extractBearerToken(r)
}

func (s *server) mapTileConfig(_ context.Context) mapTileSettings {
	cfg := mapTileSettings{
		URL:         config.DefaultMapTileURL,
		Attribution: config.DefaultMapAttribution,
		Subdomains:  config.DefaultMapSubdomains,
	}
	if s.deps.Config != nil {
		if u := strings.TrimSpace(s.deps.Config.Map.TileURL); u != "" {
			cfg.URL = u
		}
		if a := strings.TrimSpace(s.deps.Config.Map.Attribution); a != "" {
			cfg.Attribution = a
		}
		cfg.Subdomains = strings.TrimSpace(s.deps.Config.Map.Subdomains)
	}
	return cfg
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}
