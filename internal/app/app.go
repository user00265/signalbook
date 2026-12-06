// Package app is the single dependency-wiring and lifecycle site for Signal Book.
package app

import (
	"context"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/hibiken/asynq"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/user00265/signalbook/internal/analysis"
	"github.com/user00265/signalbook/internal/auth"
	"github.com/user00265/signalbook/internal/authz"
	"github.com/user00265/signalbook/internal/blobstore"
	"github.com/user00265/signalbook/internal/callbook"
	"github.com/user00265/signalbook/internal/callsign"
	"github.com/user00265/signalbook/internal/config"
	"github.com/user00265/signalbook/internal/crypto"
	"github.com/user00265/signalbook/internal/httpx"
	"github.com/user00265/signalbook/internal/id"
	"github.com/user00265/signalbook/internal/lease"
	"github.com/user00265/signalbook/internal/logx"
	"github.com/user00265/signalbook/internal/lotw"
	"github.com/user00265/signalbook/internal/mailer"
	"github.com/user00265/signalbook/internal/qso"
	"github.com/user00265/signalbook/internal/queue"
	"github.com/user00265/signalbook/internal/refdata"
	"github.com/user00265/signalbook/internal/session"
	"github.com/user00265/signalbook/internal/settings"
	"github.com/user00265/signalbook/internal/store/db"
	"github.com/user00265/signalbook/internal/store/migrate"
	"github.com/user00265/signalbook/internal/store/model"
	"github.com/user00265/signalbook/internal/syncer"
	"github.com/user00265/signalbook/internal/web"
	"github.com/user00265/signalbook/internal/worker"
)

// Build metadata injected at build time via -ldflags -X.
var (
	Version   = "dev"
	Revision  = "unknown"
	BuildTime = "unknown"
)

const (
	frontendRole          = "frontend"
	redisPingTimeout      = 5 * time.Second
	defaultLogbookName    = "General"
	defaultLocationName   = "Default"
	emailBlindIndexDomain = "users.email"
)

// Options configures application construction in New.
type Options struct {
	ConfigPath        string
	Role              string
	RequireEncryption bool
}

// App holds all wired runtime dependencies for frontend, worker, and CLI commands.
type App struct {
	Config     *config.Config
	Logger     *slog.Logger
	InstanceID string
	DB         *gorm.DB
	Redis      *redis.Client
	Keyring    *crypto.Keyring
	Blobs      blobstore.Store
	Settings   *settings.Service
	Mailer     *mailer.Service
	QSOs       *qso.Service
	RefData    *refdata.Service
	LoTW       *lotw.Service
	Callbook   *callbook.Service
	Syncer     *syncer.Service
	Analysis   *analysis.Service
	OIDC       *auth.OIDCClient
	Leases     lease.Store
	Sessions   session.Store
	Queue      queue.Queue
	HTTPClient *http.Client
	Worker     *worker.Runtime
	Router     http.Handler
}

