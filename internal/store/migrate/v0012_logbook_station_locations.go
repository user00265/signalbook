package migrate

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/pressly/goose/v3"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/user00265/signalbook/internal/id"
)

type v0012StationLocationAlter struct {
	OwnerType string `gorm:"column:owner_type;type:varchar(16);not null;default:'user';index:idx_loc_owner,priority:1"`
	OwnerID   string `gorm:"column:owner_id;type:char(36);not null;default:'';index:idx_loc_owner,priority:2"`
}

func (v0012StationLocationAlter) TableName() string { return "station_locations" }

type v0012LogbookStationLocation struct {
	ID                string    `gorm:"type:char(36);primaryKey"`
	LogbookID         string    `gorm:"type:char(36);not null;uniqueIndex:idx_lb_station_loc,priority:1"`
	StationLocationID string    `gorm:"type:char(36);not null;uniqueIndex:idx_lb_station_loc,priority:2;index"`
	IsDefault         bool      `gorm:"not null;default:false"`
	CreatedAt         time.Time `gorm:"not null"`
}

func (v0012LogbookStationLocation) TableName() string { return "logbook_station_locations" }

func v0012LogbookStationLocationsMigration(gormDB *gorm.DB) *goose.Migration {
	up := &goose.GoFunc{
		// Use RunDB rather than RunTx because MySQL/MariaDB DDL issues implicit commits.
		RunDB: func(ctx context.Context, _ *sql.DB) error {
			db := gormDB.WithContext(ctx)
			m := db.Migrator()

			for _, col := range []string{"OwnerType", "OwnerID"} {
				if !m.HasColumn(&v0012StationLocationAlter{}, col) {
					if err := m.AddColumn(&v0012StationLocationAlter{}, col); err != nil {
						return err
					}
				}
			}
			if !m.HasIndex(&v0012StationLocationAlter{}, "idx_loc_owner") {
				if err := m.CreateIndex(&v0012StationLocationAlter{}, "idx_loc_owner"); err != nil {
					return err
				}
			}

			if !m.HasTable(&v0012LogbookStationLocation{}) {
				if err := m.CreateTable(&v0012LogbookStationLocation{}); err != nil {
					return err
				}
			}

			// Backfill owner_type/owner_id and join-table links from existing station_locations.
			type locRow struct {
				ID        string
				LogbookID string
				OwnerType string
				OwnerID   string
				IsDefault bool
				CreatedAt time.Time
			}
			type lbRow struct {
				ID        string
				IsClub    bool
				CreatedBy string
			}

			var locs []locRow
			if err := db.Table("station_locations").
				Select("id, logbook_id, owner_type, owner_id, is_default, created_at").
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
				lbByID[lb.ID] = lb
			}

			now := time.Now().UTC()
			for _, loc := range locs {
				lbID := strings.TrimSpace(loc.LogbookID)
				if strings.TrimSpace(loc.OwnerID) == "" && lbID != "" {
					if lb, ok := lbByID[lbID]; ok {
						ownerType := "user"
						ownerID := strings.TrimSpace(lb.CreatedBy)
						if lb.IsClub {
							ownerType = "logbook"
							ownerID = strings.TrimSpace(lb.ID)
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
				}

				if lbID != "" {
					linkID, err := id.New()
					if err != nil {
						return err
					}
					createdAt := loc.CreatedAt
					if createdAt.IsZero() {
						createdAt = now
					}
					link := v0012LogbookStationLocation{
						ID:                linkID,
						LogbookID:         lbID,
						StationLocationID: loc.ID,
						IsDefault:         loc.IsDefault,
						CreatedAt:         createdAt,
					}
					if err := db.Clauses(clause.OnConflict{DoNothing: true}).Create(&link).Error; err != nil {
						return err
					}
				}
			}

			return nil
		},
	}

	down := &goose.GoFunc{
		RunDB: func(ctx context.Context, _ *sql.DB) error {
			m := gormDB.WithContext(ctx).Migrator()

			if m.HasTable(&v0012LogbookStationLocation{}) {
				if err := m.DropTable(&v0012LogbookStationLocation{}); err != nil {
					return err
				}
			}
			if m.HasIndex(&v0012StationLocationAlter{}, "idx_loc_owner") {
				if err := m.DropIndex(&v0012StationLocationAlter{}, "idx_loc_owner"); err != nil {
					return err
				}
			}
			for _, col := range []string{"OwnerID", "OwnerType"} {
				if m.HasColumn(&v0012StationLocationAlter{}, col) {
					if err := m.DropColumn(&v0012StationLocationAlter{}, col); err != nil {
						return err
					}
				}
			}
			return nil
		},
	}

	return goose.NewGoMigration(12, up, down)
}
