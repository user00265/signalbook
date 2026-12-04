// Package qso implements QSO persistence, validation, enrichment,
// deduplication, keyset-paginated listing, and ADIF 3.1.8 import/export.
package qso

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/user00265/signalbook/internal/adif"
	"github.com/user00265/signalbook/internal/callsign"
	"github.com/user00265/signalbook/internal/geo"
	"github.com/user00265/signalbook/internal/id"
	"github.com/user00265/signalbook/internal/refdata"
	"github.com/user00265/signalbook/internal/store/model"
)

const (
	dedupeWindow = 15 * time.Minute
	defaultLimit = 50
	maxLimit     = 500
)

var (
	// ErrNotFound reports that the requested QSO does not exist in the logbook.
	ErrNotFound = errors.New("qso: not found")

	// ErrInvalidInput reports a QSO that failed validation.
	ErrInvalidInput = errors.New("qso: invalid input")

	// ErrStationLocationNotFound reports that the referenced station location
	// does not exist in the specified logbook.
	ErrStationLocationNotFound = errors.New("qso: station location not found")
)

// UpsertAction describes the outcome of a QSO Upsert call.
type UpsertAction string

const (
	ActionAdded   UpsertAction = "added"
	ActionMerged  UpsertAction = "merged"
	ActionSkipped UpsertAction = "skipped"
)

// ListFilter configures keyset-paginated QSO listing.
type ListFilter struct {
	LogbookID         string
	StationLocationID string
	Search            string
	Band         string
	Mode         string
	QSLConfirmed bool
	CursorTime   *time.Time
	CursorID     string
	Limit        int
}

// ListResult holds a page of QSOs and the cursor for the next page.
type ListResult struct {
	Items          []model.QSO
	NextCursorTime *time.Time
	NextCursorID   string
	HasMore        bool
}

// Service owns QSO CRUD, enrichment, deduplication, and ADIF I/O.
type Service struct {
	db      *gorm.DB
	refdata *refdata.Service
}

// NewService constructs a QSO Service backed by db and optional refData.
func NewService(db *gorm.DB, refData *refdata.Service) *Service {
	return &Service{db: db, refdata: refData}
}

// UpsertOptions configures optional behavior for Service.Upsert.
type UpsertOptions struct {
	// SkipLocationEquipmentDefaults prevents snapshotStationLocation from
	// inheriting the station location's default radio, antenna, and power.
	SkipLocationEquipmentDefaults bool
	// SkipDedupe inserts the QSO directly without checking for or merging
	// with an existing duplicate within the ±15 minute window.
	SkipDedupe bool
}

// Upsert is the single shared insert, enrichment, deduplication, and merge path
// used by both manual QSO entry and ADIF import.
func (s *Service) Upsert(ctx context.Context, input *model.QSO, opts UpsertOptions) (model.QSO, UpsertAction, error) {
	if input == nil {
		return model.QSO{}, "", fmt.Errorf("%w: nil QSO", ErrInvalidInput)
	}

	q := *input
	if err := normalizeAndValidate(&q); err != nil {
		return model.QSO{}, "", err
	}

	loc, err := s.loadStationLocation(ctx, q.LogbookID, q.StationLocationID)
	if err != nil {
		return model.QSO{}, "", err
	}
	snapshotStationLocation(&q, loc, !opts.SkipLocationEquipmentDefaults)
	if err := s.resolveEquipmentSnapshots(ctx, &q); err != nil {
		return model.QSO{}, "", err
	}
	s.enrichQSO(ctx, &q)

	if !opts.SkipDedupe {
		existing, found, err := s.findDuplicate(ctx, q)
		if err != nil {
			return model.QSO{}, "", err
		}
		if found {
			changed, err := mergeQSO(&existing, q)
			if err != nil {
				return model.QSO{}, "", err
			}
			if !changed {
				return existing, ActionSkipped, nil
			}
			existing.UpdatedAt = time.Now().UTC()
			if err := s.db.WithContext(ctx).Save(&existing).Error; err != nil {
				return model.QSO{}, "", fmt.Errorf("qso: save merged QSO: %w", err)
			}
			return existing, ActionMerged, nil
		}
	}

	if q.ID == "" {
		newID, err := id.New()
		if err != nil {
			return model.QSO{}, "", fmt.Errorf("qso: generate id: %w", err)
		}
		q.ID = newID
	} else if !id.IsValid(q.ID) {
		return model.QSO{}, "", fmt.Errorf("%w: invalid UUID %q", ErrInvalidInput, q.ID)
	}

	now := time.Now().UTC()
	if q.CreatedAt.IsZero() {
		q.CreatedAt = now
	}
	q.UpdatedAt = now

	if err := s.db.WithContext(ctx).Create(&q).Error; err != nil {
		return model.QSO{}, "", fmt.Errorf("qso: insert QSO: %w", err)
	}
	return q, ActionAdded, nil
}

// Get retrieves a single QSO scoped to logbookID.
func (s *Service) Get(ctx context.Context, logbookID, qsoID string) (model.QSO, error) {
	var q model.QSO
	err := s.db.WithContext(ctx).
		Where("id = ? AND logbook_id = ?", qsoID, logbookID).
		First(&q).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return model.QSO{}, ErrNotFound
		}
		return model.QSO{}, fmt.Errorf("qso: get: %w", err)
	}
	if q.CountryCode == "" && q.DXCC > 0 {
		q.CountryCode = refdata.DXCCCountryCode(q.DXCC)
	}
	return q, nil
}

// Update updates user-editable QSO and QSL fields on an existing QSO,
// re-validates RST and QSL status codes, and recomputes MainMode and DistanceKm.
func (s *Service) Update(ctx context.Context, logbookID, qsoID string, patch *model.QSO) (model.QSO, error) {
	if patch == nil {
		return model.QSO{}, fmt.Errorf("%w: nil patch", ErrInvalidInput)
	}

	existing, err := s.Get(ctx, logbookID, qsoID)
	if err != nil {
		return model.QSO{}, err
	}

	applyPatch(&existing, patch)
	if err := normalizeAndValidate(&existing); err != nil {
		return model.QSO{}, err
	}
	if err := s.resolveEquipmentSnapshots(ctx, &existing); err != nil {
		return model.QSO{}, err
	}

	if d, ok := geo.DistanceKm(existing.MyGridsquare, existing.Grid); ok {
		existing.DistanceKm = d
	} else {
		existing.DistanceKm = 0
	}

	existing.UpdatedAt = time.Now().UTC()
	if err := s.db.WithContext(ctx).Save(&existing).Error; err != nil {
		return model.QSO{}, fmt.Errorf("qso: update: %w", err)
	}
	return existing, nil
}

