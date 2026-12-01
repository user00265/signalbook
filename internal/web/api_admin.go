package web

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"gorm.io/gorm"

	"github.com/user00265/signalbook/internal/auth"
	"github.com/user00265/signalbook/internal/id"
	"github.com/user00265/signalbook/internal/radio"
	"github.com/user00265/signalbook/internal/settings"
	"github.com/user00265/signalbook/internal/store/model"
)

const (
	inviteTokenTTL          = 48 * time.Hour
	passwordResetTokenTTL   = 1 * time.Hour
	versionCheckCacheTTL    = 6 * time.Hour
	versionCheckHTTPTimeout = 5 * time.Second
	githubLatestReleaseURL  = "https://api.github.com/repos/user00265/signalbook/releases/latest"
)

func (s *server) requireAdmin(w http.ResponseWriter, r *http.Request) (model.User, bool) {
	if s.deps.DB == nil {
		return model.User{
			ID:             "demo-user",
			Username:       "demo",
			Email:          "kf0acn@example.org",
			ActiveCallsign: "KF0ACN",
			IsAdmin:        true,
		}, true
	}
	userID, ok := userIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return model.User{}, false
	}
	var user model.User
	if err := s.deps.DB.WithContext(r.Context()).Where("id = ?", userID).First(&user).Error; err != nil {
		writeError(w, http.StatusUnauthorized, "user account not found")
		return model.User{}, false
	}
	if !user.IsAdmin {
		s.deps.Logger.WarnContext(
			r.Context(),
			"admin access denied",
			"user_id", user.ID,
			"method", r.Method,
			"path", r.URL.Path,
			"client_ip", ClientIP(r.Context()),
		)
		writeError(w, http.StatusForbidden, "administrator privileges required")
		return model.User{}, false
	}
	return user, true
}

func (s *server) settingsService() *settings.Service {
	if s.deps.Settings != nil {
		return s.deps.Settings
	}
	return settings.NewService(s.deps.DB)
}

func (s *server) handleAdminGetSettings(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	cfg, err := s.settingsService().Load(r.Context())
	if err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to load instance settings", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to load application settings")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"settings":  cfg,
		"demo_mode": s.deps.DB == nil,
	})
}

func (s *server) handleAdminUpdateSettings(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	var req settings.AppSettings
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid settings payload")
		return
	}
	saved, err := s.settingsService().Save(r.Context(), req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"settings": saved,
		"message":  "Application settings saved.",
	})
}

func (s *server) handleAdminResetMapTiles(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	saved, err := s.settingsService().ResetMapTiles(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to reset map tile settings")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"settings": saved,
		"message":  "Map tile settings reset to defaults.",
	})
}