// New loads configuration and wires every subsystem for the requested role.
func New(ctx context.Context, opts Options) (*App, error) {
	cfg, err := config.Load(opts.ConfigPath)
	if err != nil {
		return nil, fmt.Errorf("app: load config: %w", err)
	}

	logger := logx.New(cfg.Log.Level, cfg.Log.Format)

	instanceID, err := id.New()
	if err != nil {
		return nil, fmt.Errorf("app: generate instance id: %w", err)
	}

	logger.InfoContext(
		ctx,
		"starting signalbook",
		"role", opts.Role,
		"version", Version,
		"instance_id", instanceID,
		"log_level", cfg.Log.Level,
		"log_format", cfg.Log.Format,
		"db_driver", cfg.Database.Driver,
		"redis_enabled", strings.TrimSpace(cfg.Redis.Addr) != "",
		"encryption_enabled", cfg.Encryption.Enabled,
		"storage_backend", cfg.Storage.Backend,
		"oidc_enabled", cfg.OIDC.Enabled,
		"trusted_proxies", len(cfg.Proxy.TrustedProxies),
		"listen_addrs", cfg.Server.ListenAddrs,
		"listen_port", cfg.Server.ListenPort,
	)

	gormDB, err := db.Open(ctx, db.OpenOptions{
		Driver:          cfg.Database.Driver,
		DSN:             cfg.Database.DSN,
		MaxOpenConns:    cfg.Database.MaxOpenConns,
		MaxIdleConns:    cfg.Database.MaxIdleConns,
		ConnMaxLifetime: cfg.Database.ConnMaxLifetime,
	}, logger)
	if err != nil {
		return nil, fmt.Errorf("app: open database: %w", err)
	}

	a := &App{
		Config:     cfg,
		Logger:     logger,
		InstanceID: instanceID,
		DB:         gormDB,
	}

	cleanup := true
	defer func() {
		if cleanup {
			_ = a.Close()
		}
	}()

	switch opts.Role {
	case "frontend", "serve":
		migProvider, err := migrate.NewProvider(gormDB, cfg.Database.Driver, logger)
		if err != nil {
			return nil, fmt.Errorf("app: create migration provider: %w", err)
		}
		results, err := migProvider.Up(ctx)
		if err != nil {
			return nil, fmt.Errorf("app: run startup migrations: %w", err)
		}
		if len(results) > 0 {
			logger.InfoContext(ctx, "applied startup database migrations", "count", len(results))
		}
	case "worker":
		if err := waitForSchemaReady(ctx, gormDB, cfg.Database.Driver, logger); err != nil {
			return nil, err
		}
	}

	if cfg.Encryption.Enabled && opts.RequireEncryption {
		provider, err := newKEKProvider(cfg.Encryption)
		if err != nil {
			return nil, err
		}
		kr, err := crypto.NewKeyring(ctx, gormDB, provider)
		if err != nil {
			return nil, fmt.Errorf("app: initialize keyring: %w", err)
		}
		if err := gormDB.Use(crypto.NewGORMPlugin(kr)); err != nil {
			return nil, fmt.Errorf("app: register encryption plugin: %w", err)
		}
		a.Keyring = kr
		activeVer, keyCount := kr.Summary()
		if keyCount == 0 {
			logger.InfoContext(ctx, "keyring initialized", "active_version", activeVer, "key_count", keyCount)
		} else {
			logger.InfoContext(ctx, "keyring loaded", "active_version", activeVer, "key_count", keyCount)
		}
	}

	a.HTTPClient = httpx.NewClient(httpx.Options{
		Timeout:   2 * time.Minute,
		UserAgent: httpx.FormatUserAgent(Version),
		HostLimits: map[string]httpx.HostLimit{
			"clublog.org":                 {RequestsPerSecond: 0.5, Burst: 2},
			"cdn.clublog.org":             {RequestsPerSecond: 0.5, Burst: 2},
			"logbook.qrz.com":             {RequestsPerSecond: 2, Burst: 5},
			"xmldata.qrz.com":             {RequestsPerSecond: 2, Burst: 5},
			"api.qrz.ru":                  {RequestsPerSecond: 1.0 / 3.0, Burst: 1, MaxConcurrency: 1},
			"www.eqsl.cc":                 {RequestsPerSecond: 1, Burst: 3},
			"robot.hrdlog.net":            {RequestsPerSecond: 1, Burst: 3},
			"www.hamqth.com":              {RequestsPerSecond: 1, Burst: 3},
			"lotw.arrl.org":               {RequestsPerSecond: 1, Burst: 3},
			"callook.info":                {RequestsPerSecond: 2, Burst: 5},
			"api.dxqso.net":               {RequestsPerSecond: 1, Burst: 3},
			"api.potacat.com":             {RequestsPerSecond: 1, Burst: 3},
			"dcl.darc.de":                 {RequestsPerSecond: 1, Burst: 3},
			"api.dcl.darc.de":             {RequestsPerSecond: 1, Burst: 3},
			"qo100dx.club":                {RequestsPerSecond: 1, Burst: 3},
			"nominatim.openstreetmap.org": {RequestsPerSecond: 1, Burst: 1},
			"www.hamqsl.com":              {RequestsPerSecond: 0.5, Burst: 1},
			"hams.at":                     {RequestsPerSecond: 1, Burst: 2},
			"www.amsat.org":               {RequestsPerSecond: 1, Burst: 2},
			"status.amsat.org":            {RequestsPerSecond: 1, Burst: 2},
			"db.satnogs.org":              {RequestsPerSecond: 1, Burst: 2},
			"celestrak.org":               {RequestsPerSecond: 1, Burst: 2},
			"storage.sota.org.uk":         {RequestsPerSecond: 1, Burst: 2},
			"wwff.co":                     {RequestsPerSecond: 1, Burst: 2},
			"pota.app":                    {RequestsPerSecond: 1, Burst: 2},
			"www.iota-world.org":          {RequestsPerSecond: 1, Burst: 2},
			"www.df2et.de":                {RequestsPerSecond: 1, Burst: 2},
			"www.rdaward.org":             {RequestsPerSecond: 1, Burst: 2},
			"www.supercheckpartial.com":   {RequestsPerSecond: 1, Burst: 2},
			"ham2k.com":                   {RequestsPerSecond: 1, Burst: 2},
			"www.contestcalendar.com":     {RequestsPerSecond: 1, Burst: 2},
			"www.ng3k.com":                {RequestsPerSecond: 1, Burst: 2},
		},
		PathLimits: map[string]httpx.HostLimit{
			"www.eqsl.cc/qslcard/geteqsl.cfm": {RequestsPerSecond: 1.0 / 12.0, Burst: 1, MaxConcurrency: 1},
		},
	}, logger)

	switch cfg.Storage.Backend {
	case "fs":
		fsStore, err := blobstore.NewFS(cfg.Storage.UploadsDir, cfg.Storage.ExportsDir)
		if err != nil {
			return nil, fmt.Errorf("app: initialize fs blobstore: %w", err)
		}
		a.Blobs = fsStore
	case "db":
		a.Blobs = blobstore.NewDB(gormDB)
	case "s3":
		s3Store, err := blobstore.NewS3(blobstore.S3Config{
			Endpoint:        cfg.Storage.S3.Endpoint,
			Region:          cfg.Storage.S3.Region,
			Bucket:          cfg.Storage.S3.Bucket,
			AccessKeyID:     cfg.Storage.S3.AccessKeyID,
			SecretAccessKey: cfg.Storage.S3.SecretAccessKey,
			Prefix:          cfg.Storage.S3.Prefix,
			ForcePathStyle:  cfg.Storage.S3.ForcePathStyle,
		}, a.HTTPClient)
		if err != nil {
			return nil, fmt.Errorf("app: initialize s3 blobstore: %w", err)
		}
		a.Blobs = s3Store
	default:
		return nil, fmt.Errorf("app: unsupported storage backend %q", cfg.Storage.Backend)
	}

	if strings.TrimSpace(cfg.Redis.Addr) != "" {
		redisOpts := &redis.Options{
			Addr:     cfg.Redis.Addr,
			Username: cfg.Redis.Username,
			Password: cfg.Redis.Password,
			DB:       cfg.Redis.DB,
		}
		asynqOpts := asynq.RedisClientOpt{
			Addr:     cfg.Redis.Addr,
			Username: cfg.Redis.Username,
			Password: cfg.Redis.Password,
			DB:       cfg.Redis.DB,
		}
		if cfg.Redis.TLS {
			tlsCfg := &tls.Config{MinVersion: tls.VersionTLS12}
			redisOpts.TLSConfig = tlsCfg
			asynqOpts.TLSConfig = tlsCfg.Clone()
		}

		rdb := redis.NewClient(redisOpts)
		pingCtx, cancelPing := context.WithTimeout(ctx, redisPingTimeout)
		pingErr := rdb.Ping(pingCtx).Err()
		cancelPing()
		if pingErr != nil {
			_ = rdb.Close()
			return nil, fmt.Errorf("app: ping redis: %w", pingErr)
		}

		a.Redis = rdb
		if opts.Role == frontendRole || opts.Role == "serve" {
			if err := reconcileRedisState(ctx, gormDB, rdb, cfg.Redis.KeyPrefix, logger); err != nil {
				logger.WarnContext(ctx, "failed to reconcile Redis state against database", "error", err)
			}
		}
		a.Leases = lease.NewRedis(rdb, cfg.Redis.KeyPrefix)
		a.Sessions = session.NewRedis(rdb, cfg.Redis.KeyPrefix)
		a.Queue = queue.NewRedis(asynqOpts, cfg.Worker.Concurrency, logger)
	} else {
		a.Leases = lease.NewDB(gormDB)
		a.Sessions = session.NewDB(gormDB)
		a.Queue = queue.NewDB(gormDB, instanceID, cfg.Worker.Concurrency, cfg.Worker.PollInterval, logger)
	}

	if cfg.OIDC.Enabled {
		a.OIDC = auth.NewOIDCClient(auth.OIDCOptions{
			IssuerURL:    cfg.OIDC.IssuerURL,
			ClientID:     cfg.OIDC.ClientID,
			ClientSecret: cfg.OIDC.ClientSecret,
			RedirectURL:  cfg.OIDCRedirectURL(),
			Scopes:       cfg.OIDC.Scopes,
			AdminGroup:   cfg.OIDC.AdminGroup,
			GroupsClaim:  cfg.OIDC.GroupsClaim,
		}, a.HTTPClient)
	}

	settingsSvc := settings.NewService(gormDB)
	a.Settings = settingsSvc

	mailerSvc := mailer.NewService(settingsSvc, gormDB, cfg, logger)
	a.Mailer = mailerSvc

	refDataSvc := refdata.NewService(gormDB, a.HTTPClient, a.Leases, refdata.Config{
		ClubLogAPIKey: cfg.ClubLogAPIKey,
		InstanceID:    instanceID,
		Settings:      settingsSvc,
	}, logger)
	a.RefData = refDataSvc

	qsoSvc := qso.NewService(gormDB, refDataSvc)
	a.QSOs = qsoSvc

	lotwSvc := lotw.NewService(gormDB, a.HTTPClient, refDataSvc, qsoSvc, Version, logger)
	a.LoTW = lotwSvc

	callbookSvc := callbook.NewService(gormDB, a.Redis, a.HTTPClient, settingsSvc, refDataSvc, Version, logger)
	a.Callbook = callbookSvc

	syncerSvc := syncer.NewService(gormDB, a.HTTPClient, a.Blobs, syncer.Config{
		ClubLogAPIKey:    cfg.ClubLogAPIKey,
		DxQSOVendorToken: cfg.DxQSOVendorToken,
		Version:          Version,
	}, logger)
	a.Syncer = syncerSvc

	analysisSvc := analysis.NewService(gormDB, refDataSvc)
	a.Analysis = analysisSvc

	hostname, _ := os.Hostname()
	rt, err := worker.NewRuntime(a.Queue, a.Leases, worker.Options{
		InstanceID:        instanceID,
		Version:           Version,
		Hostname:          hostname,
		HeartbeatInterval: cfg.Worker.HeartbeatInterval,
		HeartbeatTTL:      cfg.Worker.HeartbeatTTL,
		OnTaskError: func(taskCtx context.Context, taskType string, taskErr error) {
			if strings.HasPrefix(taskType, "refdata.") ||
				strings.HasPrefix(taskType, "notifications.") ||
				strings.HasPrefix(taskType, "maintenance.") ||
				taskType == worker.TaskScheduledSyncDispatch {
				mailerSvc.SendTaskErrorAlert(taskCtx, taskType, taskErr)
			}
		},
	}, logger)
	if err != nil {
		return nil, fmt.Errorf("app: initialize worker runtime: %w", err)
	}
	worker.RegisterADIFTasks(rt, qsoSvc, a.Blobs, Version, logger)
	worker.RegisterMaintenanceTasks(rt, gormDB, a.Blobs, logger)
	worker.RegisterRefDataTasks(rt, refDataSvc, logger)
	worker.RegisterLoTWTasks(rt, lotwSvc, logger)
	worker.RegisterSyncTasks(rt, syncerSvc, lotwSvc, gormDB, mailerSvc, logger)
	worker.RegisterScheduledSyncTask(rt, gormDB, a.Queue, logger)
	worker.RegisterNotificationTasks(rt, gormDB, mailerSvc, logger)
	a.Worker = rt

	router, err := web.NewRouter(web.Deps{
		Config:     cfg,
		DB:         gormDB,
		HTTPClient: a.HTTPClient,
		Keyring:    a.Keyring,
		Blobs:      a.Blobs,
		Settings:   settingsSvc,
		Mailer:     mailerSvc,
		QSOs:       qsoSvc,
		RefData:    refDataSvc,
		LoTW:       lotwSvc,
		Callbook:   callbookSvc,
		Syncer:     syncerSvc,
		Analysis:   analysisSvc,
		OIDC:       a.OIDC,
		Sessions:   a.Sessions,
		Leases:     a.Leases,
		Queue:      a.Queue,
		Version:    Version,
		InstanceID: instanceID,
		Logger:     logger,
	})
	if err != nil {
		return nil, fmt.Errorf("app: initialize http router: %w", err)
	}
	a.Router = router

	cleanup = false
	return a, nil
}