// Delete removes a QSO scoped to logbookID.
func (s *Service) Delete(ctx context.Context, logbookID, qsoID string) error {
	res := s.db.WithContext(ctx).
		Where("id = ? AND logbook_id = ?", qsoID, logbookID).
		Delete(&model.QSO{})
	if res.Error != nil {
		return fmt.Errorf("qso: delete: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// Move reassigns the specified QSOs from sourceLogbookID to targetLogbookID.
// When targetLocationID is empty, the target logbook's default station location
// (if any) is assigned to station_location_id while preserving historical MY_*
// snapshots on each QSO.
func (s *Service) Move(
	ctx context.Context,
	sourceLogbookID, targetLogbookID, targetLocationID string,
	qsoIDs []string,
) (int64, error) {
	srcID := strings.TrimSpace(sourceLogbookID)
	dstID := strings.TrimSpace(targetLogbookID)
	if srcID == "" || dstID == "" {
		return 0, fmt.Errorf("%w: source and target logbook IDs are required", ErrInvalidInput)
	}
	if srcID == dstID {
		return 0, fmt.Errorf("%w: target logbook must differ from source logbook", ErrInvalidInput)
	}

	cleanIDs := make([]string, 0, len(qsoIDs))
	seen := make(map[string]struct{}, len(qsoIDs))
	for _, raw := range qsoIDs {
		qid := strings.TrimSpace(raw)
		if qid == "" {
			continue
		}
		if _, dup := seen[qid]; dup {
			continue
		}
		seen[qid] = struct{}{}
		cleanIDs = append(cleanIDs, qid)
	}
	if len(cleanIDs) == 0 {
		return 0, fmt.Errorf("%w: at least one QSO ID is required", ErrInvalidInput)
	}

	resolvedLocID := strings.TrimSpace(targetLocationID)
	var linkedLocIDs []string
	if err := s.db.WithContext(ctx).
		Model(&model.LogbookStationLocation{}).
		Where("logbook_id = ?", dstID).
		Order("is_default DESC, created_at ASC").
		Pluck("station_location_id", &linkedLocIDs).Error; err != nil {
		return 0, fmt.Errorf("qso: load target logbook locations: %w", err)
	}
	linkedSet := make(map[string]struct{}, len(linkedLocIDs))
	for _, idStr := range linkedLocIDs {
		linkedSet[idStr] = struct{}{}
	}

	if resolvedLocID != "" {
		if _, err := s.loadStationLocation(ctx, dstID, resolvedLocID); err != nil {
			return 0, err
		}
	}

	defaultLocID := ""
	if len(linkedLocIDs) > 0 {
		defaultLocID = linkedLocIDs[0]
	}

	now := time.Now().UTC()
	var totalMoved int64
	if err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if resolvedLocID != "" || defaultLocID == "" {
			updates := map[string]any{
				"logbook_id": dstID,
				"updated_at": now,
			}
			if resolvedLocID != "" {
				updates["station_location_id"] = resolvedLocID
			}
			res := tx.Model(&model.QSO{}).
				Where("logbook_id = ? AND id IN ?", srcID, cleanIDs).
				Updates(updates)
			if res.Error != nil {
				return res.Error
			}
			totalMoved = res.RowsAffected
			return nil
		}

		// Preserve station_location_id for QSOs whose location is already linked to dstID;
		// reassign the rest to dstID's default location.
		var rows []struct {
			ID                string
			StationLocationID string
		}
		if err := tx.Model(&model.QSO{}).
			Select("id, station_location_id").
			Where("logbook_id = ? AND id IN ?", srcID, cleanIDs).
			Find(&rows).Error; err != nil {
			return err
		}

		keepLocIDs := make([]string, 0, len(rows))
		remapLocIDs := make([]string, 0, len(rows))
		for _, row := range rows {
			if _, ok := linkedSet[row.StationLocationID]; ok {
				keepLocIDs = append(keepLocIDs, row.ID)
			} else {
				remapLocIDs = append(remapLocIDs, row.ID)
			}
		}

		if len(keepLocIDs) > 0 {
			res := tx.Model(&model.QSO{}).
				Where("logbook_id = ? AND id IN ?", srcID, keepLocIDs).
				Updates(map[string]any{
					"logbook_id": dstID,
					"updated_at": now,
				})
			if res.Error != nil {
				return res.Error
			}
			totalMoved += res.RowsAffected
		}
		if len(remapLocIDs) > 0 {
			res := tx.Model(&model.QSO{}).
				Where("logbook_id = ? AND id IN ?", srcID, remapLocIDs).
				Updates(map[string]any{
					"logbook_id":          dstID,
					"station_location_id": defaultLocID,
					"updated_at":          now,
				})
			if res.Error != nil {
				return res.Error
			}
			totalMoved += res.RowsAffected
		}
		return nil
	}); err != nil {
		return 0, fmt.Errorf("qso: move: %w", err)
	}
	return totalMoved, nil
}

// List returns a page of QSOs using keyset pagination on (qso_start DESC, id DESC).
func (s *Service) List(ctx context.Context, filter ListFilter) (ListResult, error) {
	logbookID := strings.TrimSpace(filter.LogbookID)
	if logbookID == "" {
		return ListResult{}, fmt.Errorf("%w: logbook_id is required", ErrInvalidInput)
	}

	limit := filter.Limit
	if limit <= 0 {
		limit = defaultLimit
	}
	if limit > maxLimit {
		limit = maxLimit
	}

	query := s.db.WithContext(ctx).Model(&model.QSO{}).Where("logbook_id = ?", logbookID)
	if locID := strings.TrimSpace(filter.StationLocationID); locID != "" {
		query = query.Where("station_location_id = ?", locID)
	}

	if search := strings.TrimSpace(filter.Search); search != "" {
		pattern := "%" + strings.ToUpper(search) + "%"
		query = query.Where(
			"UPPER(qsos.call) LIKE ? OR UPPER(name) LIKE ? OR UPPER(qth) LIKE ? OR UPPER(grid) LIKE ? OR UPPER(comment) LIKE ?",
			pattern, pattern, pattern, pattern, pattern,
		)
	}
	if band := adif.NormalizeBand(filter.Band); band != "" {
		query = query.Where("band = ?", band)
	}
	if mode := strings.ToUpper(strings.TrimSpace(filter.Mode)); mode != "" {
		query = query.Where("mode = ? OR main_mode = ? OR submode = ?", mode, mode, mode)
	}
	if filter.QSLConfirmed {
		query = query.Where(
			"qsl_rcvd IN ('Y', 'V') OR lotw_qsl_rcvd IN ('Y', 'V') OR eqsl_qsl_rcvd IN ('Y', 'V') OR qrz_qsl_rcvd IN ('Y', 'V') OR clublog_qsl_rcvd IN ('Y', 'V') OR dcl_qsl_rcvd IN ('Y', 'V')",
		)
	}
	if filter.CursorTime != nil && filter.CursorID != "" {
		ct := filter.CursorTime.UTC()
		query = query.Where("(qso_start < ?) OR (qso_start = ? AND id < ?)", ct, ct, filter.CursorID)
	}

	var items []model.QSO
	if err := query.Order("qso_start DESC, id DESC").Limit(limit + 1).Find(&items).Error; err != nil {
		return ListResult{}, fmt.Errorf("qso: list: %w", err)
	}

	res := ListResult{Items: items}
	if len(items) > limit {
		res.HasMore = true
		res.Items = items[:limit]
		last := res.Items[limit-1]
		nextTime := last.QSOStart.UTC()
		res.NextCursorTime = &nextTime
		res.NextCursorID = last.ID
	}
	for i := range res.Items {
		if res.Items[i].CountryCode == "" && res.Items[i].DXCC > 0 {
			res.Items[i].CountryCode = refdata.DXCCCountryCode(res.Items[i].DXCC)
		}
	}
	return res, nil
}

// BulkPatch carries optional fields to apply across multiple selected QSOs.
// Nil pointer fields are left untouched; empty string pointers clear the field.
type BulkPatch struct {
	StationLocationID      string
	ReapplyStationSnapshot bool
	SetRadio               bool
	RadioID                *string
	MyRig                  string
	SetAntenna             bool
	AntennaID              *string
	MyAntenna              string
	PowerWatts             *float64
	PropMode               *string
	ContestID              *string
	MyPOTARef              *string
	MySOTARef              *string
	MyWWFFRef              *string
	QSLAction              string
}

// BulkUpdate applies patch to all QSOs in logbookID whose IDs are in qsoIDs.
func (s *Service) BulkUpdate(ctx context.Context, logbookID string, qsoIDs []string, patch BulkPatch) (int64, error) {
	logbookID = strings.TrimSpace(logbookID)
	if logbookID == "" {
		return 0, fmt.Errorf("%w: logbook_id is required", ErrInvalidInput)
	}

	cleanIDs := make([]string, 0, len(qsoIDs))
	seen := make(map[string]struct{}, len(qsoIDs))
	for _, raw := range qsoIDs {
		idStr := strings.TrimSpace(raw)
		if idStr == "" {
			continue
		}
		if _, dup := seen[idStr]; dup {
			continue
		}
		seen[idStr] = struct{}{}
		cleanIDs = append(cleanIDs, idStr)
	}
	if len(cleanIDs) == 0 {
		return 0, fmt.Errorf("%w: at least one QSO ID is required", ErrInvalidInput)
	}

	now := time.Now().UTC()
	updates := map[string]any{}

	if locID := strings.TrimSpace(patch.StationLocationID); locID != "" {
		loc, err := s.loadStationLocation(ctx, logbookID, locID)
		if err != nil {
			return 0, err
		}
		updates["station_location_id"] = loc.ID
		if patch.ReapplyStationSnapshot {
			updates["station_callsign"] = callsign.ParseCallsign(loc.StationCallsign).Normalized
			updates["my_gridsquare"] = strings.ToUpper(strings.TrimSpace(loc.Gridsquare))
			updates["my_dxcc"] = loc.DXCC
			updates["my_state"] = strings.ToUpper(strings.TrimSpace(loc.State))
			updates["my_county"] = strings.TrimSpace(loc.County)
			updates["my_iota"] = strings.ToUpper(strings.TrimSpace(loc.IOTA))
			updates["my_sota_ref"] = strings.ToUpper(strings.TrimSpace(loc.SOTARef))
			updates["my_pota_ref"] = strings.ToUpper(strings.TrimSpace(loc.POTARef))
			updates["my_wwff_ref"] = strings.ToUpper(strings.TrimSpace(loc.WWFFRef))
			updates["eqsl_qth_nickname"] = strings.TrimSpace(loc.EQSLQTHNickname)
		}
	}

	if patch.SetRadio {
		updates["radio_id"] = patch.RadioID
		updates["my_rig"] = strings.TrimSpace(patch.MyRig)
	}
	if patch.SetAntenna {
		updates["antenna_id"] = patch.AntennaID
		updates["my_antenna"] = strings.TrimSpace(patch.MyAntenna)
	}
	if patch.PowerWatts != nil {
		if *patch.PowerWatts < 0 {
			return 0, fmt.Errorf("%w: tx_pwr cannot be negative", ErrInvalidInput)
		}
		updates["tx_pwr"] = *patch.PowerWatts
	}
	if patch.PropMode != nil {
		updates["prop_mode"] = strings.ToUpper(strings.TrimSpace(*patch.PropMode))
	}
	if patch.ContestID != nil {
		updates["contest_id"] = strings.TrimSpace(*patch.ContestID)
	}
	if patch.MyPOTARef != nil {
		updates["my_pota_ref"] = strings.ToUpper(strings.TrimSpace(*patch.MyPOTARef))
	}
	if patch.MySOTARef != nil {
		updates["my_sota_ref"] = strings.ToUpper(strings.TrimSpace(*patch.MySOTARef))
	}
	if patch.MyWWFFRef != nil {
		updates["my_wwff_ref"] = strings.ToUpper(strings.TrimSpace(*patch.MyWWFFRef))
	}

	switch strings.ToLower(strings.TrimSpace(patch.QSLAction)) {
	case "":
	case "paper_sent":
		updates["qsl_sent"] = adif.QSLSentYes
		updates["qsl_sent_date"] = &now
	case "paper_rcvd":
		updates["qsl_rcvd"] = adif.QSLRcvdYes
		updates["qsl_rcvd_date"] = &now
	case "lotw_queued":
		updates["lotw_qsl_sent"] = adif.QSLSentQueued
	case "lotw_sent":
		updates["lotw_qsl_sent"] = adif.QSLSentYes
		updates["lotw_qsl_sent_date"] = &now
	case "qrz_queued":
		updates["qrz_upload_status"] = adif.QSLSentQueued
	case "eqsl_queued":
		updates["eqsl_qsl_sent"] = adif.QSLSentQueued
	case "clublog_queued":
		updates["clublog_upload_status"] = adif.QSLSentQueued
	default:
		return 0, fmt.Errorf("%w: unsupported qsl_action %q", ErrInvalidInput, patch.QSLAction)
	}

	if len(updates) == 0 {
		return 0, fmt.Errorf("%w: no fields specified for bulk update", ErrInvalidInput)
	}
	updates["updated_at"] = now

	res := s.db.WithContext(ctx).
		Model(&model.QSO{}).
		Where("logbook_id = ? AND id IN ?", logbookID, cleanIDs).
		Updates(updates)
	if res.Error != nil {
		return 0, fmt.Errorf("qso: bulk update: %w", res.Error)
	}
	return res.RowsAffected, nil
}

// ReapplyStationLocation bulk-updates the MY_* snapshot columns on every QSO in
// logbookID that references locationID.
func (s *Service) ReapplyStationLocation(ctx context.Context, logbookID, locationID string) (int64, error) {
	loc, err := s.loadStationLocation(ctx, logbookID, locationID)
	if err != nil {
		return 0, err
	}

	updates := map[string]any{
		"station_callsign": callsign.ParseCallsign(loc.StationCallsign).Normalized,
		"my_gridsquare":    strings.TrimSpace(loc.Gridsquare),
		"my_dxcc":          loc.DXCC,
		"my_state":         strings.TrimSpace(loc.State),
		"my_county":        strings.TrimSpace(loc.County),
		"my_iota":          strings.TrimSpace(loc.IOTA),
		"my_sota_ref":      strings.TrimSpace(loc.SOTARef),
		"my_pota_ref":       strings.TrimSpace(loc.POTARef),
		"my_wwff_ref":       strings.TrimSpace(loc.WWFFRef),
		"eqsl_qth_nickname": strings.TrimSpace(loc.EQSLQTHNickname),
		"updated_at":        time.Now().UTC(),
	}

	if loc.DefaultRadioID != nil {
		if radioID := strings.TrimSpace(*loc.DefaultRadioID); radioID != "" {
			name, ok, err := s.lookupRadioName(ctx, radioID)
			if err != nil {
				return 0, err
			}
			if ok {
				updates["radio_id"] = radioID
				updates["my_rig"] = name
			}
		}
	}
	if loc.DefaultAntennaID != nil {
		if antennaID := strings.TrimSpace(*loc.DefaultAntennaID); antennaID != "" {
			name, ok, err := s.lookupAntennaName(ctx, antennaID)
			if err != nil {
				return 0, err
			}
			if ok {
				updates["antenna_id"] = antennaID
				updates["my_antenna"] = name
			}
		}
	}
	if loc.PowerWatts > 0 {
		updates["tx_pwr"] = float64(loc.PowerWatts)
	}

	res := s.db.WithContext(ctx).
		Model(&model.QSO{}).
		Where("logbook_id = ? AND station_location_id = ?", logbookID, locationID).
		Updates(updates)
	if res.Error != nil {
		return 0, fmt.Errorf("qso: reapply station location: %w", res.Error)
	}
	return res.RowsAffected, nil
}

func (s *Service) loadStationLocation(ctx context.Context, logbookID, locationID string) (model.StationLocation, error) {
	var loc model.StationLocation
	err := s.db.WithContext(ctx).
		Joins("JOIN logbook_station_locations lsl ON lsl.station_location_id = station_locations.id").
		Where("station_locations.id = ? AND lsl.logbook_id = ?", locationID, logbookID).
		First(&loc).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return model.StationLocation{}, ErrStationLocationNotFound
		}
		return model.StationLocation{}, fmt.Errorf("qso: load station location: %w", err)
	}
	return loc, nil
}

