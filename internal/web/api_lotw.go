package web

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	gabbi "github.com/user00265/go-gabbi"
	gabbisvc "github.com/user00265/go-gabbi/service"
	"gorm.io/gorm"

	"github.com/user00265/signalbook/internal/authz"
	"github.com/user00265/signalbook/internal/id"
	"github.com/user00265/signalbook/internal/lotw"
	"github.com/user00265/signalbook/internal/queue"
	"github.com/user00265/signalbook/internal/store/model"
	"github.com/user00265/signalbook/internal/worker"
)

const (
	maxLoTWCertUploadBytes = 2 << 20 // 2 MiB
	providerOwnerUser      = "user"
	providerOwnerLogbook   = "logbook"
)

type providerAccountResponse struct {
	ID             string     `json:"id"`
	OwnerType      string     `json:"owner_type"`
	OwnerID        string     `json:"owner_id"`
	Provider       string     `json:"provider"`
	Label          string     `json:"label"`
	Username       string     `json:"username"`
	HasSecret      bool       `json:"has_secret"`
	Disabled       bool       `json:"disabled"`
	DisabledReason string     `json:"disabled_reason,omitempty"`
	DisabledAt     *time.Time `json:"disabled_at,omitempty"`
	BlockedUntil   *time.Time `json:"blocked_until,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

type createProviderAccountRequest struct {
	OwnerType string `json:"owner_type"`
	OwnerID   string `json:"owner_id"`
	Provider  string `json:"provider"`
	Label     string `json:"label"`
	Username  string `json:"username"`
	Secret    string `json:"secret"`
	ExtraJSON string `json:"extra_json"`
}

type updateProviderAccountRequest struct {
	Label     *string `json:"label"`
	Username  *string `json:"username"`
	Secret    *string `json:"secret"`
	ExtraJSON *string `json:"extra_json"`
	Disabled  *bool   `json:"disabled"`
}

type linkLogbookProviderRequest struct {
	Provider          string `json:"provider"`
	ProviderAccountID string `json:"provider_account_id"`
	UploadEnabled     bool   `json:"upload_enabled"`
	DownloadEnabled   bool   `json:"download_enabled"`
	RealtimeEnabled   bool   `json:"realtime_enabled"`
}

type renewLoTWCertRequest struct {
	ConfirmInvalidate bool   `json:"confirm_invalidate"`
	Email             string `json:"email"`
}

func toProviderAccountResponse(a model.ProviderAccount) providerAccountResponse {
	return providerAccountResponse{
		ID:             a.ID,
		OwnerType:      a.OwnerType,
		OwnerID:        a.OwnerID,
		Provider:       a.Provider,
		Label:          a.Label,
		Username:       a.Username,
		HasSecret:      a.Secret != "",
		Disabled:       a.Disabled,
		DisabledReason: a.DisabledReason,
		DisabledAt:     a.DisabledAt,
		BlockedUntil:   a.BlockedUntil,
		CreatedAt:      a.CreatedAt,
		UpdatedAt:      a.UpdatedAt,
	}
}

func (s *server) requireLoTWService(w http.ResponseWriter) bool {
	if s.deps.LoTW == nil {
		writeError(w, http.StatusServiceUnavailable, "LoTW service is not configured")
		return false
	}
	return true
}

func (s *server) writeLoTWError(w http.ResponseWriter, r *http.Request, action string, err error, logAttrs ...any) {
	var rej *gabbisvc.RejectedError
	switch {
	case errors.Is(err, lotw.ErrNotFound):
		writeError(w, http.StatusNotFound, "LoTW certificate not found")
	case errors.Is(err, lotw.ErrInvalidInput),
		errors.Is(err, lotw.ErrCertExpired),
		errors.Is(err, lotw.ErrNoMatchingPending),
		errors.Is(err, gabbi.ErrNoCertificate),
		errors.Is(err, gabbi.ErrInvalidRequest),
		errors.Is(err, gabbi.ErrExpired),
		strings.Contains(err.Error(), "validate pkcs12"),
		strings.Contains(err.Error(), "parse tq6"):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.As(err, &rej):
		msg := strings.TrimSpace(rej.Message)
		if msg == "" {
			msg = err.Error()
		}
		writeError(w, http.StatusUnprocessableEntity, msg)
	case errors.Is(err, gabbisvc.ErrRejected),
		errors.Is(err, gabbisvc.ErrBadLogin):
		writeError(w, http.StatusUnprocessableEntity, err.Error())
	case errors.Is(err, gabbisvc.ErrRateLimited):
		writeError(w, http.StatusTooManyRequests, "LoTW rate limit reached; please try again later")
	case errors.Is(err, gabbisvc.ErrTransport),
		errors.Is(err, gabbisvc.ErrUnexpectedResponse),
		strings.Contains(err.Error(), "sync config.tq6"):
		attrs := append(logAttrs, "action", action, "error", err)
		s.deps.Logger.ErrorContext(r.Context(), "LoTW upstream error", attrs...)
		writeError(w, http.StatusBadGateway, err.Error())
	default:
		attrs := append(logAttrs, "action", action, "error", err)
		s.deps.Logger.ErrorContext(r.Context(), "LoTW operation failed", attrs...)
		writeError(w, http.StatusInternalServerError, "failed to "+action)
	}
}

func demoLoTWCertSummaries() []lotw.CertSummary {
	now := time.Now().UTC()
	qsoStart := time.Date(2019, time.January, 1, 0, 0, 0, 0, time.UTC)
	notBefore := now.AddDate(-2, 0, 0)
	notAfter := now.AddDate(1, 0, 0)
	lastUpload := now.Add(-6 * time.Hour)
	return []lotw.CertSummary{
		{
			ID:               "01950000-0000-7000-8000-00000000c001",
			Callsign:         "KF0ACN",
			DXCC:             291,
			Serial:           "4829104",
			Status:           "active",
			QSOStartDate:     &qsoStart,
			NotBefore:        notBefore,
			NotAfter:         notAfter,
			DaysUntilExpiry:  int(notAfter.Sub(now) / (24 * time.Hour)),
			ExpiringSoon:     false,
			Expired:          false,
			LastUploadAt:     &lastUpload,
			LastUploadStatus: "File queued for processing",
		},
	}
}

func demoProviderAccounts() []providerAccountResponse {
	now := time.Now().UTC()
	return []providerAccountResponse{
		{
			ID:        "01950000-0000-7000-8000-00000000a001",
			OwnerType: providerOwnerUser,
			OwnerID:   "demo-user",
			Provider:  "lotw",
			Label:     "ARRL LoTW (Demo)",
			Username:  "KF0ACN",
			HasSecret: true,
			CreatedAt: now.AddDate(0, -2, 0),
			UpdatedAt: now.AddDate(0, -1, 0),
		},
	}
}

func (s *server) handleListProviderAccounts(w http.ResponseWriter, r *http.Request) {
	if s.deps.DB == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"accounts": demoProviderAccounts(),
		})
		return
	}

	userID, ok := userIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}

	ownerType := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("owner_type")))
	ownerID := strings.TrimSpace(r.URL.Query().Get("owner_id"))
	provider := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("provider")))

	query := s.deps.DB.WithContext(r.Context()).Model(&model.ProviderAccount{})
	switch ownerType {
	case providerOwnerUser:
		query = query.Where("owner_type = ? AND owner_id = ?", providerOwnerUser, userID)
	case providerOwnerLogbook:
		if ownerID == "" {
			writeError(w, http.StatusBadRequest, "owner_id is required when owner_type is logbook")
			return
		}
		if _, _, ok := s.requireLogbookRole(w, r, ownerID, authz.ActionManageCredentials); !ok {
			return
		}
		query = query.Where("owner_type = ? AND owner_id = ?", providerOwnerLogbook, ownerID)
	case "":
		var members []model.LogbookMember
		if err := s.deps.DB.WithContext(r.Context()).Where("user_id = ?", userID).Find(&members).Error; err != nil {
			s.deps.Logger.ErrorContext(r.Context(), "failed to load logbook memberships for provider accounts", "user_id", userID, "error", err)
			writeError(w, http.StatusInternalServerError, "failed to load provider accounts")
			return
		}
		manageableLogbooks := make([]string, 0, len(members))
		for _, m := range members {
			if authz.Can(m.Role, authz.ActionManageCredentials) {
				manageableLogbooks = append(manageableLogbooks, m.LogbookID)
			}
		}
		if len(manageableLogbooks) > 0 {
			query = query.Where(
				"(owner_type = ? AND owner_id = ?) OR (owner_type = ? AND owner_id IN ?)",
				providerOwnerUser, userID, providerOwnerLogbook, manageableLogbooks,
			)
		} else {
			query = query.Where("owner_type = ? AND owner_id = ?", providerOwnerUser, userID)
		}
	default:
		writeError(w, http.StatusBadRequest, "owner_type must be user or logbook")
		return
	}

	if provider != "" {
		query = query.Where("provider = ?", provider)
	}

	var rows []model.ProviderAccount
	if err := query.Order("provider ASC, created_at ASC").Find(&rows).Error; err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to list provider accounts", "user_id", userID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to load provider accounts")
		return
	}

	accounts := make([]providerAccountResponse, 0, len(rows))
	for _, row := range rows {
		accounts = append(accounts, toProviderAccountResponse(row))
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"accounts": accounts,
	})
}

func (s *server) handleCreateProviderAccount(w http.ResponseWriter, r *http.Request) {
	var req createProviderAccountRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	provider := strings.ToLower(strings.TrimSpace(req.Provider))
	if provider == "" {
		writeError(w, http.StatusBadRequest, "provider is required")
		return
	}

	ownerType := strings.ToLower(strings.TrimSpace(req.OwnerType))
	if ownerType == "" {
		ownerType = providerOwnerUser
	}
	if ownerType != providerOwnerUser && ownerType != providerOwnerLogbook {
		writeError(w, http.StatusBadRequest, "owner_type must be user or logbook")
		return
	}

	label := strings.TrimSpace(req.Label)
	if label == "" {
		label = provider
	}

	username := strings.TrimSpace(req.Username)
	secret := req.Secret
	if provider == "clublog" {
		username = strings.ToUpper(username)
		secret = strings.TrimSpace(secret)
		if username == "" || strings.Contains(username, "@") || secret == "" {
			writeError(w, http.StatusBadRequest, "ClubLog requires your operator callsign (not email) and a cl_ API token")
			return
		}
	}

	if s.deps.DB == nil {
		now := time.Now().UTC()
		demoID, err := id.New()
		if err != nil {
			demoID = "01950000-0000-7000-8000-00000000a099"
		}
		ownerID := strings.TrimSpace(req.OwnerID)
		if ownerType == providerOwnerUser || ownerID == "" {
			ownerID = "demo-user"
		}
		writeJSON(w, http.StatusCreated, map[string]any{
			"account": providerAccountResponse{
				ID:        demoID,
				OwnerType: ownerType,
				OwnerID:   ownerID,
				Provider:  provider,
				Label:     label,
				Username:  username,
				HasSecret: secret != "",
				CreatedAt: now,
				UpdatedAt: now,
			},
		})
		return
	}

	userID, ok := userIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}

	ownerID := userID
	if ownerType == providerOwnerLogbook {
		ownerID = strings.TrimSpace(req.OwnerID)
		if ownerID == "" {
			writeError(w, http.StatusBadRequest, "owner_id is required for logbook-owned provider accounts")
			return
		}
		if _, _, ok := s.requireLogbookRole(w, r, ownerID, authz.ActionManageCredentials); !ok {
			return
		}
	}

	accountID, err := id.New()
	if err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to generate provider account ID", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to create provider account")
		return
	}

	now := time.Now().UTC()
	acct := model.ProviderAccount{
		ID:        accountID,
		OwnerType: ownerType,
		OwnerID:   ownerID,
		Provider:  provider,
		Label:     label,
		Username:  username,
		Secret:    secret,
		ExtraJSON: req.ExtraJSON,
		CreatedAt: now,
		UpdatedAt: now,
	}

	if err := s.deps.DB.WithContext(r.Context()).Create(&acct).Error; err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to create provider account", "owner_type", ownerType, "owner_id", ownerID, "provider", provider, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to create provider account")
		return
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"account": toProviderAccountResponse(acct),
	})
}

func (s *server) handleUpdateProviderAccount(w http.ResponseWriter, r *http.Request) {
	accountID := strings.TrimSpace(chi.URLParam(r, "id"))
	if accountID == "" {
		writeError(w, http.StatusBadRequest, "provider account ID is required")
		return
	}

	var req updateProviderAccountRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	if s.deps.DB == nil {
		now := time.Now().UTC()
		label := "Updated Account"
		if req.Label != nil && strings.TrimSpace(*req.Label) != "" {
			label = strings.TrimSpace(*req.Label)
		}
		username := ""
		if req.Username != nil {
			username = strings.TrimSpace(*req.Username)
		}
		disabled := false
		if req.Disabled != nil {
			disabled = *req.Disabled
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"account": providerAccountResponse{
				ID:        accountID,
				OwnerType: providerOwnerUser,
				OwnerID:   "demo-user",
				Provider:  "qrz_xml",
				Label:     label,
				Username:  username,
				HasSecret: true,
				Disabled:  disabled,
				CreatedAt: now,
				UpdatedAt: now,
			},
		})
		return
	}

	userID, ok := userIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}

	var acct model.ProviderAccount
	if err := s.deps.DB.WithContext(r.Context()).Where("id = ?", accountID).First(&acct).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeError(w, http.StatusNotFound, "provider account not found")
			return
		}
		s.deps.Logger.ErrorContext(r.Context(), "failed to load provider account for update", "account_id", accountID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to update provider account")
		return
	}

	switch acct.OwnerType {
	case providerOwnerUser:
		if strings.TrimSpace(acct.OwnerID) != userID {
			writeError(w, http.StatusNotFound, "provider account not found")
			return
		}
	case providerOwnerLogbook:
		if _, _, ok := s.requireLogbookRole(w, r, strings.TrimSpace(acct.OwnerID), authz.ActionManageCredentials); !ok {
			return
		}
	default:
		writeError(w, http.StatusForbidden, "insufficient permissions")
		return
	}

	oldUsername := acct.Username
	credsChanged := false

	if req.Label != nil {
		if v := strings.TrimSpace(*req.Label); v != "" {
			acct.Label = v
		}
	}
	if req.Username != nil {
		v := strings.TrimSpace(*req.Username)
		if acct.Provider == "clublog" {
			v = strings.ToUpper(v)
			if v == "" || strings.Contains(v, "@") {
				writeError(w, http.StatusBadRequest, "ClubLog requires your operator callsign (not email) and a cl_ API token")
				return
			}
		}
		if v != acct.Username {
			acct.Username = v
			credsChanged = true
		}
	}
	if req.Secret != nil {
		if acct.Provider == "clublog" {
			if v := strings.TrimSpace(*req.Secret); v != "" {
				acct.Secret = v
				credsChanged = true
			}
		} else if *req.Secret != "" {
			acct.Secret = *req.Secret
			credsChanged = true
		}
	}
	if req.ExtraJSON != nil {
		acct.ExtraJSON = *req.ExtraJSON
	}

	if req.Disabled != nil {
		acct.Disabled = *req.Disabled
		if !acct.Disabled {
			acct.DisabledReason = ""
			acct.DisabledAt = nil
			acct.BlockedUntil = nil
		}
	} else if credsChanged {
		// Updating credentials automatically clears any prior auth-failure disable flag.
		acct.Disabled = false
		acct.DisabledReason = ""
		acct.DisabledAt = nil
		acct.BlockedUntil = nil
	}

	acct.UpdatedAt = time.Now().UTC()
	if err := s.deps.DB.WithContext(r.Context()).Save(&acct).Error; err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to update provider account", "account_id", accountID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to update provider account")
		return
	}

	if s.deps.Callbook != nil {
		s.deps.Callbook.ClearSession(acct.Provider, oldUsername)
		s.deps.Callbook.ClearSession(acct.Provider, acct.Username)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"account": toProviderAccountResponse(acct),
	})
}

func (s *server) handleDeleteProviderAccount(w http.ResponseWriter, r *http.Request) {
	accountID := strings.TrimSpace(chi.URLParam(r, "id"))
	if accountID == "" {
		writeError(w, http.StatusBadRequest, "provider account ID is required")
		return
	}

	if s.deps.DB == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"id":      accountID,
			"deleted": true,
		})
		return
	}

	userID, ok := userIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}

	var acct model.ProviderAccount
	if err := s.deps.DB.WithContext(r.Context()).Where("id = ?", accountID).First(&acct).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeError(w, http.StatusNotFound, "provider account not found")
			return
		}
		s.deps.Logger.ErrorContext(r.Context(), "failed to load provider account for delete", "account_id", accountID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to delete provider account")
		return
	}

	switch acct.OwnerType {
	case providerOwnerUser:
		if acct.OwnerID != userID {
			writeError(w, http.StatusNotFound, "provider account not found")
			return
		}
	case providerOwnerLogbook:
		if _, _, ok := s.requireLogbookRole(w, r, acct.OwnerID, authz.ActionManageCredentials); !ok {
			return
		}
	default:
		writeError(w, http.StatusForbidden, "insufficient permissions")
		return
	}

	err := s.deps.DB.WithContext(r.Context()).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("provider_account_id = ?", accountID).Delete(&model.LogbookProviderLink{}).Error; err != nil {
			return err
		}
		if err := tx.Where("id = ?", accountID).Delete(&model.ProviderAccount{}).Error; err != nil {
			return err
		}
		_, err := worker.PruneOrphanedSyncSchedules(r.Context(), tx, "", acct.Provider)
		return err
	})
	if err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to delete provider account", "account_id", accountID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to delete provider account")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"id":      accountID,
		"deleted": true,
	})
}

func (s *server) handleListLogbookProviders(w http.ResponseWriter, r *http.Request) {
	logbookID := strings.TrimSpace(chi.URLParam(r, "id"))
	if logbookID == "" {
		writeError(w, http.StatusBadRequest, "logbook ID is required")
		return
	}

	if s.deps.DB == nil {
		now := time.Now().UTC()
		writeJSON(w, http.StatusOK, map[string]any{
			"links": []model.LogbookProviderLink{
				{
					ID:                "01950000-0000-7000-8000-00000000b001",
					LogbookID:         logbookID,
					Provider:          "lotw",
					ProviderAccountID: "01950000-0000-7000-8000-00000000a001",
					UploadEnabled:     true,
					DownloadEnabled:   true,
					CreatedAt:         now,
					UpdatedAt:         now,
				},
			},
		})
		return
	}

	if _, _, ok := s.requireLogbookRole(w, r, logbookID, authz.ActionManageCredentials); !ok {
		return
	}

	var links []model.LogbookProviderLink
	if err := s.deps.DB.WithContext(r.Context()).
		Where("logbook_id = ?", logbookID).
		Order("provider ASC").
		Find(&links).Error; err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to list logbook provider links", "logbook_id", logbookID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to load logbook provider links")
		return
	}
	if links == nil {
		links = make([]model.LogbookProviderLink, 0)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"links": links,
	})
}

func (s *server) handleUnlinkLogbookProvider(w http.ResponseWriter, r *http.Request) {
	logbookID := strings.TrimSpace(chi.URLParam(r, "id"))
	provider := strings.ToLower(strings.TrimSpace(chi.URLParam(r, "provider")))
	if logbookID == "" || provider == "" {
		writeError(w, http.StatusBadRequest, "logbook ID and provider are required")
		return
	}

	if s.deps.DB == nil {
		writeJSON(w, http.StatusOK, map[string]any{"unlinked": true, "provider": provider})
		return
	}

	if _, _, ok := s.requireLogbookRole(w, r, logbookID, authz.ActionManageCredentials); !ok {
		return
	}

	if err := s.deps.DB.WithContext(r.Context()).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("logbook_id = ? AND provider = ?", logbookID, provider).
			Delete(&model.LogbookProviderLink{}).Error; err != nil {
			return err
		}
		_, err := worker.PruneOrphanedSyncSchedules(r.Context(), tx, logbookID, provider)
		return err
	}); err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to unlink logbook provider", "logbook_id", logbookID, "provider", provider, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to unlink provider account")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"unlinked": true,
		"provider": provider,
	})
}

func (s *server) handleLinkLogbookProvider(w http.ResponseWriter, r *http.Request) {
	logbookID := strings.TrimSpace(chi.URLParam(r, "id"))
	if logbookID == "" {
		writeError(w, http.StatusBadRequest, "logbook ID is required")
		return
	}

	var req linkLogbookProviderRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	accountID := strings.TrimSpace(req.ProviderAccountID)
	if accountID == "" {
		writeError(w, http.StatusBadRequest, "provider_account_id is required")
		return
	}

	if s.deps.DB == nil {
		now := time.Now().UTC()
		provider := strings.ToLower(strings.TrimSpace(req.Provider))
		if provider == "" {
			provider = "lotw"
		}
		linkID, err := id.New()
		if err != nil {
			linkID = "01950000-0000-7000-8000-00000000b001"
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"link": model.LogbookProviderLink{
				ID:                linkID,
				LogbookID:         logbookID,
				Provider:          provider,
				ProviderAccountID: accountID,
				UploadEnabled:     req.UploadEnabled,
				DownloadEnabled:   req.DownloadEnabled,
				RealtimeEnabled:   req.RealtimeEnabled,
				CreatedAt:         now,
				UpdatedAt:         now,
			},
		})
		return
	}

	userID, _, ok := s.requireLogbookRole(w, r, logbookID, authz.ActionManageCredentials)
	if !ok {
		return
	}

	var acct model.ProviderAccount
	if err := s.deps.DB.WithContext(r.Context()).Where("id = ?", accountID).First(&acct).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeError(w, http.StatusNotFound, "provider account not found")
			return
		}
		s.deps.Logger.ErrorContext(r.Context(), "failed to load provider account for linking", "account_id", accountID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to link provider account")
		return
	}

	canUseAccount := acct.OwnerType == providerOwnerUser && acct.OwnerID == userID
	if !canUseAccount && acct.OwnerType == providerOwnerLogbook {
		if acct.OwnerID == logbookID {
			canUseAccount = true
		} else {
			// Allow reusing a logbook-owned account across any logbook the user manages.
			var member model.LogbookMember
			if err := s.deps.DB.WithContext(r.Context()).
				Where("logbook_id = ? AND user_id = ?", acct.OwnerID, userID).
				First(&member).Error; err == nil && authz.Can(member.Role, authz.ActionManageCredentials) {
				canUseAccount = true
			}
		}
	}
	if !canUseAccount {
		writeError(w, http.StatusForbidden, "insufficient permissions for provider account")
		return
	}

	provider := strings.ToLower(strings.TrimSpace(req.Provider))
	if provider == "" {
		provider = acct.Provider
	}
	if provider != acct.Provider {
		writeError(w, http.StatusBadRequest, "provider does not match provider account")
		return
	}

	now := time.Now().UTC()
	var (
		link    model.LogbookProviderLink
		created bool
	)
	err := s.deps.DB.WithContext(r.Context()).Transaction(func(tx *gorm.DB) error {
		err := tx.Where("logbook_id = ? AND provider = ?", logbookID, provider).First(&link).Error
		if err == nil {
			link.ProviderAccountID = acct.ID
			link.UploadEnabled = req.UploadEnabled
			link.DownloadEnabled = req.DownloadEnabled
			link.RealtimeEnabled = req.RealtimeEnabled
			link.UpdatedAt = now
			return tx.Save(&link).Error
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}

		linkID, err := id.New()
		if err != nil {
			return err
		}
		link = model.LogbookProviderLink{
			ID:                linkID,
			LogbookID:         logbookID,
			Provider:          provider,
			ProviderAccountID: acct.ID,
			UploadEnabled:     req.UploadEnabled,
			DownloadEnabled:   req.DownloadEnabled,
			RealtimeEnabled:   req.RealtimeEnabled,
			CreatedAt:         now,
			UpdatedAt:         now,
		}
		created = true
		return tx.Create(&link).Error
	})
	if err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to link provider account to logbook", "logbook_id", logbookID, "provider", provider, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to link provider account")
		return
	}

	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	writeJSON(w, status, map[string]any{
		"link": link,
	})
}

func (s *server) handleListLoTWCerts(w http.ResponseWriter, r *http.Request) {
	if s.deps.DB == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"certs":            demoLoTWCertSummaries(),
			"pending_requests": []lotw.PendingRequestSummary{},
			"renewal_warning":  gabbi.RenewalWarning,
		})
		return
	}
	if !s.requireLoTWService(w) {
		return
	}

	userID, ok := userIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}

	certs, err := s.deps.LoTW.ListCerts(r.Context(), providerOwnerUser, userID)
	if err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to list LoTW certificates", "user_id", userID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to load LoTW certificates")
		return
	}
	if certs == nil {
		certs = make([]lotw.CertSummary, 0)
	}
	pending, err := s.deps.LoTW.ListPendingRequests(r.Context(), providerOwnerUser, userID)
	if err != nil {
		s.deps.Logger.WarnContext(r.Context(), "failed to list pending LoTW requests", "user_id", userID, "error", err)
		pending = make([]lotw.PendingRequestSummary, 0)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"certs":            certs,
		"pending_requests": pending,
		"renewal_warning":  gabbi.RenewalWarning,
	})
}

func (s *server) handleCreateLoTWCertRequest(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Callsign     string `json:"callsign"`
		DXCC         int    `json:"dxcc"`
		Name         string `json:"name"`
		Email        string `json:"email"`
		Address1     string `json:"address1"`
		Address2     string `json:"address2"`
		City         string `json:"city"`
		State        string `json:"state"`
		Postal       string `json:"postal"`
		Country      string `json:"country"`
		QSONotBefore string `json:"qso_not_before"`
		QSONotAfter  string `json:"qso_not_after"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid certificate request payload")
		return
	}
	callsign := strings.ToUpper(strings.TrimSpace(req.Callsign))
	if callsign == "" || strings.TrimSpace(req.Name) == "" || strings.TrimSpace(req.Email) == "" || req.DXCC <= 0 {
		writeError(w, http.StatusBadRequest, "callsign, DXCC entity number, name, and email are required")
		return
	}

	if s.deps.DB == nil {
		demoID, _ := id.New()
		writeJSON(w, http.StatusCreated, map[string]any{
			"pending": lotw.PendingRequestSummary{
				ID:        demoID,
				Callsign:  callsign,
				DXCC:      req.DXCC,
				CreatedAt: time.Now().UTC(),
			},
			"message": fmt.Sprintf("Certificate request for %s submitted in demo mode. Pair the signed .tq6 once received.", callsign),
		})
		return
	}
	if !s.requireLoTWService(w) {
		return
	}

	userID, ok := userIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}

	input := lotw.NewCertRequestInput{
		Callsign: callsign,
		DXCC:     req.DXCC,
		Name:     req.Name,
		Email:    req.Email,
		Address1: req.Address1,
		Address2: req.Address2,
		City:     req.City,
		State:    req.State,
		Postal:   req.Postal,
		Country:  req.Country,
	}
	if strings.TrimSpace(req.QSONotBefore) != "" {
		t, err := time.Parse("2006-01-02", strings.TrimSpace(req.QSONotBefore))
		if err != nil {
			writeError(w, http.StatusBadRequest, "qso_not_before must be YYYY-MM-DD")
			return
		}
		input.QSONotBefore = t
	}
	if strings.TrimSpace(req.QSONotAfter) != "" {
		t, err := time.Parse("2006-01-02", strings.TrimSpace(req.QSONotAfter))
		if err != nil {
			writeError(w, http.StatusBadRequest, "qso_not_after must be YYYY-MM-DD")
			return
		}
		input.QSONotAfter = t
	}

	pending, err := s.deps.LoTW.CreateCertRequest(r.Context(), providerOwnerUser, userID, input)
	if err != nil {
		s.writeLoTWError(w, r, "submit LoTW certificate request", err, "user_id", userID, "callsign", callsign)
		return
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"pending": pending,
		"message": fmt.Sprintf("Submitted .tq5 certificate request for %s to ARRL LoTW. Upload the .tq6 response once received.", callsign),
	})
}

