package web

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"gorm.io/gorm"

	"github.com/user00265/signalbook/internal/authz"
	"github.com/user00265/signalbook/internal/id"
	"github.com/user00265/signalbook/internal/store/model"
)

type radioRequest struct {
	OwnerType     string   `json:"owner_type"`
	OwnerID       string   `json:"owner_id"`
	Name          string   `json:"name"`
	Manufacturer  string   `json:"manufacturer"`
	Model         string   `json:"model"`
	MaxPowerWatts int      `json:"max_power_watts"`
	Bands         []string `json:"bands"`
	SerialNumber  string   `json:"serial_number"`
	PurchaseDate  string   `json:"purchase_date"`
	Enabled       *bool    `json:"enabled"`
	Notes         string   `json:"notes"`
}

type antennaRequest struct {
	OwnerType     string   `json:"owner_type"`
	OwnerID       string   `json:"owner_id"`
	Name          string   `json:"name"`
	AntennaType   string   `json:"antenna_type"`
	Bands         []string `json:"bands"`
	MaxPowerWatts int      `json:"max_power_watts"`
	PurchaseDate  string   `json:"purchase_date"`
	Enabled       *bool    `json:"enabled"`
	Notes         string   `json:"notes"`
}

type validatedRadioFields struct {
	Name          string
	Manufacturer  string
	Model         string
	MaxPowerWatts int
	Bands         model.BandList
	SerialNumber  string
	PurchaseDate  string
	Notes         string
}

type validatedAntennaFields struct {
	Name          string
	AntennaType   string
	Bands         model.BandList
	MaxPowerWatts int
	PurchaseDate  string
	Notes         string
}

func demoRadios() []model.Radio {
	now := time.Now().UTC()
	return []model.Radio{
		{
			ID:            "demo-radio-ic7300",
			OwnerType:     model.EquipmentOwnerUser,
			OwnerID:       "demo-user",
			Name:          "Icom IC-7300",
			Manufacturer:  "Icom",
			Model:         "IC-7300",
			MaxPowerWatts: 100,
			Bands:         model.BandList{"160m", "80m", "60m", "40m", "30m", "20m", "17m", "15m", "12m", "10m", "6m"},
			SerialNumber:  "IC7300-02104819",
			PurchaseDate:  "2023-05-14",
			Enabled:       true,
			Notes:         "Primary HF/6m base transceiver",
			CreatedAt:     now,
			UpdatedAt:     now,
		},
		{
			ID:            "demo-radio-ic705",
			OwnerType:     model.EquipmentOwnerUser,
			OwnerID:       "demo-user",
			Name:          "Icom IC-705",
			Manufacturer:  "Icom",
			Model:         "IC-705",
			MaxPowerWatts: 10,
			Bands:         model.BandList{"160m", "80m", "60m", "40m", "30m", "20m", "17m", "15m", "12m", "10m", "6m", "2m", "70cm"},
			SerialNumber:  "IC705-11009342",
			PurchaseDate:  "2024-09-02",
			Enabled:       true,
			Notes:         "Portable QRP HF/VHF/UHF rig for POTA",
			CreatedAt:     now,
			UpdatedAt:     now,
		},
	}
}

func demoAntennas() []model.Antenna {
	now := time.Now().UTC()
	return []model.Antenna{
		{
			ID:            "demo-antenna-efhw",
			OwnerType:     model.EquipmentOwnerUser,
			OwnerID:       "demo-user",
			Name:          "40-10m EFHW",
			AntennaType:   "EFHW",
			Bands:         model.BandList{"40m", "20m", "15m", "10m"},
			MaxPowerWatts: 250,
			PurchaseDate:  "2023-06-01",
			Enabled:       true,
			Notes:         "Sloper at 10m feedpoint",
			CreatedAt:     now,
			UpdatedAt:     now,
		},
		{
			ID:            "demo-antenna-hexbeam",
			OwnerType:     model.EquipmentOwnerUser,
			OwnerID:       "demo-user",
			Name:          "Hexbeam 20-6m",
			AntennaType:   "Directional",
			Bands:         model.BandList{"20m", "17m", "15m", "12m", "10m", "6m"},
			MaxPowerWatts: 1500,
			PurchaseDate:  "2024-04-20",
			Enabled:       true,
			Notes:         "Roof tower at 12m AGL",
			CreatedAt:     now,
			UpdatedAt:     now,
		},
	}
}

