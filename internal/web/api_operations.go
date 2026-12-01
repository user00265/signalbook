package web

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"gorm.io/gorm"

	"github.com/user00265/signalbook/internal/auth"
	"github.com/user00265/signalbook/internal/authz"
	"github.com/user00265/signalbook/internal/formats"
	"github.com/user00265/signalbook/internal/id"
	"github.com/user00265/signalbook/internal/radio"
	"github.com/user00265/signalbook/internal/store/model"
)

const (
	oidcStateCookieName    = "signalbook_oidc_state"
	oidcNonceCookieName    = "signalbook_oidc_nonce"
	oidcVerifierCookieName = "signalbook_oidc_verifier"
	oidcCookiePath         = "/api/auth"
	oidcCookieMaxAge       = 600 // 10 minutes
	minScheduleIntervalMin = 5
	maxScheduleIntervalMin = 10080 // 7 days
	defaultScheduleIntMin  = 60
)

var (
	errOIDCDisabled          = errors.New("account is disabled")
	errOIDCProvisionDisabled = errors.New("auto-provisioning is disabled")
)

var validScheduleProviders = map[string]bool{
	"lotw":    true,
	"qrz":     true,
	"clublog": true,
	"eqsl":    true,
	"hrdlog":  true,
	"hamqth":  true,
	"dxqso":   true,
	"potacat": true,
	"dcl":     true,
	"webadif": true,
}

type syncScheduleUpsertRequest struct {
	Provider        string `json:"provider"`
	Enabled         bool   `json:"enabled"`
	IntervalMinutes int    `json:"interval_minutes"`
	Direction       string `json:"direction"`
}

func (s *server) setOIDCCookie(w http.ResponseWriter, r *http.Request, name, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name:     name,
		Value:    value,
		Path:     oidcCookiePath,
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   s.isHTTPS(r),
		SameSite: http.SameSiteLaxMode,
	})
}

func (s *server) clearOIDCCookies(w http.ResponseWriter, r *http.Request) {
	s.setOIDCCookie(w, r, oidcStateCookieName, "", -1)
	s.setOIDCCookie(w, r, oidcNonceCookieName, "", -1)
	s.setOIDCCookie(w, r, oidcVerifierCookieName, "", -1)
}

func (s *server) handleOIDCLogin(w http.ResponseWriter, r *http.Request) {
	if s.deps.OIDC == nil || !s.deps.Config.OIDC.Enabled {
		writeError(w, http.StatusNotFound, "OIDC authentication is not enabled")
		return
	}

	authURL, state, nonce, codeVerifier, err := s.deps.OIDC.BuildAuthURL(r.Context())
	if err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to build OIDC authorization URL", "error", err)
		writeError(w, http.StatusBadGateway, "failed to initiate OIDC sign-in")
		return
	}

	s.setOIDCCookie(w, r, oidcStateCookieName, state, oidcCookieMaxAge)
	s.setOIDCCookie(w, r, oidcNonceCookieName, nonce, oidcCookieMaxAge)
	s.setOIDCCookie(w, r, oidcVerifierCookieName, codeVerifier, oidcCookieMaxAge)

	http.Redirect(w, r, authURL, http.StatusFound)
}

