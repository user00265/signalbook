// Package app is the single dependency-wiring and lifecycle site for Signal Book.
package app

import (
	"context"
	"crypto/tls"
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

	"github.com/user00265/signalbook/internal/blobstore"
	"github.com/user00265/signalbook/internal/config"
	"github.com/user00265/signalbook/internal/crypto"
	"github.com/user00265/signalbook/internal/httpx"
	"github.com/user00265/signalbook/internal/id"
	"github.com/user00265/signalbook/internal/lease"
	"github.com/user00265/signalbook/internal/queue"
	"github.com/user00265/signalbook/internal/session"
	"github.com/user00265/signalbook/internal/store/db"
	"github.com/user00265/signalbook/internal/store/migrate"
	"github.com/user00265/signalbook/internal/store/model"
	"github.com/user00265/signalbook/internal/web"
	"github.com/user00265/signalbook/internal/worker"
)

// Version is the binary version string, overridable via -ldflags -X.
var Version = "dev"

const (
	frontendRole     = "frontend"
	redisPingTimeout = 5 * time.Second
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

	logger := newLogger(cfg.Log)

	instanceID, err := id.New()
	if err != nil {
		return nil, fmt.Errorf("app: generate instance id: %w", err)
	}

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
	}

	switch cfg.Storage.Backend {
	case "fs":
		fsStore, err := blobstore.NewFS(cfg.Storage.UploadsDir, cfg.Storage.ExportsDir)
		if err != nil {
			return nil, fmt.Errorf("app: initialize fs blobstore: %w", err)
		}
		a.Blobs = fsStore
	case "db":
		a.Blobs = blobstore.NewDB(gormDB)
	default:
		return nil, fmt.Errorf("app: unsupported storage backend %q", cfg.Storage.Backend)
	}

	if strings.TrimSpace(cfg.Redis.Addr) != "" {
		redisOpts := &redis.Options{
			Addr:     cfg.Redis.Addr,
			Password: cfg.Redis.Password,
			DB:       cfg.Redis.DB,
		}
		asynqOpts := asynq.RedisClientOpt{
			Addr:     cfg.Redis.Addr,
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
		a.Leases = lease.NewRedis(rdb, cfg.Redis.KeyPrefix)
		a.Sessions = session.NewRedis(rdb, cfg.Redis.KeyPrefix)
		a.Queue = queue.NewRedis(asynqOpts, cfg.Worker.Concurrency, logger)
	} else {
		a.Leases = lease.NewDB(gormDB)
		a.Sessions = session.NewDB(gormDB)
		a.Queue = queue.NewDB(gormDB, instanceID, cfg.Worker.Concurrency, cfg.Worker.PollInterval, logger)
	}

	a.HTTPClient = httpx.NewClient(httpx.Options{
		UserAgent: "signalbook/" + Version,
	}, logger)

	hostname, _ := os.Hostname()
	rt, err := worker.NewRuntime(a.Queue, a.Leases, worker.Options{
		InstanceID:        instanceID,
		Version:           Version,
		Hostname:          hostname,
		HeartbeatInterval: cfg.Worker.HeartbeatInterval,
		HeartbeatTTL:      cfg.Worker.HeartbeatTTL,
	}, logger)
	if err != nil {
		return nil, fmt.Errorf("app: initialize worker runtime: %w", err)
	}
	a.Worker = rt

	router, err := web.NewRouter(web.Deps{
		Config:     cfg,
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

// RunServe starts the frontend heartbeat loop and HTTP server, shutting down gracefully when ctx is cancelled.
func (a *App) RunServe(ctx context.Context) error {
	hbCtx, cancelHB := context.WithCancel(ctx)
	var hbWG sync.WaitGroup
	hbWG.Add(1)
	go func() {
		defer hbWG.Done()
		a.runFrontendHeartbeat(hbCtx)
	}()

	srv := &http.Server{
		Addr:         a.Config.Server.ListenAddr,
		Handler:      a.Router,
		ReadTimeout:  a.Config.Server.ReadTimeout,
		WriteTimeout: a.Config.Server.WriteTimeout,
		IdleTimeout:  a.Config.Server.IdleTimeout,
		BaseContext: func(_ net.Listener) context.Context {
			return ctx
		},
	}

	errCh := make(chan error, 1)
	go func() {
		a.Logger.InfoContext(
			ctx,
			"frontend server listening",
			"addr", srv.Addr,
			"instance_id", a.InstanceID,
			"version", Version,
		)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	var serveErr error
	select {
	case err := <-errCh:
		serveErr = err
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
		if err := <-errCh; err != nil && serveErr == nil {
			serveErr = err
		}
	}

	cancelHB()
	hbWG.Wait()
	return serveErr
}

// RunWorker executes the background worker runtime until ctx is cancelled.
func (a *App) RunWorker(ctx context.Context) error {
	return a.Worker.Run(ctx)
}

// RunMigrate executes a schema migration command (up, down, clear, status).
func (a *App) RunMigrate(ctx context.Context, action string) error {
	runner, err := migrate.NewRunner(a.DB, a.Config.Database.Driver)
	if err != nil {
		return fmt.Errorf("app: create migration runner: %w", err)
	}
	defer func() {
		_ = runner.Close()
	}()

	switch strings.ToLower(strings.TrimSpace(action)) {
	case "up":
		results, err := runner.Up(ctx)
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
		res, err := runner.Down(ctx)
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
		results, err := runner.Clear(ctx)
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
		statuses, err := runner.Status(ctx)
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

// RunKeyring executes a keyring management command (init, rotate-dek, rewrap-kek, status).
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
		return fmt.Errorf("app: unknown keyring action %q: expected init, rotate-dek, rewrap-kek, or status", action)
	}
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
		a.Logger.ErrorContext(
			ctx,
			"failed to record frontend heartbeat",
			"instance_id", hb.InstanceID,
			"err", err,
		)
	}
}

func newKEKProvider(cfg config.EncryptionConfig) (crypto.KEKProvider, error) {
	switch cfg.KEKProvider {
	case "env":
		return crypto.NewEnvProvider(cfg.KEKEnvVar), nil
	case "file":
		return crypto.NewFileProvider(cfg.KEKFile), nil
	default:
		return nil, fmt.Errorf("app: unsupported encryption.kek_provider %q", cfg.KEKProvider)
	}
}

func newLogger(cfg config.LogConfig) *slog.Logger {
	var level slog.Level
	switch cfg.Level {
	case "debug":
		level = slog.LevelDebug
	case "warn":
		level = slog.LevelWarn
	case "error":
		level = slog.LevelError
	default:
		level = slog.LevelInfo
	}

	opts := &slog.HandlerOptions{Level: level}
	if cfg.Format == "text" {
		return slog.New(slog.NewTextHandler(os.Stderr, opts))
	}
	return slog.New(slog.NewJSONHandler(os.Stderr, opts))
}