func (s *server) handleImportLoTWP12(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxLoTWCertUploadBytes)
	if err := r.ParseMultipartForm(maxLoTWCertUploadBytes); err != nil {
		writeError(w, http.StatusBadRequest, "failed to parse multipart upload")
		return
	}

	file, _, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "file upload field is required")
		return
	}
	defer func() {
		_ = file.Close()
	}()

	p12Bytes, err := io.ReadAll(io.LimitReader(file, maxLoTWCertUploadBytes+1))
	if err != nil {
		writeError(w, http.StatusBadRequest, "failed to read uploaded file")
		return
	}
	if len(p12Bytes) == 0 {
		writeError(w, http.StatusBadRequest, "uploaded file is empty")
		return
	}
	if len(p12Bytes) > maxLoTWCertUploadBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "certificate file exceeds 2 MiB limit")
		return
	}

	password := r.FormValue("password")

	if s.deps.DB == nil {
		writeJSON(w, http.StatusCreated, map[string]any{
			"cert": demoLoTWCertSummaries()[0],
		})
		return
	}
	if !s.requireLoTWService(w) {
		return
	}

	userID, ok := userIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}

	summary, err := s.deps.LoTW.ImportPKCS12(r.Context(), providerOwnerUser, userID, p12Bytes, password)
	if err != nil {
		s.writeLoTWError(w, r, "import LoTW certificate", err, "user_id", userID)
		return
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"cert": summary,
	})
}