func normalizeOptionalID(raw *string) *string {
	if raw == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*raw)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}

func equalStringPtr(a, b *string) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}

func (s *server) clubStationsEnabled(ctx context.Context) (bool, error) {
	appCfg, err := s.settingsService().Load(ctx)
	if err != nil {
		return false, err
	}
	return appCfg.EnableClubStations, nil
}

// visibleClubLogbookIDs returns club logbook IDs whose equipment should be
// included in GET /api/radios and GET /api/antennas. When requestedLogbookID is
// non-empty, it returns that logbook if it is a club logbook the user belongs to;
// when empty, it returns all club logbooks where the user has ActionManageLocations.
func (s *server) visibleClubLogbookIDs(ctx context.Context, userID, requestedLogbookID string) ([]string, error) {
	enabled, err := s.clubStationsEnabled(ctx)
	if err != nil {
		return nil, err
	}
	if !enabled {
		return nil, nil
	}

	type memberRow struct {
		LogbookID string
		Role      string
	}
	var rows []memberRow
	query := s.deps.DB.WithContext(ctx).
		Table("logbook_members").
		Select("logbook_members.logbook_id, logbook_members.role").
		Joins("JOIN logbooks ON logbooks.id = logbook_members.logbook_id").
		Where("logbook_members.user_id = ? AND logbooks.is_club = ?", userID, true)
	if requestedLogbookID != "" {
		query = query.Where("logbook_members.logbook_id = ?", requestedLogbookID)
	}
	if err := query.Scan(&rows).Error; err != nil {
		return nil, err
	}

	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		if requestedLogbookID != "" || authz.Can(row.Role, authz.ActionManageLocations) {
			ids = append(ids, row.LogbookID)
		}
	}
	return ids, nil
}

func (s *server) resolveEquipmentOwnerForCreate(
	w http.ResponseWriter,
	r *http.Request,
	userID, rawOwnerType, rawOwnerID string,
) (string, string, bool) {
	ownerType := strings.ToLower(strings.TrimSpace(rawOwnerType))
	if ownerType == "" {
		ownerType = model.EquipmentOwnerUser
	}

	switch ownerType {
	case model.EquipmentOwnerUser:
		trimmedOwnerID := strings.TrimSpace(rawOwnerID)
		if trimmedOwnerID != "" && trimmedOwnerID != userID {
			writeError(w, http.StatusForbidden, "cannot create personal equipment for another user")
			return "", "", false
		}
		return model.EquipmentOwnerUser, userID, true

	case model.EquipmentOwnerLogbook:
		ownerID := strings.TrimSpace(rawOwnerID)
		if ownerID == "" {
			writeError(w, http.StatusBadRequest, "owner_id is required when owner_type is logbook")
			return "", "", false
		}
		enabled, err := s.clubStationsEnabled(r.Context())
		if err != nil {
			s.deps.Logger.ErrorContext(r.Context(), "failed to load instance settings for club equipment check", "error", err)
			writeError(w, http.StatusInternalServerError, "failed to check instance settings")
			return "", "", false
		}
		if !enabled {
			writeError(w, http.StatusForbidden, "club stations are disabled by the instance administrator")
			return "", "", false
		}
		var lb model.Logbook
		if err := s.deps.DB.WithContext(r.Context()).Where("id = ?", ownerID).First(&lb).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				writeError(w, http.StatusNotFound, "logbook not found")
				return "", "", false
			}
			s.deps.Logger.ErrorContext(r.Context(), "failed to load logbook for equipment creation", "logbook_id", ownerID, "error", err)
			writeError(w, http.StatusInternalServerError, "failed to verify logbook")
			return "", "", false
		}
		if !lb.IsClub {
			writeError(w, http.StatusBadRequest, "logbook-owned equipment is only supported for club logbooks")
			return "", "", false
		}
		if _, _, ok := s.requireLogbookRole(w, r, ownerID, authz.ActionManageLocations); !ok {
			return "", "", false
		}
		return model.EquipmentOwnerLogbook, ownerID, true

	default:
		writeError(w, http.StatusBadRequest, "owner_type must be user or logbook")
		return "", "", false
	}
}