func (s *Service) findDuplicate(ctx context.Context, q model.QSO) (model.QSO, bool, error) {
	windowStart := q.QSOStart.Add(-dedupeWindow)
	windowEnd := q.QSOStart.Add(dedupeWindow)

	query := s.db.WithContext(ctx).
		Where(map[string]any{"call": q.Call}).
		Where(
			"logbook_id = ? AND station_callsign = ? AND band = ? AND main_mode = ? AND qso_start >= ? AND qso_start <= ?",
			q.LogbookID, q.StationCallsign, q.Band, q.MainMode, windowStart, windowEnd,
		)
	if q.PropMode == "SAT" {
		query = query.Where("prop_mode = ? AND sat_name = ?", q.PropMode, q.SatName)
	}

	var existing model.QSO
	err := query.Order("qso_start ASC, id ASC").First(&existing).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return model.QSO{}, false, nil
		}
		return model.QSO{}, false, fmt.Errorf("qso: dedupe lookup: %w", err)
	}
	return existing, true, nil
}

func normalizeAndValidate(q *model.QSO) error {
	q.LogbookID = strings.TrimSpace(q.LogbookID)
	if q.LogbookID == "" {
		return fmt.Errorf("%w: logbook_id is required", ErrInvalidInput)
	}
	q.StationLocationID = strings.TrimSpace(q.StationLocationID)
	if q.StationLocationID == "" {
		return fmt.Errorf("%w: station_location_id is required", ErrInvalidInput)
	}

	q.Call = callsign.ParseCallsign(q.Call).Normalized
	if q.Call == "" {
		return fmt.Errorf("%w: call is required", ErrInvalidInput)
	}
	if !callsign.IsValidCallsign(q.Call) {
		return fmt.Errorf("%w: invalid callsign %q", ErrInvalidInput, q.Call)
	}

	q.Mode = strings.ToUpper(strings.TrimSpace(q.Mode))
	q.Submode = strings.ToUpper(strings.TrimSpace(q.Submode))
	if q.Mode == "" {
		return fmt.Errorf("%w: mode is required", ErrInvalidInput)
	}
	q.MainMode = adif.MainMode(q.Mode, q.Submode)

	q.Band = adif.NormalizeBand(q.Band)
	if q.Band == "" && q.FreqHz > 0 {
		if b, ok := adif.BandFromFreqHz(q.FreqHz); ok {
			q.Band = b
		}
	}
	if q.Band == "" {
		return fmt.Errorf("%w: band or valid freq_hz is required", ErrInvalidInput)
	}
	if !adif.IsValidBand(q.Band) {
		return fmt.Errorf("%w: invalid band %q", ErrInvalidInput, q.Band)
	}

	q.RXBand = adif.NormalizeBand(q.RXBand)
	if q.RXBand == "" && q.RXFreqHz > 0 {
		if b, ok := adif.BandFromFreqHz(q.RXFreqHz); ok {
			q.RXBand = b
		}
	}

	if q.QSOStart.IsZero() {
		return fmt.Errorf("%w: qso_start is required", ErrInvalidInput)
	}
	q.QSOStart = q.QSOStart.UTC()
	if q.QSOEnd != nil {
		end := q.QSOEnd.UTC()
		q.QSOEnd = &end
	}

	q.PropMode = strings.ToUpper(strings.TrimSpace(q.PropMode))
	q.SatName = strings.ToUpper(strings.TrimSpace(q.SatName))
	q.SatMode = strings.ToUpper(strings.TrimSpace(q.SatMode))
	q.Grid = strings.TrimSpace(q.Grid)
	q.MyGridsquare = strings.TrimSpace(q.MyGridsquare)
	q.EQSLQTHNickname = strings.TrimSpace(q.EQSLQTHNickname)
	if q.StationCallsign != "" {
		q.StationCallsign = callsign.ParseCallsign(q.StationCallsign).Normalized
	}
	if q.Operator != "" {
		q.Operator = callsign.ParseCallsign(q.Operator).Normalized
	}
	q.MyRig = strings.TrimSpace(q.MyRig)
	q.MyAntenna = strings.TrimSpace(q.MyAntenna)
	if q.RadioID != nil {
		trimmed := strings.TrimSpace(*q.RadioID)
		if trimmed == "" {
			q.RadioID = nil
		} else {
			q.RadioID = &trimmed
		}
	}
	if q.AntennaID != nil {
		trimmed := strings.TrimSpace(*q.AntennaID)
		if trimmed == "" {
			q.AntennaID = nil
		} else {
			q.AntennaID = &trimmed
		}
	}
	if q.TXPwr < 0 {
		return fmt.Errorf("%w: tx_pwr cannot be negative", ErrInvalidInput)
	}

	q.RSTSent = strings.TrimSpace(q.RSTSent)
	if q.RSTSent == "" {
		q.RSTSent = adif.DefaultRST(q.Mode, q.Submode, q.PropMode)
	}
	if err := adif.ValidateRST(q.Mode, q.Submode, q.RSTSent); err != nil {
		return fmt.Errorf("%w: rst_sent %q: %w", ErrInvalidInput, q.RSTSent, err)
	}

	q.RSTRcvd = strings.TrimSpace(q.RSTRcvd)
	if q.RSTRcvd == "" {
		q.RSTRcvd = adif.DefaultRST(q.Mode, q.Submode, q.PropMode)
	}
	if err := adif.ValidateRST(q.Mode, q.Submode, q.RSTRcvd); err != nil {
		return fmt.Errorf("%w: rst_rcvd %q: %w", ErrInvalidInput, q.RSTRcvd, err)
	}

	if err := normalizeQSLStatuses(q); err != nil {
		return err
	}
	return nil
}