func (s *server) handleAdminTestEmail(w http.ResponseWriter, r *http.Request) {
	adminUser, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	var req struct {
		To string `json:"to"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	target := strings.TrimSpace(req.To)
	if target == "" {
		target = strings.TrimSpace(adminUser.Email)
	}
	if target == "" {
		writeError(w, http.StatusBadRequest, "recipient email address is required")
		return
	}
	if s.deps.DB == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"status":  "ok",
			"message": fmt.Sprintf("Test email simulated to %s in demo mode.", target),
		})
		return
	}
	if s.deps.Mailer == nil {
		writeError(w, http.StatusServiceUnavailable, "mailer service is not configured")
		return
	}
	if err := s.deps.Mailer.SendTest(r.Context(), target); err != nil {
		writeError(w, http.StatusBadGateway, fmt.Sprintf("failed to send test email: %v", err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status":  "ok",
		"message": fmt.Sprintf("Test email sent to %s.", target),
	})
}

type adminUserResponse struct {
	ID               string     `json:"id"`
	Username         string     `json:"username"`
	Email            string     `json:"email"`
	OperatorName     string     `json:"operator_name"`
	Nickname         string     `json:"nickname"`
	ActiveCallsign   string     `json:"active_callsign"`
	Timezone         string     `json:"timezone"`
	IsAdmin          bool       `json:"is_admin"`
	Disabled         bool       `json:"disabled"`
	InvitePending    bool       `json:"invite_pending"`
	FailedLoginCount int        `json:"failed_login_count"`
	LockedUntil      *time.Time `json:"locked_until,omitempty"`
	CreatedAt        time.Time  `json:"created_at"`
}

func toAdminUserResponse(u model.User) adminUserResponse {
	return adminUserResponse{
		ID:               u.ID,
		Username:         u.Username,
		Email:            u.Email,
		OperatorName:     u.OperatorName,
		Nickname:         u.Nickname,
		ActiveCallsign:   u.ActiveCallsign,
		Timezone:         u.Timezone,
		IsAdmin:          u.IsAdmin,
		Disabled:         u.Disabled,
		InvitePending:    u.InvitePending,
		FailedLoginCount: u.FailedLoginCount,
		LockedUntil:      u.LockedUntil,
		CreatedAt:        u.CreatedAt,
	}
}

func (s *server) handleAdminListUsers(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	if s.deps.DB == nil {
		now := time.Now().UTC()
		writeJSON(w, http.StatusOK, map[string]any{
			"users": []adminUserResponse{
				{
					ID:             "demo-user",
					Username:       "demo",
					Email:          "kf0acn@example.org",
					OperatorName:   "Alex Morgan",
					Nickname:       "Alex",
					ActiveCallsign: "KF0ACN",
					Timezone:       "UTC",
					IsAdmin:        true,
					CreatedAt:      now.Add(-30 * 24 * time.Hour),
				},
			},
		})
		return
	}
	var users []model.User
	if err := s.deps.DB.WithContext(r.Context()).Order("username ASC").Find(&users).Error; err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load user accounts")
		return
	}
	resp := make([]adminUserResponse, 0, len(users))
	for _, u := range users {
		resp = append(resp, toAdminUserResponse(u))
	}
	writeJSON(w, http.StatusOK, map[string]any{"users": resp})
}

func (s *server) handleAdminCreateUser(w http.ResponseWriter, r *http.Request) {
	adminUser, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	var req struct {
		Username   string `json:"username"`
		Email      string `json:"email"`
		Callsign   string `json:"callsign"`
		Password   string `json:"password"`
		IsAdmin    bool   `json:"is_admin"`
		SendInvite bool   `json:"send_invite"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid user payload")
		return
	}
	username := strings.TrimSpace(req.Username)
	email := strings.TrimSpace(req.Email)
	callsign := radio.ParseCallsign(req.Callsign).Normalized
	if username == "" || email == "" || callsign == "" {
		writeError(w, http.StatusBadRequest, "username, email, and callsign are required")
		return
	}

	if s.deps.DB == nil {
		writeJSON(w, http.StatusCreated, map[string]any{
			"user": adminUserResponse{
				ID:             "demo-new-user",
				Username:       username,
				Email:          email,
				ActiveCallsign: callsign,
				Timezone:       "UTC",
				IsAdmin:        req.IsAdmin,
				Disabled:       req.SendInvite,
				InvitePending:  req.SendInvite,
				CreatedAt:      time.Now().UTC(),
			},
			"message": "User created in demo mode.",
		})
		return
	}

	rawPassword := req.Password
	if rawPassword == "" {
		if !req.SendInvite {
			writeError(w, http.StatusBadRequest, "password is required unless sending an invite")
			return
		}
		var randBuf [24]byte
		_, _ = rand.Read(randBuf[:])
		rawPassword = hex.EncodeToString(randBuf[:])
	}

	user, err := s.createAccount(r.Context(), setupRequest{
		Username: username,
		Email:    email,
		Callsign: callsign,
		Password: rawPassword,
		Timezone: "UTC",
	}, req.IsAdmin, false, true)
	if err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}

	msg := fmt.Sprintf("Created user %s.", user.Username)
	if req.SendInvite {
		if err := s.deps.DB.WithContext(r.Context()).Model(&model.User{}).
			Where("id = ?", user.ID).
			Updates(map[string]any{
				"disabled":       true,
				"invite_pending": true,
				"updated_at":     time.Now().UTC(),
			}).Error; err != nil {
			writeError(w, http.StatusInternalServerError, "failed to lock invited account")
			return
		}
		user.Disabled = true
		user.InvitePending = true

		rawTok, tokErr := s.createUserToken(r.Context(), user.ID, model.TokenPurposeInvite, inviteTokenTTL)
		if tokErr != nil {
			s.deps.Logger.ErrorContext(r.Context(), "failed to create invite token", "user_id", user.ID, "error", tokErr)
		} else if s.deps.Mailer != nil {
			s.deps.Mailer.SendInvite(r.Context(), user, rawTok)
			msg = fmt.Sprintf("Invited %s. Account stays locked until they accept the invitation.", user.Username)
		}
	} else if s.deps.Mailer != nil {
		s.deps.Mailer.SendWelcome(r.Context(), user)
	}

	s.deps.Logger.InfoContext(
		r.Context(),
		"admin created user",
		"admin_id", adminUser.ID,
		"user_id", user.ID,
		"username", user.Username,
		"is_admin", user.IsAdmin,
		"invite_sent", req.SendInvite,
	)

	writeJSON(w, http.StatusCreated, map[string]any{
		"user":    toAdminUserResponse(user),
		"message": msg,
	})
}

