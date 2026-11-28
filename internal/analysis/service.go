// Package analysis computes maps, logbook statistics, award progress, and
// satellite pass/status views from logged QSOs and cached reference data.
package analysis

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"gorm.io/gorm"

	"github.com/user00265/signalbook/internal/radio"
	"github.com/user00265/signalbook/internal/store/model"
)

// ErrForbidden indicates that the user does not have access to the requested logbook.
var ErrForbidden = errors.New("analysis: access denied")

// Service queries logbook QSOs and reference datasets to produce analysis views.
type Service struct {
	db *gorm.DB
}

// NewService constructs an analysis Service backed by the given database handle.
func NewService(db *gorm.DB) *Service {
	return &Service{db: db}
}

// ResolveLogbookIDs resolves the set of logbook IDs accessible to userID.
// When personalScope is true, all non-club logbooks the user belongs to are returned.
// Otherwise, membership in logbookID is verified and []string{logbookID} is returned.
func (s *Service) ResolveLogbookIDs(ctx context.Context, userID, logbookID string, personalScope bool) ([]string, error) {
	uid := strings.TrimSpace(userID)
	if uid == "" {
		return nil, ErrForbidden
	}

	if personalScope {
		var ids []string
		err := s.db.WithContext(ctx).
			Model(&model.Logbook{}).
			Joins("JOIN logbook_members ON logbook_members.logbook_id = logbooks.id").
			Where("logbook_members.user_id = ? AND logbooks.is_club = ?", uid, false).
			Order("logbooks.created_at ASC").
			Pluck("logbooks.id", &ids).Error
		if err != nil {
			return nil, fmt.Errorf("analysis: resolve personal logbooks: %w", err)
		}
		return ids, nil
	}

	lbID := strings.TrimSpace(logbookID)
	if lbID == "" {
		return nil, ErrForbidden
	}

	var count int64
	if err := s.db.WithContext(ctx).
		Model(&model.LogbookMember{}).
		Where("logbook_id = ? AND user_id = ?", lbID, uid).
		Count(&count).Error; err != nil {
		return nil, fmt.Errorf("analysis: verify logbook membership: %w", err)
	}
	if count == 0 {
		return nil, ErrForbidden
	}

	return []string{lbID}, nil
}

// isConfirmed reports whether q has been confirmed via paper QSL or any online QSL service.
func isConfirmed(q model.QSO) bool {
	return strings.EqualFold(strings.TrimSpace(q.QSLRcvd), radio.QSLRcvdYes) ||
		strings.EqualFold(strings.TrimSpace(q.LoTWQSLRcvd), radio.QSLRcvdYes) ||
		strings.EqualFold(strings.TrimSpace(q.EQSLQSLRcvd), radio.QSLRcvdYes) ||
		strings.EqualFold(strings.TrimSpace(q.QRZQSLRcvd), radio.QSLRcvdYes) ||
		strings.EqualFold(strings.TrimSpace(q.ClubLogQSLRcvd), radio.QSLRcvdYes) ||
		strings.EqualFold(strings.TrimSpace(q.DCLQSLRcvd), radio.QSLRcvdYes)
}

// normalizeGrid4 extracts and validates a 4-character Maidenhead grid square.
func normalizeGrid4(grid string) string {
	g := strings.ToUpper(strings.TrimSpace(grid))
	if len(g) < 4 {
		return ""
	}
	g4 := g[:4]
	if g4[0] < 'A' || g4[0] > 'R' || g4[1] < 'A' || g4[1] > 'R' {
		return ""
	}
	if g4[2] < '0' || g4[2] > '9' || g4[3] < '0' || g4[3] > '9' {
		return ""
	}
	return g4
}

var bandRankTable = func() map[string]int {
	bands := radio.Bands()
	m := make(map[string]int, len(bands))
	for i, b := range bands {
		m[b.Name] = i
	}
	return m
}()

func bandRank(band string) int {
	if idx, ok := bandRankTable[radio.NormalizeBand(band)]; ok {
		return idx
	}
	return len(bandRankTable) + 1
}

// loadDXCCMap loads all DXCC entities keyed by ADIF number for fast enrichment lookups.
func (s *Service) loadDXCCMap(ctx context.Context) map[int]model.DXCCEntity {
	var rows []model.DXCCEntity
	if err := s.db.WithContext(ctx).Find(&rows).Error; err != nil {
		return map[int]model.DXCCEntity{}
	}
	out := make(map[int]model.DXCCEntity, len(rows))
	for _, r := range rows {
		out[r.ADIF] = r
	}
	return out
}
