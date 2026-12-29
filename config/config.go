// Package config loads typed application configuration from environment
// variables (and an optional .env file). It is the single source of truth for
// runtime settings and is read once at startup in the composition root.
package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/joho/godotenv"
)

// Environment names.
const (
	EnvDevelopment = "development"
	EnvStaging     = "staging"
	EnvProduction  = "production"
)

// Config is the root configuration aggregate.
type Config struct {
	App      AppConfig
	Server   ServerConfig
	DB       DBConfig
	Redis    RedisConfig
	JWT      JWTConfig
	CORS     CORSConfig
	AI       AIConfig
	Email    EmailConfig
	Auth     AuthConfig
	Platform PlatformConfig
	Captcha  CaptchaConfig
	MFA      MFAConfig
	OAuth    OAuthConfig
	Payment  PaymentConfig
	Storage  StorageConfig
	Orders   OrdersConfig
	Push     PushConfig
}

// PushConfig configures push notifications to phones through the Expo service.
type PushConfig struct {
	Enabled     bool
	URL         string // where notifications are sent; only tests need another one
	AccessToken string // optional, see "Additional security" in the Expo docs
}

// OrdersConfig tunes the order workflow.
type OrdersConfig struct {
	// AutoServeAfter closes a delivery this long after it was given to a waiter
	// who did not tap "served". Zero leaves it open until somebody does.
	AutoServeAfter time.Duration
}

// StorageConfig points at an S3-compatible object store (MinIO locally) that
// holds uploaded images. Leave Endpoint empty to run without uploads.
type StorageConfig struct {
	Endpoint  string // host:port, no scheme
	AccessKey string
	SecretKey string
	Bucket    string
	UseSSL    bool
	PublicURL string // absolute base for image links; empty = same-origin paths
}

// Enabled reports whether object storage is configured.
func (s StorageConfig) Enabled() bool {
	return s.Endpoint != "" && s.AccessKey != "" && s.SecretKey != "" && s.Bucket != ""
}

// PaymentConfig configures payment collection. The manual provider (cash, card
// terminal, bank transfer) is always available and is the default. An online
// gateway is wired only when GatewayAPIKey is set; until then its charges fail
// loudly rather than silently succeeding.
type PaymentConfig struct {
	DefaultProvider      string // provider used when a payment names none
	Currency             string // default invoice currency
	GatewayName          string // e.g. "stripe"; the name the gateway resolves by
	GatewayAPIKey        string
	GatewayWebhookSecret string
	// SubscriptionProvider charges venues for their plan. "simulated" moves no
	// money and only works in development, unless AllowSimulated is set.
	SubscriptionProvider string
	AllowSimulated       bool
}

// SimulatedAllowed reports whether test payments may activate a plan.
func (c *Config) SimulatedAllowed() bool {
	return c.App.Env == EnvDevelopment || c.Payment.AllowSimulated
}

// GatewayEnabled reports whether an online gateway is configured.
func (p PaymentConfig) GatewayEnabled() bool { return p.GatewayAPIKey != "" }

// MFAConfig holds secrets for multi-factor auth. EncryptionKey protects TOTP
// seeds at rest; it must be strong and stable (rotating it invalidates all
// enrolled secrets). Leave it empty to disable MFA wiring.
type MFAConfig struct {
	EncryptionKey string
}

// Enabled reports whether MFA can be wired (an encryption key is present).
func (m MFAConfig) Enabled() bool { return m.EncryptionKey != "" }

// OAuthConfig holds third-party sign-in client IDs. The backend verifies ID
// tokens minted for these audiences; a provider with an empty client ID is off.
type OAuthConfig struct {
	GoogleClientID string
	AppleClientID  string // Services ID (aud) for Sign in with Apple
}

// Enabled reports whether any federated provider is configured.
func (o OAuthConfig) Enabled() bool { return o.GoogleClientID != "" || o.AppleClientID != "" }

// AppConfig holds general application settings.
type AppConfig struct {
	Name string
	Env  string
}

// IsProduction reports whether the app runs in a production environment.
func (a AppConfig) IsProduction() bool { return a.Env == EnvProduction }

// ServerConfig holds HTTP server settings.
type ServerConfig struct {
	Host         string
	Port         string
	ReadTimeout  time.Duration
	WriteTimeout time.Duration
	IdleTimeout  time.Duration
	BodyLimit    int64 // max request body size in bytes
}

// Addr returns the host:port the server listens on.
func (s ServerConfig) Addr() string { return s.Host + ":" + s.Port }

