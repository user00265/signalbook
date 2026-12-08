package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"gorm.io/gorm"

	"github.com/user00265/signalbook/internal/auth"
	"github.com/user00265/signalbook/internal/authz"
	"github.com/user00265/signalbook/internal/blobstore"
	"github.com/user00265/signalbook/internal/callsign"
	"github.com/user00265/signalbook/internal/geo"
	"github.com/user00265/signalbook/internal/id"
	"github.com/user00265/signalbook/internal/qso"
	"github.com/user00265/signalbook/internal/store/model"
	"github.com/user00265/signalbook/internal/worker"
)

type updateMeRequest struct {
	Email           *string                `json:"email"`
	OperatorName    *string                `json:"operator_name"`
	Nickname        *string                `json:"nickname"`
	Timezone        *string                `json:"timezone"`
	ActiveCallsign  *string                `json:"active_callsign"`
	CurrentPassword string                 `json:"current_password"`
	NewPassword     string                 `json:"new_password"`
	Preferences     *model.UserPreferences `json:"preferences"`
}

type addCallsignRequest struct {
	Callsign  string     `json:"callsign"`
	IsActive  bool       `json:"is_active"`
	StartDate *time.Time `json:"start_date"`
	EndDate   *time.Time `json:"end_date"`
}

type onboardingRequest struct {
	OperatorName string `json:"operator_name"`
	Nickname     string `json:"nickname"`
	Callsign     string `json:"callsign"`
	LogbookName  string `json:"logbook_name"`
	Gridsquare   string `json:"gridsquare"`
}

type createAPIKeyRequest struct {
	Name      string     `json:"name"`
	Scopes    string     `json:"scopes"`
	ExpiresAt *time.Time `json:"expires_at"`
}

type apiKeyResponse struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Scopes     string     `json:"scopes"`
	LastUsedAt *time.Time `json:"last_used_at"`
	ExpiresAt  *time.Time `json:"expires_at"`
	CreatedAt  time.Time  `json:"created_at"`
}

type logbookRequest struct {
	Name                string  `json:"name"`
	Callsign            string  `json:"callsign"`
	IsClub              bool    `json:"is_club"`
	Description         string  `json:"description"`
	OQRSEnabled         *bool   `json:"oqrs_enabled"`
	OQRSNote            *string `json:"oqrs_note"`
	OQRSNotifyEmail     *bool   `json:"oqrs_notify_email"`
	OQRSAllowBureau     *bool   `json:"oqrs_allow_bureau"`
	OQRSAllowDirect     *bool   `json:"oqrs_allow_direct"`
	OQRSAllowElectronic *bool   `json:"oqrs_allow_electronic"`
	OQRSAutoMatch       *bool   `json:"oqrs_auto_match"`
	OQRSAutoMatchDirect *bool   `json:"oqrs_auto_match_direct"`
}

type logbookWithRole struct {
	Logbook   model.Logbook           `json:"logbook"`
	Role      string                  `json:"role"`
	Locations []model.StationLocation `json:"locations"`
	QSOCount  int64                   `json:"qso_count"`
}

type memberRequest struct {
	UserID   string `json:"user_id"`
	Username string `json:"username"`
	Role     string `json:"role"`
}

