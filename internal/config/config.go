package config

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/goccy/go-yaml"
)

const (
	appDirName     = "signalbook"
	configFileName = "config.yaml"
)

// Config holds the runtime configuration for both frontend and worker roles.
type Config struct {
	Server        ServerConfig     `yaml:"server"`
	Database      DatabaseConfig   `yaml:"database"`
	Redis         RedisConfig      `yaml:"redis"`
	Encryption    EncryptionConfig `yaml:"encryption"`
	Storage       StorageConfig    `yaml:"storage"`
	OIDC          OIDCConfig       `yaml:"oidc"`
	Proxy            ProxyConfig      `yaml:"proxy"`
	Worker           WorkerConfig     `yaml:"worker"`
	Log              LogConfig        `yaml:"log"`
	Map              MapConfig        `yaml:"map"`
	ClubLogAPIKey    string           `yaml:"clublog_api_key"`
	DxQSOVendorToken string           `yaml:"dxqso_vendor_token"`
}

// ServerConfig configures the HTTP server for the frontend role.
// An empty ListenAddrs list binds dual-stack IPv4 and IPv6 on all interfaces.
type ServerConfig struct {
	ListenAddrs     []string      `yaml:"listen_addr"`
	ListenPort      int           `yaml:"listen_port"`
	BaseURL         string        `yaml:"base_url"`
	ReadTimeout     time.Duration `yaml:"read_timeout"`
	WriteTimeout    time.Duration `yaml:"write_timeout"`
	IdleTimeout     time.Duration `yaml:"idle_timeout"`
	ShutdownTimeout time.Duration `yaml:"shutdown_timeout"`
}

// BindTargets returns the host:port addresses to listen on.
// When ListenAddrs is empty, it returns a single wildcard ":<port>" target for
// dual-stack IPv4/IPv6 listening.
func (s ServerConfig) BindTargets() []string {
	port := strconv.Itoa(s.ListenPort)
	if len(s.ListenAddrs) == 0 {
		return []string{":" + port}
	}
	targets := make([]string, 0, len(s.ListenAddrs))
	for _, addr := range s.ListenAddrs {
		targets = append(targets, net.JoinHostPort(addr, port))
	}
	return targets
}

// DatabaseConfig configures the SQL database connection pool.
type DatabaseConfig struct {
	Driver          string        `yaml:"driver"`
	DSN             string        `yaml:"dsn"`
	MaxOpenConns    int           `yaml:"max_open_conns"`
	MaxIdleConns    int           `yaml:"max_idle_conns"`
	ConnMaxLifetime time.Duration `yaml:"conn_max_lifetime"`
}

// RedisConfig configures the optional Redis or Valkey backend.
type RedisConfig struct {
	Addr      string `yaml:"addr"`
	Username  string `yaml:"username"`
	Password  string `yaml:"password"`
	DB        int    `yaml:"db"`
	TLS       bool   `yaml:"tls"`
	KeyPrefix string `yaml:"key_prefix"`
}

// EncryptionConfig configures envelope encryption at rest.
// When Enabled is true, KeyFile is checked first and Key is used as fallback.
type EncryptionConfig struct {
	Enabled bool   `yaml:"enabled"`
	KeyFile string `yaml:"key_file"`
	Key     string `yaml:"key"`
}

// StorageConfig configures blob storage for uploads and exports.
type StorageConfig struct {
	Backend    string   `yaml:"backend"`
	UploadsDir string   `yaml:"uploads_dir"`
	ExportsDir string   `yaml:"exports_dir"`
	S3         S3Config `yaml:"s3"`
}

// S3Config configures an S3-compatible object storage backend.
type S3Config struct {
	Endpoint        string `yaml:"endpoint"`
	Region          string `yaml:"region"`
	Bucket          string `yaml:"bucket"`
	AccessKeyID     string `yaml:"access_key_id"`
	SecretAccessKey string `yaml:"secret_access_key"`
	Prefix          string `yaml:"prefix"`
	ForcePathStyle  bool   `yaml:"force_path_style"`
}

// OIDCConfig configures optional OpenID Connect authentication.
// The callback URL is derived from server.base_url + "/api/auth/callback".
type OIDCConfig struct {
	Enabled       bool     `yaml:"enabled"`
	IssuerURL     string   `yaml:"issuer_url"`
	ClientID      string   `yaml:"client_id"`
	ClientSecret  string   `yaml:"client_secret"`
	Scopes        []string `yaml:"scopes"`
	DisplayName   string   `yaml:"display_name"`
	AutoProvision bool     `yaml:"auto_provision"`
	AdminGroup    string   `yaml:"admin_group"`
	GroupsClaim   string   `yaml:"groups_claim"`
}