func normalizeQSLStatuses(q *model.QSO) error {
	sentFields := []struct {
		name   string
		val    *string
		upload bool
	}{
		{"qsl_sent", &q.QSLSent, false},
		{"lotw_qsl_sent", &q.LoTWQSLSent, false},
		{"eqsl_qsl_sent", &q.EQSLQSLSent, false},
		{"qrz_upload_status", &q.QRZUploadStatus, true},
		{"club_log_upload_status", &q.ClubLogUploadStatus, true},
		{"hrd_log_upload_status", &q.HRDLogUploadStatus, true},
		{"dcl_qsl_sent", &q.DCLQSLSent, false},
	}
	for _, f := range sentFields {
		v := strings.ToUpper(strings.TrimSpace(*f.val))
		if v == "" {
			*f.val = adif.QSLSentNo
			continue
		}
		valid := adif.ValidQSLSent(v)
		if f.upload {
			valid = adif.ValidQSLUploadStatus(v)
		}
		if !valid {
			return fmt.Errorf("%w: invalid %s status %q", ErrInvalidInput, f.name, v)
		}
		*f.val = v
	}

	rcvdFields := []struct {
		name string
		val  *string
	}{
		{"qsl_rcvd", &q.QSLRcvd},
		{"lotw_qsl_rcvd", &q.LoTWQSLRcvd},
		{"eqsl_qsl_rcvd", &q.EQSLQSLRcvd},
		{"qrz_qsl_rcvd", &q.QRZQSLRcvd},
		{"club_log_qsl_rcvd", &q.ClubLogQSLRcvd},
		{"dcl_qsl_rcvd", &q.DCLQSLRcvd},
	}
	for _, f := range rcvdFields {
		v := strings.ToUpper(strings.TrimSpace(*f.val))
		if v == "" {
			*f.val = adif.QSLRcvdNo
			continue
		}
		if !adif.ValidQSLRcvd(v) {
			return fmt.Errorf("%w: invalid %s status %q", ErrInvalidInput, f.name, v)
		}
		*f.val = v
	}

	q.QSLSentVia = strings.ToUpper(strings.TrimSpace(q.QSLSentVia))
	if q.QSLSentVia != "" && !adif.ValidQSLSentVia(q.QSLSentVia) {
		return fmt.Errorf("%w: invalid qsl_sent_via %q", ErrInvalidInput, q.QSLSentVia)
	}
	return nil
}