type memberResponse struct {
	ID             string    `json:"id"`
	LogbookID      string    `json:"logbook_id"`
	UserID         string    `json:"user_id"`
	Username       string    `json:"username"`
	ActiveCallsign string    `json:"active_callsign"`
	Role           string    `json:"role"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

type locationRequest struct {
	OwnerType         string   `json:"owner_type"`
	OwnerID           string   `json:"owner_id"`
	Name              string   `json:"name"`
	StationCallsign   string   `json:"station_callsign"`
	Gridsquare        string   `json:"gridsquare"`
	DXCC              int      `json:"dxcc"`
	CQZone            int      `json:"cq_zone"`
	ITUZone           int      `json:"itu_zone"`
	State             string   `json:"state"`
	County            string   `json:"county"`
	IOTA              string   `json:"iota"`
	SOTARef           string   `json:"sota_ref"`
	POTARef           string   `json:"pota_ref"`
	WWFFRef           string   `json:"wwff_ref"`
	SIG               string   `json:"sig"`
	SIGInfo           string   `json:"sig_info"`
	EQSLQTHNickname   *string  `json:"eqsl_qth_nickname"`
	PowerWatts        int      `json:"power_watts"`
	DefaultRadioID    *string  `json:"default_radio_id"`
	DefaultAntennaID  *string  `json:"default_antenna_id"`
	IsDefault         bool     `json:"is_default"`
	LogbookIDs        []string `json:"logbook_ids"`
	DefaultLogbookIDs []string `json:"default_logbook_ids"`
}

var (
	errCallsignExists = errors.New("callsign already exists")
	errLastOfficer    = errors.New("logbook must have at least one officer")
)

func toAPIKeyResponse(k model.APIKey) apiKeyResponse {
	return apiKeyResponse{
		ID:         k.ID,
		Name:       k.Name,
		Scopes:     k.Scopes,
		LastUsedAt: k.LastUsedAt,
		ExpiresAt:  k.ExpiresAt,
		CreatedAt:  k.CreatedAt,
	}
}

func (s *server) requireDB(w http.ResponseWriter) bool {
	if s.deps.DB == nil {
		writeError(w, http.StatusServiceUnavailable, "database is not configured")
		return false
	}
	return true
}

func (s *server) requireLogbookMember(w http.ResponseWriter, r *http.Request, logbookID string) (string, string, bool) {
	if !s.requireDB(w) {
		return "", "", false
	}
	userID, ok := userIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return "", "", false
	}

	var member model.LogbookMember
	err := s.deps.DB.WithContext(r.Context()).
		Where("logbook_id = ? AND user_id = ?", logbookID, userID).
		First(&member).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeError(w, http.StatusNotFound, "logbook not found")
			return "", "", false
		}
		s.deps.Logger.ErrorContext(r.Context(), "failed to look up logbook membership", "logbook_id", logbookID, "user_id", userID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to check logbook permissions")
		return "", "", false
	}

	return userID, member.Role, true
}

func (s *server) requireLogbookRole(w http.ResponseWriter, r *http.Request, logbookID, action string) (string, string, bool) {
	userID, role, ok := s.requireLogbookMember(w, r, logbookID)
	if !ok {
		return "", "", false
	}
	if !authz.Can(role, action) {
		writeError(w, http.StatusForbidden, "insufficient permissions")
		return "", "", false
	}
	return userID, role, true
}

func (s *server) loadAccessibleLogbooks(r *http.Request, userID string) ([]logbookWithRole, error) {
	ctx := r.Context()

	var members []model.LogbookMember
	if err := s.deps.DB.WithContext(ctx).Where("user_id = ?", userID).Find(&members).Error; err != nil {
		return nil, err
	}
	if len(members) == 0 {
		return make([]logbookWithRole, 0), nil
	}

	logbookIDs := make([]string, 0, len(members))
	roleByLogbook := make(map[string]string, len(members))
	for _, m := range members {
		logbookIDs = append(logbookIDs, m.LogbookID)
		roleByLogbook[m.LogbookID] = m.Role
	}

	var logbooks []model.Logbook
	if err := s.deps.DB.WithContext(ctx).
		Where("id IN ?", logbookIDs).
		Order("created_at ASC").
		Find(&logbooks).Error; err != nil {
		return nil, err
	}

	var links []model.LogbookStationLocation
	if err := s.deps.DB.WithContext(ctx).
		Where("logbook_id IN ?", logbookIDs).
		Order("is_default DESC, created_at ASC").
		Find(&links).Error; err != nil {
		return nil, err
	}

	locIDSet := make(map[string]struct{}, len(links))
	locIDs := make([]string, 0, len(links))
	logbookIDsByLoc := make(map[string][]string, len(links))
	defaultLBIDsByLoc := make(map[string][]string, len(links))
	for _, lk := range links {
		if _, seen := locIDSet[lk.StationLocationID]; !seen {
			locIDSet[lk.StationLocationID] = struct{}{}
			locIDs = append(locIDs, lk.StationLocationID)
		}
		logbookIDsByLoc[lk.StationLocationID] = append(logbookIDsByLoc[lk.StationLocationID], lk.LogbookID)
		if lk.IsDefault {
			defaultLBIDsByLoc[lk.StationLocationID] = append(defaultLBIDsByLoc[lk.StationLocationID], lk.LogbookID)
		}
	}

	locByID := make(map[string]model.StationLocation, len(locIDs))
	if len(locIDs) > 0 {
		var locations []model.StationLocation
		if err := s.deps.DB.WithContext(ctx).
			Where("id IN ?", locIDs).
			Order("name ASC").
			Find(&locations).Error; err != nil {
			return nil, err
		}
		for _, loc := range locations {
			loc.LogbookIDs = logbookIDsByLoc[loc.ID]
			loc.DefaultLogbookIDs = defaultLBIDsByLoc[loc.ID]
			locByID[loc.ID] = loc
		}
	}

	locsByLogbook := make(map[string][]model.StationLocation, len(logbooks))
	for _, lk := range links {
		loc, ok := locByID[lk.StationLocationID]
		if !ok {
			continue
		}
		locCopy := loc
		locCopy.IsDefault = lk.IsDefault
		locsByLogbook[lk.LogbookID] = append(locsByLogbook[lk.LogbookID], locCopy)
	}

	var qsoCountRows []struct {
		LogbookID string
		Count     int64
	}
	if err := s.deps.DB.WithContext(ctx).
		Model(&model.QSO{}).
		Select("logbook_id, COUNT(*) AS count").
		Where("logbook_id IN ?", logbookIDs).
		Group("logbook_id").
		Scan(&qsoCountRows).Error; err != nil {
		return nil, err
	}
	qsoCountByLogbook := make(map[string]int64, len(qsoCountRows))
	for _, row := range qsoCountRows {
		qsoCountByLogbook[row.LogbookID] = row.Count
	}

	result := make([]logbookWithRole, 0, len(logbooks))
	for _, lb := range logbooks {
		locs := locsByLogbook[lb.ID]
		if locs == nil {
			locs = make([]model.StationLocation, 0)
		}
		result = append(result, logbookWithRole{
			Logbook:   lb,
			Role:      roleByLogbook[lb.ID],
			Locations: locs,
			QSOCount:  qsoCountByLogbook[lb.ID],
		})
	}
	return result, nil
}

func (s *server) loadAccessibleStationCallsigns(
	ctx context.Context,
	callsigns []model.UserCallsign,
	logbooks []logbookWithRole,
) ([]string, error) {
	seen := make(map[string]struct{})
	add := func(raw string) {
		c := strings.ToUpper(strings.TrimSpace(raw))
		if c != "" {
			seen[c] = struct{}{}
		}
	}

	for _, uc := range callsigns {
		add(uc.Callsign)
	}

	lbIDs := make([]string, 0, len(logbooks))
	for _, entry := range logbooks {
		lbIDs = append(lbIDs, entry.Logbook.ID)
		add(entry.Logbook.Callsign)
		for _, loc := range entry.Locations {
			add(loc.StationCallsign)
		}
	}

	if len(lbIDs) > 0 {
		var distinctCalls []string
		if err := s.deps.DB.WithContext(ctx).
			Model(&model.QSO{}).
			Distinct("station_callsign").
			Where("logbook_id IN ? AND station_callsign <> ''", lbIDs).
			Pluck("station_callsign", &distinctCalls).Error; err != nil {
			return nil, err
		}
		for _, c := range distinctCalls {
			add(c)
		}
	}

	out := make([]string, 0, len(seen))
	for c := range seen {
		out = append(out, c)
	}
	sort.Strings(out)
	return out, nil
}

func (s *server) handleGetMe(w http.ResponseWriter, r *http.Request) {
	appCfg, _ := s.settingsService().Load(r.Context())
	contests, _ := s.settingsService().ListContests(r.Context())
	allModes, _ := s.settingsService().ListModes(r.Context())
	enabledModes := make([]string, 0, len(allModes))
	seenModes := make(map[string]struct{}, len(allModes))
	for _, m := range allModes {
		if !m.Enabled {
			continue
		}
		label := m.Mode
		if m.Submode != "" {
			label = m.Submode
		}
		if label == "" {
			continue
		}
		if _, dup := seenModes[label]; dup {
			continue
		}
		seenModes[label] = struct{}{}
		enabledModes = append(enabledModes, label)
	}
	tiles := s.mapTileConfig(r.Context())
	tileURL := tiles.URL
	attribution := tiles.Attribution
	subdomains := tiles.Subdomains
	appDefaults := map[string]any{
		"default_palette":          appCfg.DefaultPalette,
		"default_units":            appCfg.DefaultUnits,
		"default_date_format":      appCfg.DefaultDateFormat,
		"callbook_order":           appCfg.CallbookOrder,
		"show_dashboard_map":       appCfg.ShowDashboardMap,
		"enable_dcl":               appCfg.EnableDCL,
		"enable_club_stations":     appCfg.EnableClubStations,
		"enable_oqrs":              appCfg.EnableOQRS,
		"enable_eqsl_massdownload": appCfg.EnableEQSLMassDownload,
		"enable_public_maps":       appCfg.EnablePublicMaps,
		"enable_version_check":     appCfg.EnableVersionCheck,
		"local_auth_enabled":       appCfg.LocalAuthEnabled,
	}
	if s.deps.DB == nil {
		warning := s.proxyGuard.UntrustedProxySeen() || UntrustedProxyWarning(r.Context())
		writeJSON(w, http.StatusOK, map[string]any{
			"demo_mode":               true,
			"version":                 s.deps.Version,
			"user":                    demoOperatorProfile("demo", "KF0ACN", "kf0acn@example.org", "UTC"),
			"preferences":             model.UserPreferences{},
			"app_defaults":            appDefaults,
			"enabled_modes":           enabledModes,
			"contests":                contests,
			"callsigns":               demoCallsigns(),
			"station_callsigns":       []string{"KF0ACN", "W0NE"},
			"logbooks":                demoLogbooksWithLocations(),
			"station_locations":       demoStationLocations(),
			"active_logbook_id":       demoActiveLogbookID,
			"active_location_id":      demoStationLocationID,
			"untrusted_proxy_warning": warning,
			"docs_url":                reverseProxyDocsPath,
			"map_tile_url":            tileURL,
			"map_attribution":         attribution,
			"map_subdomains":          subdomains,
		})
		return
	}
	userID, ok := userIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}

	var user model.User
	if err := s.deps.DB.WithContext(r.Context()).Where("id = ?", userID).First(&user).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeError(w, http.StatusUnauthorized, "user not found")
			return
		}
		s.deps.Logger.ErrorContext(r.Context(), "failed to load user profile", "user_id", userID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to load profile")
		return
	}

	var callsigns []model.UserCallsign
	if err := s.deps.DB.WithContext(r.Context()).
		Where("user_id = ?", userID).
		Order("is_active DESC, created_at ASC").
		Find(&callsigns).Error; err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to load user callsigns", "user_id", userID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to load callsigns")
		return
	}
	if callsigns == nil {
		callsigns = make([]model.UserCallsign, 0)
	}

	logbooks, err := s.loadAccessibleLogbooks(r, userID)
	if err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to load user logbooks", "user_id", userID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to load logbooks")
		return
	}

	stationCallsigns, err := s.loadAccessibleStationCallsigns(r.Context(), callsigns, logbooks)
	if err != nil {
		s.deps.Logger.WarnContext(r.Context(), "failed to load distinct station callsigns", "user_id", userID, "error", err)
		stationCallsigns = make([]string, 0)
	}

	warning := s.proxyGuard.UntrustedProxySeen() || UntrustedProxyWarning(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"user":                    toUserProfile(user),
		"preferences":             model.ParseUserPreferences(user.PreferencesJSON),
		"app_defaults":            appDefaults,
		"enabled_modes":           enabledModes,
		"contests":                contests,
		"callsigns":               callsigns,
		"station_callsigns":       stationCallsigns,
		"logbooks":                logbooks,
		"untrusted_proxy_warning": warning,
		"docs_url":                reverseProxyDocsPath,
		"map_tile_url":            tileURL,
		"map_attribution":         attribution,
		"map_subdomains":          subdomains,
	})
}

func (s *server) handleUpdateMe(w http.ResponseWriter, r *http.Request) {
	if s.deps.DB == nil {
		var req updateMeRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid request body")
			return
		}
		activeCall := "KF0ACN"
		if req.ActiveCallsign != nil {
			if c := callsign.ParseCallsign(*req.ActiveCallsign).Normalized; c != "" {
				activeCall = c
			}
		}
		email := "kf0acn@example.org"
		if req.Email != nil && strings.TrimSpace(*req.Email) != "" {
			email = strings.TrimSpace(*req.Email)
		}
		tz := "UTC"
		if req.Timezone != nil && strings.TrimSpace(*req.Timezone) != "" {
			tz = strings.TrimSpace(*req.Timezone)
		}
		prefs := model.UserPreferences{}
		if req.Preferences != nil {
			prefs = *req.Preferences
		}
		profile := demoOperatorProfile("demo", activeCall, email, tz)
		if req.OperatorName != nil {
			profile.OperatorName = strings.TrimSpace(*req.OperatorName)
		}
		if req.Nickname != nil {
			profile.Nickname = strings.TrimSpace(*req.Nickname)
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"user":        profile,
			"preferences": prefs,
		})
		return
	}
	userID, ok := userIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}

	var req updateMeRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	var user model.User
	if err := s.deps.DB.WithContext(r.Context()).Where("id = ?", userID).First(&user).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeError(w, http.StatusUnauthorized, "user not found")
			return
		}
		s.deps.Logger.ErrorContext(r.Context(), "failed to load user for update", "user_id", userID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to load profile")
		return
	}

	if req.Email != nil {
		email := strings.TrimSpace(*req.Email)
		if email == "" {
			writeError(w, http.StatusBadRequest, "email cannot be empty")
			return
		}
		bidx, err := s.computeEmailBlindIndex(r.Context(), email)
		if err != nil {
			s.deps.Logger.ErrorContext(r.Context(), "failed to compute email blind index", "user_id", userID, "error", err)
			writeError(w, http.StatusInternalServerError, "failed to update profile")
			return
		}
		user.Email = email
		user.EmailBlindIndex = bidx
	}

	if req.OperatorName != nil {
		name := strings.TrimSpace(*req.OperatorName)
		if utf8.RuneCountInString(name) > 128 {
			writeError(w, http.StatusBadRequest, "operator_name must be 128 characters or fewer")
			return
		}
		user.OperatorName = name
	}

	if req.Nickname != nil {
		nick := strings.TrimSpace(*req.Nickname)
		if utf8.RuneCountInString(nick) > 64 {
			writeError(w, http.StatusBadRequest, "nickname must be 64 characters or fewer")
			return
		}
		user.Nickname = nick
	}

	if req.Preferences != nil {
		rawPrefs, err := json.Marshal(req.Preferences)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid preferences payload")
			return
		}
		user.PreferencesJSON = string(rawPrefs)
	}

	if req.Timezone != nil {
		tz := strings.TrimSpace(*req.Timezone)
		if tz == "" {
			tz = "UTC"
		}
		if _, err := time.LoadLocation(tz); err != nil {
			writeError(w, http.StatusBadRequest, "invalid timezone")
			return
		}
		user.Timezone = tz
	}

	if req.NewPassword != "" {
		if req.CurrentPassword == "" {
			writeError(w, http.StatusBadRequest, "current_password is required to change password")
			return
		}
		matched, err := auth.VerifyPassword(req.CurrentPassword, user.PasswordHash)
		if err != nil {
			s.deps.Logger.ErrorContext(r.Context(), "failed to verify current password", "user_id", userID, "error", err)
			writeError(w, http.StatusInternalServerError, "failed to verify password")
			return
		}
		if !matched {
			writeError(w, http.StatusUnauthorized, "current password is incorrect")
			return
		}
		newHash, err := auth.HashPassword(req.NewPassword)
		if err != nil {
			if errors.Is(err, auth.ErrPasswordTooShort) {
				writeError(w, http.StatusBadRequest, "password must be at least 8 characters")
				return
			}
			s.deps.Logger.ErrorContext(r.Context(), "failed to hash new password", "user_id", userID, "error", err)
			writeError(w, http.StatusInternalServerError, "failed to update password")
			return
		}
		user.PasswordHash = newHash
	}

	var newActiveCallsign string
	if req.ActiveCallsign != nil {
		callsign := callsign.ParseCallsign(*req.ActiveCallsign).Normalized
		if callsign == "" {
			writeError(w, http.StatusBadRequest, "active_callsign cannot be empty")
			return
		}
		newActiveCallsign = callsign
		user.ActiveCallsign = callsign
	}

	user.UpdatedAt = time.Now().UTC()
	err := s.deps.DB.WithContext(r.Context()).Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(&user).Error; err != nil {
			return err
		}
		if newActiveCallsign != "" {
			if err := activateUserCallsignTx(tx, user.ID, newActiveCallsign, nil, nil); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to save user profile", "user_id", userID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to update profile")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"user":        toUserProfile(user),
		"preferences": model.ParseUserPreferences(user.PreferencesJSON),
	})
}

func (s *server) handleAddCallsign(w http.ResponseWriter, r *http.Request) {
	if !s.requireDB(w) {
		return
	}
	userID, ok := userIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}

	var req addCallsignRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	callsign := callsign.ParseCallsign(req.Callsign).Normalized
	if callsign == "" {
		writeError(w, http.StatusBadRequest, "callsign is required")
		return
	}

	created := false
	err := s.deps.DB.WithContext(r.Context()).Transaction(func(tx *gorm.DB) error {
		var existing model.UserCallsign
		err := tx.Where("user_id = ? AND callsign = ?", userID, callsign).First(&existing).Error
		exists := err == nil
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}

		if req.IsActive {
			if err := activateUserCallsignTx(tx, userID, callsign, req.StartDate, req.EndDate); err != nil {
				return err
			}
			var user model.User
			if err := tx.Where("id = ?", userID).First(&user).Error; err != nil {
				return err
			}
			user.ActiveCallsign = callsign
			user.UpdatedAt = time.Now().UTC()
			if err := tx.Save(&user).Error; err != nil {
				return err
			}
			created = !exists
			return nil
		}

		if exists {
			return errCallsignExists
		}

		newID, err := id.New()
		if err != nil {
			return err
		}
		uc := model.UserCallsign{
			ID:        newID,
			UserID:    userID,
			Callsign:  callsign,
			IsActive:  false,
			StartDate: req.StartDate,
			EndDate:   req.EndDate,
			CreatedAt: time.Now().UTC(),
		}
		created = true
		return tx.Create(&uc).Error
	})
	if err != nil {
		if errors.Is(err, errCallsignExists) {
			writeError(w, http.StatusConflict, "callsign already exists on this account")
			return
		}
		s.deps.Logger.ErrorContext(r.Context(), "failed to add user callsign", "user_id", userID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to save callsign")
		return
	}

	var callsigns []model.UserCallsign
	if err := s.deps.DB.WithContext(r.Context()).
		Where("user_id = ?", userID).
		Order("is_active DESC, created_at ASC").
		Find(&callsigns).Error; err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to reload user callsigns", "user_id", userID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to load callsigns")
		return
	}

	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	writeJSON(w, status, map[string]any{
		"callsigns": callsigns,
	})
}

func (s *server) handleUpdateCallsign(w http.ResponseWriter, r *http.Request) {
	if !s.requireDB(w) {
		return
	}
	userID, ok := userIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}

	callsignID := strings.TrimSpace(chi.URLParam(r, "id"))
	if callsignID == "" {
		writeError(w, http.StatusBadRequest, "callsign ID is required")
		return
	}

	var req addCallsignRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	callsign := callsign.ParseCallsign(req.Callsign).Normalized
	if callsign == "" {
		writeError(w, http.StatusBadRequest, "callsign is required")
		return
	}

	var activeCall string
	err := s.deps.DB.WithContext(r.Context()).Transaction(func(tx *gorm.DB) error {
		var uc model.UserCallsign
		if err := tx.Where("id = ? AND user_id = ?", callsignID, userID).First(&uc).Error; err != nil {
			return err
		}

		var dupCount int64
		if err := tx.Model(&model.UserCallsign{}).
			Where("user_id = ? AND callsign = ? AND id <> ?", userID, callsign, callsignID).
			Count(&dupCount).Error; err != nil {
			return err
		}
		if dupCount > 0 {
			return errCallsignExists
		}

		uc.Callsign = callsign
		if req.StartDate != nil {
			uc.StartDate = req.StartDate
		}
		if req.EndDate != nil {
			uc.EndDate = req.EndDate
		}
		if err := tx.Save(&uc).Error; err != nil {
			return err
		}

		var user model.User
		if err := tx.Where("id = ?", userID).First(&user).Error; err != nil {
			return err
		}
		if uc.IsActive {
			user.ActiveCallsign = callsign
			user.UpdatedAt = time.Now().UTC()
			if err := tx.Save(&user).Error; err != nil {
				return err
			}
		}
		activeCall = user.ActiveCallsign
		return nil
	})
	if err != nil {
		switch {
		case errors.Is(err, gorm.ErrRecordNotFound):
			writeError(w, http.StatusNotFound, "callsign not found")
		case errors.Is(err, errCallsignExists):
			writeError(w, http.StatusConflict, "callsign already exists on this account")
		default:
			s.deps.Logger.ErrorContext(r.Context(), "failed to update user callsign", "user_id", userID, "callsign_id", callsignID, "error", err)
			writeError(w, http.StatusInternalServerError, "failed to update callsign")
		}
		return
	}

	var callsigns []model.UserCallsign
	if err := s.deps.DB.WithContext(r.Context()).
		Where("user_id = ?", userID).
		Order("is_active DESC, created_at ASC").
		Find(&callsigns).Error; err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to reload user callsigns", "user_id", userID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to load callsigns")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"callsigns":       callsigns,
		"active_callsign": activeCall,
	})
}

var errLastActiveCallsign = errors.New("cannot delete your only active callsign; edit it or add another callsign first")

func (s *server) handleDeleteCallsign(w http.ResponseWriter, r *http.Request) {
	if !s.requireDB(w) {
		return
	}
	userID, ok := userIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}

	callsignID := strings.TrimSpace(chi.URLParam(r, "id"))
	if callsignID == "" {
		writeError(w, http.StatusBadRequest, "callsign ID is required")
		return
	}

	var activeCall string
	err := s.deps.DB.WithContext(r.Context()).Transaction(func(tx *gorm.DB) error {
		var uc model.UserCallsign
		if err := tx.Where("id = ? AND user_id = ?", callsignID, userID).First(&uc).Error; err != nil {
			return err
		}

		if uc.IsActive {
			var fallback model.UserCallsign
			err := tx.Where("user_id = ? AND id <> ?", userID, callsignID).
				Order("created_at DESC").
				First(&fallback).Error
			if err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) {
					return errLastActiveCallsign
				}
				return err
			}
			if err := tx.Model(&model.UserCallsign{}).
				Where("id = ?", fallback.ID).
				Update("is_active", true).Error; err != nil {
				return err
			}
			var user model.User
			if err := tx.Where("id = ?", userID).First(&user).Error; err != nil {
				return err
			}
			user.ActiveCallsign = fallback.Callsign
			user.UpdatedAt = time.Now().UTC()
			if err := tx.Save(&user).Error; err != nil {
				return err
			}
			activeCall = fallback.Callsign
		} else {
			var user model.User
			if err := tx.Where("id = ?", userID).First(&user).Error; err == nil {
				activeCall = user.ActiveCallsign
			}
		}

		return tx.Delete(&uc).Error
	})
	if err != nil {
		switch {
		case errors.Is(err, gorm.ErrRecordNotFound):
			writeError(w, http.StatusNotFound, "callsign not found")
		case errors.Is(err, errLastActiveCallsign):
			writeError(w, http.StatusBadRequest, errLastActiveCallsign.Error())
		default:
			s.deps.Logger.ErrorContext(r.Context(), "failed to delete user callsign", "user_id", userID, "callsign_id", callsignID, "error", err)
			writeError(w, http.StatusInternalServerError, "failed to delete callsign")
		}
		return
	}

	var callsigns []model.UserCallsign
	if err := s.deps.DB.WithContext(r.Context()).
		Where("user_id = ?", userID).
		Order("is_active DESC, created_at ASC").
		Find(&callsigns).Error; err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to reload user callsigns", "user_id", userID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to load callsigns")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"callsigns":       callsigns,
		"active_callsign": activeCall,
		"deleted":         true,
	})
}

func (s *server) handleCompleteOnboarding(w http.ResponseWriter, r *http.Request) {
	if !s.requireDB(w) {
		return
	}
	userID, ok := userIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}

	var req onboardingRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	operatorName := strings.TrimSpace(req.OperatorName)
	if utf8.RuneCountInString(operatorName) > 128 {
		writeError(w, http.StatusBadRequest, "operator_name must be 128 characters or fewer")
		return
	}

	nickname := strings.TrimSpace(req.Nickname)
	if utf8.RuneCountInString(nickname) > 64 {
		writeError(w, http.StatusBadRequest, "nickname must be 64 characters or fewer")
		return
	}

	parsedCall := callsign.ParseCallsign(req.Callsign)
	if parsedCall.Normalized == "" || !callsign.IsValidCallsign(parsedCall.Normalized) {
		writeError(w, http.StatusBadRequest, "enter a valid amateur radio callsign")
		return
	}
	callsign := parsedCall.Normalized

	grid := strings.ToUpper(strings.TrimSpace(req.Gridsquare))
	if grid != "" {
		if _, _, ok := geo.GridToLatLon(grid); !ok {
			writeError(w, http.StatusBadRequest, "gridsquare must be a valid 4- or 6-character Maidenhead locator")
			return
		}
	}

	logbookName := strings.TrimSpace(req.LogbookName)
	if logbookName == "" {
		logbookName = defaultLogbookName
	}

	var logbookID string
	now := time.Now().UTC()
	err := s.deps.DB.WithContext(r.Context()).Transaction(func(tx *gorm.DB) error {
		var user model.User
		if err := tx.Where("id = ?", userID).First(&user).Error; err != nil {
			return err
		}

		user.OperatorName = operatorName
		user.Nickname = nickname
		user.ActiveCallsign = callsign
		user.UpdatedAt = now
		if err := tx.Save(&user).Error; err != nil {
			return err
		}

		if err := activateUserCallsignTx(tx, user.ID, callsign, nil, nil); err != nil {
			return err
		}

		var memberCount int64
		if err := tx.Model(&model.LogbookMember{}).Where("user_id = ?", user.ID).Count(&memberCount).Error; err != nil {
			return err
		}
		if memberCount == 0 {
			lbID, err := id.New()
			if err != nil {
				return err
			}
			memberID, err := id.New()
			if err != nil {
				return err
			}
			locID, err := id.New()
			if err != nil {
				return err
			}

			lb := model.Logbook{
				ID:                  lbID,
				Name:                logbookName,
				Callsign:            callsign,
				IsClub:              false,
				OQRSNotifyEmail:     true,
				OQRSAllowBureau:     true,
				OQRSAllowDirect:     true,
				OQRSAllowElectronic: false,
				OQRSAutoMatch:       true,
				OQRSAutoMatchDirect: true,
				CreatedBy:           user.ID,
				CreatedAt:           now,
				UpdatedAt:           now,
			}
			if err := tx.Select("*").Create(&lb).Error; err != nil {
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
				ID:              locID,
				LogbookID:       lb.ID,
				OwnerType:       "user",
				OwnerID:         userID,
				Name:            "Home QTH",
				StationCallsign: callsign,
				Gridsquare:      grid,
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
			if err := tx.Create(&model.LogbookStationLocation{
				ID:                linkID,
				LogbookID:         lb.ID,
				StationLocationID: loc.ID,
				IsDefault:         true,
				CreatedAt:         now,
			}).Error; err != nil {
				return err
			}
			logbookID = lb.ID
		}
		return nil
	})
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeError(w, http.StatusNotFound, "user not found")
			return
		}
		s.deps.Logger.ErrorContext(r.Context(), "failed to complete operator callsign onboarding", "user_id", userID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to save callsign")
		return
	}

	s.deps.Logger.InfoContext(r.Context(), "completed operator callsign onboarding", "user_id", userID, "callsign", callsign)
	writeJSON(w, http.StatusOK, map[string]any{
		"operator_name":   operatorName,
		"nickname":        nickname,
		"active_callsign": callsign,
		"logbook_id":      logbookID,
	})
}

func activateUserCallsignTx(tx *gorm.DB, userID, callsign string, startDate, endDate *time.Time) error {
	if err := tx.Model(&model.UserCallsign{}).
		Where("user_id = ?", userID).
		Update("is_active", false).Error; err != nil {
		return err
	}

	var existing model.UserCallsign
	err := tx.Where("user_id = ? AND callsign = ?", userID, callsign).First(&existing).Error
	if err == nil {
		existing.IsActive = true
		if startDate != nil {
			existing.StartDate = startDate
		}
		if endDate != nil {
			existing.EndDate = endDate
		}
		return tx.Save(&existing).Error
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}

	newID, err := id.New()
	if err != nil {
		return err
	}
	uc := model.UserCallsign{
		ID:        newID,
		UserID:    userID,
		Callsign:  callsign,
		IsActive:  true,
		StartDate: startDate,
		EndDate:   endDate,
		CreatedAt: time.Now().UTC(),
	}
	return tx.Create(&uc).Error
}

func (s *server) handleListAPIKeys(w http.ResponseWriter, r *http.Request) {
	if s.deps.DB == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"api_keys": make([]apiKeyResponse, 0),
		})
		return
	}
	userID, ok := userIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}

	var keys []model.APIKey
	if err := s.deps.DB.WithContext(r.Context()).
		Where("user_id = ?", userID).
		Order("created_at DESC").
		Find(&keys).Error; err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to list API keys", "user_id", userID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to load API keys")
		return
	}

	resp := make([]apiKeyResponse, 0, len(keys))
	for _, k := range keys {
		resp = append(resp, toAPIKeyResponse(k))
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"api_keys": resp,
	})
}

func (s *server) validatePersonalLogbookIDs(ctx context.Context, userID string, requestedIDs []string) ([]string, string, error) {
	clean := make([]string, 0, len(requestedIDs))
	seen := make(map[string]struct{}, len(requestedIDs))
	for _, raw := range requestedIDs {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		if _, dup := seen[trimmed]; dup {
			continue
		}
		seen[trimmed] = struct{}{}
		clean = append(clean, trimmed)
	}
	if len(clean) == 0 {
		return clean, "", nil
	}

	var lbs []model.Logbook
	if err := s.deps.DB.WithContext(ctx).Where("id IN ?", clean).Find(&lbs).Error; err != nil {
		return nil, "", err
	}
	lbMap := make(map[string]model.Logbook, len(lbs))
	for _, lb := range lbs {
		lbMap[lb.ID] = lb
	}

	var members []model.LogbookMember
	if err := s.deps.DB.WithContext(ctx).
		Where("user_id = ? AND logbook_id IN ?", userID, clean).
		Find(&members).Error; err != nil {
		return nil, "", err
	}
	roleMap := make(map[string]string, len(members))
	for _, m := range members {
		roleMap[m.LogbookID] = m.Role
	}

	for _, idStr := range clean {
		target, exists := lbMap[idStr]
		if !exists {
			return nil, "one or more selected logbooks were not found", nil
		}
		if target.IsClub {
			return nil, "personal station locations cannot be linked to club logbooks", nil
		}
		if !authz.Can(roleMap[idStr], authz.ActionManageLocations) {
			return nil, "insufficient permissions on one or more selected logbooks", nil
		}
	}
	return clean, "", nil
}

func (s *server) handleCreateTopLevelLocation(w http.ResponseWriter, r *http.Request) {
	userID, ok := userIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}

	var req locationRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	name := strings.TrimSpace(req.Name)
	stationCall := callsign.ParseCallsign(req.StationCallsign).Normalized
	if name == "" || stationCall == "" {
		writeError(w, http.StatusBadRequest, "name and station_callsign are required")
		return
	}

	ownerType := strings.TrimSpace(req.OwnerType)
	if ownerType == "" {
		ownerType = "user"
	}
	ownerID := userID
	var primaryLB model.Logbook
	var targetLBIDs []string

	switch ownerType {
	case "logbook":
		clubLBID := strings.TrimSpace(req.OwnerID)
		if clubLBID == "" {
			writeError(w, http.StatusBadRequest, "owner_id is required for a club station location")
			return
		}
		if _, _, allowed := s.requireLogbookRole(w, r, clubLBID, authz.ActionManageLocations); !allowed {
			return
		}
		if err := s.deps.DB.WithContext(r.Context()).Where("id = ?", clubLBID).First(&primaryLB).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				writeError(w, http.StatusNotFound, "club logbook not found")
				return
			}
			s.deps.Logger.ErrorContext(r.Context(), "failed to load club logbook", "logbook_id", clubLBID, "error", err)
			writeError(w, http.StatusInternalServerError, "failed to load club logbook")
			return
		}
		if !primaryLB.IsClub {
			writeError(w, http.StatusBadRequest, "logbook-owned station locations must belong to a club logbook")
			return
		}
		ownerID = primaryLB.ID
		targetLBIDs = []string{primaryLB.ID}
	case "user":
		cleanIDs, validationErr, err := s.validatePersonalLogbookIDs(r.Context(), userID, req.LogbookIDs)
		if err != nil {
			s.deps.Logger.ErrorContext(r.Context(), "failed to validate linked logbooks", "user_id", userID, "error", err)
			writeError(w, http.StatusInternalServerError, "failed to validate linked logbooks")
			return
		}
		if validationErr != "" {
			writeError(w, http.StatusBadRequest, validationErr)
			return
		}
		targetLBIDs = cleanIDs
	default:
		writeError(w, http.StatusBadRequest, "owner_type must be user or logbook")
		return
	}

	defaultRadioID := normalizeOptionalID(req.DefaultRadioID)
	defaultAntennaID := normalizeOptionalID(req.DefaultAntennaID)
	if defaultRadioID != nil || defaultAntennaID != nil {
		validationErr, err := s.validateLocationEquipmentDefaults(r.Context(), primaryLB, userID, defaultRadioID, defaultAntennaID)
		if err != nil {
			s.deps.Logger.ErrorContext(r.Context(), "failed to validate station location equipment defaults", "user_id", userID, "error", err)
			writeError(w, http.StatusInternalServerError, "failed to validate equipment defaults")
			return
		}
		if validationErr != "" {
			writeError(w, http.StatusBadRequest, validationErr)
			return
		}
	}

	locID, err := id.New()
	if err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to generate station location id", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to generate station location ID")
		return
	}

	defaultSet := make(map[string]bool, len(req.DefaultLogbookIDs))
	for _, idStr := range req.DefaultLogbookIDs {
		defaultSet[strings.TrimSpace(idStr)] = true
	}
	if ownerType == "logbook" && req.IsDefault {
		defaultSet[ownerID] = true
	}

	primaryLBID := ""
	if len(targetLBIDs) > 0 {
		primaryLBID = targetLBIDs[0]
	}

	now := time.Now().UTC()
	loc := model.StationLocation{
		ID:               locID,
		LogbookID:        primaryLBID,
		OwnerType:        ownerType,
		OwnerID:          ownerID,
		Name:             name,
		StationCallsign:  stationCall,
		Gridsquare:       strings.TrimSpace(req.Gridsquare),
		DXCC:             req.DXCC,
		CQZone:           req.CQZone,
		ITUZone:          req.ITUZone,
		State:            strings.TrimSpace(req.State),
		County:           strings.TrimSpace(req.County),
		IOTA:             strings.TrimSpace(req.IOTA),
		SOTARef:          strings.TrimSpace(req.SOTARef),
		POTARef:          strings.TrimSpace(req.POTARef),
		WWFFRef:          strings.TrimSpace(req.WWFFRef),
		SIG:              strings.TrimSpace(req.SIG),
		SIGInfo:          strings.TrimSpace(req.SIGInfo),
		PowerWatts:       req.PowerWatts,
		DefaultRadioID:   defaultRadioID,
		DefaultAntennaID: defaultAntennaID,
		IsDefault:        primaryLBID != "" && defaultSet[primaryLBID],
		CreatedAt:        now,
		UpdatedAt:        now,
	}
	if req.EQSLQTHNickname != nil {
		loc.EQSLQTHNickname = strings.TrimSpace(*req.EQSLQTHNickname)
	}

	err = s.deps.DB.WithContext(r.Context()).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&loc).Error; err != nil {
			return err
		}
		return syncLocationLogbookLinks(tx, loc.ID, targetLBIDs, defaultSet, now)
	})
	if err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to create station location", "user_id", userID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to create station location")
		return
	}

	locsSlice := []model.StationLocation{loc}
	_ = s.enrichLocationsWithLinks(r.Context(), locsSlice, "")
	writeJSON(w, http.StatusCreated, map[string]any{
		"location": locsSlice[0],
	})
}

func (s *server) handleUpdateTopLevelLocation(w http.ResponseWriter, r *http.Request) {
	userID, ok := userIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}

	locID := strings.TrimSpace(chi.URLParam(r, "locId"))
	if locID == "" {
		writeError(w, http.StatusBadRequest, "location ID is required")
		return
	}

	var req locationRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	var loc model.StationLocation
	if err := s.deps.DB.WithContext(r.Context()).Where("id = ?", locID).First(&loc).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeError(w, http.StatusNotFound, "station location not found")
			return
		}
		s.deps.Logger.ErrorContext(r.Context(), "failed to load station location", "location_id", locID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to load station location")
		return
	}

	var primaryLB model.Logbook
	var targetLBIDs []string
	if loc.OwnerType == "logbook" {
		clubOwnerID := strings.TrimSpace(loc.OwnerID)
		if _, _, allowed := s.requireLogbookRole(w, r, clubOwnerID, authz.ActionManageLocations); !allowed {
			return
		}
		if err := s.deps.DB.WithContext(r.Context()).Where("id = ?", clubOwnerID).First(&primaryLB).Error; err != nil {
			s.deps.Logger.ErrorContext(r.Context(), "failed to load club logbook for location update", "logbook_id", clubOwnerID, "error", err)
			writeError(w, http.StatusInternalServerError, "failed to load club logbook")
			return
		}
		targetLBIDs = []string{primaryLB.ID}
	} else {
		if strings.TrimSpace(loc.OwnerID) != userID {
			writeError(w, http.StatusForbidden, "you do not own this station location")
			return
		}
		cleanIDs, validationErr, err := s.validatePersonalLogbookIDs(r.Context(), userID, req.LogbookIDs)
		if err != nil {
			s.deps.Logger.ErrorContext(r.Context(), "failed to validate linked logbooks for location update", "location_id", locID, "error", err)
			writeError(w, http.StatusInternalServerError, "failed to validate linked logbooks")
			return
		}
		if validationErr != "" {
			writeError(w, http.StatusBadRequest, validationErr)
			return
		}
		targetLBIDs = cleanIDs
	}

	defaultRadioID := normalizeOptionalID(req.DefaultRadioID)
	defaultAntennaID := normalizeOptionalID(req.DefaultAntennaID)
	if defaultRadioID != nil || defaultAntennaID != nil {
		validationErr, err := s.validateLocationEquipmentDefaults(r.Context(), primaryLB, userID, defaultRadioID, defaultAntennaID)
		if err != nil {
			s.deps.Logger.ErrorContext(r.Context(), "failed to validate station location equipment defaults", "location_id", locID, "error", err)
			writeError(w, http.StatusInternalServerError, "failed to validate equipment defaults")
			return
		}
		if validationErr != "" {
			writeError(w, http.StatusBadRequest, validationErr)
			return
		}
	}

	if name := strings.TrimSpace(req.Name); name != "" {
		loc.Name = name
	}
	if call := callsign.ParseCallsign(req.StationCallsign).Normalized; call != "" {
		loc.StationCallsign = call
	}
	loc.Gridsquare = strings.TrimSpace(req.Gridsquare)
	loc.DXCC = req.DXCC
	loc.CQZone = req.CQZone
	loc.ITUZone = req.ITUZone
	loc.State = strings.TrimSpace(req.State)
	loc.County = strings.TrimSpace(req.County)
	loc.IOTA = strings.TrimSpace(req.IOTA)
	loc.SOTARef = strings.TrimSpace(req.SOTARef)
	loc.POTARef = strings.TrimSpace(req.POTARef)
	loc.WWFFRef = strings.TrimSpace(req.WWFFRef)
	loc.SIG = strings.TrimSpace(req.SIG)
	loc.SIGInfo = strings.TrimSpace(req.SIGInfo)
	if req.EQSLQTHNickname != nil {
		loc.EQSLQTHNickname = strings.TrimSpace(*req.EQSLQTHNickname)
	}
	loc.PowerWatts = req.PowerWatts
	loc.DefaultRadioID = defaultRadioID
	loc.DefaultAntennaID = defaultAntennaID

	defaultSet := make(map[string]bool, len(req.DefaultLogbookIDs))
	for _, idStr := range req.DefaultLogbookIDs {
		defaultSet[strings.TrimSpace(idStr)] = true
	}
	if loc.OwnerType == "logbook" && req.IsDefault {
		defaultSet[loc.OwnerID] = true
	}

	if len(targetLBIDs) > 0 {
		loc.LogbookID = targetLBIDs[0]
		loc.IsDefault = defaultSet[loc.LogbookID]
	} else {
		loc.LogbookID = ""
		loc.IsDefault = false
	}

	now := time.Now().UTC()
	loc.UpdatedAt = now

	err := s.deps.DB.WithContext(r.Context()).Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(&loc).Error; err != nil {
			return err
		}
		return syncLocationLogbookLinks(tx, loc.ID, targetLBIDs, defaultSet, now)
	})
	if err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to update station location", "location_id", locID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to update station location")
		return
	}

	locsSlice := []model.StationLocation{loc}
	_ = s.enrichLocationsWithLinks(r.Context(), locsSlice, "")
	writeJSON(w, http.StatusOK, map[string]any{
		"location": locsSlice[0],
	})
}

func (s *server) handleDeleteTopLevelLocation(w http.ResponseWriter, r *http.Request) {
	userID, ok := userIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}

	locID := strings.TrimSpace(chi.URLParam(r, "locId"))
	if locID == "" {
		writeError(w, http.StatusBadRequest, "location ID is required")
		return
	}

	var loc model.StationLocation
	if err := s.deps.DB.WithContext(r.Context()).Where("id = ?", locID).First(&loc).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeError(w, http.StatusNotFound, "station location not found")
			return
		}
		s.deps.Logger.ErrorContext(r.Context(), "failed to load station location for delete", "location_id", locID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to load station location")
		return
	}

	if loc.OwnerType == "logbook" {
		clubOwnerID := strings.TrimSpace(loc.OwnerID)
		if _, _, allowed := s.requireLogbookRole(w, r, clubOwnerID, authz.ActionManageLocations); !allowed {
			return
		}
	} else if strings.TrimSpace(loc.OwnerID) != userID {
		writeError(w, http.StatusForbidden, "you do not own this station location")
		return
	}

	var qsoCount int64
	if err := s.deps.DB.WithContext(r.Context()).
		Model(&model.QSO{}).
		Where("station_location_id = ?", locID).
		Count(&qsoCount).Error; err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to count QSOs for station location delete", "location_id", locID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to delete station location")
		return
	}

	if err := s.deps.DB.WithContext(r.Context()).Transaction(func(tx *gorm.DB) error {
		var linkedLogbookIDs []string
		if err := tx.Model(&model.LogbookStationLocation{}).
			Where("station_location_id = ?", locID).
			Pluck("logbook_id", &linkedLogbookIDs).Error; err != nil {
			return err
		}
		if err := tx.Where("station_location_id = ?", locID).
			Delete(&model.StationLocationCredential{}).Error; err != nil {
			return err
		}
		if err := tx.Where("station_location_id = ?", locID).
			Delete(&model.LogbookStationLocation{}).Error; err != nil {
			return err
		}
		if err := tx.Where("id = ?", locID).Delete(&model.StationLocation{}).Error; err != nil {
			return err
		}
		for _, lbID := range linkedLogbookIDs {
			if _, err := worker.PruneOrphanedSyncSchedules(r.Context(), tx, lbID, ""); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to delete station location", "location_id", locID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to delete station location")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"id":        locID,
		"deleted":   true,
		"qso_count": qsoCount,
	})
}

func (s *server) handleCreateAPIKey(w http.ResponseWriter, r *http.Request) {
	if !s.requireDB(w) {
		return
	}
	userID, ok := userIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}

	var req createAPIKeyRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	name := strings.TrimSpace(req.Name)
	if name == "" {
		writeError(w, http.StatusBadRequest, "name is required")
		return
	}
	scopes := strings.TrimSpace(req.Scopes)
	if scopes == "" {
		scopes = "read,write"
	}

	rawKey, keyHash, err := auth.GenerateAPIKey()
	if err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to generate API key", "user_id", userID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to generate API key")
		return
	}

	keyID, err := id.New()
	if err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to generate API key ID", "user_id", userID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to create API key")
		return
	}

	var expiresAt *time.Time
	if req.ExpiresAt != nil {
		t := req.ExpiresAt.UTC()
		expiresAt = &t
	}

	apiKey := model.APIKey{
		ID:        keyID,
		UserID:    userID,
		Name:      name,
		KeyHash:   keyHash,
		Scopes:    scopes,
		ExpiresAt: expiresAt,
		CreatedAt: time.Now().UTC(),
	}
	if err := s.deps.DB.WithContext(r.Context()).Create(&apiKey).Error; err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to store API key", "user_id", userID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to create API key")
		return
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"api_key": toAPIKeyResponse(apiKey),
		"key":     rawKey,
	})
}

func (s *server) handleDeleteAPIKey(w http.ResponseWriter, r *http.Request) {
	if !s.requireDB(w) {
		return
	}
	userID, ok := userIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}

	keyID := strings.TrimSpace(chi.URLParam(r, "id"))
	if keyID == "" {
		writeError(w, http.StatusBadRequest, "API key ID is required")
		return
	}

	res := s.deps.DB.WithContext(r.Context()).
		Where("id = ? AND user_id = ?", keyID, userID).
		Delete(&model.APIKey{})
	if res.Error != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to delete API key", "user_id", userID, "api_key_id", keyID, "error", res.Error)
		writeError(w, http.StatusInternalServerError, "failed to revoke API key")
		return
	}
	if res.RowsAffected == 0 {
		writeError(w, http.StatusNotFound, "API key not found")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"id":      keyID,
		"deleted": true,
	})
}

func (s *server) handleListLogbooks(w http.ResponseWriter, r *http.Request) {
	if s.deps.DB == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"logbooks": demoLogbooksWithLocations(),
		})
		return
	}
	userID, ok := userIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}

	logbooks, err := s.loadAccessibleLogbooks(r, userID)
	if err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to list logbooks", "user_id", userID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to load logbooks")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"logbooks": logbooks,
	})
}

func applyLogbookOQRSFields(lb *model.Logbook, req logbookRequest) {
	if req.OQRSEnabled != nil {
		lb.OQRSEnabled = *req.OQRSEnabled
	}
	if req.OQRSNote != nil {
		lb.OQRSNote = strings.TrimSpace(*req.OQRSNote)
	}
	if req.OQRSNotifyEmail != nil {
		lb.OQRSNotifyEmail = *req.OQRSNotifyEmail
	}
	if req.OQRSAllowBureau != nil {
		lb.OQRSAllowBureau = *req.OQRSAllowBureau
	}
	if req.OQRSAllowDirect != nil {
		lb.OQRSAllowDirect = *req.OQRSAllowDirect
	}
	if req.OQRSAllowElectronic != nil {
		lb.OQRSAllowElectronic = *req.OQRSAllowElectronic
	}
	if req.OQRSAutoMatch != nil {
		lb.OQRSAutoMatch = *req.OQRSAutoMatch
	}
	if req.OQRSAutoMatchDirect != nil {
		lb.OQRSAutoMatchDirect = *req.OQRSAutoMatchDirect
	}
}

func (s *server) handleCreateLogbook(w http.ResponseWriter, r *http.Request) {
	if !s.requireDB(w) {
		return
	}
	userID, ok := userIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}

	var req logbookRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	if req.IsClub {
		appCfg, err := s.settingsService().Load(r.Context())
		if err != nil {
			s.deps.Logger.ErrorContext(r.Context(), "failed to load instance settings for club station check", "error", err)
			writeError(w, http.StatusInternalServerError, "failed to check instance settings")
			return
		}
		if !appCfg.EnableClubStations {
			writeError(w, http.StatusForbidden, "club stations are disabled by the instance administrator")
			return
		}
	}

	name := strings.TrimSpace(req.Name)
	callsign := callsign.ParseCallsign(req.Callsign).Normalized
	if name == "" {
		writeError(w, http.StatusBadRequest, "name is required")
		return
	}
	if callsign == "" {
		writeError(w, http.StatusBadRequest, "callsign is required")
		return
	}

	logbookID, err := id.New()
	if err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to generate logbook ID", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to create logbook")
		return
	}
	memberID, err := id.New()
	if err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to generate logbook member ID", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to create logbook")
		return
	}
	locID, err := id.New()
	if err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to generate default location ID", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to create logbook")
		return
	}

	now := time.Now().UTC()
	lb := model.Logbook{
		ID:                  logbookID,
		Name:                name,
		Callsign:            callsign,
		IsClub:              req.IsClub,
		Description:         strings.TrimSpace(req.Description),
		OQRSNotifyEmail:     true,
		OQRSAllowBureau:     true,
		OQRSAllowDirect:     true,
		OQRSAllowElectronic: false,
		OQRSAutoMatch:       true,
		OQRSAutoMatchDirect: true,
		CreatedBy:           userID,
		CreatedAt:           now,
		UpdatedAt:           now,
	}
	applyLogbookOQRSFields(&lb, req)
	locOwnerType := "user"
	locOwnerID := userID
	if lb.IsClub {
		locOwnerType = "logbook"
		locOwnerID = lb.ID
	}
	loc := model.StationLocation{
		ID:                locID,
		LogbookID:         lb.ID,
		OwnerType:         locOwnerType,
		OwnerID:           locOwnerID,
		Name:              defaultLocationName,
		StationCallsign:   callsign,
		IsDefault:         true,
		LogbookIDs:        []string{lb.ID},
		DefaultLogbookIDs: []string{lb.ID},
		CreatedAt:         now,
		UpdatedAt:         now,
	}

	err = s.deps.DB.WithContext(r.Context()).Transaction(func(tx *gorm.DB) error {
		if err := tx.Select("*").Create(&lb).Error; err != nil {
			return err
		}
		member := model.LogbookMember{
			ID:        memberID,
			LogbookID: lb.ID,
			UserID:    userID,
			Role:      authz.RoleOfficer,
			CreatedAt: now,
			UpdatedAt: now,
		}
		if err := tx.Create(&member).Error; err != nil {
			return err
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
		s.deps.Logger.ErrorContext(r.Context(), "failed to create logbook", "user_id", userID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to create logbook")
		return
	}

	writeJSON(w, http.StatusCreated, logbookWithRole{
		Logbook:   lb,
		Role:      authz.RoleOfficer,
		Locations: []model.StationLocation{loc},
	})
}

func (s *server) handleUpdateLogbook(w http.ResponseWriter, r *http.Request) {
	logbookID := strings.TrimSpace(chi.URLParam(r, "id"))
	if s.deps.DB == nil {
		var req logbookRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid request body")
			return
		}
		demoLB := model.Logbook{
			ID:                  logbookID,
			Name:                req.Name,
			Callsign:            req.Callsign,
			IsClub:              req.IsClub,
			Description:         strings.TrimSpace(req.Description),
			OQRSNotifyEmail:     true,
			OQRSAllowBureau:     true,
			OQRSAllowDirect:     true,
			OQRSAllowElectronic: false,
			OQRSAutoMatch:       true,
			OQRSAutoMatchDirect: true,
			UpdatedAt:           time.Now().UTC(),
		}
		applyLogbookOQRSFields(&demoLB, req)
		writeJSON(w, http.StatusOK, map[string]any{
			"logbook": demoLB,
		})
		return
	}
	if _, _, ok := s.requireLogbookRole(w, r, logbookID, authz.ActionManageLogbook); !ok {
		return
	}

	var req logbookRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	var lb model.Logbook
	if err := s.deps.DB.WithContext(r.Context()).Where("id = ?", logbookID).First(&lb).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeError(w, http.StatusNotFound, "logbook not found")
			return
		}
		s.deps.Logger.ErrorContext(r.Context(), "failed to load logbook for update", "logbook_id", logbookID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to load logbook")
		return
	}

	if !lb.IsClub && req.IsClub {
		appCfg, err := s.settingsService().Load(r.Context())
		if err != nil {
			s.deps.Logger.ErrorContext(r.Context(), "failed to load instance settings for club station check", "error", err)
			writeError(w, http.StatusInternalServerError, "failed to check instance settings")
			return
		}
		if !appCfg.EnableClubStations {
			writeError(w, http.StatusForbidden, "club stations are disabled by the instance administrator")
			return
		}
	}

	if name := strings.TrimSpace(req.Name); name != "" {
		lb.Name = name
	}
	if callsign := callsign.ParseCallsign(req.Callsign).Normalized; callsign != "" {
		lb.Callsign = callsign
	}
	lb.IsClub = req.IsClub
	lb.Description = strings.TrimSpace(req.Description)
	applyLogbookOQRSFields(&lb, req)
	lb.UpdatedAt = time.Now().UTC()

	if err := s.deps.DB.WithContext(r.Context()).Save(&lb).Error; err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to update logbook", "logbook_id", logbookID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to update logbook")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"logbook": lb,
	})
}

func (s *server) handleClearLogbookQSOs(w http.ResponseWriter, r *http.Request) {
	logbookID := strings.TrimSpace(chi.URLParam(r, "id"))
	if logbookID == "" {
		writeError(w, http.StatusBadRequest, "logbook ID is required")
		return
	}
	if s.deps.DB == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"logbook_id":   logbookID,
			"deleted_qsos": 0,
		})
		return
	}
	if _, _, ok := s.requireLogbookRole(w, r, logbookID, authz.ActionManageLogbook); !ok {
		return
	}

	var (
		blobKeys    []string
		deletedQSOs int64
	)
	now := time.Now().UTC()
	err := s.deps.DB.WithContext(r.Context()).Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&model.QSLImage{}).
			Where("logbook_id = ?", logbookID).
			Pluck("blob_key", &blobKeys).Error; err != nil {
			return fmt.Errorf("load QSL image keys: %w", err)
		}
		if err := tx.Where("logbook_id = ?", logbookID).Delete(&model.QSLImage{}).Error; err != nil {
			return fmt.Errorf("delete QSL images: %w", err)
		}
		if err := tx.Model(&model.OQRSRequest{}).
			Where("logbook_id = ?", logbookID).
			Updates(map[string]any{
				"qso_id":     nil,
				"updated_at": now,
			}).Error; err != nil {
			return fmt.Errorf("unlink OQRS requests: %w", err)
		}
		res := tx.Where("logbook_id = ?", logbookID).Delete(&model.QSO{})
		if res.Error != nil {
			return fmt.Errorf("delete QSOs: %w", res.Error)
		}
		deletedQSOs = res.RowsAffected

		if err := tx.Model(&model.LogbookProviderLink{}).
			Where("logbook_id = ?", logbookID).
			Updates(map[string]any{
				"last_sync_at":     nil,
				"last_upload_at":   nil,
				"last_download_at": nil,
				"sync_cursor":      "",
				"last_sync_result": "Logbook QSOs cleared",
				"updated_at":       now,
			}).Error; err != nil {
			return fmt.Errorf("reset provider sync watermarks: %w", err)
		}
		return nil
	})
	if err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to clear logbook QSOs", "logbook_id", logbookID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to clear logbook QSOs")
		return
	}

	if s.deps.Blobs != nil {
		for _, key := range blobKeys {
			if k := strings.TrimSpace(key); k != "" {
				if delErr := s.deps.Blobs.Delete(r.Context(), blobstore.NamespaceUploads, k); delErr != nil {
					s.deps.Logger.WarnContext(r.Context(), "failed to delete QSL image blob after clearing logbook", "blob_key", k, "error", delErr)
				}
			}
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"logbook_id":   logbookID,
		"deleted_qsos": deletedQSOs,
	})
}

func (s *server) handleDeleteLogbook(w http.ResponseWriter, r *http.Request) {
	logbookID := strings.TrimSpace(chi.URLParam(r, "id"))
	if logbookID == "" {
		writeError(w, http.StatusBadRequest, "logbook ID is required")
		return
	}
	if s.deps.DB == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"id":           logbookID,
			"deleted":      true,
			"deleted_qsos": 0,
		})
		return
	}
	userID, _, ok := s.requireLogbookRole(w, r, logbookID, authz.ActionManageLogbook)
	if !ok {
		return
	}

	var lb model.Logbook
	if err := s.deps.DB.WithContext(r.Context()).Where("id = ?", logbookID).First(&lb).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeError(w, http.StatusNotFound, "logbook not found")
			return
		}
		s.deps.Logger.ErrorContext(r.Context(), "failed to load logbook for delete", "logbook_id", logbookID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to delete logbook")
		return
	}

	if !lb.IsClub {
		var personalCount int64
		if err := s.deps.DB.WithContext(r.Context()).
			Model(&model.Logbook{}).
			Where("owner_user_id = ? AND is_club = ?", userID, false).
			Count(&personalCount).Error; err != nil {
			s.deps.Logger.ErrorContext(r.Context(), "failed to count personal logbooks", "user_id", userID, "error", err)
			writeError(w, http.StatusInternalServerError, "failed to delete logbook")
			return
		}
		if personalCount <= 1 {
			writeError(w, http.StatusBadRequest, "cannot delete your last personal logbook; clear its QSOs instead or create another logbook first")
			return
		}
	}

	var (
		blobKeys    []string
		deletedQSOs int64
	)
	err := s.deps.DB.WithContext(r.Context()).Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&model.QSLImage{}).
			Where("logbook_id = ?", logbookID).
			Pluck("blob_key", &blobKeys).Error; err != nil {
			return fmt.Errorf("load QSL image keys: %w", err)
		}
		if err := tx.Where("logbook_id = ?", logbookID).Delete(&model.QSLImage{}).Error; err != nil {
			return fmt.Errorf("delete QSL images: %w", err)
		}
		if err := tx.Where("logbook_id = ?", logbookID).Delete(&model.OQRSRequest{}).Error; err != nil {
			return fmt.Errorf("delete OQRS requests: %w", err)
		}
		res := tx.Where("logbook_id = ?", logbookID).Delete(&model.QSO{})
		if res.Error != nil {
			return fmt.Errorf("delete QSOs: %w", res.Error)
		}
		deletedQSOs = res.RowsAffected

		if err := tx.Where("logbook_id = ?", logbookID).Delete(&model.SyncSchedule{}).Error; err != nil {
			return fmt.Errorf("delete sync schedules: %w", err)
		}
		if err := tx.Where("logbook_id = ?", logbookID).Delete(&model.LogbookProviderLink{}).Error; err != nil {
			return fmt.Errorf("delete provider links: %w", err)
		}
		if err := tx.Where("logbook_id = ?", logbookID).Delete(&model.LogbookStationLocation{}).Error; err != nil {
			return fmt.Errorf("delete station location links: %w", err)
		}

		// Delete logbook-owned station locations (leaving shared personal locations intact).
		var ownedLocIDs []string
		if err := tx.Model(&model.StationLocation{}).
			Where("owner_type = ? AND owner_id = ?", "logbook", logbookID).
			Pluck("id", &ownedLocIDs).Error; err != nil {
			return fmt.Errorf("load logbook-owned locations: %w", err)
		}
		if len(ownedLocIDs) > 0 {
			if err := tx.Where("station_location_id IN ?", ownedLocIDs).Delete(&model.StationLocationCredential{}).Error; err != nil {
				return fmt.Errorf("delete logbook location credentials: %w", err)
			}
			if err := tx.Where("station_location_id IN ?", ownedLocIDs).Delete(&model.LogbookStationLocation{}).Error; err != nil {
				return fmt.Errorf("delete logbook location links: %w", err)
			}
			if err := tx.Where("id IN ?", ownedLocIDs).Delete(&model.StationLocation{}).Error; err != nil {
				return fmt.Errorf("delete logbook-owned locations: %w", err)
			}
		}

		if err := tx.Where("owner_type = ? AND owner_id = ?", providerOwnerLogbook, logbookID).Delete(&model.ProviderAccount{}).Error; err != nil {
			return fmt.Errorf("delete logbook provider accounts: %w", err)
		}
		if err := tx.Where("owner_type = ? AND owner_id = ?", providerOwnerLogbook, logbookID).Delete(&model.LoTWCert{}).Error; err != nil {
			return fmt.Errorf("delete logbook LoTW certs: %w", err)
		}
		if err := tx.Where("owner_type = ? AND owner_id = ?", providerOwnerLogbook, logbookID).Delete(&model.LoTWPendingRenewal{}).Error; err != nil {
			return fmt.Errorf("delete logbook LoTW pending renewals: %w", err)
		}
		if err := tx.Where("logbook_id = ?", logbookID).Delete(&model.LogbookMember{}).Error; err != nil {
			return fmt.Errorf("delete logbook members: %w", err)
		}
		if err := tx.Where("id = ?", logbookID).Delete(&model.Logbook{}).Error; err != nil {
			return fmt.Errorf("delete logbook: %w", err)
		}
		return nil
	})
	if err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to delete logbook", "logbook_id", logbookID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to delete logbook")
		return
	}

	if s.deps.Blobs != nil {
		for _, key := range blobKeys {
			if k := strings.TrimSpace(key); k != "" {
				if delErr := s.deps.Blobs.Delete(r.Context(), blobstore.NamespaceUploads, k); delErr != nil {
					s.deps.Logger.WarnContext(r.Context(), "failed to delete QSL image blob after deleting logbook", "blob_key", k, "error", delErr)
				}
			}
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"id":           logbookID,
		"deleted":      true,
		"deleted_qsos": deletedQSOs,
	})
}

func (s *server) handleListLogbookMembers(w http.ResponseWriter, r *http.Request) {
	logbookID := strings.TrimSpace(chi.URLParam(r, "id"))
	if s.deps.DB == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"members": []map[string]any{
				{"user_id": "demo-user", "username": "demo", "active_callsign": "KF0ACN", "role": "officer"},
				{"user_id": "demo-k6wx", "username": "k6wx", "active_callsign": "K6WX", "role": "editor"},
				{"user_id": "demo-n0ham", "username": "n0ham", "active_callsign": "N0HAM", "role": "operator"},
			},
		})
		return
	}
	if _, _, ok := s.requireLogbookRole(w, r, logbookID, authz.ActionViewLogbook); !ok {
		return
	}

	var members []model.LogbookMember
	if err := s.deps.DB.WithContext(r.Context()).
		Where("logbook_id = ?", logbookID).
		Order("created_at ASC").
		Find(&members).Error; err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to list logbook members", "logbook_id", logbookID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to load logbook members")
		return
	}

	userIDs := make([]string, 0, len(members))
	for _, m := range members {
		userIDs = append(userIDs, m.UserID)
	}

	usersByID := make(map[string]model.User, len(userIDs))
	if len(userIDs) > 0 {
		var users []model.User
		if err := s.deps.DB.WithContext(r.Context()).Where("id IN ?", userIDs).Find(&users).Error; err != nil {
			s.deps.Logger.ErrorContext(r.Context(), "failed to load member user details", "logbook_id", logbookID, "error", err)
			writeError(w, http.StatusInternalServerError, "failed to load logbook members")
			return
		}
		for _, u := range users {
			usersByID[u.ID] = u
		}
	}

	resp := make([]memberResponse, 0, len(members))
	for _, m := range members {
		u := usersByID[m.UserID]
		resp = append(resp, memberResponse{
			ID:             m.ID,
			LogbookID:      m.LogbookID,
			UserID:         m.UserID,
			Username:       u.Username,
			ActiveCallsign: u.ActiveCallsign,
			Role:           m.Role,
			CreatedAt:      m.CreatedAt,
			UpdatedAt:      m.UpdatedAt,
		})
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"members": resp,
	})
}

func (s *server) handleUpsertLogbookMember(w http.ResponseWriter, r *http.Request) {
	logbookID := strings.TrimSpace(chi.URLParam(r, "id"))
	if _, _, ok := s.requireLogbookRole(w, r, logbookID, authz.ActionManageMembers); !ok {
		return
	}

	var req memberRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	role := strings.ToLower(strings.TrimSpace(req.Role))
	if !authz.IsValidRole(role) {
		writeError(w, http.StatusBadRequest, "invalid role")
		return
	}

	targetUserID := strings.TrimSpace(req.UserID)
	targetUsername := strings.TrimSpace(req.Username)
	if targetUserID == "" && targetUsername == "" {
		writeError(w, http.StatusBadRequest, "user_id or username is required")
		return
	}

	var targetUser model.User
	query := s.deps.DB.WithContext(r.Context())
	if targetUserID != "" {
		query = query.Where("id = ?", targetUserID)
	} else {
		query = query.Where("username = ?", targetUsername)
	}
	if err := query.First(&targetUser).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeError(w, http.StatusNotFound, "user not found")
			return
		}
		s.deps.Logger.ErrorContext(r.Context(), "failed to look up target member user", "logbook_id", logbookID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to look up user")
		return
	}

	var member model.LogbookMember
	created := false
	now := time.Now().UTC()

	err := s.deps.DB.WithContext(r.Context()).Transaction(func(tx *gorm.DB) error {
		err := tx.Where("logbook_id = ? AND user_id = ?", logbookID, targetUser.ID).First(&member).Error
		if err == nil {
			if member.Role == authz.RoleOfficer && role != authz.RoleOfficer {
				var officers int64
				if err := tx.Model(&model.LogbookMember{}).
					Where("logbook_id = ? AND role = ?", logbookID, authz.RoleOfficer).
					Count(&officers).Error; err != nil {
					return err
				}
				if officers <= 1 {
					return errLastOfficer
				}
			}
			member.Role = role
			member.UpdatedAt = now
			return tx.Save(&member).Error
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}

		memberID, err := id.New()
		if err != nil {
			return err
		}
		member = model.LogbookMember{
			ID:        memberID,
			LogbookID: logbookID,
			UserID:    targetUser.ID,
			Role:      role,
			CreatedAt: now,
			UpdatedAt: now,
		}
		created = true
		return tx.Create(&member).Error
	})
	if err != nil {
		if errors.Is(err, errLastOfficer) {
			writeError(w, http.StatusBadRequest, errLastOfficer.Error())
			return
		}
		s.deps.Logger.ErrorContext(r.Context(), "failed to upsert logbook member", "logbook_id", logbookID, "target_user_id", targetUser.ID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to update logbook member")
		return
	}

	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	writeJSON(w, status, map[string]any{
		"member": memberResponse{
			ID:             member.ID,
			LogbookID:      member.LogbookID,
			UserID:         member.UserID,
			Username:       targetUser.Username,
			ActiveCallsign: targetUser.ActiveCallsign,
			Role:           member.Role,
			CreatedAt:      member.CreatedAt,
			UpdatedAt:      member.UpdatedAt,
		},
	})
}

func (s *server) handleDeleteLogbookMember(w http.ResponseWriter, r *http.Request) {
	logbookID := strings.TrimSpace(chi.URLParam(r, "id"))
	if _, _, ok := s.requireLogbookRole(w, r, logbookID, authz.ActionManageMembers); !ok {
		return
	}

	targetUserID := strings.TrimSpace(chi.URLParam(r, "userId"))
	if targetUserID == "" {
		writeError(w, http.StatusBadRequest, "user ID is required")
		return
	}

	err := s.deps.DB.WithContext(r.Context()).Transaction(func(tx *gorm.DB) error {
		var member model.LogbookMember
		if err := tx.Where("logbook_id = ? AND user_id = ?", logbookID, targetUserID).First(&member).Error; err != nil {
			return err
		}
		if member.Role == authz.RoleOfficer {
			var officers int64
			if err := tx.Model(&model.LogbookMember{}).
				Where("logbook_id = ? AND role = ?", logbookID, authz.RoleOfficer).
				Count(&officers).Error; err != nil {
				return err
			}
			if officers <= 1 {
				return errLastOfficer
			}
		}
		return tx.Delete(&member).Error
	})
	if err != nil {
		switch {
		case errors.Is(err, gorm.ErrRecordNotFound):
			writeError(w, http.StatusNotFound, "member not found")
		case errors.Is(err, errLastOfficer):
			writeError(w, http.StatusBadRequest, errLastOfficer.Error())
		default:
			s.deps.Logger.ErrorContext(r.Context(), "failed to delete logbook member", "logbook_id", logbookID, "target_user_id", targetUserID, "error", err)
			writeError(w, http.StatusInternalServerError, "failed to remove logbook member")
		}
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"user_id": targetUserID,
		"deleted": true,
	})
}

func (s *server) enrichLocationsWithLinks(ctx context.Context, locs []model.StationLocation, activeLogbookID string) error {
	if len(locs) == 0 {
		return nil
	}
	ids := make([]string, 0, len(locs))
	for _, loc := range locs {
		ids = append(ids, loc.ID)
	}
	var links []model.LogbookStationLocation
	if err := s.deps.DB.WithContext(ctx).
		Where("station_location_id IN ?", ids).
		Order("created_at ASC").
		Find(&links).Error; err != nil {
		return err
	}
	lbIDsByLoc := make(map[string][]string, len(locs))
	defLBIDsByLoc := make(map[string][]string, len(locs))
	activeDefByLoc := make(map[string]bool, len(locs))
	for _, lk := range links {
		lbIDsByLoc[lk.StationLocationID] = append(lbIDsByLoc[lk.StationLocationID], lk.LogbookID)
		if lk.IsDefault {
			defLBIDsByLoc[lk.StationLocationID] = append(defLBIDsByLoc[lk.StationLocationID], lk.LogbookID)
			if activeLogbookID != "" && lk.LogbookID == activeLogbookID {
				activeDefByLoc[lk.StationLocationID] = true
			}
		}
	}
	for i := range locs {
		locs[i].LogbookIDs = lbIDsByLoc[locs[i].ID]
		if locs[i].LogbookIDs == nil {
			locs[i].LogbookIDs = make([]string, 0)
		}
		locs[i].DefaultLogbookIDs = defLBIDsByLoc[locs[i].ID]
		if locs[i].DefaultLogbookIDs == nil {
			locs[i].DefaultLogbookIDs = make([]string, 0)
		}
		if activeLogbookID != "" {
			locs[i].IsDefault = activeDefByLoc[locs[i].ID]
		}
	}
	return nil
}

func (s *server) handleListAllLocations(w http.ResponseWriter, r *http.Request) {
	if s.deps.DB == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"locations": demoStationLocations(),
		})
		return
	}
	userID, ok := userIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}

	var memberships []model.LogbookMember
	if err := s.deps.DB.WithContext(r.Context()).
		Where("user_id = ?", userID).
		Find(&memberships).Error; err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to load memberships for locations", "user_id", userID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to load station locations")
		return
	}

	memberLBIDs := make([]string, 0, len(memberships))
	for _, m := range memberships {
		memberLBIDs = append(memberLBIDs, m.LogbookID)
	}

	var linkedLocIDs []string
	if len(memberLBIDs) > 0 {
		if err := s.deps.DB.WithContext(r.Context()).
			Model(&model.LogbookStationLocation{}).
			Where("logbook_id IN ?", memberLBIDs).
			Distinct("station_location_id").
			Pluck("station_location_id", &linkedLocIDs).Error; err != nil {
			s.deps.Logger.ErrorContext(r.Context(), "failed to load linked station location ids", "user_id", userID, "error", err)
			writeError(w, http.StatusInternalServerError, "failed to load station locations")
			return
		}
	}

	var locations []model.StationLocation
	q := s.deps.DB.WithContext(r.Context()).Model(&model.StationLocation{})
	switch {
	case len(memberLBIDs) > 0 && len(linkedLocIDs) > 0:
		q = q.Where(
			"(owner_type = ? AND owner_id = ?) OR (owner_type = ? AND owner_id IN ?) OR id IN ?",
			"user", userID, "logbook", memberLBIDs, linkedLocIDs,
		)
	case len(memberLBIDs) > 0:
		q = q.Where(
			"(owner_type = ? AND owner_id = ?) OR (owner_type = ? AND owner_id IN ?)",
			"user", userID, "logbook", memberLBIDs,
		)
	default:
		q = q.Where("owner_type = ? AND owner_id = ?", "user", userID)
	}
	if err := q.Order("name ASC, created_at ASC").Find(&locations).Error; err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to list all station locations", "user_id", userID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to load station locations")
		return
	}
	if locations == nil {
		locations = make([]model.StationLocation, 0)
	}
	if err := s.enrichLocationsWithLinks(r.Context(), locations, ""); err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to enrich station location links", "user_id", userID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to load station locations")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"locations": locations,
	})
}

func (s *server) handleListLocations(w http.ResponseWriter, r *http.Request) {
	logbookID := strings.TrimSpace(chi.URLParam(r, "id"))
	if s.deps.DB == nil {
		all := demoStationLocations()
		locs := make([]demoStationLocation, 0)
		for _, loc := range all {
			if logbookID == "" || loc.LogbookID == logbookID {
				locs = append(locs, loc)
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"locations": locs,
		})
		return
	}
	if _, _, ok := s.requireLogbookRole(w, r, logbookID, authz.ActionViewLogbook); !ok {
		return
	}

	var locations []model.StationLocation
	if err := s.deps.DB.WithContext(r.Context()).
		Model(&model.StationLocation{}).
		Joins("JOIN logbook_station_locations lsl ON lsl.station_location_id = station_locations.id").
		Where("lsl.logbook_id = ?", logbookID).
		Order("lsl.is_default DESC, station_locations.name ASC").
		Find(&locations).Error; err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to list station locations", "logbook_id", logbookID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to load station locations")
		return
	}
	if locations == nil {
		locations = make([]model.StationLocation, 0)
	}
	if err := s.enrichLocationsWithLinks(r.Context(), locations, logbookID); err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to enrich station location links", "logbook_id", logbookID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to load station locations")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"locations": locations,
	})
}

// resolveLocationTargetLogbooks validates the requested linked logbook IDs for a location.
// Club locations stay bound strictly to their club logbook; personal locations can be
// linked to any personal logbooks where userID has ActionManageLocations.
func (s *server) resolveLocationTargetLogbooks(
	ctx context.Context,
	userID string,
	primaryLB model.Logbook,
	ownerType string,
	requestedIDs []string,
) ([]string, string, error) {
	if ownerType == "logbook" || primaryLB.IsClub {
		return []string{primaryLB.ID}, "", nil
	}

	rawIDs := requestedIDs
	if len(rawIDs) == 0 {
		rawIDs = []string{primaryLB.ID}
	}

	clean := make([]string, 0, len(rawIDs))
	seen := make(map[string]struct{}, len(rawIDs))
	for _, raw := range rawIDs {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		if _, dup := seen[trimmed]; dup {
			continue
		}
		seen[trimmed] = struct{}{}
		clean = append(clean, trimmed)
	}
	if len(clean) == 0 {
		return nil, "select at least one logbook for this station location", nil
	}

	var lbs []model.Logbook
	if err := s.deps.DB.WithContext(ctx).Where("id IN ?", clean).Find(&lbs).Error; err != nil {
		return nil, "", err
	}
	lbMap := make(map[string]model.Logbook, len(lbs))
	for _, lb := range lbs {
		lbMap[lb.ID] = lb
	}

	var members []model.LogbookMember
	if err := s.deps.DB.WithContext(ctx).
		Where("user_id = ? AND logbook_id IN ?", userID, clean).
		Find(&members).Error; err != nil {
		return nil, "", err
	}
	roleMap := make(map[string]string, len(members))
	for _, m := range members {
		roleMap[m.LogbookID] = m.Role
	}

	for _, idStr := range clean {
		target, exists := lbMap[idStr]
		if !exists {
			return nil, "one or more selected logbooks were not found", nil
		}
		if target.IsClub {
			return nil, "personal station locations cannot be linked to club logbooks", nil
		}
		if !authz.Can(roleMap[idStr], authz.ActionManageLocations) {
			return nil, "insufficient permissions on one or more selected logbooks", nil
		}
	}
	return clean, "", nil
}

func syncLocationLogbookLinks(
	tx *gorm.DB,
	locID string,
	targetLogbookIDs []string,
	defaultLogbookSet map[string]bool,
	now time.Time,
) error {
	var existing []model.LogbookStationLocation
	if err := tx.Where("station_location_id = ?", locID).Find(&existing).Error; err != nil {
		return err
	}
	existingByLB := make(map[string]model.LogbookStationLocation, len(existing))
	for _, lk := range existing {
		existingByLB[lk.LogbookID] = lk
	}

	targetSet := make(map[string]struct{}, len(targetLogbookIDs))
	for _, lbID := range targetLogbookIDs {
		targetSet[lbID] = struct{}{}
		isDef := defaultLogbookSet[lbID]
		if isDef {
			if err := tx.Model(&model.LogbookStationLocation{}).
				Where("logbook_id = ? AND station_location_id <> ?", lbID, locID).
				Update("is_default", false).Error; err != nil {
				return err
			}
		}
		if lk, exists := existingByLB[lbID]; exists {
			if lk.IsDefault != isDef {
				if err := tx.Model(&model.LogbookStationLocation{}).
					Where("id = ?", lk.ID).
					Update("is_default", isDef).Error; err != nil {
					return err
				}
			}
		} else {
			linkID, err := id.New()
			if err != nil {
				return err
			}
			newLink := model.LogbookStationLocation{
				ID:                linkID,
				LogbookID:         lbID,
				StationLocationID: locID,
				IsDefault:         isDef,
				CreatedAt:         now,
			}
			if err := tx.Create(&newLink).Error; err != nil {
				return err
			}
		}
	}

	for _, lk := range existing {
		if _, keep := targetSet[lk.LogbookID]; !keep {
			if err := tx.Delete(&lk).Error; err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *server) handleCreateLocation(w http.ResponseWriter, r *http.Request) {
	logbookID := strings.TrimSpace(chi.URLParam(r, "id"))
	userID, _, ok := s.requireLogbookRole(w, r, logbookID, authz.ActionManageLocations)
	if !ok {
		return
	}

	var req locationRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	name := strings.TrimSpace(req.Name)
	if name == "" {
		writeError(w, http.StatusBadRequest, "name is required")
		return
	}

	var lb model.Logbook
	if err := s.deps.DB.WithContext(r.Context()).Where("id = ?", logbookID).First(&lb).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeError(w, http.StatusNotFound, "logbook not found")
			return
		}
		s.deps.Logger.ErrorContext(r.Context(), "failed to load logbook for station location creation", "logbook_id", logbookID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to create station location")
		return
	}

	stationCall := callsign.ParseCallsign(req.StationCallsign).Normalized
	if stationCall == "" {
		stationCall = lb.Callsign
	}

	defaultRadioID := normalizeOptionalID(req.DefaultRadioID)
	defaultAntennaID := normalizeOptionalID(req.DefaultAntennaID)
	if defaultRadioID != nil || defaultAntennaID != nil {
		validationErr, err := s.validateLocationEquipmentDefaults(r.Context(), lb, userID, defaultRadioID, defaultAntennaID)
		if err != nil {
			s.deps.Logger.ErrorContext(r.Context(), "failed to validate station location equipment defaults", "logbook_id", logbookID, "error", err)
			writeError(w, http.StatusInternalServerError, "failed to validate equipment defaults")
			return
		}
		if validationErr != "" {
			writeError(w, http.StatusBadRequest, validationErr)
			return
		}
	}

	locID, err := id.New()
	if err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to generate station location ID", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to create station location")
		return
	}

	ownerType := "user"
	ownerID := userID
	if lb.IsClub {
		ownerType = "logbook"
		ownerID = lb.ID
	}

	targetLBIDs, linkValidationErr, err := s.resolveLocationTargetLogbooks(
		r.Context(),
		userID,
		lb,
		ownerType,
		req.LogbookIDs,
	)
	if err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to validate linked logbooks for station location", "logbook_id", logbookID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to validate linked logbooks")
		return
	}
	if linkValidationErr != "" {
		writeError(w, http.StatusBadRequest, linkValidationErr)
		return
	}

	defaultSet := make(map[string]bool, len(targetLBIDs))
	if len(req.DefaultLogbookIDs) > 0 {
		for _, idStr := range req.DefaultLogbookIDs {
			defaultSet[strings.TrimSpace(idStr)] = true
		}
	} else if req.IsDefault {
		defaultSet[logbookID] = true
	}

	now := time.Now().UTC()
	loc := model.StationLocation{
		ID:               locID,
		LogbookID:        targetLBIDs[0],
		OwnerType:        ownerType,
		OwnerID:          ownerID,
		Name:             name,
		StationCallsign:  stationCall,
		Gridsquare:       strings.TrimSpace(req.Gridsquare),
		DXCC:             req.DXCC,
		CQZone:           req.CQZone,
		ITUZone:          req.ITUZone,
		State:            strings.TrimSpace(req.State),
		County:           strings.TrimSpace(req.County),
		IOTA:             strings.TrimSpace(req.IOTA),
		SOTARef:          strings.TrimSpace(req.SOTARef),
		POTARef:          strings.TrimSpace(req.POTARef),
		WWFFRef:          strings.TrimSpace(req.WWFFRef),
		SIG:              strings.TrimSpace(req.SIG),
		SIGInfo:          strings.TrimSpace(req.SIGInfo),
		PowerWatts:       req.PowerWatts,
		DefaultRadioID:   defaultRadioID,
		DefaultAntennaID: defaultAntennaID,
		IsDefault:        defaultSet[logbookID],
		CreatedAt:        now,
		UpdatedAt:        now,
	}
	if req.EQSLQTHNickname != nil {
		loc.EQSLQTHNickname = strings.TrimSpace(*req.EQSLQTHNickname)
	}

	err = s.deps.DB.WithContext(r.Context()).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&loc).Error; err != nil {
			return err
		}
		return syncLocationLogbookLinks(tx, loc.ID, targetLBIDs, defaultSet, now)
	})
	if err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to create station location", "logbook_id", logbookID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to create station location")
		return
	}
	locsSlice := []model.StationLocation{loc}
	_ = s.enrichLocationsWithLinks(r.Context(), locsSlice, logbookID)
	loc = locsSlice[0]

	writeJSON(w, http.StatusCreated, map[string]any{
		"location": loc,
	})
}

func (s *server) handleUpdateLocation(w http.ResponseWriter, r *http.Request) {
	logbookID := strings.TrimSpace(chi.URLParam(r, "id"))
	userID, _, ok := s.requireLogbookRole(w, r, logbookID, authz.ActionManageLocations)
	if !ok {
		return
	}

	locID := strings.TrimSpace(chi.URLParam(r, "locId"))
	if locID == "" {
		writeError(w, http.StatusBadRequest, "location ID is required")
		return
	}

	var req locationRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	var lb model.Logbook
	if err := s.deps.DB.WithContext(r.Context()).Where("id = ?", logbookID).First(&lb).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeError(w, http.StatusNotFound, "logbook not found")
			return
		}
		s.deps.Logger.ErrorContext(r.Context(), "failed to load logbook for station location update", "logbook_id", logbookID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to load logbook")
		return
	}

	var loc model.StationLocation
	if err := s.deps.DB.WithContext(r.Context()).
		Model(&model.StationLocation{}).
		Joins("JOIN logbook_station_locations lsl ON lsl.station_location_id = station_locations.id").
		Where("station_locations.id = ? AND lsl.logbook_id = ?", locID, logbookID).
		First(&loc).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeError(w, http.StatusNotFound, "station location not found")
			return
		}
		s.deps.Logger.ErrorContext(r.Context(), "failed to load station location", "logbook_id", logbookID, "location_id", locID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to load station location")
		return
	}

	defaultRadioID := normalizeOptionalID(req.DefaultRadioID)
	defaultAntennaID := normalizeOptionalID(req.DefaultAntennaID)
	if defaultRadioID != nil || defaultAntennaID != nil {
		validationErr, err := s.validateLocationEquipmentDefaults(r.Context(), lb, userID, defaultRadioID, defaultAntennaID)
		if err != nil {
			s.deps.Logger.ErrorContext(r.Context(), "failed to validate station location equipment defaults", "logbook_id", logbookID, "location_id", locID, "error", err)
			writeError(w, http.StatusInternalServerError, "failed to validate equipment defaults")
			return
		}
		if validationErr != "" {
			writeError(w, http.StatusBadRequest, validationErr)
			return
		}
	}

	if name := strings.TrimSpace(req.Name); name != "" {
		loc.Name = name
	}
	if call := callsign.ParseCallsign(req.StationCallsign).Normalized; call != "" {
		loc.StationCallsign = call
	}
	loc.Gridsquare = strings.TrimSpace(req.Gridsquare)
	loc.DXCC = req.DXCC
	loc.CQZone = req.CQZone
	loc.ITUZone = req.ITUZone
	loc.State = strings.TrimSpace(req.State)
	loc.County = strings.TrimSpace(req.County)
	loc.IOTA = strings.TrimSpace(req.IOTA)
	loc.SOTARef = strings.TrimSpace(req.SOTARef)
	loc.POTARef = strings.TrimSpace(req.POTARef)
	loc.WWFFRef = strings.TrimSpace(req.WWFFRef)
	loc.SIG = strings.TrimSpace(req.SIG)
	loc.SIGInfo = strings.TrimSpace(req.SIGInfo)
	if req.EQSLQTHNickname != nil {
		loc.EQSLQTHNickname = strings.TrimSpace(*req.EQSLQTHNickname)
	}
	loc.PowerWatts = req.PowerWatts
	loc.DefaultRadioID = defaultRadioID
	loc.DefaultAntennaID = defaultAntennaID
	loc.IsDefault = req.IsDefault
	now := time.Now().UTC()
	loc.UpdatedAt = now

	var targetLBIDs []string
	updateLinks := len(req.LogbookIDs) > 0
	if updateLinks {
		resolvedIDs, linkValidationErr, linkErr := s.resolveLocationTargetLogbooks(
			r.Context(),
			userID,
			lb,
			loc.OwnerType,
			req.LogbookIDs,
		)
		if linkErr != nil {
			s.deps.Logger.ErrorContext(r.Context(), "failed to validate linked logbooks for station location update", "logbook_id", logbookID, "location_id", locID, "error", linkErr)
			writeError(w, http.StatusInternalServerError, "failed to validate linked logbooks")
			return
		}
		if linkValidationErr != "" {
			writeError(w, http.StatusBadRequest, linkValidationErr)
			return
		}
		targetLBIDs = resolvedIDs
		loc.LogbookID = targetLBIDs[0]
	}

	err := s.deps.DB.WithContext(r.Context()).Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(&loc).Error; err != nil {
			return err
		}
		if updateLinks {
			defaultSet := make(map[string]bool, len(targetLBIDs))
			if len(req.DefaultLogbookIDs) > 0 {
				for _, idStr := range req.DefaultLogbookIDs {
					defaultSet[strings.TrimSpace(idStr)] = true
				}
			} else if req.IsDefault {
				defaultSet[logbookID] = true
			}
			return syncLocationLogbookLinks(tx, loc.ID, targetLBIDs, defaultSet, now)
		}
		if req.IsDefault {
			if err := tx.Model(&model.LogbookStationLocation{}).
				Where("logbook_id = ? AND station_location_id <> ?", logbookID, loc.ID).
				Update("is_default", false).Error; err != nil {
				return err
			}
		}
		return tx.Model(&model.LogbookStationLocation{}).
			Where("logbook_id = ? AND station_location_id = ?", logbookID, loc.ID).
			Update("is_default", req.IsDefault).Error
	})
	if err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to update station location", "logbook_id", logbookID, "location_id", locID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to update station location")
		return
	}
	locsSlice := []model.StationLocation{loc}
	_ = s.enrichLocationsWithLinks(r.Context(), locsSlice, logbookID)
	loc = locsSlice[0]

	writeJSON(w, http.StatusOK, map[string]any{
		"location": loc,
	})
}

func (s *server) handleReapplyLocation(w http.ResponseWriter, r *http.Request) {
	logbookID := strings.TrimSpace(chi.URLParam(r, "id"))
	if _, _, ok := s.requireLogbookRole(w, r, logbookID, authz.ActionManageLocations); !ok {
		return
	}
	if s.deps.QSOs == nil {
		writeError(w, http.StatusServiceUnavailable, "QSO service is not configured")
		return
	}

	locID := strings.TrimSpace(chi.URLParam(r, "locId"))
	if locID == "" {
		writeError(w, http.StatusBadRequest, "location ID is required")
		return
	}

	updated, err := s.deps.QSOs.ReapplyStationLocation(r.Context(), logbookID, locID)
	if err != nil {
		if errors.Is(err, qso.ErrStationLocationNotFound) {
			writeError(w, http.StatusNotFound, "station location not found")
			return
		}
		s.deps.Logger.ErrorContext(r.Context(), "failed to reapply station location", "logbook_id", logbookID, "location_id", locID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to reapply station location")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"updated": updated,
	})
}