// OIDCRedirectURL returns the fixed OIDC callback URL derived from server.base_url.
func (c *Config) OIDCRedirectURL() string {
	return strings.TrimRight(strings.TrimSpace(c.Server.BaseURL), "/") + "/api/auth/callback"
}

// ProxyConfig configures reverse-proxy header trust.
// An empty TrustedProxies list fails closed and ignores X-Forwarded-* headers.
type ProxyConfig struct {
	TrustedProxies []string `yaml:"trusted_proxies"`
}

// WorkerConfig configures background job execution and instance heartbeats.
type WorkerConfig struct {
	Concurrency       int           `yaml:"concurrency"`
	PollInterval      time.Duration `yaml:"poll_interval"`
	HeartbeatInterval time.Duration `yaml:"heartbeat_interval"`
	HeartbeatTTL      time.Duration `yaml:"heartbeat_ttl"`
}

// LogConfig configures structured logging output.
type LogConfig struct {
	Level  string `yaml:"level"`
	Format string `yaml:"format"`
}

// MapConfig configures the raster tile server used by QSO and grid maps.
type MapConfig struct {
	TileURL     string `yaml:"tile_url"`
	Subdomains  string `yaml:"subdomains"`
	Attribution string `yaml:"attribution"`
}

// Default map tile configuration values.
const (
	DefaultMapTileURL     = "https://tile.openstreetmap.org/{z}/{x}/{y}.png"
	DefaultMapSubdomains  = "abc"
	DefaultMapAttribution = "© OpenStreetMap contributors"
)

func defaults() *Config {
	return &Config{
		Server: ServerConfig{
			ListenPort:      8080,
			ReadTimeout:     15 * time.Second,
			WriteTimeout:    30 * time.Second,
			IdleTimeout:     60 * time.Second,
			ShutdownTimeout: 15 * time.Second,
		},
		Database: DatabaseConfig{
			Driver:          "postgres",
			MaxOpenConns:    25,
			MaxIdleConns:    5,
			ConnMaxLifetime: 30 * time.Minute,
		},
		Redis: RedisConfig{
			KeyPrefix: "signalbook",
		},
		Encryption: EncryptionConfig{
			Enabled: true,
		},
		Storage: StorageConfig{
			Backend:    "fs",
			UploadsDir: "/data/uploads",
			ExportsDir: "/data/exports",
			S3: S3Config{
				Region: "us-east-1",
			},
		},
		OIDC: OIDCConfig{
			Scopes:      []string{"openid", "profile", "email"},
			DisplayName: "Single sign-on",
			GroupsClaim: "groups",
		},
		Worker: WorkerConfig{
			Concurrency:       4,
			PollInterval:      2 * time.Second,
			HeartbeatInterval: 15 * time.Second,
			HeartbeatTTL:      45 * time.Second,
		},
		Log: LogConfig{
			Level:  "info",
			Format: "json",
		},
		Map: MapConfig{
			TileURL:     DefaultMapTileURL,
			Subdomains:  DefaultMapSubdomains,
			Attribution: DefaultMapAttribution,
		},
	}
}

// DefaultConfigPath returns <UserConfigDir>/signalbook/config.yaml.
func DefaultConfigPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("resolve user config dir: %w", err)
	}
	return filepath.Join(dir, appDirName, configFileName), nil
}

// Load reads configuration from defaults, an optional YAML file, and SIGNALBOOK_*
// environment variables, then validates the result.
// When path is empty, DefaultConfigPath is checked and a missing file is ignored.
// When path is non-empty, a missing file returns an error.
func Load(path string) (*Config, error) {
	cfg := defaults()

	explicit := path != ""
	if !explicit {
		if defaultPath, err := DefaultConfigPath(); err == nil {
			path = defaultPath
		}
	}

	if path != "" {
		data, err := os.ReadFile(path)
		if err != nil {
			if explicit || !errors.Is(err, os.ErrNotExist) {
				return nil, fmt.Errorf("read config %q: %w", path, err)
			}
		} else if len(strings.TrimSpace(string(data))) > 0 {
			if err := yaml.UnmarshalWithOptions(data, cfg, yaml.Strict()); err != nil {
				return nil, fmt.Errorf("parse config %q: %w", path, err)
			}
		}
	}

	if err := applyEnv(cfg); err != nil {
		return nil, err
	}

	if err := cfg.Validate(); err != nil {
		return nil, err
	}

	return cfg, nil
}