func (s *server) authorizeEquipmentMutation(
	w http.ResponseWriter,
	r *http.Request,
	userID, ownerType, ownerID string,
) bool {
	switch ownerType {
	case model.EquipmentOwnerUser:
		if ownerID != userID {
			writeError(w, http.StatusForbidden, "insufficient permissions")
			return false
		}
		return true
	case model.EquipmentOwnerLogbook:
		enabled, err := s.clubStationsEnabled(r.Context())
		if err != nil {
			s.deps.Logger.ErrorContext(r.Context(), "failed to load instance settings for club equipment mutation", "error", err)
			writeError(w, http.StatusInternalServerError, "failed to check instance settings")
			return false
		}
		if !enabled {
			writeError(w, http.StatusForbidden, "club stations are disabled by the instance administrator")
			return false
		}
		_, _, ok := s.requireLogbookRole(w, r, ownerID, authz.ActionManageLocations)
		return ok
	default:
		writeError(w, http.StatusForbidden, "insufficient permissions")
		return false
	}
}

func parseActiveOnlyQuery(r *http.Request) bool {
	v := strings.TrimSpace(r.URL.Query().Get("active_only"))
	return v == "1" || strings.EqualFold(v, "true")
}

func normalizeBandList(raw []string, maxJoinedLen int) (model.BandList, string) {
	seen := make(map[string]struct{}, len(raw))
	out := make(model.BandList, 0, len(raw))
	for _, entry := range raw {
		norm := strings.ToLower(strings.TrimSpace(entry))
		if norm == "" {
			continue
		}
		if _, dup := seen[norm]; dup {
			continue
		}
		seen[norm] = struct{}{}
		out = append(out, norm)
	}
	if maxJoinedLen > 0 && utf8.RuneCountInString(strings.Join(out, ",")) > maxJoinedLen {
		return nil, "bands must be 128 characters or fewer"
	}
	return out, ""
}

func validatePurchaseDate(raw string) (string, string) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", ""
	}
	if len(trimmed) != 10 {
		return "", "purchase_date must be in YYYY-MM-DD format"
	}
	if _, err := time.Parse("2006-01-02", trimmed); err != nil {
		return "", "purchase_date must be in YYYY-MM-DD format"
	}
	return trimmed, ""
}

func isRadioToggleOnly(req radioRequest) bool {
	return req.Enabled != nil &&
		strings.TrimSpace(req.Name) == "" &&
		strings.TrimSpace(req.Manufacturer) == "" &&
		strings.TrimSpace(req.Model) == "" &&
		req.MaxPowerWatts == 0 &&
		len(req.Bands) == 0 &&
		strings.TrimSpace(req.SerialNumber) == "" &&
		strings.TrimSpace(req.PurchaseDate) == "" &&
		strings.TrimSpace(req.Notes) == ""
}

func isAntennaToggleOnly(req antennaRequest) bool {
	return req.Enabled != nil &&
		strings.TrimSpace(req.Name) == "" &&
		strings.TrimSpace(req.AntennaType) == "" &&
		len(req.Bands) == 0 &&
		req.MaxPowerWatts == 0 &&
		strings.TrimSpace(req.PurchaseDate) == "" &&
		strings.TrimSpace(req.Notes) == ""
}

func validateRadioFields(req radioRequest) (validatedRadioFields, string) {
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return validatedRadioFields{}, "name is required"
	}
	if utf8.RuneCountInString(name) > 128 {
		return validatedRadioFields{}, "name must be 128 characters or fewer"
	}
	manufacturer := strings.TrimSpace(req.Manufacturer)
	if utf8.RuneCountInString(manufacturer) > 64 {
		return validatedRadioFields{}, "manufacturer must be 64 characters or fewer"
	}
	modelName := strings.TrimSpace(req.Model)
	if utf8.RuneCountInString(modelName) > 64 {
		return validatedRadioFields{}, "model must be 64 characters or fewer"
	}
	if req.MaxPowerWatts < 0 {
		return validatedRadioFields{}, "max_power_watts must be zero or greater"
	}
	bands, bandErr := normalizeBandList(req.Bands, 0)
	if bandErr != "" {
		return validatedRadioFields{}, bandErr
	}
	serialNumber := strings.TrimSpace(req.SerialNumber)
	if utf8.RuneCountInString(serialNumber) > 128 {
		return validatedRadioFields{}, "serial_number must be 128 characters or fewer"
	}
	purchaseDate, dateErr := validatePurchaseDate(req.PurchaseDate)
	if dateErr != "" {
		return validatedRadioFields{}, dateErr
	}
	return validatedRadioFields{
		Name:          name,
		Manufacturer:  manufacturer,
		Model:         modelName,
		MaxPowerWatts: req.MaxPowerWatts,
		Bands:         bands,
		SerialNumber:  serialNumber,
		PurchaseDate:  purchaseDate,
		Notes:         strings.TrimSpace(req.Notes),
	}, ""
}