func (s *Service) resolveEquipmentSnapshots(ctx context.Context, q *model.QSO) error {
	if q.RadioID != nil && *q.RadioID != "" && q.MyRig == "" {
		name, ok, err := s.lookupRadioName(ctx, *q.RadioID)
		if err != nil {
			return err
		}
		if ok {
			q.MyRig = name
		}
	}
	if q.AntennaID != nil && *q.AntennaID != "" && q.MyAntenna == "" {
		name, ok, err := s.lookupAntennaName(ctx, *q.AntennaID)
		if err != nil {
			return err
		}
		if ok {
			q.MyAntenna = name
		}
	}
	return nil
}

func (s *Service) lookupRadioName(ctx context.Context, radioID string) (string, bool, error) {
	var r model.Radio
	err := s.db.WithContext(ctx).Select("id", "name").Where("id = ?", radioID).First(&r).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return "", false, nil
		}
		return "", false, fmt.Errorf("qso: lookup radio %s: %w", radioID, err)
	}
	return strings.TrimSpace(r.Name), true, nil
}

func (s *Service) lookupAntennaName(ctx context.Context, antennaID string) (string, bool, error) {
	var a model.Antenna
	err := s.db.WithContext(ctx).Select("id", "name").Where("id = ?", antennaID).First(&a).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return "", false, nil
		}
		return "", false, fmt.Errorf("qso: lookup antenna %s: %w", antennaID, err)
	}
	return strings.TrimSpace(a.Name), true, nil
}