func (s *server) handleRenewLoTWCert(w http.ResponseWriter, r *http.Request) {
	certID := strings.TrimSpace(chi.URLParam(r, "id"))
	if certID == "" {
		writeError(w, http.StatusBadRequest, "certificate ID is required")
		return
	}

	var req renewLoTWCertRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if !req.ConfirmInvalidate {
		writeError(w, http.StatusBadRequest, "confirm_invalidate must be true to confirm invalidating the current certificate")
		return
	}
	email := strings.TrimSpace(req.Email)
	if email == "" {
		writeError(w, http.StatusBadRequest, "email is required")
		return
	}

	if s.deps.DB == nil {
		pendingID, err := id.New()
		if err != nil {
			pendingID = "01950000-0000-7000-8000-00000000d001"
		}
		writeJSON(w, http.StatusAccepted, map[string]any{
			"pending_renewal": model.LoTWPendingRenewal{
				ID:           pendingID,
				OwnerType:    providerOwnerUser,
				OwnerID:      "demo-user",
				Callsign:     "KF0ACN",
				DXCC:         291,
				SourceCertID: certID,
				CreatedAt:    time.Now().UTC(),
			},
		})
		return
	}
	if !s.requireLoTWService(w) {
		return
	}

	userID, ok := userIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}

	pending, err := s.deps.LoTW.RequestRenewal(r.Context(), providerOwnerUser, userID, certID, email)
	if err != nil {
		s.writeLoTWError(w, r, "submit LoTW renewal request", err, "user_id", userID, "cert_id", certID)
		return
	}

	writeJSON(w, http.StatusAccepted, map[string]any{
		"pending_renewal": pending,
	})
}