// Validate normalizes enum fields and checks that configuration values are valid.
func (c *Config) Validate() error {
	if c.Server.ListenPort < 1 || c.Server.ListenPort > 65535 {
		return fmt.Errorf("invalid server.listen_port %d: must be between 1 and 65535", c.Server.ListenPort)
	}
	cleanAddrs := make([]string, 0, len(c.Server.ListenAddrs))
	for _, raw := range c.Server.ListenAddrs {
		addr := strings.TrimSpace(raw)
		if addr == "" {
			continue
		}
		if _, err := netip.ParseAddr(addr); err != nil {
			return fmt.Errorf("invalid server.listen_addr %q: must be an IPv4 or IPv6 address without port", raw)
		}
		cleanAddrs = append(cleanAddrs, addr)
	}
	c.Server.ListenAddrs = cleanAddrs

	c.Database.Driver = strings.ToLower(strings.TrimSpace(c.Database.Driver))
	switch c.Database.Driver {
	case "postgres", "mysql", "mariadb":
	default:
		return fmt.Errorf("invalid database.driver %q: must be postgres, mysql, or mariadb", c.Database.Driver)
	}

	c.Storage.Backend = strings.ToLower(strings.TrimSpace(c.Storage.Backend))
	switch c.Storage.Backend {
	case "fs":
		if strings.TrimSpace(c.Storage.UploadsDir) == "" {
			return errors.New("storage.uploads_dir must not be empty when storage.backend is fs")
		}
		if strings.TrimSpace(c.Storage.ExportsDir) == "" {
			return errors.New("storage.exports_dir must not be empty when storage.backend is fs")
		}
	case "db":
	case "s3":
		if strings.TrimSpace(c.Storage.S3.Bucket) == "" {
			return errors.New("storage.s3.bucket must not be empty when storage.backend is s3")
		}
		if strings.TrimSpace(c.Storage.S3.Region) == "" {
			return errors.New("storage.s3.region must not be empty when storage.backend is s3")
		}
		if strings.TrimSpace(c.Storage.S3.AccessKeyID) == "" {
			return errors.New("storage.s3.access_key_id must not be empty when storage.backend is s3")
		}
		if strings.TrimSpace(c.Storage.S3.SecretAccessKey) == "" {
			return errors.New("storage.s3.secret_access_key must not be empty when storage.backend is s3")
		}
	default:
		return fmt.Errorf("invalid storage.backend %q: must be fs, db, or s3", c.Storage.Backend)
	}

	if c.OIDC.Enabled {
		if strings.TrimSpace(c.OIDC.IssuerURL) == "" {
			return errors.New("oidc.issuer_url must not be empty when oidc.enabled is true")
		}
		if strings.TrimSpace(c.OIDC.ClientID) == "" {
			return errors.New("oidc.client_id must not be empty when oidc.enabled is true")
		}
		if strings.TrimSpace(c.OIDC.ClientSecret) == "" {
			return errors.New("oidc.client_secret must not be empty when oidc.enabled is true")
		}
		if strings.TrimSpace(c.Server.BaseURL) == "" {
			return errors.New("server.base_url must not be empty when oidc.enabled is true")
		}
		if len(c.OIDC.Scopes) == 0 {
			c.OIDC.Scopes = []string{"openid", "profile", "email"}
		}
		if strings.TrimSpace(c.OIDC.DisplayName) == "" {
			c.OIDC.DisplayName = "Single sign-on"
		}
		c.OIDC.AdminGroup = strings.TrimSpace(c.OIDC.AdminGroup)
		c.OIDC.GroupsClaim = strings.TrimSpace(c.OIDC.GroupsClaim)
		if c.OIDC.GroupsClaim == "" {
			c.OIDC.GroupsClaim = "groups"
		}
	}

	c.Encryption.KeyFile = strings.TrimSpace(c.Encryption.KeyFile)
	c.Encryption.Key = strings.TrimSpace(c.Encryption.Key)

	if c.Worker.Concurrency < 1 {
		return fmt.Errorf("worker.concurrency must be at least 1, got %d", c.Worker.Concurrency)
	}
	if c.Worker.PollInterval <= 0 {
		return errors.New("worker.poll_interval must be positive")
	}
	if c.Worker.HeartbeatInterval <= 0 {
		return errors.New("worker.heartbeat_interval must be positive")
	}
	if c.Worker.HeartbeatTTL <= c.Worker.HeartbeatInterval {
		return errors.New("worker.heartbeat_ttl must be greater than worker.heartbeat_interval")
	}

	c.Log.Level = strings.ToLower(strings.TrimSpace(c.Log.Level))
	switch c.Log.Level {
	case "trace", "debug", "info", "notice", "warn", "error":
	default:
		return fmt.Errorf("invalid log.level %q: must be trace, debug, info, notice, warn, or error", c.Log.Level)
	}

	c.Log.Format = strings.ToLower(strings.TrimSpace(c.Log.Format))
	switch c.Log.Format {
	case "json", "text":
	default:
		return fmt.Errorf("invalid log.format %q: must be json or text", c.Log.Format)
	}

	return nil
}