func validateAntennaFields(req antennaRequest) (validatedAntennaFields, string) {
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return validatedAntennaFields{}, "name is required"
	}
	if utf8.RuneCountInString(name) > 128 {
		return validatedAntennaFields{}, "name must be 128 characters or fewer"
	}
	antennaType := strings.TrimSpace(req.AntennaType)
	if utf8.RuneCountInString(antennaType) > 64 {
		return validatedAntennaFields{}, "antenna_type must be 64 characters or fewer"
	}
	bands, bandErr := normalizeBandList(req.Bands, 128)
	if bandErr != "" {
		return validatedAntennaFields{}, bandErr
	}
	if req.MaxPowerWatts < 0 {
		return validatedAntennaFields{}, "max_power_watts must be zero or greater"
	}
	purchaseDate, dateErr := validatePurchaseDate(req.PurchaseDate)
	if dateErr != "" {
		return validatedAntennaFields{}, dateErr
	}
	return validatedAntennaFields{
		Name:          name,
		AntennaType:   antennaType,
		Bands:         bands,
		MaxPowerWatts: req.MaxPowerWatts,
		PurchaseDate:  purchaseDate,
		Notes:         strings.TrimSpace(req.Notes),
	}, ""
}

// validateLocationEquipmentDefaults verifies that optional station-location
// default radio and antenna IDs exist and belong to the right owner: club
// logbook gear for club logbooks, or personal gear for personal logbooks.
func (s *server) validateLocationEquipmentDefaults(
	ctx context.Context,
	lb model.Logbook,
	userID string,
	radioID, antennaID *string,
) (string, error) {
	expectedType := model.EquipmentOwnerUser
	expectedID := userID
	radioErrMsg := "default_radio_id must reference one of your personal radios"
	antennaErrMsg := "default_antenna_id must reference one of your personal antennas"
	if lb.IsClub {
		expectedType = model.EquipmentOwnerLogbook
		expectedID = lb.ID
		radioErrMsg = "default_radio_id must reference a radio owned by this club logbook"
		antennaErrMsg = "default_antenna_id must reference an antenna owned by this club logbook"
	}

	if radioID != nil {
		var count int64
		if err := s.deps.DB.WithContext(ctx).
			Model(&model.Radio{}).
			Where("id = ? AND owner_type = ? AND owner_id = ?", *radioID, expectedType, expectedID).
			Count(&count).Error; err != nil {
			return "", err
		}
		if count == 0 {
			return radioErrMsg, nil
		}
	}

	if antennaID != nil {
		var count int64
		if err := s.deps.DB.WithContext(ctx).
			Model(&model.Antenna{}).
			Where("id = ? AND owner_type = ? AND owner_id = ?", *antennaID, expectedType, expectedID).
			Count(&count).Error; err != nil {
			return "", err
		}
		if count == 0 {
			return antennaErrMsg, nil
		}
	}

	return "", nil
}

// validateEquipmentVisibleForQSO verifies that optional radio/antenna IDs on a
// QSO exist and are visible to userID in lb (the caller's personal gear, or the
// logbook's club gear when lb.IsClub is true).
func (s *server) validateEquipmentVisibleForQSO(
	ctx context.Context,
	lb model.Logbook,
	userID string,
	radioID, antennaID *string,
) (string, error) {
	if radioID != nil {
		var item model.Radio
		err := s.deps.DB.WithContext(ctx).Where("id = ?", *radioID).First(&item).Error
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return "selected radio not found", nil
			}
			return "", err
		}
		visible := (item.OwnerType == model.EquipmentOwnerUser && item.OwnerID == userID) ||
			(lb.IsClub && item.OwnerType == model.EquipmentOwnerLogbook && item.OwnerID == lb.ID)
		if !visible {
			return "selected radio is not accessible in this logbook", nil
		}
	}

	if antennaID != nil {
		var item model.Antenna
		err := s.deps.DB.WithContext(ctx).Where("id = ?", *antennaID).First(&item).Error
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return "selected antenna not found", nil
			}
			return "", err
		}
		visible := (item.OwnerType == model.EquipmentOwnerUser && item.OwnerID == userID) ||
			(lb.IsClub && item.OwnerType == model.EquipmentOwnerLogbook && item.OwnerID == lb.ID)
		if !visible {
			return "selected antenna is not accessible in this logbook", nil
		}
	}

	return "", nil
}