func (s *server) handleAdminUpdateUser(w http.ResponseWriter, r *http.Request) {
	adminUser, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	targetID := strings.TrimSpace(chi.URLParam(r, "id"))
	if targetID == "" {
		writeError(w, http.StatusBadRequest, "user id is required")
		return
	}
	var req struct {
		IsAdmin  *bool  `json:"is_admin"`
		Disabled *bool  `json:"disabled"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid user update payload")
		return
	}
	if s.deps.DB == nil {
		writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "message": "User updated in demo mode."})
		return
	}
	if targetID == adminUser.ID {
		if req.Disabled != nil && *req.Disabled {
			writeError(w, http.StatusBadRequest, "cannot disable your own account")
			return
		}
		if req.IsAdmin != nil && !*req.IsAdmin {
			writeError(w, http.StatusBadRequest, "cannot remove administrator privileges from your own account")
			return
		}
	}

	var user model.User
	if err := s.deps.DB.WithContext(r.Context()).Where("id = ?", targetID).First(&user).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeError(w, http.StatusNotFound, "user not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to load user")
		return
	}

	// Prevent demoting or disabling the last active administrator.
	if user.IsAdmin && ((req.IsAdmin != nil && !*req.IsAdmin) || (req.Disabled != nil && *req.Disabled)) {
		var otherAdmins int64
		if err := s.deps.DB.WithContext(r.Context()).Model(&model.User{}).
			Where("is_admin = ? AND disabled = ? AND id <> ?", true, false, targetID).
			Count(&otherAdmins).Error; err != nil {
			writeError(w, http.StatusInternalServerError, "failed to verify administrator count")
			return
		}
		if otherAdmins == 0 {
			writeError(w, http.StatusBadRequest, "cannot demote or disable the only active administrator")
			return
		}
	}

	updates := map[string]any{"updated_at": time.Now().UTC()}
	if req.IsAdmin != nil {
		updates["is_admin"] = *req.IsAdmin
		user.IsAdmin = *req.IsAdmin
	}
	if req.Disabled != nil {
		if user.InvitePending && !*req.Disabled {
			writeError(w, http.StatusBadRequest, "invited accounts can only be activated by accepting their invitation link")
			return
		}
		updates["disabled"] = *req.Disabled
		user.Disabled = *req.Disabled
	}
	if strings.TrimSpace(req.Password) != "" {
		hash, err := auth.HashPassword(req.Password)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		updates["password_hash"] = hash
	}

	if err := s.deps.DB.WithContext(r.Context()).Model(&model.User{}).Where("id = ?", targetID).Updates(updates).Error; err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to update user", "admin_id", adminUser.ID, "target_user_id", targetID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to update user")
		return
	}
	s.deps.Logger.InfoContext(
		r.Context(),
		"admin updated user",
		"admin_id", adminUser.ID,
		"target_user_id", targetID,
		"is_admin", user.IsAdmin,
		"disabled", user.Disabled,
	)
	writeJSON(w, http.StatusOK, map[string]any{
		"user":    toAdminUserResponse(user),
		"message": fmt.Sprintf("Updated user %s.", user.Username),
	})
}

func (s *server) handleAdminDeleteUser(w http.ResponseWriter, r *http.Request) {
	adminUser, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	targetID := strings.TrimSpace(chi.URLParam(r, "id"))
	if targetID == "" {
		writeError(w, http.StatusBadRequest, "user id is required")
		return
	}
	if targetID == adminUser.ID {
		writeError(w, http.StatusBadRequest, "cannot delete your own account")
		return
	}
	if s.deps.DB == nil {
		writeJSON(w, http.StatusOK, map[string]any{"status": "ok"})
		return
	}
	if err := s.deps.DB.WithContext(r.Context()).Where("id = ?", targetID).Delete(&model.User{}).Error; err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to delete user", "admin_id", adminUser.ID, "target_user_id", targetID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to delete user")
		return
	}
	s.deps.Logger.InfoContext(r.Context(), "admin deleted user", "admin_id", adminUser.ID, "target_user_id", targetID)
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok"})
}

func (s *server) handleAdminUnlockUser(w http.ResponseWriter, r *http.Request) {
	adminUser, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	targetID := strings.TrimSpace(chi.URLParam(r, "id"))
	if targetID == "" {
		writeError(w, http.StatusBadRequest, "user id is required")
		return
	}
	if s.deps.DB == nil {
		writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "message": "Account unlocked."})
		return
	}
	if err := s.deps.DB.WithContext(r.Context()).Model(&model.User{}).
		Where("id = ?", targetID).
		Updates(map[string]any{
			"failed_login_count": 0,
			"locked_until":       nil,
			"updated_at":         time.Now().UTC(),
		}).Error; err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to unlock user", "admin_id", adminUser.ID, "target_user_id", targetID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to unlock user")
		return
	}
	s.deps.Logger.InfoContext(r.Context(), "admin unlocked user", "admin_id", adminUser.ID, "target_user_id", targetID)
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "message": "Account unlocked."})
}

func (s *server) handleAdminResendInvite(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	targetID := strings.TrimSpace(chi.URLParam(r, "id"))
	if s.deps.DB == nil {
		writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "message": "Invitation email queued in demo mode."})
		return
	}
	var user model.User
	if err := s.deps.DB.WithContext(r.Context()).Where("id = ?", targetID).First(&user).Error; err != nil {
		writeError(w, http.StatusNotFound, "user not found")
		return
	}
	if !user.InvitePending {
		writeError(w, http.StatusBadRequest, "cannot resend invite for an already active account")
		return
	}
	// Invalidate all previous unused invite tokens for this user before issuing a new one.
	now := time.Now().UTC()
	if err := s.deps.DB.WithContext(r.Context()).Model(&model.UserToken{}).
		Where("user_id = ? AND purpose = ? AND used_at IS NULL", user.ID, model.TokenPurposeInvite).
		Update("used_at", now).Error; err != nil {
		writeError(w, http.StatusInternalServerError, "failed to invalidate prior invitation tokens")
		return
	}
	rawTok, err := s.createUserToken(r.Context(), user.ID, model.TokenPurposeInvite, inviteTokenTTL)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create invitation token")
		return
	}
	if s.deps.Mailer != nil {
		s.deps.Mailer.SendInvite(r.Context(), user, rawTok)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status":  "ok",
		"message": fmt.Sprintf("Resent invitation email to %s (previous invite link invalidated).", user.Email),
	})
}

func (s *server) handleAdminListModes(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	modes, err := s.settingsService().ListModes(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load modes")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"modes": modes})
}

func (s *server) handleAdminUpdateModes(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	var req struct {
		Modes []model.AppMode `json:"modes"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid modes payload")
		return
	}
	modes, err := s.settingsService().SaveModes(r.Context(), req.Modes)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to save modes")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"modes":   modes,
		"message": "Mode settings saved.",
	})
}