func snapshotStationLocation(q *model.QSO, loc model.StationLocation, applyEquipDefaults bool) {
	if q.StationCallsign == "" {
		q.StationCallsign = callsign.ParseCallsign(loc.StationCallsign).Normalized
	}
	if q.MyGridsquare == "" {
		q.MyGridsquare = strings.TrimSpace(loc.Gridsquare)
	}
	if q.MyDXCC == 0 {
		q.MyDXCC = loc.DXCC
	}
	if q.MyState == "" {
		q.MyState = strings.TrimSpace(loc.State)
	}
	if q.MyCounty == "" {
		q.MyCounty = strings.TrimSpace(loc.County)
	}
	if q.MyIOTA == "" {
		q.MyIOTA = strings.TrimSpace(loc.IOTA)
	}
	if q.MySOTARef == "" {
		q.MySOTARef = strings.TrimSpace(loc.SOTARef)
	}
	if q.MyPOTARef == "" {
		q.MyPOTARef = strings.TrimSpace(loc.POTARef)
	}
	if q.MyWWFFRef == "" {
		q.MyWWFFRef = strings.TrimSpace(loc.WWFFRef)
	}
	if q.EQSLQTHNickname == "" {
		q.EQSLQTHNickname = strings.TrimSpace(loc.EQSLQTHNickname)
	}
	if applyEquipDefaults {
		if (q.RadioID == nil || *q.RadioID == "") && q.MyRig == "" && loc.DefaultRadioID != nil {
			if idCopy := strings.TrimSpace(*loc.DefaultRadioID); idCopy != "" {
				q.RadioID = &idCopy
			}
		}
		if (q.AntennaID == nil || *q.AntennaID == "") && q.MyAntenna == "" && loc.DefaultAntennaID != nil {
			if idCopy := strings.TrimSpace(*loc.DefaultAntennaID); idCopy != "" {
				q.AntennaID = &idCopy
			}
		}
		if q.TXPwr <= 0 && loc.PowerWatts > 0 {
			q.TXPwr = float64(loc.PowerWatts)
		}
	}
}

func (s *Service) enrichQSO(ctx context.Context, q *model.QSO) {
	if s.refdata != nil && (q.DXCC == 0 || q.Country == "" || q.CountryCode == "" || q.CQZone == 0 || q.ITUZone == 0 || q.Grid == "" || q.State == "") {
		resolved := s.refdata.ResolveStationGeo(ctx, refdata.GeoQuery{
			Call:    q.Call,
			Date:    q.QSOStart,
			Grid:    q.Grid,
			POTARef: q.POTARef,
			SOTARef: q.SOTARef,
			WWFFRef: q.WWFFRef,
		})
		if q.Grid == "" && resolved.Grid != "" {
			q.Grid = resolved.Grid
		}
		if q.State == "" && resolved.State != "" {
			q.State = resolved.State
		}
		if q.DXCC == 0 && resolved.DXCC > 0 {
			q.DXCC = resolved.DXCC
		}
		if q.Country == "" && resolved.Country != "" {
			q.Country = resolved.Country
		}
		if q.CountryCode == "" && resolved.CountryCode != "" {
			q.CountryCode = resolved.CountryCode
		}
		if q.CQZone == 0 && resolved.CQZone > 0 {
			q.CQZone = resolved.CQZone
		}
		if q.ITUZone == 0 && resolved.ITUZone > 0 {
			q.ITUZone = resolved.ITUZone
		}
	}
	if q.DXCC > 0 && s.refdata != nil {
		// Match Wavelog: DXCC entity name from synced dxcc_entities (ADIF/ARRL "&" form)
		// is the canonical source of truth for Country whenever DXCC is known.
		if ent, ok := s.refdata.LookupDXCCByADIF(ctx, q.DXCC); ok && ent.Name != "" {
			q.Country = ent.Name
		}
	}
	if q.CountryCode == "" && q.DXCC > 0 {
		q.CountryCode = refdata.DXCCCountryCode(q.DXCC)
	}

	if q.DistanceKm == 0 && q.MyGridsquare != "" && q.Grid != "" {
		if d, ok := geo.DistanceKm(q.MyGridsquare, q.Grid); ok {
			q.DistanceKm = d
		}
	}
}

