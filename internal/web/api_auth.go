package web

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/user00265/signalbook/internal/auth"
	"github.com/user00265/signalbook/internal/authz"
	"github.com/user00265/signalbook/internal/callsign"
	"github.com/user00265/signalbook/internal/id"
	"github.com/user00265/signalbook/internal/session"
	"github.com/user00265/signalbook/internal/store/model"
)

const (
	settingOpenRegistration = "open_registration"
	defaultLogbookName      = "General"
	defaultLocationName     = "Default"
	emailBlindIndexDomain   = "users.email"
)

var (
	errSetupCompleted = errors.New("setup already completed")
	errUsernameTaken  = errors.New("username already taken")
)

type loginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type setupRequest struct {
	Username string `json:"username"`
	Email    string `json:"email"`
	Password string `json:"password"`
	Callsign string `json:"callsign"`
	Timezone string `json:"timezone"`
}

type userProfileResponse struct {
	ID             string    `json:"id"`
	Username       string    `json:"username"`
	Email          string    `json:"email"`
	OperatorName   string    `json:"operator_name"`
	Nickname       string    `json:"nickname"`
	ActiveCallsign string    `json:"active_callsign"`
	Timezone       string    `json:"timezone"`
	IsAdmin        bool      `json:"is_admin"`
	Disabled       bool      `json:"disabled"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

func toUserProfile(u model.User) userProfileResponse {
	return userProfileResponse{
		ID:             u.ID,
		Username:       u.Username,
		Email:          u.Email,
		OperatorName:   u.OperatorName,
		Nickname:       u.Nickname,
		ActiveCallsign: u.ActiveCallsign,
		Timezone:       u.Timezone,
		IsAdmin:        u.IsAdmin,
		Disabled:       u.Disabled,
		CreatedAt:      u.CreatedAt,
		UpdatedAt:      u.UpdatedAt,
	}
}

func (s *server) handleSetupStatus(w http.ResponseWriter, r *http.Request) {
	oidcEnabled := s.deps.Config != nil && s.deps.Config.OIDC.Enabled && s.deps.OIDC != nil
	oidcDisplayName := ""
	if oidcEnabled {
		oidcDisplayName = strings.TrimSpace(s.deps.Config.OIDC.DisplayName)
		if oidcDisplayName == "" {
			oidcDisplayName = "Single sign-on"
		}
	}

	appCfg, _ := s.settingsService().Load(r.Context())

	if s.deps.DB == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"needs_setup":        false,
			"demo_mode":          true,
			"oidc_enabled":       oidcEnabled,
			"oidc_display_name":  oidcDisplayName,
			"local_auth_enabled": appCfg.LocalAuthEnabled,
			"open_registration":  appCfg.OpenRegistration,
			"default_palette":    appCfg.DefaultPalette,
		})
		return
	}

	var count int64
	if err := s.deps.DB.WithContext(r.Context()).Model(&model.User{}).Limit(1).Count(&count).Error; err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to check setup status", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to check setup status")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"needs_setup":        count == 0,
		"oidc_enabled":       oidcEnabled,
		"oidc_display_name":  oidcDisplayName,
		"local_auth_enabled": appCfg.LocalAuthEnabled,
		"open_registration":  appCfg.OpenRegistration,
		"default_palette":    appCfg.DefaultPalette,
	})
}

func (s *server) handleSetup(w http.ResponseWriter, r *http.Request) {
	var req setupRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	if s.deps.DB == nil {
		s.handleDemoSetupFallback(w, r, req)
		return
	}

	user, err := s.createAccount(r.Context(), req, true, true, false)
	if err != nil {
		switch {
		case errors.Is(err, errSetupCompleted):
			writeError(w, http.StatusConflict, "setup has already been completed")
		case errors.Is(err, errUsernameTaken):
			writeError(w, http.StatusConflict, "username is already taken")
		case errors.Is(err, auth.ErrPasswordTooShort):
			writeError(w, http.StatusBadRequest, "password must be at least 8 characters")
		case errors.Is(err, errValidation):
			writeError(w, http.StatusBadRequest, strings.TrimPrefix(err.Error(), errValidation.Error()+": "))
		default:
			s.deps.Logger.ErrorContext(r.Context(), "failed to complete initial setup", "error", err)
			writeError(w, http.StatusInternalServerError, "failed to complete setup")
		}
		return
	}

	if err := s.issueSession(w, r, user.ID); err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to create session after setup", "user_id", user.ID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to create session")
		return
	}

	s.deps.Logger.InfoContext(r.Context(), "initial setup completed", "user_id", user.ID, "username", user.Username)

	writeJSON(w, http.StatusCreated, map[string]any{
		"user":           toUserProfile(user),
		"setup_complete": true,
	})
}

func (s *server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req loginRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	username := strings.TrimSpace(req.Username)
	if username == "" || req.Password == "" {
		writeError(w, http.StatusBadRequest, "username and password are required")
		return
	}

	if s.deps.DB == nil {
		if err := s.issueSession(w, r, demoUserID); err != nil {
			s.deps.Logger.ErrorContext(r.Context(), "failed to create demo session on login", "error", err)
			writeError(w, http.StatusInternalServerError, "failed to create session")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"user": demoOperatorProfile(username, "KF0ACN", "kf0acn@example.org", "UTC"),
		})
		return
	}

	appCfg, _ := s.settingsService().Load(r.Context())
	if !appCfg.LocalAuthEnabled {
		writeError(w, http.StatusForbidden, "local password login is disabled on this instance")
		return
	}

	var user model.User
	if err := s.deps.DB.WithContext(r.Context()).Where("username = ?", username).First(&user).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			s.deps.Logger.WarnContext(r.Context(), "failed login attempt", "username", username, "client_ip", ClientIP(r.Context()), "reason", "user_not_found")
			writeError(w, http.StatusUnauthorized, "invalid username or password")
			return
		}
		s.deps.Logger.ErrorContext(r.Context(), "failed to look up user on login", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to authenticate")
		return
	}

	if user.InvitePending {
		s.deps.Logger.WarnContext(r.Context(), "login rejected for pending invite", "username", username, "user_id", user.ID, "client_ip", ClientIP(r.Context()))
		writeError(w, http.StatusForbidden, "account invitation has not been accepted yet")
		return
	}

	if user.Disabled {
		s.deps.Logger.WarnContext(r.Context(), "login rejected for disabled account", "username", username, "user_id", user.ID, "client_ip", ClientIP(r.Context()))
		writeError(w, http.StatusForbidden, "account is disabled")
		return
	}

	now := time.Now().UTC()
	if user.LockedUntil != nil && now.Before(*user.LockedUntil) {
		s.deps.Logger.WarnContext(r.Context(), "login rejected for locked account", "username", username, "user_id", user.ID, "client_ip", ClientIP(r.Context()))
		writeError(w, http.StatusTooManyRequests, "account is temporarily locked due to failed login attempts")
		return
	}

	ok, err := auth.VerifyPassword(req.Password, user.PasswordHash)
	if err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to verify password on login", "user_id", user.ID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to authenticate")
		return
	}
	if !ok {
		attempts := user.FailedLoginCount + 1
		updates := map[string]any{
			"failed_login_count": attempts,
			"updated_at":         now,
		}
		var lockedUntil *time.Time
		if appCfg.MaxLoginAttempts > 0 && attempts >= appCfg.MaxLoginAttempts {
			until := now.Add(time.Duration(appCfg.LockoutMinutes) * time.Minute)
			lockedUntil = &until
			updates["locked_until"] = until
		}
		_ = s.deps.DB.WithContext(r.Context()).Model(&model.User{}).Where("id = ?", user.ID).Updates(updates).Error

		clientIP := ClientIP(r.Context())
		if clientIP == "" {
			clientIP = r.RemoteAddr
		}
		if s.deps.Mailer != nil {
			s.deps.Mailer.SendFailedLoginAlert(r.Context(), user, clientIP)
			if lockedUntil != nil {
				s.deps.Mailer.SendAdminLockoutAlert(r.Context(), user, attempts, *lockedUntil, clientIP)
			}
		}
		if lockedUntil != nil {
			s.deps.Logger.WarnContext(r.Context(), "account locked after failed login attempts", "username", username, "user_id", user.ID, "attempts", attempts, "client_ip", clientIP)
			writeError(w, http.StatusTooManyRequests, "account is temporarily locked due to failed login attempts")
			return
		}
		s.deps.Logger.WarnContext(r.Context(), "failed login attempt", "username", username, "user_id", user.ID, "attempts", attempts, "client_ip", clientIP, "reason", "invalid_password")
		writeError(w, http.StatusUnauthorized, "invalid username or password")
		return
	}

	if user.FailedLoginCount > 0 || user.LockedUntil != nil {
		_ = s.deps.DB.WithContext(r.Context()).Model(&model.User{}).Where("id = ?", user.ID).Updates(map[string]any{
			"failed_login_count": 0,
			"locked_until":       nil,
			"updated_at":         now,
		}).Error
	}

	if err := s.issueSession(w, r, user.ID); err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to create session on login", "user_id", user.ID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to create session")
		return
	}

	s.deps.Logger.InfoContext(r.Context(), "user logged in", "user_id", user.ID, "username", user.Username, "client_ip", ClientIP(r.Context()))

	writeJSON(w, http.StatusOK, map[string]any{
		"user": toUserProfile(user),
	})
}

func (s *server) handleRegister(w http.ResponseWriter, r *http.Request) {
	if s.deps.DB == nil {
		writeError(w, http.StatusForbidden, "registration is disabled")
		return
	}

	var setting model.InstanceSetting
	err := s.deps.DB.WithContext(r.Context()).Where("key = ?", settingOpenRegistration).First(&setting).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeError(w, http.StatusForbidden, "registration is disabled")
			return
		}
		s.deps.Logger.ErrorContext(r.Context(), "failed to read open_registration setting", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to check registration policy")
		return
	}
	if !strings.EqualFold(strings.TrimSpace(setting.Value), "true") {
		writeError(w, http.StatusForbidden, "registration is disabled")
		return
	}

	var req setupRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	user, err := s.createAccount(r.Context(), req, false, false, true)
	if err != nil {
		switch {
		case errors.Is(err, errUsernameTaken):
			writeError(w, http.StatusConflict, "username is already taken")
		case errors.Is(err, auth.ErrPasswordTooShort):
			writeError(w, http.StatusBadRequest, "password must be at least 8 characters")
		case errors.Is(err, errValidation):
			writeError(w, http.StatusBadRequest, strings.TrimPrefix(err.Error(), errValidation.Error()+": "))
		default:
			s.deps.Logger.ErrorContext(r.Context(), "failed to register user", "error", err)
			writeError(w, http.StatusInternalServerError, "failed to register account")
		}
		return
	}

	if err := s.issueSession(w, r, user.ID); err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to create session after register", "user_id", user.ID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to create session")
		return
	}

	if s.deps.Mailer != nil {
		s.deps.Mailer.SendWelcome(r.Context(), user)
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"user": toUserProfile(user),
	})
}

func (s *server) handleForgotPassword(w http.ResponseWriter, r *http.Request) {
	appCfg, _ := s.settingsService().Load(r.Context())
	if !appCfg.LocalAuthEnabled {
		writeError(w, http.StatusForbidden, "password reset is unavailable when local authentication is disabled")
		return
	}

	var req struct {
		Identifier string `json:"identifier"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	ident := strings.TrimSpace(req.Identifier)
	if ident == "" {
		writeError(w, http.StatusBadRequest, "username or email is required")
		return
	}

	// Always return 200 to avoid leaking whether an account exists.
	okResp := map[string]any{
		"status":  "ok",
		"message": "If an account matches, a password reset link has been sent.",
	}
	if s.deps.DB == nil {
		writeJSON(w, http.StatusOK, okResp)
		return
	}

	var user model.User
	err := s.deps.DB.WithContext(r.Context()).Where("username = ?", ident).First(&user).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		if bidx, bErr := s.computeEmailBlindIndex(r.Context(), ident); bErr == nil && bidx != "" {
			err = s.deps.DB.WithContext(r.Context()).Where("email_blind_index = ?", bidx).First(&user).Error
		}
	}
	if err == nil && !user.Disabled && !user.InvitePending {
		if rawTok, tokErr := s.createUserToken(r.Context(), user.ID, model.TokenPurposePasswordReset, passwordResetTokenTTL); tokErr == nil && s.deps.Mailer != nil {
			s.deps.Mailer.SendPasswordReset(r.Context(), user, rawTok)
		}
	}
	writeJSON(w, http.StatusOK, okResp)
}