// NewDemo constructs a lightweight frontend-only App backed by in-memory
// sessions and realistic demo data, requiring no database, Redis, or encryption key.
func NewDemo(ctx context.Context, configPath string, listenAddrs []string, listenPort int) (*App, error) {
	cfg, err := config.Load(configPath)
	if err != nil {
		return nil, fmt.Errorf("app: load config: %w", err)
	}
	if listenAddrs != nil {
		cfg.Server.ListenAddrs = listenAddrs
	}
	if listenPort > 0 {
		cfg.Server.ListenPort = listenPort
	}
	if err := cfg.Validate(); err != nil {
		return nil, fmt.Errorf("app: validate demo config: %w", err)
	}

	logger := logx.New(cfg.Log.Level, cfg.Log.Format)

	instanceID, err := id.New()
	if err != nil {
		return nil, fmt.Errorf("app: generate instance id: %w", err)
	}

	logger.InfoContext(
		ctx,
		"starting signalbook",
		"role", "demo",
		"version", Version,
		"instance_id", instanceID,
		"log_level", cfg.Log.Level,
		"log_format", cfg.Log.Format,
		"db_driver", "memory",
		"redis_enabled", false,
		"encryption_enabled", false,
		"storage_backend", "memory",
		"oidc_enabled", false,
		"trusted_proxies", len(cfg.Proxy.TrustedProxies),
		"listen_addrs", cfg.Server.ListenAddrs,
		"listen_port", cfg.Server.ListenPort,
	)

	settingsSvc := settings.NewService(nil)
	sessions := session.NewMemory()
	router, err := web.NewRouter(web.Deps{
		Config:     cfg,
		DB:         nil,
		Settings:   settingsSvc,
		Sessions:   sessions,
		Version:    Version,
		InstanceID: instanceID,
		Logger:     logger,
	})
	if err != nil {
		return nil, fmt.Errorf("app: initialize demo http router: %w", err)
	}

	return &App{
		Config:     cfg,
		Logger:     logger,
		InstanceID: instanceID,
		Sessions:   sessions,
		Router:     router,
	}, nil
}