// mergeQSO fills only empty fields and upgrades QSL confirmation statuses on dst
// from incoming. It never overwrites non-empty user-entered values.
func mergeQSO(dst *model.QSO, incoming model.QSO) (bool, error) {
	changed := false

	mergeStr := func(target *string, val string) {
		if *target == "" && val != "" {
			*target = val
			changed = true
		}
	}
	mergeInt := func(target *int, val int) {
		if *target == 0 && val != 0 {
			*target = val
			changed = true
		}
	}
	mergeInt64 := func(target *int64, val int64) {
		if *target == 0 && val != 0 {
			*target = val
			changed = true
		}
	}
	mergeFloat64 := func(target *float64, val float64) {
		if *target == 0 && val > 0 {
			*target = val
			changed = true
		}
	}
	mergeStrPtr := func(target **string, val *string) {
		if (*target == nil || **target == "") && val != nil && *val != "" {
			v := *val
			*target = &v
			changed = true
		}
	}
	mergeTimePtr := func(target **time.Time, val *time.Time) {
		if *target == nil && val != nil {
			t := val.UTC()
			*target = &t
			changed = true
		}
	}
	mergeQSL := func(target *string, val string) {
		cur := strings.ToUpper(strings.TrimSpace(*target))
		inc := strings.ToUpper(strings.TrimSpace(val))
		if inc == "" || inc == adif.QSLRcvdNo {
			return
		}
		switch cur {
		case "", adif.QSLRcvdNo:
			if inc == adif.QSLRcvdRequested || inc == adif.QSLRcvdYes || inc == adif.QSLRcvdVerified || inc == adif.QSLUploadModified {
				*target = inc
				changed = true
			}
		case adif.QSLRcvdRequested:
			if inc == adif.QSLRcvdYes || inc == adif.QSLRcvdVerified {
				*target = inc
				changed = true
			}
		case adif.QSLRcvdYes:
			if inc == adif.QSLRcvdVerified {
				*target = inc
				changed = true
			}
		}
	}

	mergeTimePtr(&dst.QSOEnd, incoming.QSOEnd)
	mergeInt64(&dst.FreqHz, incoming.FreqHz)
	mergeStr(&dst.RXBand, incoming.RXBand)
	mergeInt64(&dst.RXFreqHz, incoming.RXFreqHz)
	mergeStr(&dst.Submode, incoming.Submode)
	mergeStr(&dst.RSTSent, incoming.RSTSent)
	mergeStr(&dst.RSTRcvd, incoming.RSTRcvd)
	mergeStr(&dst.Name, incoming.Name)
	mergeStr(&dst.QTH, incoming.QTH)
	mergeStr(&dst.Grid, incoming.Grid)
	mergeInt(&dst.DXCC, incoming.DXCC)
	mergeStr(&dst.Country, incoming.Country)
	mergeStr(&dst.CountryCode, incoming.CountryCode)
	mergeInt(&dst.CQZone, incoming.CQZone)
	mergeInt(&dst.ITUZone, incoming.ITUZone)
	mergeStr(&dst.State, incoming.State)
	mergeStr(&dst.County, incoming.County)
	mergeStr(&dst.IOTA, incoming.IOTA)
	mergeStr(&dst.SOTARef, incoming.SOTARef)
	mergeStr(&dst.POTARef, incoming.POTARef)
	mergeStr(&dst.WWFFRef, incoming.WWFFRef)
	mergeStr(&dst.DOK, incoming.DOK)
	mergeStr(&dst.PropMode, incoming.PropMode)
	mergeStr(&dst.SatName, incoming.SatName)
	mergeStr(&dst.SatMode, incoming.SatMode)
	mergeInt(&dst.DistanceKm, incoming.DistanceKm)
	mergeStr(&dst.Comment, incoming.Comment)
	mergeStr(&dst.Notes, incoming.Notes)
	mergeStr(&dst.Operator, incoming.Operator)
	mergeStr(&dst.MyGridsquare, incoming.MyGridsquare)
	mergeInt(&dst.MyDXCC, incoming.MyDXCC)
	mergeStr(&dst.MyState, incoming.MyState)
	mergeStr(&dst.MyCounty, incoming.MyCounty)
	mergeStr(&dst.MyIOTA, incoming.MyIOTA)
	mergeStr(&dst.MySOTARef, incoming.MySOTARef)
	mergeStr(&dst.MyPOTARef, incoming.MyPOTARef)
	mergeStr(&dst.MyWWFFRef, incoming.MyWWFFRef)
	mergeStr(&dst.EQSLQTHNickname, incoming.EQSLQTHNickname)
	if strings.TrimSpace(dst.MyRig) == "" {
		mergeStrPtr(&dst.RadioID, incoming.RadioID)
		mergeStr(&dst.MyRig, incoming.MyRig)
	}
	if strings.TrimSpace(dst.MyAntenna) == "" {
		mergeStrPtr(&dst.AntennaID, incoming.AntennaID)
		mergeStr(&dst.MyAntenna, incoming.MyAntenna)
	}
	mergeFloat64(&dst.TXPwr, incoming.TXPwr)

	mergeQSL(&dst.QSLSent, incoming.QSLSent)
	mergeStr(&dst.QSLSentVia, incoming.QSLSentVia)
	mergeQSL(&dst.QSLRcvd, incoming.QSLRcvd)
	mergeTimePtr(&dst.QSLSentDate, incoming.QSLSentDate)
	mergeTimePtr(&dst.QSLRcvdDate, incoming.QSLRcvdDate)
	mergeStr(&dst.QSLMsgSent, incoming.QSLMsgSent)
	mergeStr(&dst.QSLMsgRcvd, incoming.QSLMsgRcvd)

	mergeQSL(&dst.LoTWQSLSent, incoming.LoTWQSLSent)
	mergeQSL(&dst.LoTWQSLRcvd, incoming.LoTWQSLRcvd)
	mergeTimePtr(&dst.LoTWQSLSentDate, incoming.LoTWQSLSentDate)
	mergeTimePtr(&dst.LoTWQSLRcvdDate, incoming.LoTWQSLRcvdDate)

	mergeQSL(&dst.EQSLQSLSent, incoming.EQSLQSLSent)
	mergeQSL(&dst.EQSLQSLRcvd, incoming.EQSLQSLRcvd)
	mergeTimePtr(&dst.EQSLQSLSentDate, incoming.EQSLQSLSentDate)
	mergeTimePtr(&dst.EQSLQSLRcvdDate, incoming.EQSLQSLRcvdDate)

	mergeQSL(&dst.QRZUploadStatus, incoming.QRZUploadStatus)
	mergeTimePtr(&dst.QRZUploadDate, incoming.QRZUploadDate)
	mergeQSL(&dst.QRZQSLRcvd, incoming.QRZQSLRcvd)
	mergeTimePtr(&dst.QRZQSLRcvdDate, incoming.QRZQSLRcvdDate)

	mergeQSL(&dst.ClubLogUploadStatus, incoming.ClubLogUploadStatus)
	mergeTimePtr(&dst.ClubLogUploadDate, incoming.ClubLogUploadDate)
	mergeQSL(&dst.ClubLogQSLRcvd, incoming.ClubLogQSLRcvd)
	mergeTimePtr(&dst.ClubLogQSLRcvdDate, incoming.ClubLogQSLRcvdDate)

	mergeQSL(&dst.HRDLogUploadStatus, incoming.HRDLogUploadStatus)
	mergeTimePtr(&dst.HRDLogUploadDate, incoming.HRDLogUploadDate)

	mergeQSL(&dst.DCLQSLSent, incoming.DCLQSLSent)
	mergeQSL(&dst.DCLQSLRcvd, incoming.DCLQSLRcvd)
	mergeTimePtr(&dst.DCLQSLSentDate, incoming.DCLQSLSentDate)
	mergeTimePtr(&dst.DCLQSLRcvdDate, incoming.DCLQSLRcvdDate)

	if incoming.ExtraADIF != "" {
		merged, extraChanged, err := mergeExtraADIF(dst.ExtraADIF, incoming.ExtraADIF)
		if err != nil {
			return false, err
		}
		if extraChanged {
			dst.ExtraADIF = merged
			changed = true
		}
	}

	if dst.DistanceKm == 0 && dst.MyGridsquare != "" && dst.Grid != "" {
		if d, ok := geo.DistanceKm(dst.MyGridsquare, dst.Grid); ok {
			dst.DistanceKm = d
			changed = true
		}
	}

	return changed, nil
}

func mergeExtraADIF(existingJSON, incomingJSON string) (string, bool, error) {
	incoming := make(map[string]string)
	if err := json.Unmarshal([]byte(incomingJSON), &incoming); err != nil {
		return existingJSON, false, fmt.Errorf("qso: parse incoming extra_adif: %w", err)
	}
	if len(incoming) == 0 {
		return existingJSON, false, nil
	}

	existing := make(map[string]string)
	if existingJSON != "" {
		if err := json.Unmarshal([]byte(existingJSON), &existing); err != nil {
			return existingJSON, false, fmt.Errorf("qso: parse existing extra_adif: %w", err)
		}
	}

	changed := false
	for k, v := range incoming {
		if v == "" {
			continue
		}
		if cur, ok := existing[k]; !ok || cur == "" {
			existing[k] = v
			changed = true
		}
	}
	if !changed {
		return existingJSON, false, nil
	}

	b, err := json.Marshal(existing)
	if err != nil {
		return existingJSON, false, fmt.Errorf("qso: marshal extra_adif: %w", err)
	}
	return string(b), true, nil
}