func (s *server) handleAdminListContests(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	contests, err := s.settingsService().ListContests(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load contests")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"contests": contests})
}

func (s *server) handleAdminUpsertContest(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	var req model.AppContest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid contest payload")
		return
	}
	if cid := strings.TrimSpace(chi.URLParam(r, "id")); cid != "" {
		req.ID = cid
	}
	saved, err := s.settingsService().UpsertContest(r.Context(), req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"contest": saved,
		"message": fmt.Sprintf("Saved contest %s.", saved.Name),
	})
}

func (s *server) handleAdminDeleteContest(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	cid := strings.TrimSpace(chi.URLParam(r, "id"))
	if cid == "" {
		writeError(w, http.StatusBadRequest, "contest id is required")
		return
	}
	if err := s.settingsService().DeleteContest(r.Context(), cid); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to delete contest")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok"})
}

func (s *server) handleAdminVersionCheck(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}

	currentVersion := strings.TrimSpace(s.deps.Version)
	appCfg, err := s.settingsService().Load(r.Context())
	if err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to load instance settings for version check", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to load application settings")
		return
	}
	if !appCfg.EnableVersionCheck {
		writeJSON(w, http.StatusOK, map[string]any{
			"enabled":         false,
			"current_version": currentVersion,
		})
		return
	}

	if s.deps.DB == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"enabled":          true,
			"current_version":  currentVersion,
			"latest_version":   currentVersion,
			"update_available": false,
		})
		return
	}

	var latestVersion, releaseURL string
	now := time.Now().UTC()
	s.versionMu.Lock()
	if !s.versionCache.checkedAt.IsZero() && now.Sub(s.versionCache.checkedAt) < versionCheckCacheTTL {
		latestVersion = s.versionCache.latestVersion
		releaseURL = s.versionCache.releaseURL
	}
	s.versionMu.Unlock()

	if latestVersion == "" {
		if s.deps.HTTPClient == nil {
			writeError(w, http.StatusServiceUnavailable, "HTTP client is not configured")
			return
		}
		reqCtx, cancel := context.WithTimeout(r.Context(), versionCheckHTTPTimeout)
		defer cancel()

		req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, githubLatestReleaseURL, nil)
		if err != nil {
			s.deps.Logger.ErrorContext(r.Context(), "failed to build version check request", "error", err)
			writeError(w, http.StatusInternalServerError, "failed to check latest version")
			return
		}
		req.Header.Set("Accept", "application/vnd.github+json")
		if currentVersion != "" {
			req.Header.Set("User-Agent", "SignalBook/"+currentVersion)
		} else {
			req.Header.Set("User-Agent", "SignalBook")
		}

		resp, err := s.deps.HTTPClient.Do(req)
		if err != nil {
			s.deps.Logger.WarnContext(r.Context(), "version check request failed", "error", err)
			writeError(w, http.StatusBadGateway, "failed to check latest version")
			return
		}
		defer func() {
			_ = resp.Body.Close()
		}()

		if resp.StatusCode != http.StatusOK {
			s.deps.Logger.WarnContext(r.Context(), "version check returned non-200 status", "status_code", resp.StatusCode)
			writeError(w, http.StatusBadGateway, "failed to check latest version")
			return
		}

		var release struct {
			TagName string `json:"tag_name"`
			HTMLURL string `json:"html_url"`
		}
		if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&release); err != nil {
			s.deps.Logger.WarnContext(r.Context(), "failed to decode version check response", "error", err)
			writeError(w, http.StatusBadGateway, "failed to parse latest version response")
			return
		}

		latestVersion = strings.TrimSpace(release.TagName)
		releaseURL = strings.TrimSpace(release.HTMLURL)

		s.versionMu.Lock()
		s.versionCache = versionCheckCache{
			checkedAt:     time.Now().UTC(),
			latestVersion: latestVersion,
			releaseURL:    releaseURL,
		}
		s.versionMu.Unlock()
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"enabled":          true,
		"current_version":  currentVersion,
		"latest_version":   latestVersion,
		"update_available": isNewerReleaseVersion(currentVersion, latestVersion),
		"release_url":      releaseURL,
	})
}