// RunServe starts the frontend heartbeat loop and HTTP server, shutting down gracefully when ctx is cancelled.
func (a *App) RunServe(ctx context.Context) error {
	hbCtx, cancelHB := context.WithCancel(ctx)
	var hbWG sync.WaitGroup
	if a.Leases != nil {
		hbWG.Add(1)
		go func() {
			defer hbWG.Done()
			a.runFrontendHeartbeat(hbCtx)
		}()
	}

	targets := a.Config.Server.BindTargets()
	listeners := make([]net.Listener, 0, len(targets))
	lc := net.ListenConfig{}
	for _, target := range targets {
		ln, err := lc.Listen(ctx, "tcp", target)
		if err != nil {
			for _, open := range listeners {
				_ = open.Close()
			}
			cancelHB()
			hbWG.Wait()
			return fmt.Errorf("app: listen on %s: %w", target, err)
		}
		listeners = append(listeners, ln)
	}

	srv := &http.Server{
		Handler:      a.Router,
		ReadTimeout:  a.Config.Server.ReadTimeout,
		WriteTimeout: a.Config.Server.WriteTimeout,
		IdleTimeout:  a.Config.Server.IdleTimeout,
		ErrorLog:     slog.NewLogLogger(a.Logger.Handler(), slog.LevelWarn),
		BaseContext: func(_ net.Listener) context.Context {
			return ctx
		},
	}

	errCh := make(chan error, len(listeners))
	var serveWG sync.WaitGroup
	for _, ln := range listeners {
		serveWG.Add(1)
		go func(listener net.Listener) {
			defer serveWG.Done()
			a.Logger.InfoContext(
				ctx,
				"frontend server listening",
				"addr", listener.Addr().String(),
				"instance_id", a.InstanceID,
				"version", Version,
			)
			if err := srv.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
				errCh <- err
			}
		}(ln)
	}
	go func() {
		serveWG.Wait()
		close(errCh)
	}()

	var serveErr error
	select {
	case err := <-errCh:
		serveErr = err
		if serveErr != nil {
			shutdownCtx, cancelShutdown := context.WithTimeout(context.Background(), a.Config.Server.ShutdownTimeout)
			defer cancelShutdown()
			_ = srv.Shutdown(shutdownCtx)
		}
	case <-ctx.Done():
		a.Logger.InfoContext(
			context.Background(),
			"shutting down frontend server",
			"instance_id", a.InstanceID,
		)
		shutdownCtx, cancelShutdown := context.WithTimeout(context.Background(), a.Config.Server.ShutdownTimeout)
		defer cancelShutdown()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			serveErr = fmt.Errorf("app: shutdown http server: %w", err)
		}
	}

	serveWG.Wait()
	cancelHB()
	hbWG.Wait()

	return serveErr
}