func (s *server) handleOIDCCallback(w http.ResponseWriter, r *http.Request) {
	if s.deps.OIDC == nil || !s.deps.Config.OIDC.Enabled {
		writeError(w, http.StatusNotFound, "OIDC authentication is not enabled")
		return
	}
	if s.deps.DB == nil {
		writeError(w, http.StatusServiceUnavailable, "database is not available")
		return
	}

	stateCookie, _ := r.Cookie(oidcStateCookieName)
	nonceCookie, _ := r.Cookie(oidcNonceCookieName)
	verifierCookie, _ := r.Cookie(oidcVerifierCookieName)
	s.clearOIDCCookies(w, r)

	if errCode := strings.TrimSpace(r.URL.Query().Get("error")); errCode != "" {
		s.deps.Logger.WarnContext(r.Context(), "OIDC provider returned error", "oidc_error", errCode)
		writeError(w, http.StatusBadRequest, "OIDC provider rejected the sign-in request")
		return
	}

	code := strings.TrimSpace(r.URL.Query().Get("code"))
	state := strings.TrimSpace(r.URL.Query().Get("state"))
	if code == "" || state == "" || stateCookie == nil || stateCookie.Value == "" {
		writeError(w, http.StatusBadRequest, "invalid or expired OIDC callback state")
		return
	}
	if subtle.ConstantTimeCompare([]byte(state), []byte(stateCookie.Value)) != 1 {
		writeError(w, http.StatusBadRequest, "OIDC state mismatch")
		return
	}

	var nonce, codeVerifier string
	if nonceCookie != nil {
		nonce = nonceCookie.Value
	}
	if verifierCookie != nil {
		codeVerifier = verifierCookie.Value
	}

	tok, err := s.deps.OIDC.Exchange(r.Context(), code, codeVerifier, nonce)
	if err != nil {
		s.deps.Logger.WarnContext(r.Context(), "failed to exchange OIDC authorization code", "error", err)
		writeError(w, http.StatusUnauthorized, "failed to verify OIDC identity")
		return
	}

	user, err := s.resolveOrProvisionOIDCUser(r.Context(), tok)
	if err != nil {
		switch {
		case errors.Is(err, errOIDCDisabled):
			writeError(w, http.StatusForbidden, "account is disabled")
		case errors.Is(err, errOIDCProvisionDisabled):
			writeError(w, http.StatusForbidden, "no local account matches this identity and auto-provisioning is disabled")
		default:
			s.deps.Logger.ErrorContext(r.Context(), "failed to resolve OIDC user", "issuer", tok.Issuer, "error", err)
			writeError(w, http.StatusInternalServerError, "failed to complete OIDC sign-in")
		}
		return
	}

	if err := s.issueSession(w, r, user.ID); err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to create session after OIDC login", "user_id", user.ID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to create session")
		return
	}

	http.Redirect(w, r, "/", http.StatusFound)
}

func (s *server) handleOIDCRefresh(w http.ResponseWriter, r *http.Request) {
	if s.deps.Config == nil || !s.deps.Config.OIDC.Enabled || s.deps.OIDC == nil {
		writeError(w, http.StatusNotFound, "OIDC authentication is not enabled")
		return
	}
	if s.deps.DB == nil {
		writeError(w, http.StatusBadRequest, "OIDC refresh is unavailable in demo mode")
		return
	}

	ctx := r.Context()
	userID, ok := userIDFromContext(ctx)
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}

	var identity model.OIDCIdentity
	if err := s.deps.DB.WithContext(ctx).
		Where("user_id = ? AND refresh_token <> ''", userID).
		Order("updated_at DESC").
		First(&identity).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeError(w, http.StatusNotFound, "no refreshable OIDC identity found for this account")
			return
		}
		s.deps.Logger.ErrorContext(ctx, "failed to load OIDC identity for refresh", "user_id", userID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to load OIDC identity")
		return
	}

	refreshed, err := s.deps.OIDC.Refresh(ctx, identity.RefreshToken)
	if err != nil {
		s.deps.Logger.WarnContext(ctx, "failed to refresh OIDC token", "user_id", userID, "issuer", identity.Issuer, "error", err)
		writeError(w, http.StatusBadGateway, "failed to refresh OIDC token with identity provider")
		return
	}

	now := time.Now().UTC()
	if refreshed.RefreshToken != "" {
		identity.RefreshToken = refreshed.RefreshToken
	}
	if strings.TrimSpace(refreshed.Email) != "" {
		identity.Email = strings.TrimSpace(refreshed.Email)
	}
	if !refreshed.ExpiresAt.IsZero() {
		exp := refreshed.ExpiresAt.UTC()
		identity.TokenExpiresAt = &exp
	}
	identity.UpdatedAt = now

	if err := s.deps.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(&identity).Error; err != nil {
			return fmt.Errorf("save refreshed oidc identity: %w", err)
		}
		var user model.User
		if err := tx.Where("id = ?", userID).First(&user).Error; err != nil {
			return fmt.Errorf("load user for oidc admin sync: %w", err)
		}
		return s.syncOIDCAdminTx(ctx, tx, &user, refreshed)
	}); err != nil {
		s.deps.Logger.ErrorContext(ctx, "failed to persist refreshed OIDC identity", "user_id", userID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to save refreshed OIDC token")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"issuer":           identity.Issuer,
		"subject":          identity.Subject,
		"token_expires_at": identity.TokenExpiresAt,
	})
}