func (s *server) handleListRadios(w http.ResponseWriter, r *http.Request) {
	activeOnly := parseActiveOnlyQuery(r)
	if s.deps.DB == nil {
		items := demoRadios()
		if activeOnly {
			filtered := make([]model.Radio, 0, len(items))
			for _, item := range items {
				if item.Enabled {
					filtered = append(filtered, item)
				}
			}
			items = filtered
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"items": items,
		})
		return
	}
	userID, ok := userIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}

	requestedLogbookID := strings.TrimSpace(r.URL.Query().Get("logbook_id"))
	clubIDs, err := s.visibleClubLogbookIDs(r.Context(), userID, requestedLogbookID)
	if err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to resolve visible club logbooks for radios", "user_id", userID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to load radios")
		return
	}

	query := s.deps.DB.WithContext(r.Context()).Model(&model.Radio{})
	if len(clubIDs) > 0 {
		query = query.Where(
			"(owner_type = ? AND owner_id = ?) OR (owner_type = ? AND owner_id IN ?)",
			model.EquipmentOwnerUser, userID, model.EquipmentOwnerLogbook, clubIDs,
		)
	} else {
		query = query.Where("owner_type = ? AND owner_id = ?", model.EquipmentOwnerUser, userID)
	}
	if activeOnly {
		query = query.Where("enabled = ?", true)
	}

	var items []model.Radio
	if err := query.Order("owner_type ASC, name ASC").Find(&items).Error; err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to list radios", "user_id", userID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to load radios")
		return
	}
	if items == nil {
		items = make([]model.Radio, 0)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"items": items,
	})
}

func (s *server) handleCreateRadio(w http.ResponseWriter, r *http.Request) {
	var req radioRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	fields, validationErr := validateRadioFields(req)
	if validationErr != "" {
		writeError(w, http.StatusBadRequest, validationErr)
		return
	}

	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}

	if s.deps.DB == nil {
		newID, err := id.New()
		if err != nil {
			s.deps.Logger.ErrorContext(r.Context(), "failed to generate demo radio ID", "error", err)
			writeError(w, http.StatusInternalServerError, "failed to create radio")
			return
		}
		now := time.Now().UTC()
		ownerType := strings.ToLower(strings.TrimSpace(req.OwnerType))
		ownerID := strings.TrimSpace(req.OwnerID)
		if ownerType == "" {
			ownerType = model.EquipmentOwnerUser
			ownerID = "demo-user"
		}
		writeJSON(w, http.StatusCreated, map[string]any{
			"radio": model.Radio{
				ID:            newID,
				OwnerType:     ownerType,
				OwnerID:       ownerID,
				Name:          fields.Name,
				Manufacturer:  fields.Manufacturer,
				Model:         fields.Model,
				MaxPowerWatts: fields.MaxPowerWatts,
				Bands:         fields.Bands,
				SerialNumber:  fields.SerialNumber,
				PurchaseDate:  fields.PurchaseDate,
				Enabled:       enabled,
				Notes:         fields.Notes,
				CreatedAt:     now,
				UpdatedAt:     now,
			},
		})
		return
	}

	userID, ok := userIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}

	ownerType, ownerID, ok := s.resolveEquipmentOwnerForCreate(w, r, userID, req.OwnerType, req.OwnerID)
	if !ok {
		return
	}

	radioID, err := id.New()
	if err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to generate radio ID", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to create radio")
		return
	}

	now := time.Now().UTC()
	item := model.Radio{
		ID:            radioID,
		OwnerType:     ownerType,
		OwnerID:       ownerID,
		Name:          fields.Name,
		Manufacturer:  fields.Manufacturer,
		Model:         fields.Model,
		MaxPowerWatts: fields.MaxPowerWatts,
		Bands:         fields.Bands,
		SerialNumber:  fields.SerialNumber,
		PurchaseDate:  fields.PurchaseDate,
		Enabled:       enabled,
		Notes:         fields.Notes,
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	// Select("*") ensures an explicit enabled=false is persisted instead of falling back to GORM's default:true.
	if err := s.deps.DB.WithContext(r.Context()).Select("*").Create(&item).Error; err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to create radio", "user_id", userID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to create radio")
		return
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"radio": item,
	})
}