const (
	schemaWaitTimeout      = 60 * time.Second
	schemaPollInterval     = time.Second
	dbInstanceIDSettingKey = "db_instance_id"
)

// reconcileRedisState binds Redis keys to a persistent database epoch ID stored in
// instance_settings. If the database was reset or replaced while Redis still holds
// stale sessions, leases, or Asynq jobs, Signal Book clears only its own keyspace
// and records a NOTICE log entry.
func reconcileRedisState(
	ctx context.Context,
	gormDB *gorm.DB,
	rdb *redis.Client,
	keyPrefix string,
	logger *slog.Logger,
) error {
	prefix := strings.TrimRight(strings.TrimSpace(keyPrefix), ":")
	if prefix == "" {
		prefix = "signalbook"
	}

	var setting model.InstanceSetting
	err := gormDB.WithContext(ctx).Where(clause.Eq{Column: "key", Value: dbInstanceIDSettingKey}).First(&setting).Error
	if err != nil {
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return fmt.Errorf("load db_instance_id: %w", err)
		}
		newID, idErr := id.New()
		if idErr != nil {
			return fmt.Errorf("generate db_instance_id: %w", idErr)
		}
		setting = model.InstanceSetting{
			Key:       dbInstanceIDSettingKey,
			Value:     newID,
			UpdatedAt: time.Now().UTC(),
		}
		// Ignore conflict in case another frontend replica initialized it concurrently.
		if createErr := gormDB.WithContext(ctx).
			Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "key"}}, DoNothing: true}).
			Create(&setting).Error; createErr != nil {
			return fmt.Errorf("persist db_instance_id: %w", createErr)
		}
		if reloadErr := gormDB.WithContext(ctx).
			Where(clause.Eq{Column: "key", Value: dbInstanceIDSettingKey}).
			First(&setting).Error; reloadErr != nil {
			return fmt.Errorf("reload db_instance_id: %w", reloadErr)
		}
	}

	dbEpochID := strings.TrimSpace(setting.Value)
	redisEpochKey := prefix + ":db_instance_id"
	redisEpochID, getErr := rdb.Get(ctx, redisEpochKey).Result()
	if getErr != nil && !errors.Is(getErr, redis.Nil) {
		return fmt.Errorf("read redis db_instance_id: %w", getErr)
	}
	if redisEpochID == dbEpochID {
		return nil
	}

	patterns := []string{prefix + ":*", "asynq:*"}
	var deleted int64
	for _, pat := range patterns {
		n, delErr := deleteRedisByPattern(ctx, rdb, pat)
		if delErr != nil {
			return fmt.Errorf("clear redis pattern %q: %w", pat, delErr)
		}
		deleted += n
	}

	if setErr := rdb.Set(ctx, redisEpochKey, dbEpochID, 0).Err(); setErr != nil {
		return fmt.Errorf("store redis db_instance_id: %w", setErr)
	}

	if deleted > 0 {
		logger.Log(
			ctx,
			logx.LevelNotice,
			"cleared stale Redis state after database reset or mismatch",
			"db_instance_id", dbEpochID,
			"previous_redis_id", redisEpochID,
			"deleted_keys", deleted,
		)
	} else {
		logger.DebugContext(ctx, "bound Redis keyspace to database instance", "db_instance_id", dbEpochID)
	}
	return nil
}

func deleteRedisByPattern(ctx context.Context, rdb *redis.Client, pattern string) (int64, error) {
	var (
		cursor  uint64
		deleted int64
	)
	for {
		keys, next, err := rdb.Scan(ctx, cursor, pattern, 250).Result()
		if err != nil {
			return deleted, err
		}
		if len(keys) > 0 {
			n, err := rdb.Unlink(ctx, keys...).Result()
			if err != nil {
				return deleted, err
			}
			deleted += n
		}
		cursor = next
		if cursor == 0 {
			break
		}
	}
	return deleted, nil
}

// waitForSchemaReady waits for the frontend/serve role to complete database
// migrations on a fresh install without modifying the database from the worker.
func waitForSchemaReady(ctx context.Context, gormDB *gorm.DB, driver string, logger *slog.Logger) error {
	deadline := time.Now().Add(schemaWaitTimeout)
	logged := false
	for {
		if gormDB.Migrator().HasTable("keyring") {
			migProvider, err := migrate.NewProvider(gormDB, driver, logger)
			if err != nil {
				return fmt.Errorf("app: create migration provider: %w", err)
			}
			pending, err := migProvider.HasPending(ctx)
			if err == nil && !pending {
				return nil
			}
		}
		if !logged {
			logger.InfoContext(ctx, "waiting for frontend to finish database migrations")
			logged = true
		}
		if time.Now().After(deadline) {
			return errors.New("app: timed out waiting for database migrations to complete; ensure the serve role is running or run 'signalbook migrate up'")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(schemaPollInterval):
		}
	}
}