// DBConfig holds PostgreSQL connection settings.
type DBConfig struct {
	Enabled         bool
	Host            string
	Port            string
	User            string
	Password        string
	Name            string
	SSLMode         string
	MaxConns        int32
	MinConns        int32
	MaxConnLifetime time.Duration
	MaxConnIdleTime time.Duration
	HealthCheck     time.Duration
	MigrationsPath  string
}

// DSN builds a PostgreSQL connection string.
func (d DBConfig) DSN() string {
	return fmt.Sprintf(
		"postgres://%s:%s@%s:%s/%s?sslmode=%s",
		d.User, d.Password, d.Host, d.Port, d.Name, d.SSLMode,
	)
}

// RedisConfig holds Redis connection settings. Redis is feature-flagged;
// when disabled, dependent middleware degrades gracefully (fail-open).
type RedisConfig struct {
	Enabled  bool
	Host     string
	Port     string
	Password string
	DB       int
}

// Addr returns the host:port for the Redis client.
func (r RedisConfig) Addr() string { return r.Host + ":" + r.Port }

// JWTConfig holds token settings.
type JWTConfig struct {
	Secret     string
	AccessTTL  time.Duration
	RefreshTTL time.Duration
	Issuer     string
}

// CORSConfig holds cross-origin settings.
type CORSConfig struct {
	AllowedOrigins []string
}

// AIConfig holds settings for the AI assistant features (menu chat, suggestions).
type AIConfig struct {
	Enabled bool
	APIKey  string
	Model   string
}

// EmailConfig holds email delivery settings. When UseSMTP is false a log-only
// sender is used (development).
type EmailConfig struct {
	UseSMTP  bool
	From     string
	Host     string
	Port     string
	User     string
	Password string

	// Branding props shared by every email's header/footer.
	BrandName    string
	BrandTagLine string
	SupportEmail string
	Location     string
	Website      string
}

// AuthConfig tunes credential lifecycle and abuse protection.
type AuthConfig struct {
	MaxFailedLogins              int           // consecutive failures before the account is locked
	LockDuration                 time.Duration // how long a locked account stays locked
	CaptchaAfter                 int           // failed attempts (per ip+device) before a captcha is required
	ResetTokenTTL                time.Duration // password reset token lifetime
	InviteTokenTTL               time.Duration // set-password (invite) link lifetime
	TempPasswordGrace            time.Duration // age after which an unchanged temp password triggers reminders
	TempPasswordReminderInterval time.Duration // minimum spacing between consecutive set-password nudges
	TempPasswordMaxReminders     int           // stop nudging an account after this many set-password reminders
	AppBaseURL                   string        // web app origin, used to build links in emails (e.g. reset links)
}

// PlatformConfig holds the bootstrap platform super-admin. On first boot, if no
// platform admin exists and these are set, one is created with a forced password
// change. Leave the password empty to skip bootstrapping.
type PlatformConfig struct {
	BootstrapEmail    string
	BootstrapPassword string
	BootstrapName     string
}

// CaptchaConfig configures captcha verification. When Enabled is false a
// development verifier accepts any non-empty token.
type CaptchaConfig struct {
	Enabled  bool
	Provider string // e.g. "turnstile", "recaptcha", "hcaptcha"
	Secret   string
}

// devDefaultSecret is the throwaway JWT secret used in development. The app
// refuses to boot in production if this value is still in use.
const devDefaultSecret = "dev-insecure-change-me"