func (s *server) handleUpdateRadio(w http.ResponseWriter, r *http.Request) {
	radioID := strings.TrimSpace(chi.URLParam(r, "id"))
	if radioID == "" {
		writeError(w, http.StatusBadRequest, "radio ID is required")
		return
	}

	var req radioRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	toggleOnly := isRadioToggleOnly(req)
	var fields validatedRadioFields
	if !toggleOnly {
		var validationErr string
		fields, validationErr = validateRadioFields(req)
		if validationErr != "" {
			writeError(w, http.StatusBadRequest, validationErr)
			return
		}
	}

	if s.deps.DB == nil {
		now := time.Now().UTC()
		enabled := true
		if req.Enabled != nil {
			enabled = *req.Enabled
		}
		if toggleOnly {
			for _, demo := range demoRadios() {
				if demo.ID == radioID {
					demo.Enabled = enabled
					demo.UpdatedAt = now
					writeJSON(w, http.StatusOK, map[string]any{"radio": demo})
					return
				}
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"radio": model.Radio{
				ID:            radioID,
				OwnerType:     model.EquipmentOwnerUser,
				OwnerID:       "demo-user",
				Name:          fields.Name,
				Manufacturer:  fields.Manufacturer,
				Model:         fields.Model,
				MaxPowerWatts: fields.MaxPowerWatts,
				Bands:         fields.Bands,
				SerialNumber:  fields.SerialNumber,
				PurchaseDate:  fields.PurchaseDate,
				Enabled:       enabled,
				Notes:         fields.Notes,
				CreatedAt:     now,
				UpdatedAt:     now,
			},
		})
		return
	}

	userID, ok := userIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}

	var item model.Radio
	if err := s.deps.DB.WithContext(r.Context()).Where("id = ?", radioID).First(&item).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeError(w, http.StatusNotFound, "radio not found")
			return
		}
		s.deps.Logger.ErrorContext(r.Context(), "failed to load radio for update", "radio_id", radioID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to load radio")
		return
	}

	if !s.authorizeEquipmentMutation(w, r, userID, item.OwnerType, item.OwnerID) {
		return
	}

	if toggleOnly {
		item.Enabled = *req.Enabled
	} else {
		item.Name = fields.Name
		item.Manufacturer = fields.Manufacturer
		item.Model = fields.Model
		item.MaxPowerWatts = fields.MaxPowerWatts
		item.Bands = fields.Bands
		item.SerialNumber = fields.SerialNumber
		item.PurchaseDate = fields.PurchaseDate
		item.Notes = fields.Notes
		if req.Enabled != nil {
			item.Enabled = *req.Enabled
		}
	}
	item.UpdatedAt = time.Now().UTC()

	if err := s.deps.DB.WithContext(r.Context()).Save(&item).Error; err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to update radio", "radio_id", radioID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to update radio")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"radio": item,
	})
}

func (s *server) handleDeleteRadio(w http.ResponseWriter, r *http.Request) {
	radioID := strings.TrimSpace(chi.URLParam(r, "id"))
	if radioID == "" {
		writeError(w, http.StatusBadRequest, "radio ID is required")
		return
	}

	if s.deps.DB == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"id":      radioID,
			"deleted": true,
		})
		return
	}

	userID, ok := userIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}

	var item model.Radio
	if err := s.deps.DB.WithContext(r.Context()).Where("id = ?", radioID).First(&item).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeError(w, http.StatusNotFound, "radio not found")
			return
		}
		s.deps.Logger.ErrorContext(r.Context(), "failed to load radio for deletion", "radio_id", radioID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to load radio")
		return
	}

	if !s.authorizeEquipmentMutation(w, r, userID, item.OwnerType, item.OwnerID) {
		return
	}

	err := s.deps.DB.WithContext(r.Context()).Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&model.StationLocation{}).
			Where("default_radio_id = ?", radioID).
			Update("default_radio_id", nil).Error; err != nil {
			return err
		}
		if err := tx.Model(&model.QSO{}).
			Where("radio_id = ?", radioID).
			Update("radio_id", nil).Error; err != nil {
			return err
		}
		return tx.Delete(&item).Error
	})
	if err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to delete radio", "radio_id", radioID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to delete radio")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"id":      radioID,
		"deleted": true,
	})
}