// RunMigrate executes a schema migration command (up, down, clear, status).
func (a *App) RunMigrate(ctx context.Context, action string) error {
	provider, err := migrate.NewProvider(a.DB, a.Config.Database.Driver, a.Logger)
	if err != nil {
		return fmt.Errorf("app: create migration provider: %w", err)
	}
	defer func() {
		_ = provider.Close()
	}()

	switch strings.ToLower(strings.TrimSpace(action)) {
	case "up":
		results, err := provider.Up(ctx)
		if err != nil {
			return fmt.Errorf("app: migrate up: %w", err)
		}
		if len(results) == 0 {
			fmt.Println("migrate: up to date")
			return nil
		}
		for _, res := range results {
			fmt.Printf("applied %d (%s) in %s\n", res.Source.Version, res.Source.Path, res.Duration)
		}
		return nil

	case "down":
		res, err := provider.Down(ctx)
		if err != nil {
			return fmt.Errorf("app: migrate down: %w", err)
		}
		if res == nil || res.Source == nil {
			fmt.Println("migrate: no migration rolled back")
			return nil
		}
		fmt.Printf("rolled back %d (%s) in %s\n", res.Source.Version, res.Source.Path, res.Duration)
		return nil

	case "clear":
		results, err := provider.DownTo(ctx, 0)
		if err != nil {
			return fmt.Errorf("app: migrate clear: %w", err)
		}
		if len(results) == 0 {
			fmt.Println("migrate: already at version 0")
			return nil
		}
		for _, res := range results {
			fmt.Printf("rolled back %d (%s) in %s\n", res.Source.Version, res.Source.Path, res.Duration)
		}
		return nil

	case "status":
		statuses, err := provider.Status(ctx)
		if err != nil {
			return fmt.Errorf("app: migrate status: %w", err)
		}
		for _, st := range statuses {
			appliedAt := "pending"
			if !st.AppliedAt.IsZero() {
				appliedAt = st.AppliedAt.UTC().Format(time.RFC3339)
			}
			fmt.Printf("%d\t%s\t%s\n", st.Source.Version, st.State, appliedAt)
		}
		return nil

	default:
		return fmt.Errorf("app: unknown migrate action %q: expected up, down, clear, or status", action)
	}
}

// RunKeyring executes a keyring management command (init, rotate-dek, rewrap-kek, re-encrypt, status).
func (a *App) RunKeyring(ctx context.Context, action string, newKeyEnv, newKeyFile string) error {
	if a.Keyring == nil {
		return errors.New("app: encryption is disabled or keyring is not initialized")
	}

	switch strings.ToLower(strings.TrimSpace(action)) {
	case "init":
		version, err := a.Keyring.EnsureActiveDEK(ctx)
		if err != nil {
			return fmt.Errorf("app: init keyring: %w", err)
		}
		fmt.Printf("keyring: active DEK version %d\n", version)
		return nil

	case "rotate-dek":
		version, err := a.Keyring.RotateDEK(ctx)
		if err != nil {
			return fmt.Errorf("app: rotate DEK: %w", err)
		}
		fmt.Printf("keyring: rotated active DEK to version %d\n", version)
		return nil

	case "rewrap-kek":
		newKeyEnv = strings.TrimSpace(newKeyEnv)
		newKeyFile = strings.TrimSpace(newKeyFile)
		if (newKeyEnv == "" && newKeyFile == "") || (newKeyEnv != "" && newKeyFile != "") {
			return errors.New("app: rewrap-kek requires exactly one of --new-key-env or --new-key-file")
		}
		var newProvider crypto.KEKProvider
		if newKeyEnv != "" {
			newProvider = crypto.NewEnvProvider(newKeyEnv)
		} else {
			newProvider = crypto.NewFileProvider(newKeyFile)
		}
		if err := a.Keyring.RewrapKEK(ctx, newProvider); err != nil {
			return fmt.Errorf("app: rewrap KEK: %w", err)
		}
		fmt.Println("keyring: re-wrapped all DEKs with new KEK")
		return nil

	case "re-encrypt":
		count, err := a.ReEncryptAll(ctx)
		if err != nil {
			return fmt.Errorf("app: re-encrypt rows: %w", err)
		}
		fmt.Printf("keyring: re-encrypted %d rows with active DEK\n", count)
		return nil

	case "status":
		entries, err := a.Keyring.Status(ctx)
		if err != nil {
			return fmt.Errorf("app: keyring status: %w", err)
		}
		if len(entries) == 0 {
			fmt.Println("keyring: no DEKs initialized")
			return nil
		}
		for _, e := range entries {
			rotated := "-"
			if e.RotatedAt != nil {
				rotated = e.RotatedAt.UTC().Format(time.RFC3339)
			}
			fmt.Printf("version=%d\tstatus=%s\tcreated_at=%s\trotated_at=%s\n",
				e.Version, e.Status, e.CreatedAt.UTC().Format(time.RFC3339), rotated)
		}
		return nil

	default:
		return fmt.Errorf("app: unknown keyring action %q: expected init, rotate-dek, rewrap-kek, re-encrypt, or status", action)
	}
}