func applyEnv(cfg *Config) error {
	envStringSlice("SIGNALBOOK_SERVER_LISTEN_ADDR", &cfg.Server.ListenAddrs)
	if err := envInt("SIGNALBOOK_SERVER_LISTEN_PORT", &cfg.Server.ListenPort); err != nil {
		return err
	}
	envString("SIGNALBOOK_SERVER_BASE_URL", &cfg.Server.BaseURL)
	if err := envDuration("SIGNALBOOK_SERVER_READ_TIMEOUT", &cfg.Server.ReadTimeout); err != nil {
		return err
	}
	if err := envDuration("SIGNALBOOK_SERVER_WRITE_TIMEOUT", &cfg.Server.WriteTimeout); err != nil {
		return err
	}
	if err := envDuration("SIGNALBOOK_SERVER_IDLE_TIMEOUT", &cfg.Server.IdleTimeout); err != nil {
		return err
	}
	if err := envDuration("SIGNALBOOK_SERVER_SHUTDOWN_TIMEOUT", &cfg.Server.ShutdownTimeout); err != nil {
		return err
	}

	envString("SIGNALBOOK_DATABASE_DRIVER", &cfg.Database.Driver)
	envString("SIGNALBOOK_DATABASE_DSN", &cfg.Database.DSN)
	if err := envInt("SIGNALBOOK_DATABASE_MAX_OPEN_CONNS", &cfg.Database.MaxOpenConns); err != nil {
		return err
	}
	if err := envInt("SIGNALBOOK_DATABASE_MAX_IDLE_CONNS", &cfg.Database.MaxIdleConns); err != nil {
		return err
	}
	if err := envDuration("SIGNALBOOK_DATABASE_CONN_MAX_LIFETIME", &cfg.Database.ConnMaxLifetime); err != nil {
		return err
	}

	envString("SIGNALBOOK_REDIS_ADDR", &cfg.Redis.Addr)
	envString("SIGNALBOOK_REDIS_USERNAME", &cfg.Redis.Username)
	envString("SIGNALBOOK_REDIS_PASSWORD", &cfg.Redis.Password)
	if err := envInt("SIGNALBOOK_REDIS_DB", &cfg.Redis.DB); err != nil {
		return err
	}
	if err := envBool("SIGNALBOOK_REDIS_TLS", &cfg.Redis.TLS); err != nil {
		return err
	}
	envString("SIGNALBOOK_REDIS_KEY_PREFIX", &cfg.Redis.KeyPrefix)

	if err := envBool("SIGNALBOOK_ENCRYPTION_ENABLED", &cfg.Encryption.Enabled); err != nil {
		return err
	}
	envString("SIGNALBOOK_ENCRYPTION_KEY_FILE", &cfg.Encryption.KeyFile)
	envString("SIGNALBOOK_ENCRYPTION_KEY", &cfg.Encryption.Key)

	envString("SIGNALBOOK_STORAGE_BACKEND", &cfg.Storage.Backend)
	envString("SIGNALBOOK_STORAGE_UPLOADS_DIR", &cfg.Storage.UploadsDir)
	envString("SIGNALBOOK_STORAGE_EXPORTS_DIR", &cfg.Storage.ExportsDir)
	envString("SIGNALBOOK_STORAGE_S3_ENDPOINT", &cfg.Storage.S3.Endpoint)
	envString("SIGNALBOOK_STORAGE_S3_REGION", &cfg.Storage.S3.Region)
	envString("SIGNALBOOK_STORAGE_S3_BUCKET", &cfg.Storage.S3.Bucket)
	envString("SIGNALBOOK_STORAGE_S3_ACCESS_KEY_ID", &cfg.Storage.S3.AccessKeyID)
	envString("SIGNALBOOK_STORAGE_S3_SECRET_ACCESS_KEY", &cfg.Storage.S3.SecretAccessKey)
	envString("SIGNALBOOK_STORAGE_S3_PREFIX", &cfg.Storage.S3.Prefix)
	if err := envBool("SIGNALBOOK_STORAGE_S3_FORCE_PATH_STYLE", &cfg.Storage.S3.ForcePathStyle); err != nil {
		return err
	}

	if err := envBool("SIGNALBOOK_OIDC_ENABLED", &cfg.OIDC.Enabled); err != nil {
		return err
	}
	envString("SIGNALBOOK_OIDC_ISSUER_URL", &cfg.OIDC.IssuerURL)
	envString("SIGNALBOOK_OIDC_CLIENT_ID", &cfg.OIDC.ClientID)
	envString("SIGNALBOOK_OIDC_CLIENT_SECRET", &cfg.OIDC.ClientSecret)
	envStringSlice("SIGNALBOOK_OIDC_SCOPES", &cfg.OIDC.Scopes)
	envString("SIGNALBOOK_OIDC_DISPLAY_NAME", &cfg.OIDC.DisplayName)
	if err := envBool("SIGNALBOOK_OIDC_AUTO_PROVISION", &cfg.OIDC.AutoProvision); err != nil {
		return err
	}
	envString("SIGNALBOOK_OIDC_ADMIN_GROUP", &cfg.OIDC.AdminGroup)
	envString("SIGNALBOOK_OIDC_GROUPS_CLAIM", &cfg.OIDC.GroupsClaim)

	envStringSlice("SIGNALBOOK_PROXY_TRUSTED_PROXIES", &cfg.Proxy.TrustedProxies)
	envStringSlice("SIGNALBOOK_TRUSTED_PROXIES", &cfg.Proxy.TrustedProxies)

	if err := envInt("SIGNALBOOK_WORKER_CONCURRENCY", &cfg.Worker.Concurrency); err != nil {
		return err
	}
	if err := envDuration("SIGNALBOOK_WORKER_POLL_INTERVAL", &cfg.Worker.PollInterval); err != nil {
		return err
	}
	if err := envDuration("SIGNALBOOK_WORKER_HEARTBEAT_INTERVAL", &cfg.Worker.HeartbeatInterval); err != nil {
		return err
	}
	if err := envDuration("SIGNALBOOK_WORKER_HEARTBEAT_TTL", &cfg.Worker.HeartbeatTTL); err != nil {
		return err
	}

	envString("SIGNALBOOK_LOG_LEVEL", &cfg.Log.Level)
	envString("SIGNALBOOK_LOG_FORMAT", &cfg.Log.Format)

	envString("SIGNALBOOK_MAP_TILE_URL", &cfg.Map.TileURL)
	envString("SIGNALBOOK_MAP_SUBDOMAINS", &cfg.Map.Subdomains)
	envString("SIGNALBOOK_MAP_ATTRIBUTION", &cfg.Map.Attribution)

	envString("SIGNALBOOK_CLUBLOG_API_KEY", &cfg.ClubLogAPIKey)
	envString("SIGNALBOOK_DXQSO_VENDOR_TOKEN", &cfg.DxQSOVendorToken)

	return nil
}