func (s *server) handleResetPassword(w http.ResponseWriter, r *http.Request) {
	appCfg, _ := s.settingsService().Load(r.Context())
	if !appCfg.LocalAuthEnabled {
		writeError(w, http.StatusForbidden, "password reset is unavailable when local authentication is disabled")
		return
	}
	s.handleSetPasswordFromToken(w, r, model.TokenPurposePasswordReset)
}

func (s *server) handleSetPasswordFromToken(w http.ResponseWriter, r *http.Request, purpose string) {
	var req struct {
		Token    string `json:"token"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if len(req.Password) < 8 {
		writeError(w, http.StatusBadRequest, "password must be at least 8 characters")
		return
	}
	if s.deps.DB == nil {
		writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "message": "Password updated in demo mode."})
		return
	}

	tok, err := s.consumeUserToken(r.Context(), req.Token, purpose)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	hash, err := auth.HashPassword(req.Password)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	now := time.Now().UTC()
	updates := map[string]any{
		"password_hash":      hash,
		"failed_login_count": 0,
		"locked_until":       nil,
		"updated_at":         now,
	}
	if purpose == model.TokenPurposeInvite {
		updates["invite_pending"] = false
		updates["disabled"] = false
	}
	if err := s.deps.DB.WithContext(r.Context()).Model(&model.User{}).
		Where("id = ?", tok.UserID).
		Updates(updates).Error; err != nil {
		writeError(w, http.StatusInternalServerError, "failed to update password")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status":  "ok",
		"message": "Password updated. You can sign in now.",
	})
}

var errValidation = errors.New("validation error")

func (s *server) createAccount(ctx context.Context, req setupRequest, isAdmin, requireEmptyUsers, requireCallsign bool) (model.User, error) {
	username := strings.TrimSpace(req.Username)
	email := strings.TrimSpace(req.Email)
	callsign := callsign.ParseCallsign(req.Callsign).Normalized
	tz := strings.TrimSpace(req.Timezone)
	if tz == "" {
		tz = "UTC"
	}

	if username == "" {
		return model.User{}, fmt.Errorf("%w: username is required", errValidation)
	}
	if email == "" {
		return model.User{}, fmt.Errorf("%w: email is required", errValidation)
	}
	if requireCallsign && callsign == "" {
		return model.User{}, fmt.Errorf("%w: callsign is required", errValidation)
	}
	if _, err := time.LoadLocation(tz); err != nil {
		return model.User{}, fmt.Errorf("%w: invalid timezone", errValidation)
	}

	passwordHash, err := auth.HashPassword(req.Password)
	if err != nil {
		return model.User{}, err
	}

	emailBlindIndex, err := s.computeEmailBlindIndex(ctx, email)
	if err != nil {
		return model.User{}, err
	}

	userID, err := id.New()
	if err != nil {
		return model.User{}, fmt.Errorf("generate user id: %w", err)
	}

	var callsignID, logbookID, memberID, locationID string
	if callsign != "" {
		callsignID, err = id.New()
		if err != nil {
			return model.User{}, fmt.Errorf("generate callsign id: %w", err)
		}
		logbookID, err = id.New()
		if err != nil {
			return model.User{}, fmt.Errorf("generate logbook id: %w", err)
		}
		memberID, err = id.New()
		if err != nil {
			return model.User{}, fmt.Errorf("generate member id: %w", err)
		}
		locationID, err = id.New()
		if err != nil {
			return model.User{}, fmt.Errorf("generate location id: %w", err)
		}
	}

	now := time.Now().UTC()
	user := model.User{
		ID:              userID,
		Username:        username,
		Email:           email,
		EmailBlindIndex: emailBlindIndex,
		PasswordHash:    passwordHash,
		ActiveCallsign:  callsign,
		Timezone:        tz,
		IsAdmin:         isAdmin,
		Disabled:        false,
		CreatedAt:       now,
		UpdatedAt:       now,
	}

	err = s.deps.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if requireEmptyUsers {
			var count int64
			if err := tx.Model(&model.User{}).Limit(1).Count(&count).Error; err != nil {
				return err
			}
			if count > 0 {
				return errSetupCompleted
			}
		} else {
			var existing int64
			if err := tx.Model(&model.User{}).Where("username = ?", username).Count(&existing).Error; err != nil {
				return err
			}
			if existing > 0 {
				return errUsernameTaken
			}
		}

		if err := tx.Create(&user).Error; err != nil {
			return err
		}

		if callsign == "" {
			return nil
		}

		uc := model.UserCallsign{
			ID:        callsignID,
			UserID:    user.ID,
			Callsign:  callsign,
			IsActive:  true,
			CreatedAt: now,
		}
		if err := tx.Create(&uc).Error; err != nil {
			return err
		}

		lb := model.Logbook{
			ID:        logbookID,
			Name:      defaultLogbookName,
			Callsign:  callsign,
			IsClub:    false,
			CreatedBy: user.ID,
			CreatedAt: now,
			UpdatedAt: now,
		}
		if err := tx.Create(&lb).Error; err != nil {
			return err
		}

		member := model.LogbookMember{
			ID:        memberID,
			LogbookID: lb.ID,
			UserID:    user.ID,
			Role:      authz.RoleOfficer,
			CreatedAt: now,
			UpdatedAt: now,
		}
		if err := tx.Create(&member).Error; err != nil {
			return err
		}

		loc := model.StationLocation{
			ID:              locationID,
			LogbookID:       lb.ID,
			OwnerType:       "user",
			OwnerID:         userID,
			Name:            defaultLocationName,
			StationCallsign: callsign,
			IsDefault:       true,
			CreatedAt:       now,
			UpdatedAt:       now,
		}
		if err := tx.Create(&loc).Error; err != nil {
			return err
		}
		linkID, err := id.New()
		if err != nil {
			return err
		}
		return tx.Create(&model.LogbookStationLocation{
			ID:                linkID,
			LogbookID:         lb.ID,
			StationLocationID: loc.ID,
			IsDefault:         true,
			CreatedAt:         now,
		}).Error
	})
	if err != nil {
		return model.User{}, err
	}

	return user, nil
}

func (s *server) computeEmailBlindIndex(ctx context.Context, email string) (string, error) {
	if s.deps.Keyring == nil {
		return "", nil
	}
	if _, err := s.deps.Keyring.EnsureActiveDEK(ctx); err != nil {
		return "", fmt.Errorf("ensure active DEK: %w", err)
	}
	bidx, err := s.deps.Keyring.BlindIndex(emailBlindIndexDomain, email)
	if err != nil {
		return "", fmt.Errorf("compute email blind index: %w", err)
	}
	return hex.EncodeToString(bidx), nil
}

func (s *server) issueSession(w http.ResponseWriter, r *http.Request, userID string) error {
	if s.deps.Sessions == nil {
		return nil
	}

	token, _, err := s.deps.Sessions.Create(r.Context(), session.CreateOptions{
		UserID:    userID,
		TTL:       defaultSessionTTL,
		UserAgent: r.UserAgent(),
		IPAddress: ClientIP(r.Context()),
	})
	if err != nil {
		return err
	}

	s.setSessionCookie(w, r, token, int(defaultSessionTTL.Seconds()))
	return nil
}

func (s *server) handleDemoSetupFallback(w http.ResponseWriter, r *http.Request, req setupRequest) {
	username := strings.TrimSpace(req.Username)
	if username == "" || req.Password == "" {
		writeError(w, http.StatusBadRequest, "username and password are required")
		return
	}

	callsign := strings.ToUpper(strings.TrimSpace(req.Callsign))
	if callsign == "" {
		callsign = "KF0ACN"
	}
	email := strings.TrimSpace(req.Email)
	if email == "" {
		email = "kf0acn@example.org"
	}
	tz := strings.TrimSpace(req.Timezone)
	if tz == "" {
		tz = "UTC"
	}

	if err := s.issueSession(w, r, demoUserID); err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to create demo session on setup", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to create session")
		return
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"user":           demoOperatorProfile(username, callsign, email, tz),
		"setup_complete": true,
	})
}