// Load reads configuration from the environment (loading .env if present) into
// a typed Config. It returns an error for invalid or unsafe configurations.
func Load() (*Config, error) {
	// Best-effort: a missing .env is fine (real env vars take over).
	_ = godotenv.Load()

	cfg := &Config{
		App: AppConfig{
			Name: getEnv("APP_NAME", "tavola"),
			Env:  getEnv("APP_ENV", EnvDevelopment),
		},
		Server: ServerConfig{
			Host:         getEnv("SERVER_HOST", "0.0.0.0"),
			Port:         getEnv("SERVER_PORT", "8080"),
			ReadTimeout:  getEnvDuration("SERVER_READ_TIMEOUT", 10*time.Second),
			WriteTimeout: getEnvDuration("SERVER_WRITE_TIMEOUT", 15*time.Second),
			IdleTimeout:  getEnvDuration("SERVER_IDLE_TIMEOUT", 60*time.Second),
			BodyLimit:    int64(getEnvInt("SERVER_BODY_LIMIT_BYTES", 2<<20)), // 2 MiB
		},
		DB: DBConfig{
			Enabled:         getEnvBool("DB_ENABLED", false),
			Host:            getEnv("DB_HOST", "localhost"),
			Port:            getEnv("DB_PORT", "5432"),
			User:            getEnv("DB_USER", "postgres"),
			Password:        getEnv("DB_PASSWORD", "postgres"),
			Name:            getEnv("DB_NAME", "tavola"),
			SSLMode:         getEnv("DB_SSLMODE", "disable"),
			MaxConns:        int32(getEnvInt("DB_MAX_CONNS", 20)),
			MinConns:        int32(getEnvInt("DB_MIN_CONNS", 2)),
			MaxConnLifetime: getEnvDuration("DB_MAX_CONN_LIFETIME", time.Hour),
			MaxConnIdleTime: getEnvDuration("DB_MAX_CONN_IDLE_TIME", 30*time.Minute),
			HealthCheck:     getEnvDuration("DB_HEALTHCHECK_PERIOD", time.Minute),
			MigrationsPath:  getEnv("DB_MIGRATIONS_PATH", "migrations"),
		},
		Redis: RedisConfig{
			Enabled:  getEnvBool("REDIS_ENABLED", false),
			Host:     getEnv("REDIS_HOST", "localhost"),
			Port:     getEnv("REDIS_PORT", "6379"),
			Password: getEnv("REDIS_PASSWORD", ""),
			DB:       getEnvInt("REDIS_DB", 0),
		},
		JWT: JWTConfig{
			Secret:     getEnv("JWT_SECRET", devDefaultSecret),
			AccessTTL:  getEnvDuration("JWT_ACCESS_TTL", 15*time.Minute),
			RefreshTTL: getEnvDuration("JWT_REFRESH_TTL", 7*24*time.Hour),
			Issuer:     getEnv("JWT_ISSUER", "tavola"),
		},
		CORS: CORSConfig{
			AllowedOrigins: getEnvList("CORS_ALLOWED_ORIGINS", []string{"*"}),
		},
		AI: AIConfig{
			Enabled: getEnvBool("AI_ENABLED", false),
			APIKey:  getEnv("AI_API_KEY", ""),
			Model:   getEnv("AI_MODEL", "claude-opus-4-8"),
		},
		Email: EmailConfig{
			UseSMTP:  getEnvBool("EMAIL_USE_SMTP", false),
			From:     getEnv("EMAIL_FROM", "no-reply@tavola.local"),
			Host:     getEnv("SMTP_HOST", "localhost"),
			Port:     getEnv("SMTP_PORT", "1025"),
			User:     getEnv("SMTP_USER", ""),
			Password: getEnv("SMTP_PASSWORD", ""),

			BrandName:    getEnv("BRAND_NAME", getEnv("APP_NAME", "Tavola")),
			BrandTagLine: getEnv("BRAND_TAGLINE", ""),
			SupportEmail: getEnv("SUPPORT_EMAIL", ""),
			Location:     getEnv("BRAND_LOCATION", ""),
			Website:      getEnv("BRAND_WEBSITE", ""),
		},
		Auth: AuthConfig{
			MaxFailedLogins:              getEnvInt("AUTH_MAX_FAILED_LOGINS", 5),
			LockDuration:                 getEnvDuration("AUTH_LOCK_DURATION", 15*time.Minute),
			CaptchaAfter:                 getEnvInt("AUTH_CAPTCHA_AFTER", 2),
			ResetTokenTTL:                getEnvDuration("AUTH_RESET_TOKEN_TTL", time.Hour),
			InviteTokenTTL:               getEnvDuration("AUTH_INVITE_TOKEN_TTL", 72*time.Hour),
			TempPasswordGrace:            getEnvDuration("AUTH_TEMP_PASSWORD_GRACE", 3*24*time.Hour),
			TempPasswordReminderInterval: getEnvDuration("AUTH_TEMP_PASSWORD_REMINDER_INTERVAL", 3*24*time.Hour),
			TempPasswordMaxReminders:     getEnvInt("AUTH_TEMP_PASSWORD_MAX_REMINDERS", 3),
			AppBaseURL:                   getEnv("APP_BASE_URL", "http://localhost:5173"),
		},
		Platform: PlatformConfig{
			BootstrapEmail:    getEnv("PLATFORM_ADMIN_EMAIL", ""),
			BootstrapPassword: getEnv("PLATFORM_ADMIN_PASSWORD", ""),
			BootstrapName:     getEnv("PLATFORM_ADMIN_NAME", "Platform Admin"),
		},
		Captcha: CaptchaConfig{
			Enabled:  getEnvBool("CAPTCHA_ENABLED", false),
			Provider: getEnv("CAPTCHA_PROVIDER", ""),
			Secret:   getEnv("CAPTCHA_SECRET", ""),
		},
		MFA: MFAConfig{
			EncryptionKey: getEnv("MFA_ENCRYPTION_KEY", ""),
		},
		OAuth: OAuthConfig{
			GoogleClientID: getEnv("OAUTH_GOOGLE_CLIENT_ID", ""),
			AppleClientID:  getEnv("OAUTH_APPLE_CLIENT_ID", ""),
		},
		Payment: PaymentConfig{
			DefaultProvider:      getEnv("PAYMENT_DEFAULT_PROVIDER", "manual"),
			Currency:             getEnv("PAYMENT_CURRENCY", "USD"),
			GatewayName:          getEnv("PAYMENT_GATEWAY_NAME", "gateway"),
			GatewayAPIKey:        getEnv("PAYMENT_GATEWAY_API_KEY", ""),
			GatewayWebhookSecret: getEnv("PAYMENT_GATEWAY_WEBHOOK_SECRET", ""),
			SubscriptionProvider: getEnv("SUBSCRIPTION_PAYMENT_PROVIDER", "simulated"),
			AllowSimulated:       getEnvBool("PAYMENT_ALLOW_SIMULATED", false),
		},
		Orders: OrdersConfig{
			AutoServeAfter: getEnvDuration("ORDER_AUTO_SERVE_AFTER", 10*time.Minute),
		},
		Push: PushConfig{
			Enabled:     getEnvBool("PUSH_ENABLED", false),
			URL:         getEnv("PUSH_URL", "https://exp.host/--/api/v2/push/send"),
			AccessToken: getEnv("EXPO_ACCESS_TOKEN", ""),
		},
		Storage: StorageConfig{
			Endpoint:  getEnv("STORAGE_ENDPOINT", ""),
			AccessKey: getEnv("STORAGE_ACCESS_KEY", ""),
			SecretKey: getEnv("STORAGE_SECRET_KEY", ""),
			Bucket:    getEnv("STORAGE_BUCKET", "tavola"),
			UseSSL:    getEnvBool("STORAGE_USE_SSL", false),
			PublicURL: strings.TrimRight(getEnv("STORAGE_PUBLIC_URL", ""), "/"),
		},
	}

	if err := cfg.validate(); err != nil {
		return nil, err
	}
	return cfg, nil
}