func (s *server) resolveOrProvisionOIDCUser(ctx context.Context, tok auth.OIDCTokenResult) (model.User, error) {
	now := time.Now().UTC()
	var expiresAt *time.Time
	if !tok.ExpiresAt.IsZero() {
		t := tok.ExpiresAt.UTC()
		expiresAt = &t
	}

	var emailBlindIndex string
	if strings.TrimSpace(tok.Email) != "" {
		var err error
		emailBlindIndex, err = s.computeEmailBlindIndex(ctx, strings.TrimSpace(tok.Email))
		if err != nil {
			return model.User{}, err
		}
	}

	var resolved model.User
	err := s.deps.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var identity model.OIDCIdentity
		err := tx.Where("issuer = ? AND subject = ?", tok.Issuer, tok.Subject).First(&identity).Error
		if err == nil {
			var user model.User
			if err := tx.Where("id = ?", identity.UserID).First(&user).Error; err != nil {
				return fmt.Errorf("load linked user: %w", err)
			}
			if user.Disabled {
				return errOIDCDisabled
			}
			if strings.TrimSpace(tok.Email) != "" {
				identity.Email = strings.TrimSpace(tok.Email)
			}
			if tok.RefreshToken != "" {
				identity.RefreshToken = tok.RefreshToken
			}
			if expiresAt != nil {
				identity.TokenExpiresAt = expiresAt
			}
			identity.UpdatedAt = now
			if err := tx.Save(&identity).Error; err != nil {
				return fmt.Errorf("update oidc identity: %w", err)
			}
			if err := s.syncOIDCAdminTx(ctx, tx, &user, tok); err != nil {
				return err
			}
			resolved = user
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return fmt.Errorf("lookup oidc identity: %w", err)
		}

		// Attempt to link an existing local user by email before auto-provisioning.
		var existingUser model.User
		linkedExisting := false
		if strings.TrimSpace(tok.Email) != "" {
			var lookupErr error
			if emailBlindIndex != "" {
				lookupErr = tx.Where("email_blind_index = ?", emailBlindIndex).First(&existingUser).Error
			} else {
				lookupErr = tx.Where("email = ?", strings.TrimSpace(tok.Email)).First(&existingUser).Error
			}
			if lookupErr == nil {
				if existingUser.Disabled {
					return errOIDCDisabled
				}
				linkedExisting = true
			} else if !errors.Is(lookupErr, gorm.ErrRecordNotFound) {
				return fmt.Errorf("lookup user by email: %w", lookupErr)
			}
		}

		var adminCount int64
		if err := tx.Model(&model.User{}).Where("is_admin = ?", true).Count(&adminCount).Error; err != nil {
			return fmt.Errorf("count admin users: %w", err)
		}
		isFirstRunAdmin := adminCount == 0

		if linkedExisting {
			if isFirstRunAdmin && !existingUser.IsAdmin {
				existingUser.IsAdmin = true
				existingUser.UpdatedAt = now
				if err := tx.Model(&existingUser).Update("is_admin", true).Error; err != nil {
					return fmt.Errorf("promote first-run oidc admin: %w", err)
				}
			}
			identID, err := id.New()
			if err != nil {
				return fmt.Errorf("generate oidc identity id: %w", err)
			}
			newIdent := model.OIDCIdentity{
				ID:             identID,
				UserID:         existingUser.ID,
				Issuer:         tok.Issuer,
				Subject:        tok.Subject,
				Email:          strings.TrimSpace(tok.Email),
				RefreshToken:   tok.RefreshToken,
				TokenExpiresAt: expiresAt,
				CreatedAt:      now,
				UpdatedAt:      now,
			}
			if err := tx.Create(&newIdent).Error; err != nil {
				return fmt.Errorf("create linked oidc identity: %w", err)
			}
			if err := s.syncOIDCAdminTx(ctx, tx, &existingUser, tok); err != nil {
				return err
			}
			resolved = existingUser
			return nil
		}

		if !isFirstRunAdmin && !s.deps.Config.OIDC.AutoProvision {
			return errOIDCProvisionDisabled
		}

		isAdmin := isFirstRunAdmin || (tok.GroupsResolved && s.deps.OIDC.IsAdminGroupMember(tok.Groups))
		user, err := s.provisionOIDCUserTx(tx, tok, emailBlindIndex, expiresAt, now, isAdmin)
		if err != nil {
			return err
		}
		if isFirstRunAdmin {
			s.deps.Logger.InfoContext(ctx, "provisioned first-run OIDC administrator", "user_id", user.ID, "username", user.Username, "issuer", tok.Issuer)
		} else if isAdmin {
			s.deps.Logger.InfoContext(ctx, "provisioned OIDC administrator from group", "user_id", user.ID, "username", user.Username, "issuer", tok.Issuer, "admin_group", s.deps.Config.OIDC.AdminGroup)
		}
		resolved = user
		return nil
	})
	if err != nil {
		return model.User{}, err
	}
	return resolved, nil
}

