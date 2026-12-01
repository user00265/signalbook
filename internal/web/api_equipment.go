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
	OwnerType     string `json:"owner_type"`
	OwnerID       string `json:"owner_id"`
	Name          string `json:"name"`
	Manufacturer  string `json:"manufacturer"`
	Model         string `json:"model"`
	MaxPowerWatts int    `json:"max_power_watts"`
	Notes         string `json:"notes"`
}

type antennaRequest struct {
	OwnerType   string `json:"owner_type"`
	OwnerID     string `json:"owner_id"`
	Name        string `json:"name"`
	AntennaType string `json:"antenna_type"`
	Bands       string `json:"bands"`
	Notes       string `json:"notes"`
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
			ID:          "demo-antenna-efhw",
			OwnerType:   model.EquipmentOwnerUser,
			OwnerID:     "demo-user",
			Name:        "40-10m EFHW",
			AntennaType: "EFHW",
			Bands:       "40m-10m",
			Notes:       "Sloper at 10m feedpoint",
			CreatedAt:   now,
			UpdatedAt:   now,
		},
		{
			ID:          "demo-antenna-hexbeam",
			OwnerType:   model.EquipmentOwnerUser,
			OwnerID:     "demo-user",
			Name:        "Hexbeam 20-6m",
			AntennaType: "Directional",
			Bands:       "20m-6m",
			Notes:       "Roof tower at 12m AGL",
			CreatedAt:   now,
			UpdatedAt:   now,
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

func validateRadioFields(req radioRequest) (name, manufacturer, modelName, notes string, msg string) {
	name = strings.TrimSpace(req.Name)
	if name == "" {
		return "", "", "", "", "name is required"
	}
	if utf8.RuneCountInString(name) > 128 {
		return "", "", "", "", "name must be 128 characters or fewer"
	}
	manufacturer = strings.TrimSpace(req.Manufacturer)
	if utf8.RuneCountInString(manufacturer) > 64 {
		return "", "", "", "", "manufacturer must be 64 characters or fewer"
	}
	modelName = strings.TrimSpace(req.Model)
	if utf8.RuneCountInString(modelName) > 64 {
		return "", "", "", "", "model must be 64 characters or fewer"
	}
	if req.MaxPowerWatts < 0 {
		return "", "", "", "", "max_power_watts must be zero or greater"
	}
	notes = strings.TrimSpace(req.Notes)
	return name, manufacturer, modelName, notes, ""
}

func validateAntennaFields(req antennaRequest) (name, antennaType, bands, notes string, msg string) {
	name = strings.TrimSpace(req.Name)
	if name == "" {
		return "", "", "", "", "name is required"
	}
	if utf8.RuneCountInString(name) > 128 {
		return "", "", "", "", "name must be 128 characters or fewer"
	}
	antennaType = strings.TrimSpace(req.AntennaType)
	if utf8.RuneCountInString(antennaType) > 64 {
		return "", "", "", "", "antenna_type must be 64 characters or fewer"
	}
	bands = strings.TrimSpace(req.Bands)
	if utf8.RuneCountInString(bands) > 128 {
		return "", "", "", "", "bands must be 128 characters or fewer"
	}
	notes = strings.TrimSpace(req.Notes)
	return name, antennaType, bands, notes, ""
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
	if s.deps.DB == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"items": demoRadios(),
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

	name, manufacturer, modelName, notes, validationErr := validateRadioFields(req)
	if validationErr != "" {
		writeError(w, http.StatusBadRequest, validationErr)
		return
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
				Name:          name,
				Manufacturer:  manufacturer,
				Model:         modelName,
				MaxPowerWatts: req.MaxPowerWatts,
				Notes:         notes,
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
		Name:          name,
		Manufacturer:  manufacturer,
		Model:         modelName,
		MaxPowerWatts: req.MaxPowerWatts,
		Notes:         notes,
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	if err := s.deps.DB.WithContext(r.Context()).Create(&item).Error; err != nil {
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

	name, manufacturer, modelName, notes, validationErr := validateRadioFields(req)
	if validationErr != "" {
		writeError(w, http.StatusBadRequest, validationErr)
		return
	}

	if s.deps.DB == nil {
		now := time.Now().UTC()
		writeJSON(w, http.StatusOK, map[string]any{
			"radio": model.Radio{
				ID:            radioID,
				OwnerType:     model.EquipmentOwnerUser,
				OwnerID:       "demo-user",
				Name:          name,
				Manufacturer:  manufacturer,
				Model:         modelName,
				MaxPowerWatts: req.MaxPowerWatts,
				Notes:         notes,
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

	item.Name = name
	item.Manufacturer = manufacturer
	item.Model = modelName
	item.MaxPowerWatts = req.MaxPowerWatts
	item.Notes = notes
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
	if s.deps.DB == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"items": demoAntennas(),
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

	name, antennaType, bands, notes, validationErr := validateAntennaFields(req)
	if validationErr != "" {
		writeError(w, http.StatusBadRequest, validationErr)
		return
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
				ID:          newID,
				OwnerType:   ownerType,
				OwnerID:     ownerID,
				Name:        name,
				AntennaType: antennaType,
				Bands:       bands,
				Notes:       notes,
				CreatedAt:   now,
				UpdatedAt:   now,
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
		ID:          antennaID,
		OwnerType:   ownerType,
		OwnerID:     ownerID,
		Name:        name,
		AntennaType: antennaType,
		Bands:       bands,
		Notes:       notes,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := s.deps.DB.WithContext(r.Context()).Create(&item).Error; err != nil {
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

	name, antennaType, bands, notes, validationErr := validateAntennaFields(req)
	if validationErr != "" {
		writeError(w, http.StatusBadRequest, validationErr)
		return
	}

	if s.deps.DB == nil {
		now := time.Now().UTC()
		writeJSON(w, http.StatusOK, map[string]any{
			"antenna": model.Antenna{
				ID:          antennaID,
				OwnerType:   model.EquipmentOwnerUser,
				OwnerID:     "demo-user",
				Name:        name,
				AntennaType: antennaType,
				Bands:       bands,
				Notes:       notes,
				CreatedAt:   now,
				UpdatedAt:   now,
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

	item.Name = name
	item.AntennaType = antennaType
	item.Bands = bands
	item.Notes = notes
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