func (s *server) handlePairLoTWTQ6(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxLoTWCertUploadBytes)
	if err := r.ParseMultipartForm(maxLoTWCertUploadBytes); err != nil {
		writeError(w, http.StatusBadRequest, "failed to parse multipart upload")
		return
	}

	file, _, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "file upload field is required")
		return
	}
	defer func() {
		_ = file.Close()
	}()

	tq6Bytes, err := io.ReadAll(io.LimitReader(file, maxLoTWCertUploadBytes+1))
	if err != nil {
		writeError(w, http.StatusBadRequest, "failed to read uploaded file")
		return
	}
	if len(tq6Bytes) == 0 {
		writeError(w, http.StatusBadRequest, "uploaded file is empty")
		return
	}
	if len(tq6Bytes) > maxLoTWCertUploadBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "tq6 file exceeds 2 MiB limit")
		return
	}

	if s.deps.DB == nil {
		writeJSON(w, http.StatusCreated, map[string]any{
			"cert": demoLoTWCertSummaries()[0],
		})
		return
	}
	if !s.requireLoTWService(w) {
		return
	}

	userID, ok := userIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}

	summary, err := s.deps.LoTW.PairTQ6(r.Context(), providerOwnerUser, userID, tq6Bytes)
	if err != nil {
		s.writeLoTWError(w, r, "pair LoTW certificate", err, "user_id", userID)
		return
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"cert": summary,
	})
}