func applyPatch(dst *model.QSO, patch *model.QSO) {
	if patch.StationLocationID != "" {
		dst.StationLocationID = patch.StationLocationID
	}
	if patch.Call != "" {
		dst.Call = patch.Call
	}
	if !patch.QSOStart.IsZero() {
		dst.QSOStart = patch.QSOStart
	}
	dst.QSOEnd = patch.QSOEnd
	if patch.Band != "" || patch.FreqHz > 0 {
		dst.Band = patch.Band
		dst.FreqHz = patch.FreqHz
	}
	dst.RXBand = patch.RXBand
	dst.RXFreqHz = patch.RXFreqHz
	if patch.Mode != "" {
		dst.Mode = patch.Mode
	}
	dst.Submode = patch.Submode
	if patch.RSTSent != "" {
		dst.RSTSent = patch.RSTSent
	}
	if patch.RSTRcvd != "" {
		dst.RSTRcvd = patch.RSTRcvd
	}
	dst.Name = patch.Name
	dst.QTH = patch.QTH
	dst.Grid = patch.Grid
	dst.DXCC = patch.DXCC
	dst.Country = patch.Country
	dst.CountryCode = patch.CountryCode
	dst.CQZone = patch.CQZone
	dst.ITUZone = patch.ITUZone
	dst.State = patch.State
	dst.County = patch.County
	dst.IOTA = patch.IOTA
	dst.SOTARef = patch.SOTARef
	dst.POTARef = patch.POTARef
	dst.WWFFRef = patch.WWFFRef
	dst.DOK = patch.DOK
	dst.PropMode = patch.PropMode
	dst.SatName = patch.SatName
	dst.SatMode = patch.SatMode
	dst.Comment = patch.Comment
	dst.Notes = patch.Notes
	if patch.StationCallsign != "" {
		dst.StationCallsign = patch.StationCallsign
	}
	dst.Operator = patch.Operator
	dst.MyGridsquare = patch.MyGridsquare
	dst.MyDXCC = patch.MyDXCC
	dst.MyState = patch.MyState
	dst.MyCounty = patch.MyCounty
	dst.MyIOTA = patch.MyIOTA
	dst.MySOTARef = patch.MySOTARef
	dst.MyPOTARef = patch.MyPOTARef
	dst.MyWWFFRef = patch.MyWWFFRef
	dst.EQSLQTHNickname = patch.EQSLQTHNickname
	dst.RadioID = patch.RadioID
	dst.AntennaID = patch.AntennaID
	dst.MyRig = patch.MyRig
	dst.MyAntenna = patch.MyAntenna
	dst.TXPwr = patch.TXPwr

	if patch.QSLSent != "" {
		dst.QSLSent = patch.QSLSent
	}
	dst.QSLSentVia = patch.QSLSentVia
	if patch.QSLRcvd != "" {
		dst.QSLRcvd = patch.QSLRcvd
	}
	dst.QSLSentDate = patch.QSLSentDate
	dst.QSLRcvdDate = patch.QSLRcvdDate
	dst.QSLMsgSent = patch.QSLMsgSent
	dst.QSLMsgRcvd = patch.QSLMsgRcvd

	if patch.LoTWQSLSent != "" {
		dst.LoTWQSLSent = patch.LoTWQSLSent
	}
	if patch.LoTWQSLRcvd != "" {
		dst.LoTWQSLRcvd = patch.LoTWQSLRcvd
	}
	dst.LoTWQSLSentDate = patch.LoTWQSLSentDate
	dst.LoTWQSLRcvdDate = patch.LoTWQSLRcvdDate

	if patch.EQSLQSLSent != "" {
		dst.EQSLQSLSent = patch.EQSLQSLSent
	}
	if patch.EQSLQSLRcvd != "" {
		dst.EQSLQSLRcvd = patch.EQSLQSLRcvd
	}
	dst.EQSLQSLSentDate = patch.EQSLQSLSentDate
	dst.EQSLQSLRcvdDate = patch.EQSLQSLRcvdDate

	if patch.QRZUploadStatus != "" {
		dst.QRZUploadStatus = patch.QRZUploadStatus
	}
	dst.QRZUploadDate = patch.QRZUploadDate
	if patch.QRZQSLRcvd != "" {
		dst.QRZQSLRcvd = patch.QRZQSLRcvd
	}
	dst.QRZQSLRcvdDate = patch.QRZQSLRcvdDate

	if patch.ClubLogUploadStatus != "" {
		dst.ClubLogUploadStatus = patch.ClubLogUploadStatus
	}
	dst.ClubLogUploadDate = patch.ClubLogUploadDate
	if patch.ClubLogQSLRcvd != "" {
		dst.ClubLogQSLRcvd = patch.ClubLogQSLRcvd
	}
	dst.ClubLogQSLRcvdDate = patch.ClubLogQSLRcvdDate

	if patch.HRDLogUploadStatus != "" {
		dst.HRDLogUploadStatus = patch.HRDLogUploadStatus
	}
	dst.HRDLogUploadDate = patch.HRDLogUploadDate

	if patch.DCLQSLSent != "" {
		dst.DCLQSLSent = patch.DCLQSLSent
	}
	if patch.DCLQSLRcvd != "" {
		dst.DCLQSLRcvd = patch.DCLQSLRcvd
	}
	dst.DCLQSLSentDate = patch.DCLQSLSentDate
	dst.DCLQSLRcvdDate = patch.DCLQSLRcvdDate

	if patch.ExtraADIF != "" {
		dst.ExtraADIF = patch.ExtraADIF
	}
	dst.ExtraADIF = stripExtraADIFKeys(dst.ExtraADIF, "MY_RIG", "MY_ANTENNA", "TX_PWR")
}

func stripExtraADIFKeys(extraJSON string, keys ...string) string {
	if extraJSON == "" || len(keys) == 0 {
		return extraJSON
	}
	m := make(map[string]string)
	if err := json.Unmarshal([]byte(extraJSON), &m); err != nil {
		return extraJSON
	}
	removed := false
	for _, k := range keys {
		if _, ok := m[k]; ok {
			delete(m, k)
			removed = true
		}
	}
	if !removed {
		return extraJSON
	}
	if len(m) == 0 {
		return ""
	}
	b, err := json.Marshal(m)
	if err != nil {
		return extraJSON
	}
	return string(b)
}
