// Package db opens and configures GORM database connections across supported SQL dialects.
package db

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"

	"github.com/user00265/signalbook/internal/logx"
)

// OpenOptions configures a database connection pool.
type OpenOptions struct {
	Driver          string
	DSN             string
	MaxOpenConns    int
	MaxIdleConns    int
	ConnMaxLifetime time.Duration
}

// Open initializes a GORM database handle for PostgreSQL, MySQL, or MariaDB,
// configures its connection pool, and verifies connectivity using ctx.
func Open(ctx context.Context, opts OpenOptions, log *slog.Logger) (*gorm.DB, error) {
	if strings.TrimSpace(opts.DSN) == "" {
		return nil, errors.New("db: dsn is required")
	}

	var dialector gorm.Dialector
	switch strings.ToLower(strings.TrimSpace(opts.Driver)) {
	case "postgres":
		dialector = postgres.Open(opts.DSN)
	case "mysql", "mariadb":
		dialector = mysql.Open(opts.DSN)
	default:
		return nil, fmt.Errorf("db: unsupported driver %q", opts.Driver)
	}

	glog := gormlogger.Discard
	if log != nil {
		glog = &gormSlogLogger{
			logger:               log.With("component", "db"),
			slowThreshold:        200 * time.Millisecond,
			ignoreRecordNotFound: true,
			level:                gormlogger.Info,
		}
	}

	gormDB, err := gorm.Open(dialector, &gorm.Config{
		Logger: glog,
		NowFunc: func() time.Time {
			return time.Now().UTC()
		},
	})
	if err != nil {
		return nil, fmt.Errorf("db: open %s connection: %w", opts.Driver, err)
	}

	sqlDB, err := gormDB.DB()
	if err != nil {
		return nil, fmt.Errorf("db: get underlying sql.DB: %w", err)
	}

	if opts.MaxOpenConns > 0 {
		sqlDB.SetMaxOpenConns(opts.MaxOpenConns)
	}
	if opts.MaxIdleConns > 0 {
		sqlDB.SetMaxIdleConns(opts.MaxIdleConns)
	}
	if opts.ConnMaxLifetime > 0 {
		sqlDB.SetConnMaxLifetime(opts.ConnMaxLifetime)
	}

	if err := sqlDB.PingContext(ctx); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("db: ping database: %w", err)
	}

	return gormDB, nil
}

type gormSlogLogger struct {
	logger               *slog.Logger
	slowThreshold        time.Duration
	ignoreRecordNotFound bool
	level                gormlogger.LogLevel
}

func (l *gormSlogLogger) LogMode(level gormlogger.LogLevel) gormlogger.Interface {
	cp := *l
	cp.level = level
	return &cp
}

func (l *gormSlogLogger) Info(ctx context.Context, msg string, data ...any) {
	if l.level >= gormlogger.Info && l.logger.Enabled(ctx, slog.LevelDebug) {
		l.logger.DebugContext(ctx, "gorm info", "detail", fmt.Sprintf(msg, data...))
	}
}

func (l *gormSlogLogger) Warn(ctx context.Context, msg string, data ...any) {
	if l.level >= gormlogger.Warn && l.logger.Enabled(ctx, slog.LevelWarn) {
		l.logger.WarnContext(ctx, "gorm warn", "detail", fmt.Sprintf(msg, data...))
	}
}

func (l *gormSlogLogger) Error(ctx context.Context, msg string, data ...any) {
	if l.level >= gormlogger.Error && l.logger.Enabled(ctx, slog.LevelError) {
		l.logger.ErrorContext(ctx, "gorm error", "detail", fmt.Sprintf(msg, data...))
	}
}

func (l *gormSlogLogger) Trace(ctx context.Context, begin time.Time, fc func() (string, int64), err error) {
	if l.level <= gormlogger.Silent {
		return
	}

	elapsed := time.Since(begin)
	switch {
	case err != nil && (!l.ignoreRecordNotFound || !errors.Is(err, gorm.ErrRecordNotFound)):
		if l.level >= gormlogger.Error && l.logger.Enabled(ctx, slog.LevelError) {
			sql, rows := fc()
			l.logger.ErrorContext(ctx, "sql query failed", "err", err, "elapsed", elapsed, "rows", rows, "sql", sql)
		}
	case l.slowThreshold > 0 && elapsed > l.slowThreshold:
		if l.level >= gormlogger.Warn && l.logger.Enabled(ctx, slog.LevelWarn) {
			sql, rows := fc()
			l.logger.WarnContext(ctx, "slow sql query", "elapsed", elapsed, "threshold", l.slowThreshold, "rows", rows, "sql", sql)
		}
	case l.level >= gormlogger.Info && l.logger.Enabled(ctx, logx.LevelTrace):
		sql, rows := fc()
		l.logger.Log(ctx, logx.LevelTrace, "sql query", "elapsed", elapsed, "rows", rows, "sql", sql)
	}
}

func (l *gormSlogLogger) ParamsFilter(_ context.Context, sql string, _ ...any) (string, []any) {
	return sql, nil
}