func (s *server) handleDeleteLoTWCert(w http.ResponseWriter, r *http.Request) {
	certID := strings.TrimSpace(chi.URLParam(r, "id"))
	if certID == "" {
		writeError(w, http.StatusBadRequest, "certificate ID is required")
		return
	}

	if s.deps.DB == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"id":      certID,
			"deleted": true,
		})
		return
	}
	if !s.requireLoTWService(w) {
		return
	}

	userID, ok := userIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}

	if err := s.deps.LoTW.DeleteCert(r.Context(), providerOwnerUser, userID, certID); err != nil {
		switch {
		case errors.Is(err, lotw.ErrNotFound):
			writeError(w, http.StatusNotFound, "LoTW certificate not found")
		case errors.Is(err, lotw.ErrInvalidInput):
			writeError(w, http.StatusBadRequest, err.Error())
		default:
			s.deps.Logger.ErrorContext(r.Context(), "failed to delete LoTW certificate", "user_id", userID, "cert_id", certID, "error", err)
			writeError(w, http.StatusInternalServerError, "failed to delete LoTW certificate")
		}
		return
	}

	if _, err := worker.PruneOrphanedSyncSchedules(r.Context(), s.deps.DB, "", "lotw"); err != nil {
		s.deps.Logger.WarnContext(r.Context(), "failed to prune orphaned LoTW sync schedules after cert delete", "user_id", userID, "cert_id", certID, "error", err)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"id":      certID,
		"deleted": true,
	})
}

