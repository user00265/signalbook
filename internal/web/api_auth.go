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
	"github.com/user00265/signalbook/internal/id"
	"github.com/user00265/signalbook/internal/radio"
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

	if s.deps.DB == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"needs_setup":       false,
			"demo_mode":         true,
			"oidc_enabled":      oidcEnabled,
			"oidc_display_name": oidcDisplayName,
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
		"needs_setup":       count == 0,
		"oidc_enabled":      oidcEnabled,
		"oidc_display_name": oidcDisplayName,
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

	user, err := s.createAccount(r.Context(), req, true, true)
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

	var user model.User
	if err := s.deps.DB.WithContext(r.Context()).Where("username = ?", username).First(&user).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeError(w, http.StatusUnauthorized, "invalid username or password")
			return
		}
		s.deps.Logger.ErrorContext(r.Context(), "failed to look up user on login", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to authenticate")
		return
	}

	if user.Disabled {
		writeError(w, http.StatusForbidden, "account is disabled")
		return
	}

	ok, err := auth.VerifyPassword(req.Password, user.PasswordHash)
	if err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to verify password on login", "user_id", user.ID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to authenticate")
		return
	}
	if !ok {
		writeError(w, http.StatusUnauthorized, "invalid username or password")
		return
	}

	if err := s.issueSession(w, r, user.ID); err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to create session on login", "user_id", user.ID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to create session")
		return
	}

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

	user, err := s.createAccount(r.Context(), req, false, false)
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

	writeJSON(w, http.StatusCreated, map[string]any{
		"user": toUserProfile(user),
	})
}

var errValidation = errors.New("validation error")

func (s *server) createAccount(ctx context.Context, req setupRequest, isAdmin, requireEmptyUsers bool) (model.User, error) {
	username := strings.TrimSpace(req.Username)
	email := strings.TrimSpace(req.Email)
	callsign := radio.ParseCallsign(req.Callsign).Normalized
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
	if callsign == "" {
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
	callsignID, err := id.New()
	if err != nil {
		return model.User{}, fmt.Errorf("generate callsign id: %w", err)
	}
	logbookID, err := id.New()
	if err != nil {
		return model.User{}, fmt.Errorf("generate logbook id: %w", err)
	}
	memberID, err := id.New()
	if err != nil {
		return model.User{}, fmt.Errorf("generate member id: %w", err)
	}
	locationID, err := id.New()
	if err != nil {
		return model.User{}, fmt.Errorf("generate location id: %w", err)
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
			Name:            defaultLocationName,
			StationCallsign: callsign,
			IsDefault:       true,
			CreatedAt:       now,
			UpdatedAt:       now,
		}
		return tx.Create(&loc).Error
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