// ReEncryptAll loads every table containing encrypted columns in batches via GORM
// (decrypting with the original DEK) and saves each row back inside a single
// transaction so GORM re-encrypts all fields with the active DEK and refreshes
// blind indexes.
func (a *App) ReEncryptAll(ctx context.Context) (int, error) {
	if a.DB == nil {
		return 0, errors.New("app: database is not configured")
	}
	if a.Keyring == nil {
		return 0, errors.New("app: encryption is disabled or keyring is not initialized")
	}
	if _, err := a.Keyring.EnsureActiveDEK(ctx); err != nil {
		return 0, fmt.Errorf("ensure active DEK: %w", err)
	}

	var total int
	err := a.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		n, err := reEncryptModel(tx, func(u *model.User) error {
			if strings.TrimSpace(u.Email) == "" {
				return nil
			}
			bidx, err := a.Keyring.BlindIndex(emailBlindIndexDomain, u.Email)
			if err != nil {
				return fmt.Errorf("compute email blind index for user %s: %w", u.ID, err)
			}
			u.EmailBlindIndex = hex.EncodeToString(bidx)
			return nil
		})
		if err != nil {
			return fmt.Errorf("users: %w", err)
		}
		total += n

		n, err = reEncryptModel[model.InstanceSecret](tx, nil)
		if err != nil {
			return fmt.Errorf("instance_secrets: %w", err)
		}
		total += n

		n, err = reEncryptModel[model.ProviderAccount](tx, nil)
		if err != nil {
			return fmt.Errorf("provider_accounts: %w", err)
		}
		total += n

		n, err = reEncryptModel[model.StationLocationCredential](tx, nil)
		if err != nil {
			return fmt.Errorf("station_location_credentials: %w", err)
		}
		total += n

		n, err = reEncryptModel[model.LoTWCert](tx, nil)
		if err != nil {
			return fmt.Errorf("lotw_certs: %w", err)
		}
		total += n

		n, err = reEncryptModel[model.LoTWPendingRenewal](tx, nil)
		if err != nil {
			return fmt.Errorf("lotw_pending_renewals: %w", err)
		}
		total += n

		n, err = reEncryptModel[model.OIDCIdentity](tx, nil)
		if err != nil {
			return fmt.Errorf("oidc_identities: %w", err)
		}
		total += n

		n, err = reEncryptModel[model.OQRSRequest](tx, nil)
		if err != nil {
			return fmt.Errorf("oqrs_requests: %w", err)
		}
		total += n

		return nil
	})
	if err != nil {
		return 0, err
	}
	return total, nil
}

func reEncryptModel[T any](tx *gorm.DB, beforeSave func(*T) error) (int, error) {
	const batchSize = 100
	saveDB := tx.Session(&gorm.Session{NewDB: true})
	var (
		batch []T
		count int
	)
	err := tx.Session(&gorm.Session{NewDB: true}).FindInBatches(&batch, batchSize, func(_ *gorm.DB, _ int) error {
		for i := range batch {
			if beforeSave != nil {
				if err := beforeSave(&batch[i]); err != nil {
					return err
				}
			}
			if err := saveDB.Save(&batch[i]).Error; err != nil {
				return err
			}
			count++
		}
		return nil
	}).Error
	if err != nil {
		return 0, err
	}
	return count, nil
}

// CreateUser creates a local user account together with a default active callsign,
// default "General" logbook, officer membership, and default station location in
// a single database transaction.
func (a *App) CreateUser(ctx context.Context, username, email, password, rawCall string, isAdmin bool) (model.User, error) {
	username = strings.TrimSpace(username)
	email = strings.TrimSpace(email)
	normalizedCall := callsign.ParseCallsign(rawCall).Normalized

	if username == "" {
		return model.User{}, errors.New("app: username is required")
	}
	if email == "" {
		return model.User{}, errors.New("app: email is required")
	}
	if normalizedCall == "" {
		return model.User{}, errors.New("app: callsign is required")
	}

	passwordHash, err := auth.HashPassword(password)
	if err != nil {
		return model.User{}, fmt.Errorf("app: hash password: %w", err)
	}

	var emailBlindIndex string
	if a.Keyring != nil {
		if _, err := a.Keyring.EnsureActiveDEK(ctx); err != nil {
			return model.User{}, fmt.Errorf("app: ensure active DEK: %w", err)
		}
		bidx, err := a.Keyring.BlindIndex(emailBlindIndexDomain, email)
		if err != nil {
			return model.User{}, fmt.Errorf("app: compute email blind index: %w", err)
		}
		emailBlindIndex = hex.EncodeToString(bidx)
	}

	userID, err := id.New()
	if err != nil {
		return model.User{}, fmt.Errorf("app: generate user id: %w", err)
	}
	callsignID, err := id.New()
	if err != nil {
		return model.User{}, fmt.Errorf("app: generate callsign id: %w", err)
	}
	logbookID, err := id.New()
	if err != nil {
		return model.User{}, fmt.Errorf("app: generate logbook id: %w", err)
	}
	memberID, err := id.New()
	if err != nil {
		return model.User{}, fmt.Errorf("app: generate member id: %w", err)
	}
	locationID, err := id.New()
	if err != nil {
		return model.User{}, fmt.Errorf("app: generate location id: %w", err)
	}

	now := time.Now().UTC()
	user := model.User{
		ID:              userID,
		Username:        username,
		Email:           email,
		EmailBlindIndex: emailBlindIndex,
		PasswordHash:    passwordHash,
		ActiveCallsign:  normalizedCall,
		Timezone:        "UTC",
		IsAdmin:         isAdmin,
		Disabled:        false,
		CreatedAt:       now,
		UpdatedAt:       now,
	}

	err = a.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var existing int64
		if err := tx.Model(&model.User{}).Where("username = ?", username).Count(&existing).Error; err != nil {
			return fmt.Errorf("app: check existing username: %w", err)
		}
		if existing > 0 {
			return fmt.Errorf("app: username %q already exists", username)
		}

		if err := tx.Create(&user).Error; err != nil {
			return fmt.Errorf("app: create user: %w", err)
		}

		uc := model.UserCallsign{
			ID:        callsignID,
			UserID:    user.ID,
			Callsign:  normalizedCall,
			IsActive:  true,
			CreatedAt: now,
		}
		if err := tx.Create(&uc).Error; err != nil {
			return fmt.Errorf("app: create default callsign: %w", err)
		}

		lb := model.Logbook{
			ID:        logbookID,
			Name:      defaultLogbookName,
			Callsign:  normalizedCall,
			IsClub:    false,
			CreatedBy: user.ID,
			CreatedAt: now,
			UpdatedAt: now,
		}
		if err := tx.Create(&lb).Error; err != nil {
			return fmt.Errorf("app: create default logbook: %w", err)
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
			return fmt.Errorf("app: create default logbook member: %w", err)
		}

		loc := model.StationLocation{
			ID:              locationID,
			LogbookID:       lb.ID,
			OwnerType:       "user",
			OwnerID:         userID,
			Name:            defaultLocationName,
			StationCallsign: normalizedCall,
			IsDefault:       true,
			CreatedAt:       now,
			UpdatedAt:       now,
		}
		if err := tx.Create(&loc).Error; err != nil {
			return fmt.Errorf("app: create default station location: %w", err)
		}
		linkID, err := id.New()
		if err != nil {
			return fmt.Errorf("app: generate station location link id: %w", err)
		}
		if err := tx.Create(&model.LogbookStationLocation{
			ID:                linkID,
			LogbookID:         lb.ID,
			StationLocationID: loc.ID,
			IsDefault:         true,
			CreatedAt:         now,
		}).Error; err != nil {
			return fmt.Errorf("app: link default station location: %w", err)
		}
		return nil
	})
	if err != nil {
		return model.User{}, err
	}

	return user, nil
}