func (s *server) handleLoTWUpload(w http.ResponseWriter, r *http.Request) {
	logbookID := strings.TrimSpace(chi.URLParam(r, "id"))
	if logbookID == "" {
		writeError(w, http.StatusBadRequest, "logbook ID is required")
		return
	}

	if s.deps.DB == nil {
		jobID, err := id.New()
		if err != nil {
			jobID = "01950000-0000-7000-8000-00000000e001"
		}
		writeJSON(w, http.StatusAccepted, map[string]any{
			"job_id": jobID,
			"status": queue.StatusPending,
		})
		return
	}

	userID, role, ok := s.requireLogbookMember(w, r, logbookID)
	if !ok {
		return
	}
	if !authz.Can(role, authz.ActionManageCredentials) && !authz.Can(role, authz.ActionLogQSO) {
		writeError(w, http.StatusForbidden, "insufficient permissions")
		return
	}
	if s.deps.Queue == nil {
		writeError(w, http.StatusServiceUnavailable, "background job queue is not configured")
		return
	}

	payloadBytes, err := json.Marshal(worker.LoTWUploadPayload{
		LogbookID: logbookID,
		OwnerType: providerOwnerUser,
		OwnerID:   userID,
	})
	if err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to encode LoTW upload payload", "logbook_id", logbookID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to enqueue LoTW upload")
		return
	}

	jobID, err := s.deps.Queue.Enqueue(r.Context(), worker.TaskLoTWUpload, payloadBytes, queue.EnqueueOptions{})
	if err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to enqueue LoTW upload job", "logbook_id", logbookID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to enqueue LoTW upload")
		return
	}

	writeJSON(w, http.StatusAccepted, map[string]any{
		"job_id": jobID,
		"status": queue.StatusPending,
	})
}