// validate enforces safety invariants, especially for production.
func (c *Config) validate() error {
	if c.App.IsProduction() {
		if c.JWT.Secret == devDefaultSecret || c.JWT.Secret == "" {
			return fmt.Errorf("config: JWT_SECRET must be set to a strong value in production")
		}
		if c.DB.Enabled && (c.DB.Password == "postgres" || c.DB.Password == "") {
			return fmt.Errorf("config: DB_PASSWORD must not be a default/empty value in production")
		}
		if c.DB.Enabled && c.DB.SSLMode == "disable" {
			return fmt.Errorf("config: DB_SSLMODE must be require/verify-full in production")
		}
		if c.Push.Enabled && !strings.HasPrefix(c.Push.URL, "https://") {
			return fmt.Errorf("config: PUSH_URL must use https in production")
		}
		for _, o := range c.CORS.AllowedOrigins {
			if o == "*" {
				return fmt.Errorf("config: CORS wildcard '*' is not allowed in production")
			}
		}
	}
	return nil
}

// --- env helpers ---

func getEnv(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return fallback
}

func getEnvInt(key string, fallback int) int {
	if v, ok := os.LookupEnv(key); ok {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return fallback
}

func getEnvBool(key string, fallback bool) bool {
	if v, ok := os.LookupEnv(key); ok {
		if b, err := strconv.ParseBool(v); err == nil {
			return b
		}
	}
	return fallback
}

func getEnvDuration(key string, fallback time.Duration) time.Duration {
	if v, ok := os.LookupEnv(key); ok {
		if d, err := time.ParseDuration(v); err == nil {
			return d
		}
	}
	return fallback
}

func getEnvList(key string, fallback []string) []string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		parts := strings.Split(v, ",")
		out := make([]string, 0, len(parts))
		for _, p := range parts {
			if s := strings.TrimSpace(p); s != "" {
				out = append(out, s)
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	return fallback
}