// ImportADIFFile opens an ADIF file from disk and imports its records into the
// specified logbook and station location.
func (a *App) ImportADIFFile(ctx context.Context, logbookID, locationID, operatorCallsign, filePath string) (qso.ImportReport, error) {
	filePath = strings.TrimSpace(filePath)
	if filePath == "" {
		return qso.ImportReport{}, errors.New("app: ADIF file path is required")
	}
	if a.QSOs == nil {
		return qso.ImportReport{}, errors.New("app: QSO service is not initialized")
	}

	f, err := os.Open(filePath)
	if err != nil {
		return qso.ImportReport{}, fmt.Errorf("app: open ADIF file: %w", err)
	}

	report, importErr := a.QSOs.ImportADIF(ctx, logbookID, locationID, operatorCallsign, f, qso.ImportOptions{})
	closeErr := f.Close()
	if importErr != nil {
		return report, fmt.Errorf("app: import ADIF file: %w", importErr)
	}
	if closeErr != nil {
		return report, fmt.Errorf("app: close ADIF file: %w", closeErr)
	}
	return report, nil
}

// Close releases queue, Redis, and SQL database resources held by the App.
func (a *App) Close() error {
	var errs []error

	if a.Queue != nil {
		if err := a.Queue.Close(); err != nil {
			errs = append(errs, fmt.Errorf("close queue: %w", err))
		}
	}
	if a.Redis != nil {
		if err := a.Redis.Close(); err != nil {
			errs = append(errs, fmt.Errorf("close redis: %w", err))
		}
	}
	if a.DB != nil {
		if sqlDB, err := a.DB.DB(); err != nil {
			errs = append(errs, fmt.Errorf("resolve sql db: %w", err))
		} else if err := sqlDB.Close(); err != nil {
			errs = append(errs, fmt.Errorf("close db: %w", err))
		}
	}

	return errors.Join(errs...)
}

func (a *App) runFrontendHeartbeat(ctx context.Context) {
	hostname, _ := os.Hostname()
	hb := model.InstanceHeartbeat{
		InstanceID: a.InstanceID,
		Role:       frontendRole,
		Version:    Version,
		Hostname:   hostname,
	}

	a.recordHeartbeat(ctx, hb)

	ticker := time.NewTicker(a.Config.Worker.HeartbeatInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			a.recordHeartbeat(ctx, hb)
		}
	}
}

func (a *App) recordHeartbeat(ctx context.Context, hb model.InstanceHeartbeat) {
	if err := a.Leases.Heartbeat(ctx, hb, a.Config.Worker.HeartbeatTTL); err != nil {
		if ctx.Err() != nil {
			return
		}
		a.Logger.WarnContext(
			ctx,
			"failed to record frontend heartbeat",
			"instance_id", hb.InstanceID,
			"error", err,
		)
		return
	}
	a.Logger.DebugContext(
		ctx,
		"recorded frontend heartbeat",
		"instance_id", hb.InstanceID,
		"ttl", a.Config.Worker.HeartbeatTTL,
	)
}

func newKEKProvider(cfg config.EncryptionConfig) (crypto.KEKProvider, error) {
	if path := strings.TrimSpace(cfg.KeyFile); path != "" {
		return crypto.NewFileProvider(path), nil
	}
	if key := strings.TrimSpace(cfg.Key); key != "" {
		return crypto.NewStaticProvider(key), nil
	}
	return nil, fmt.Errorf(
		"%w: set SIGNALBOOK_ENCRYPTION_KEY_FILE or SIGNALBOOK_ENCRYPTION_KEY (or set SIGNALBOOK_ENCRYPTION_ENABLED=false)",
		crypto.ErrMissingKEK,
	)
}