func (s *server) handleListAntennas(w http.ResponseWriter, r *http.Request) {
	activeOnly := parseActiveOnlyQuery(r)
	if s.deps.DB == nil {
		items := demoAntennas()
		if activeOnly {
			filtered := make([]model.Antenna, 0, len(items))
			for _, item := range items {
				if item.Enabled {
					filtered = append(filtered, item)
				}
			}
			items = filtered
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"items": items,
		})
		return
	}
	userID, ok := userIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}

	requestedLogbookID := strings.TrimSpace(r.URL.Query().Get("logbook_id"))
	clubIDs, err := s.visibleClubLogbookIDs(r.Context(), userID, requestedLogbookID)
	if err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to resolve visible club logbooks for antennas", "user_id", userID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to load antennas")
		return
	}

	query := s.deps.DB.WithContext(r.Context()).Model(&model.Antenna{})
	if len(clubIDs) > 0 {
		query = query.Where(
			"(owner_type = ? AND owner_id = ?) OR (owner_type = ? AND owner_id IN ?)",
			model.EquipmentOwnerUser, userID, model.EquipmentOwnerLogbook, clubIDs,
		)
	} else {
		query = query.Where("owner_type = ? AND owner_id = ?", model.EquipmentOwnerUser, userID)
	}
	if activeOnly {
		query = query.Where("enabled = ?", true)
	}

	var items []model.Antenna
	if err := query.Order("owner_type ASC, name ASC").Find(&items).Error; err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to list antennas", "user_id", userID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to load antennas")
		return
	}
	if items == nil {
		items = make([]model.Antenna, 0)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"items": items,
	})
}

func (s *server) handleCreateAntenna(w http.ResponseWriter, r *http.Request) {
	var req antennaRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	fields, validationErr := validateAntennaFields(req)
	if validationErr != "" {
		writeError(w, http.StatusBadRequest, validationErr)
		return
	}

	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}

	if s.deps.DB == nil {
		newID, err := id.New()
		if err != nil {
			s.deps.Logger.ErrorContext(r.Context(), "failed to generate demo antenna ID", "error", err)
			writeError(w, http.StatusInternalServerError, "failed to create antenna")
			return
		}
		now := time.Now().UTC()
		ownerType := strings.ToLower(strings.TrimSpace(req.OwnerType))
		ownerID := strings.TrimSpace(req.OwnerID)
		if ownerType == "" {
			ownerType = model.EquipmentOwnerUser
			ownerID = "demo-user"
		}
		writeJSON(w, http.StatusCreated, map[string]any{
			"antenna": model.Antenna{
				ID:            newID,
				OwnerType:     ownerType,
				OwnerID:       ownerID,
				Name:          fields.Name,
				AntennaType:   fields.AntennaType,
				Bands:         fields.Bands,
				MaxPowerWatts: fields.MaxPowerWatts,
				PurchaseDate:  fields.PurchaseDate,
				Enabled:       enabled,
				Notes:         fields.Notes,
				CreatedAt:     now,
				UpdatedAt:     now,
			},
		})
		return
	}

	userID, ok := userIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}

	ownerType, ownerID, ok := s.resolveEquipmentOwnerForCreate(w, r, userID, req.OwnerType, req.OwnerID)
	if !ok {
		return
	}

	antennaID, err := id.New()
	if err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to generate antenna ID", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to create antenna")
		return
	}

	now := time.Now().UTC()
	item := model.Antenna{
		ID:            antennaID,
		OwnerType:     ownerType,
		OwnerID:       ownerID,
		Name:          fields.Name,
		AntennaType:   fields.AntennaType,
		Bands:         fields.Bands,
		MaxPowerWatts: fields.MaxPowerWatts,
		PurchaseDate:  fields.PurchaseDate,
		Enabled:       enabled,
		Notes:         fields.Notes,
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	// Select("*") ensures an explicit enabled=false is persisted instead of falling back to GORM's default:true.
	if err := s.deps.DB.WithContext(r.Context()).Select("*").Create(&item).Error; err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to create antenna", "user_id", userID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to create antenna")
		return
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"antenna": item,
	})
}