func (s *server) handleLoTWDownload(w http.ResponseWriter, r *http.Request) {
	logbookID := strings.TrimSpace(chi.URLParam(r, "id"))
	if logbookID == "" {
		writeError(w, http.StatusBadRequest, "logbook ID is required")
		return
	}

	if s.deps.DB == nil {
		jobID, err := id.New()
		if err != nil {
			jobID = "01950000-0000-7000-8000-00000000e002"
		}
		writeJSON(w, http.StatusAccepted, map[string]any{
			"job_id": jobID,
			"status": queue.StatusPending,
		})
		return
	}

	if _, _, ok := s.requireLogbookRole(w, r, logbookID, authz.ActionManageCredentials); !ok {
		return
	}
	if s.deps.Queue == nil {
		writeError(w, http.StatusServiceUnavailable, "background job queue is not configured")
		return
	}

	var req struct {
		FullReconcile bool `json:"full_reconcile"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&req)
	}

	payloadBytes, err := json.Marshal(worker.LoTWDownloadPayload{
		LogbookID:     logbookID,
		FullReconcile: req.FullReconcile,
	})
	if err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to encode LoTW download payload", "logbook_id", logbookID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to enqueue LoTW download")
		return
	}

	jobID, err := s.deps.Queue.Enqueue(r.Context(), worker.TaskLoTWDownload, payloadBytes, queue.EnqueueOptions{})
	if err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to enqueue LoTW download job", "logbook_id", logbookID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to enqueue LoTW download")
		return
	}

	writeJSON(w, http.StatusAccepted, map[string]any{
		"job_id": jobID,
		"status": queue.StatusPending,
	})
}