func (s *server) syncOIDCAdminTx(ctx context.Context, tx *gorm.DB, user *model.User, tok auth.OIDCTokenResult) error {
	if s.deps.OIDC == nil || s.deps.Config == nil || strings.TrimSpace(s.deps.Config.OIDC.AdminGroup) == "" || !tok.GroupsResolved {
		return nil
	}

	wantAdmin := s.deps.OIDC.IsAdminGroupMember(tok.Groups)
	if user.IsAdmin == wantAdmin {
		return nil
	}

	if !wantAdmin {
		var adminCount int64
		if err := tx.Model(&model.User{}).Where("is_admin = ? AND disabled = ?", true, false).Count(&adminCount).Error; err != nil {
			return fmt.Errorf("count active admins: %w", err)
		}
		if adminCount <= 1 {
			s.deps.Logger.WarnContext(ctx, "skipping OIDC admin demotion for sole administrator", "user_id", user.ID, "username", user.Username)
			return nil
		}
	}

	now := time.Now().UTC()
	if err := tx.Model(user).Updates(map[string]any{
		"is_admin":   wantAdmin,
		"updated_at": now,
	}).Error; err != nil {
		return fmt.Errorf("update user admin status from oidc group: %w", err)
	}
	user.IsAdmin = wantAdmin
	user.UpdatedAt = now
	s.deps.Logger.InfoContext(ctx, "updated user admin status from OIDC group", "user_id", user.ID, "username", user.Username, "is_admin", wantAdmin, "admin_group", s.deps.Config.OIDC.AdminGroup)
	return nil
}