func envString(key string, dst *string) {
	if v, ok := os.LookupEnv(key); ok {
		*dst = v
	}
}

func envInt(key string, dst *int) error {
	v, ok := os.LookupEnv(key)
	if !ok {
		return nil
	}
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil {
		return fmt.Errorf("invalid %s=%q: %w", key, v, err)
	}
	*dst = n
	return nil
}

func envBool(key string, dst *bool) error {
	v, ok := os.LookupEnv(key)
	if !ok {
		return nil
	}
	b, err := strconv.ParseBool(strings.TrimSpace(v))
	if err != nil {
		return fmt.Errorf("invalid %s=%q: %w", key, v, err)
	}
	*dst = b
	return nil
}

func envDuration(key string, dst *time.Duration) error {
	v, ok := os.LookupEnv(key)
	if !ok {
		return nil
	}
	d, err := time.ParseDuration(strings.TrimSpace(v))
	if err != nil {
		return fmt.Errorf("invalid %s=%q: %w", key, v, err)
	}
	*dst = d
	return nil
}

func envStringSlice(key string, dst *[]string) {
	v, ok := os.LookupEnv(key)
	if !ok {
		return
	}
	if strings.TrimSpace(v) == "" {
		*dst = nil
		return
	}
	parts := strings.Split(v, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if s := strings.TrimSpace(p); s != "" {
			out = append(out, s)
		}
	}
	*dst = out
}
