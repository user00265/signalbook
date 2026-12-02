package migrate

import (
	"context"
	"database/sql"
	"strings"

	"github.com/pressly/goose/v3"
	"gorm.io/gorm"
)

func v0013BackfillStationLocationOwnerMigration(gormDB *gorm.DB) *goose.Migration {
	up := &goose.GoFunc{
		RunDB: func(ctx context.Context, _ *sql.DB) error {
			db := gormDB.WithContext(ctx)

			type locRow struct {
				ID        string
				LogbookID string
				OwnerType string
				OwnerID   string
			}
			type lbRow struct {
				ID        string
				IsClub    bool
				CreatedBy string
			}

			var locs []locRow
			if err := db.Table("station_locations").
				Select("id, logbook_id, owner_type, owner_id").
				Find(&locs).Error; err != nil {
				return err
			}
			if len(locs) == 0 {
				return nil
			}

			var lbs []lbRow
			if err := db.Table("logbooks").
				Select("id, is_club, created_by").
				Find(&lbs).Error; err != nil {
				return err
			}
			lbByID := make(map[string]lbRow, len(lbs))
			for _, lb := range lbs {
				lbByID[strings.TrimSpace(lb.ID)] = lb
			}

			for _, loc := range locs {
				if strings.TrimSpace(loc.OwnerID) != "" {
					continue
				}
				lbID := strings.TrimSpace(loc.LogbookID)
				if lbID == "" {
					continue
				}
				lb, ok := lbByID[lbID]
				if !ok {
					continue
				}
				ownerType := "user"
				ownerID := strings.TrimSpace(lb.CreatedBy)
				if lb.IsClub {
					ownerType = "logbook"
					ownerID = strings.TrimSpace(lb.ID)
				}
				if ownerID == "" {
					continue
				}
				if err := db.Table("station_locations").
					Where("id = ?", loc.ID).
					Updates(map[string]any{
						"owner_type": ownerType,
						"owner_id":   ownerID,
					}).Error; err != nil {
					return err
				}
			}

			return nil
		},
	}

	down := &goose.GoFunc{
		RunDB: func(_ context.Context, _ *sql.DB) error {
			return nil
		},
	}

	return goose.NewGoMigration(13, up, down)
}