func (s *server) provisionOIDCUserTx(
	tx *gorm.DB,
	tok auth.OIDCTokenResult,
	emailBlindIndex string,
	expiresAt *time.Time,
	now time.Time,
	isAdmin bool,
) (model.User, error) {
	baseUsername := deriveOIDCUsername(tok)
	username := baseUsername
	for attempt := 0; attempt < 10; attempt++ {
		var count int64
		if err := tx.Model(&model.User{}).Where("username = ?", username).Count(&count).Error; err != nil {
			return model.User{}, fmt.Errorf("check oidc username availability: %w", err)
		}
		if count == 0 {
			break
		}
		suffix, err := id.New()
		if err != nil {
			return model.User{}, fmt.Errorf("generate username suffix: %w", err)
		}
		username = fmt.Sprintf("%s_%s", baseUsername, suffix[len(suffix)-6:])
	}

	callsign := radio.ParseCallsign(username).Normalized
	if callsign == "" {
		callsign = "N0CALL"
	}

	email := strings.TrimSpace(tok.Email)
	if email == "" {
		email = username + "@oidc.local"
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
	identID, err := id.New()
	if err != nil {
		return model.User{}, fmt.Errorf("generate oidc identity id: %w", err)
	}

	user := model.User{
		ID:              userID,
		Username:        username,
		Email:           email,
		EmailBlindIndex: emailBlindIndex,
		PasswordHash:    "",
		ActiveCallsign:  callsign,
		Timezone:        "UTC",
		IsAdmin:         isAdmin,
		Disabled:        false,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	if err := tx.Create(&user).Error; err != nil {
		return model.User{}, fmt.Errorf("create provisioned oidc user: %w", err)
	}

	uc := model.UserCallsign{
		ID:        callsignID,
		UserID:    user.ID,
		Callsign:  callsign,
		IsActive:  true,
		CreatedAt: now,
	}
	if err := tx.Create(&uc).Error; err != nil {
		return model.User{}, fmt.Errorf("create provisioned callsign: %w", err)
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
		return model.User{}, fmt.Errorf("create provisioned logbook: %w", err)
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
		return model.User{}, fmt.Errorf("create provisioned logbook member: %w", err)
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
	if err := tx.Create(&loc).Error; err != nil {
		return model.User{}, fmt.Errorf("create provisioned station location: %w", err)
	}

	ident := model.OIDCIdentity{
		ID:             identID,
		UserID:         user.ID,
		Issuer:         tok.Issuer,
		Subject:        tok.Subject,
		Email:          strings.TrimSpace(tok.Email),
		RefreshToken:   tok.RefreshToken,
		TokenExpiresAt: expiresAt,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	if err := tx.Create(&ident).Error; err != nil {
		return model.User{}, fmt.Errorf("create provisioned oidc identity: %w", err)
	}

	return user, nil
}

func deriveOIDCUsername(tok auth.OIDCTokenResult) string {
	candidate := strings.TrimSpace(tok.PreferredUsername)
	if candidate == "" && strings.Contains(tok.Email, "@") {
		candidate = strings.SplitN(strings.TrimSpace(tok.Email), "@", 2)[0]
	}
	if candidate == "" {
		sub := strings.TrimSpace(tok.Subject)
		if len(sub) > 12 {
			sub = sub[:12]
		}
		candidate = "oidc_" + sub
	}
	candidate = strings.ReplaceAll(candidate, " ", "_")
	if len(candidate) > 64 {
		candidate = candidate[:64]
	}
	return candidate
}

func (s *server) handleExportCabrillo(w http.ResponseWriter, r *http.Request) {
	logbookID := strings.TrimSpace(chi.URLParam(r, "id"))
	if logbookID == "" {
		writeError(w, http.StatusBadRequest, "logbook ID is required")
		return
	}

	startPtr, endPtr, ok := parseOptionalTimeRange(w, r)
	if !ok {
		return
	}

	q := r.URL.Query()
	opts := formats.CabrilloOptions{
		Contest:             strings.TrimSpace(q.Get("contest")),
		Callsign:            strings.TrimSpace(q.Get("callsign")),
		CategoryOperator:    strings.TrimSpace(q.Get("category_operator")),
		CategoryAssisted:    strings.TrimSpace(q.Get("category_assisted")),
		CategoryBand:        strings.TrimSpace(q.Get("category_band")),
		CategoryPower:       strings.TrimSpace(q.Get("category_power")),
		CategoryMode:        strings.TrimSpace(q.Get("category_mode")),
		CategoryTransmitter: strings.TrimSpace(q.Get("category_transmitter")),
		Location:            strings.TrimSpace(q.Get("location")),
		Operators:           strings.TrimSpace(q.Get("operators")),
		Club:                strings.TrimSpace(q.Get("club")),
		Name:                strings.TrimSpace(q.Get("name")),
		Email:               strings.TrimSpace(q.Get("email")),
		Soapbox:             strings.TrimSpace(q.Get("soapbox")),
	}

	if s.deps.DB == nil {
		if isAllPersonalExportScope(r) {
			logbookID = ""
		}
		s.handleDemoExportCabrillo(w, r, logbookID, startPtr, endPtr, opts)
		return
	}

	logbookIDs, ok := s.resolveExportLogbookIDs(w, r, logbookID)
	if !ok {
		return
	}

	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="signalbook.cbr"`)
	w.WriteHeader(http.StatusOK)

	if _, err := formats.ExportCabrillo(r.Context(), s.deps.DB, logbookIDs, startPtr, endPtr, opts, w); err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to stream Cabrillo export", "logbook_id", logbookID, "error", err)
	}
}

func (s *server) handleDemoExportCabrillo(
	w http.ResponseWriter,
	r *http.Request,
	logbookID string,
	startPtr, endPtr *time.Time,
	opts formats.CabrilloOptions,
) {
	records := filterDemoQSOsForExport(logbookID, startPtr, endPtr)

	callsign := strings.ToUpper(strings.TrimSpace(opts.Callsign))
	if callsign == "" && len(records) > 0 {
		callsign = strings.ToUpper(strings.TrimSpace(records[0].StationCallsign))
	}
	if callsign == "" {
		callsign = "KF0ACN"
	}

	var buf bytes.Buffer
	buf.WriteString("START-OF-LOG: 3.0\n")
	buf.WriteString("CREATED-BY: Signal Book\n")
	if opts.Contest != "" {
		fmt.Fprintf(&buf, "CONTEST: %s\n", strings.ToUpper(opts.Contest))
	}
	fmt.Fprintf(&buf, "CALLSIGN: %s\n", callsign)
	if opts.CategoryBand != "" {
		fmt.Fprintf(&buf, "CATEGORY-BAND: %s\n", strings.ToUpper(opts.CategoryBand))
	}
	if opts.CategoryPower != "" {
		fmt.Fprintf(&buf, "CATEGORY-POWER: %s\n", strings.ToUpper(opts.CategoryPower))
	}
	if opts.CategoryMode != "" {
		fmt.Fprintf(&buf, "CATEGORY-MODE: %s\n", strings.ToUpper(opts.CategoryMode))
	}

	for _, item := range records {
		t, err := time.Parse(time.RFC3339, item.QSOStart)
		if err != nil {
			t = time.Now().UTC()
		}
		t = t.UTC()

		freqKHz := item.FreqHz / 1000
		if freqKHz <= 0 {
			freqKHz = 14000
		}
		mode := demoCabrilloMode(item.Mode, item.Submode)
		myExch := item.MyGridsquare
		if myExch == "" {
			myExch = "-"
		}
		rcvdExch := item.State
		if rcvdExch == "" {
			rcvdExch = item.Grid
		}
		if rcvdExch == "" {
			rcvdExch = "-"
		}
		stationCall := strings.ToUpper(strings.TrimSpace(item.StationCallsign))
		if stationCall == "" {
			stationCall = callsign
		}
		fmt.Fprintf(
			&buf,
			"QSO: %5d %2s %s %s %-13s %-3s %-6s %-13s %-3s %s\n",
			freqKHz,
			mode,
			t.Format("2006-01-02"),
			t.Format("1504"),
			stationCall,
			item.RSTSent,
			strings.ToUpper(myExch),
			strings.ToUpper(item.Call),
			item.RSTRcvd,
			strings.ToUpper(rcvdExch),
		)
	}
	buf.WriteString("END-OF-LOG:\n")

	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="signalbook.cbr"`)
	w.WriteHeader(http.StatusOK)
	if _, err := w.Write(buf.Bytes()); err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to write demo Cabrillo export", "logbook_id", logbookID, "error", err)
	}
}

func demoCabrilloMode(mode, submode string) string {
	switch radio.MainMode(mode, submode) {
	case "CW":
		return "CW"
	case "SSB", "AM", "DIGITALVOICE":
		return "PH"
	case "FM":
		return "FM"
	case "RTTY", "RTTYM":
		return "RY"
	default:
		return "DG"
	}
}

func (s *server) handleListSyncSchedules(w http.ResponseWriter, r *http.Request) {
	logbookID := strings.TrimSpace(chi.URLParam(r, "id"))
	if logbookID == "" {
		writeError(w, http.StatusBadRequest, "logbook ID is required")
		return
	}

	if s.deps.DB == nil {
		now := time.Now().UTC()
		lastRun := now.Add(-25 * time.Minute)
		writeJSON(w, http.StatusOK, map[string]any{
			"schedules": []model.SyncSchedule{
				{
					ID:              "demo-sched-lotw",
					UserID:          demoUserID,
					LogbookID:       logbookID,
					Provider:        "lotw",
					Enabled:         true,
					IntervalMinutes: 60,
					Direction:       "both",
					LastRunAt:       &lastRun,
					LastResult:      "enqueued lotw.upload, lotw.download",
					CreatedAt:       now.Add(-48 * time.Hour),
					UpdatedAt:       lastRun,
				},
				{
					ID:              "demo-sched-qrz",
					UserID:          demoUserID,
					LogbookID:       logbookID,
					Provider:        "qrz",
					Enabled:         false,
					IntervalMinutes: 120,
					Direction:       "upload",
					CreatedAt:       now.Add(-48 * time.Hour),
					UpdatedAt:       now.Add(-24 * time.Hour),
				},
			},
		})
		return
	}

	if _, _, ok := s.requireLogbookRole(w, r, logbookID, authz.ActionManageCredentials); !ok {
		return
	}

	var schedules []model.SyncSchedule
	if err := s.deps.DB.WithContext(r.Context()).
		Where("logbook_id = ?", logbookID).
		Order("provider ASC").
		Find(&schedules).Error; err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to list sync schedules", "logbook_id", logbookID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to load sync schedules")
		return
	}
	if schedules == nil {
		schedules = make([]model.SyncSchedule, 0)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"schedules": schedules,
	})
}