func isNewerReleaseVersion(current, latest string) bool {
	cur := strings.TrimPrefix(strings.TrimSpace(current), "v")
	lat := strings.TrimPrefix(strings.TrimSpace(latest), "v")
	if lat == "" || cur == "" || strings.EqualFold(cur, "dev") || strings.EqualFold(cur, "next") {
		return false
	}
	if cur == lat {
		return false
	}
	curParts, curOK := parseSemverCore(cur)
	latParts, latOK := parseSemverCore(lat)
	if curOK && latOK {
		for i := range 3 {
			if latParts[i] != curParts[i] {
				return latParts[i] > curParts[i]
			}
		}
		return false
	}
	return cur != lat
}

func parseSemverCore(raw string) ([3]int, bool) {
	var out [3]int
	core := raw
	if idx := strings.IndexAny(core, "-+"); idx >= 0 {
		core = core[:idx]
	}
	parts := strings.Split(core, ".")
	if len(parts) < 2 || len(parts) > 3 {
		return out, false
	}
	for i, part := range parts {
		n, err := strconv.Atoi(part)
		if err != nil || n < 0 {
			return out, false
		}
		out[i] = n
	}
	return out, true
}

func (s *server) createUserToken(ctx context.Context, userID, purpose string, ttl time.Duration) (string, error) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", fmt.Errorf("generate token: %w", err)
	}
	rawHex := hex.EncodeToString(raw[:])
	sum := sha256.Sum256([]byte(rawHex))
	tokID, err := id.New()
	if err != nil {
		return "", fmt.Errorf("generate token id: %w", err)
	}
	now := time.Now().UTC()
	row := model.UserToken{
		ID:        tokID,
		UserID:    userID,
		Purpose:   purpose,
		TokenHash: hex.EncodeToString(sum[:]),
		ExpiresAt: now.Add(ttl),
		CreatedAt: now,
	}
	if err := s.deps.DB.WithContext(ctx).Create(&row).Error; err != nil {
		return "", fmt.Errorf("persist user token: %w", err)
	}
	return rawHex, nil
}

func (s *server) consumeUserToken(ctx context.Context, rawToken, purpose string) (model.UserToken, error) {
	rawToken = strings.TrimSpace(rawToken)
	if rawToken == "" {
		return model.UserToken{}, errors.New("token is required")
	}
	sum := sha256.Sum256([]byte(rawToken))
	hash := hex.EncodeToString(sum[:])

	var tok model.UserToken
	err := s.deps.DB.WithContext(ctx).
		Where("token_hash = ? AND purpose = ?", hash, purpose).
		First(&tok).Error
	if err != nil {
		return model.UserToken{}, errors.New("invalid or expired token")
	}
	now := time.Now().UTC()
	if tok.UsedAt != nil || now.After(tok.ExpiresAt) {
		return model.UserToken{}, errors.New("invalid or expired token")
	}
	if err := s.deps.DB.WithContext(ctx).Model(&model.UserToken{}).
		Where("id = ?", tok.ID).
		Update("used_at", now).Error; err != nil {
		return model.UserToken{}, err
	}
	return tok, nil
}