func (s *server) handleUpdateAntenna(w http.ResponseWriter, r *http.Request) {
	antennaID := strings.TrimSpace(chi.URLParam(r, "id"))
	if antennaID == "" {
		writeError(w, http.StatusBadRequest, "antenna ID is required")
		return
	}

	var req antennaRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	toggleOnly := isAntennaToggleOnly(req)
	var fields validatedAntennaFields
	if !toggleOnly {
		var validationErr string
		fields, validationErr = validateAntennaFields(req)
		if validationErr != "" {
			writeError(w, http.StatusBadRequest, validationErr)
			return
		}
	}

	if s.deps.DB == nil {
		now := time.Now().UTC()
		enabled := true
		if req.Enabled != nil {
			enabled = *req.Enabled
		}
		if toggleOnly {
			for _, demo := range demoAntennas() {
				if demo.ID == antennaID {
					demo.Enabled = enabled
					demo.UpdatedAt = now
					writeJSON(w, http.StatusOK, map[string]any{"antenna": demo})
					return
				}
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"antenna": model.Antenna{
				ID:            antennaID,
				OwnerType:     model.EquipmentOwnerUser,
				OwnerID:       "demo-user",
				Name:          fields.Name,
				AntennaType:   fields.AntennaType,
				Bands:         fields.Bands,
				MaxPowerWatts: fields.MaxPowerWatts,
				PurchaseDate:  fields.PurchaseDate,
				Enabled:       enabled,
				Notes:         fields.Notes,
				CreatedAt:     now,
				UpdatedAt:     now,
			},
		})
		return
	}

	userID, ok := userIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}

	var item model.Antenna
	if err := s.deps.DB.WithContext(r.Context()).Where("id = ?", antennaID).First(&item).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeError(w, http.StatusNotFound, "antenna not found")
			return
		}
		s.deps.Logger.ErrorContext(r.Context(), "failed to load antenna for update", "antenna_id", antennaID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to load antenna")
		return
	}

	if !s.authorizeEquipmentMutation(w, r, userID, item.OwnerType, item.OwnerID) {
		return
	}

	if toggleOnly {
		item.Enabled = *req.Enabled
	} else {
		item.Name = fields.Name
		item.AntennaType = fields.AntennaType
		item.Bands = fields.Bands
		item.MaxPowerWatts = fields.MaxPowerWatts
		item.PurchaseDate = fields.PurchaseDate
		item.Notes = fields.Notes
		if req.Enabled != nil {
			item.Enabled = *req.Enabled
		}
	}
	item.UpdatedAt = time.Now().UTC()

	if err := s.deps.DB.WithContext(r.Context()).Save(&item).Error; err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to update antenna", "antenna_id", antennaID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to update antenna")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"antenna": item,
	})
}

func (s *server) handleDeleteAntenna(w http.ResponseWriter, r *http.Request) {
	antennaID := strings.TrimSpace(chi.URLParam(r, "id"))
	if antennaID == "" {
		writeError(w, http.StatusBadRequest, "antenna ID is required")
		return
	}

	if s.deps.DB == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"id":      antennaID,
			"deleted": true,
		})
		return
	}

	userID, ok := userIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}

	var item model.Antenna
	if err := s.deps.DB.WithContext(r.Context()).Where("id = ?", antennaID).First(&item).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeError(w, http.StatusNotFound, "antenna not found")
			return
		}
		s.deps.Logger.ErrorContext(r.Context(), "failed to load antenna for deletion", "antenna_id", antennaID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to load antenna")
		return
	}

	if !s.authorizeEquipmentMutation(w, r, userID, item.OwnerType, item.OwnerID) {
		return
	}

	err := s.deps.DB.WithContext(r.Context()).Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&model.StationLocation{}).
			Where("default_antenna_id = ?", antennaID).
			Update("default_antenna_id", nil).Error; err != nil {
			return err
		}
		if err := tx.Model(&model.QSO{}).
			Where("antenna_id = ?", antennaID).
			Update("antenna_id", nil).Error; err != nil {
			return err
		}
		return tx.Delete(&item).Error
	})
	if err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to delete antenna", "antenna_id", antennaID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to delete antenna")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"id":      antennaID,
		"deleted": true,
	})
}