func (s *server) handleUpsertSyncSchedule(w http.ResponseWriter, r *http.Request) {
	logbookID := strings.TrimSpace(chi.URLParam(r, "id"))
	if logbookID == "" {
		writeError(w, http.StatusBadRequest, "logbook ID is required")
		return
	}

	var req syncScheduleUpsertRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	provider := strings.ToLower(strings.TrimSpace(req.Provider))
	if !validScheduleProviders[provider] {
		writeError(w, http.StatusBadRequest, "unsupported sync provider")
		return
	}

	direction := strings.ToLower(strings.TrimSpace(req.Direction))
	if direction == "" {
		direction = "upload"
	}
	if direction != "upload" && direction != "download" && direction != "both" {
		writeError(w, http.StatusBadRequest, "direction must be upload, download, or both")
		return
	}

	interval := req.IntervalMinutes
	if interval == 0 {
		interval = defaultScheduleIntMin
	}
	if interval < minScheduleIntervalMin || interval > maxScheduleIntervalMin {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("interval_minutes must be between %d and %d", minScheduleIntervalMin, maxScheduleIntervalMin))
		return
	}

	now := time.Now().UTC()
	if s.deps.DB == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"schedule": model.SyncSchedule{
				ID:              "demo-sched-" + provider,
				UserID:          demoUserID,
				LogbookID:       logbookID,
				Provider:        provider,
				Enabled:         req.Enabled,
				IntervalMinutes: interval,
				Direction:       direction,
				CreatedAt:       now,
				UpdatedAt:       now,
			},
		})
		return
	}

	userID, _, ok := s.requireLogbookRole(w, r, logbookID, authz.ActionManageCredentials)
	if !ok {
		return
	}

	var sched model.SyncSchedule
	err := s.deps.DB.WithContext(r.Context()).
		Where("logbook_id = ? AND provider = ?", logbookID, provider).
		First(&sched).Error
	switch {
	case err == nil:
		sched.UserID = userID
		sched.Enabled = req.Enabled
		sched.IntervalMinutes = interval
		sched.Direction = direction
		sched.UpdatedAt = now
		if err := s.deps.DB.WithContext(r.Context()).Save(&sched).Error; err != nil {
			s.deps.Logger.ErrorContext(r.Context(), "failed to update sync schedule", "logbook_id", logbookID, "provider", provider, "error", err)
			writeError(w, http.StatusInternalServerError, "failed to save sync schedule")
			return
		}
	case errors.Is(err, gorm.ErrRecordNotFound):
		schedID, idErr := id.New()
		if idErr != nil {
			s.deps.Logger.ErrorContext(r.Context(), "failed to generate sync schedule id", "error", idErr)
			writeError(w, http.StatusInternalServerError, "failed to save sync schedule")
			return
		}
		sched = model.SyncSchedule{
			ID:              schedID,
			UserID:          userID,
			LogbookID:       logbookID,
			Provider:        provider,
			Enabled:         req.Enabled,
			IntervalMinutes: interval,
			Direction:       direction,
			CreatedAt:       now,
			UpdatedAt:       now,
		}
		if err := s.deps.DB.WithContext(r.Context()).Create(&sched).Error; err != nil {
			s.deps.Logger.ErrorContext(r.Context(), "failed to create sync schedule", "logbook_id", logbookID, "provider", provider, "error", err)
			writeError(w, http.StatusInternalServerError, "failed to save sync schedule")
			return
		}
	default:
		s.deps.Logger.ErrorContext(r.Context(), "failed to look up sync schedule", "logbook_id", logbookID, "provider", provider, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to save sync schedule")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"schedule": sched,
	})
}
