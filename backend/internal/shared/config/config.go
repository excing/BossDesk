package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/joho/godotenv"
)

const (
	devDefaultJWTSecret = "bossdesk-dev-jwt-secret-change-in-prod"
	devDefaultMasterKey = "bossdesk-dev-master-key-change-in-prod"
	devDefaultAdminPass = "admin123456"
)

// Config holds application runtime configuration loaded from environment variables.
type Config struct {
	Env              string // "development" (default) or "production"
	ListenAddr       string
	DBDriver         string // "sqlite" or "postgres"
	DBDSN            string
	StorageDir       string
	MaxUploadBytes   int64
	JWTSecret        string
	MasterKey        string // 32-byte hex or base64 or raw passphrase hashed to 32 bytes
	DefaultAdminUser string
	DefaultAdminPass string
	PublicBaseURL    string
	CORSOrigins      []string
	WebDir           string
}

// Load reads configuration from optional .env files and process environment variables.
// Existing process environment variables take precedence over values defined in .env.
func Load() (*Config, error) {
	if err := loadDotEnv(); err != nil {
		return nil, err
	}

	env := strings.ToLower(strings.TrimSpace(getEnv("BOSSDESK_ENV", "development")))
	if env != "development" && env != "production" {
		return nil, fmt.Errorf("unsupported BOSSDESK_ENV: %q (must be development or production)", env)
	}
	driver := strings.ToLower(strings.TrimSpace(getEnv("BOSSDESK_DB_DRIVER", "sqlite")))
	if driver != "sqlite" && driver != "postgres" {
		return nil, fmt.Errorf("unsupported BOSSDESK_DB_DRIVER: %q (must be sqlite or postgres)", driver)
	}

	defaultDSN := "./data/bossdesk.db"
	if driver == "postgres" {
		defaultDSN = ""
	}
	dsn := strings.TrimSpace(getEnv("BOSSDESK_DB_DSN", defaultDSN))
	if dsn == "" {
		return nil, fmt.Errorf("BOSSDESK_DB_DSN is required for driver %q", driver)
	}

	maxUpload := int64(50 * 1024 * 1024) // 50 MiB default
	if raw := strings.TrimSpace(os.Getenv("BOSSDESK_MAX_UPLOAD_BYTES")); raw != "" {
		v, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || v <= 0 {
			return nil, fmt.Errorf("invalid BOSSDESK_MAX_UPLOAD_BYTES: %q", raw)
		}
		maxUpload = v
	}

	jwtSecret := getEnv("BOSSDESK_JWT_SECRET", devDefaultJWTSecret)
	masterKey := getEnv("BOSSDESK_MASTER_KEY", devDefaultMasterKey)
	adminPass := getEnv("BOSSDESK_ADMIN_PASSWORD", devDefaultAdminPass)

	if env == "production" {
		if jwtSecret == devDefaultJWTSecret || len(jwtSecret) < 16 {
			return nil, fmt.Errorf("BOSSDESK_JWT_SECRET must be explicitly set (>=16 chars) in production")
		}
		if masterKey == devDefaultMasterKey || len(masterKey) < 16 {
			return nil, fmt.Errorf("BOSSDESK_MASTER_KEY must be explicitly set (>=16 chars) in production")
		}
		if adminPass == devDefaultAdminPass || len(adminPass) < 8 {
			return nil, fmt.Errorf("BOSSDESK_ADMIN_PASSWORD must be explicitly set (>=8 chars) in production")
		}
	}

	var cors []string
	for _, origin := range strings.Split(getEnv("BOSSDESK_CORS_ORIGINS", "*"), ",") {
		if trimmed := strings.TrimSpace(origin); trimmed != "" {
			cors = append(cors, trimmed)
		}
	}
	if len(cors) == 0 {
		return nil, fmt.Errorf("BOSSDESK_CORS_ORIGINS must contain at least one valid origin or '*'")
	}

	return &Config{
		Env:              env,
		ListenAddr:       getEnv("BOSSDESK_LISTEN_ADDR", ":8080"),
		DBDriver:         driver,
		DBDSN:            dsn,
		StorageDir:       getEnv("BOSSDESK_STORAGE_DIR", "./data/files"),
		MaxUploadBytes:   maxUpload,
		JWTSecret:        jwtSecret,
		MasterKey:        masterKey,
		DefaultAdminUser: getEnv("BOSSDESK_ADMIN_USER", "admin"),
		DefaultAdminPass: adminPass,
		PublicBaseURL:    strings.TrimRight(getEnv("BOSSDESK_PUBLIC_BASE_URL", "http://localhost:8080"), "/"),
		CORSOrigins:      cors,
		WebDir:           strings.TrimSpace(os.Getenv("BOSSDESK_WEB_DIR")),
	}, nil
}

func loadDotEnv() error {
	if explicit := strings.TrimSpace(os.Getenv("BOSSDESK_ENV_FILE")); explicit != "" {
		if err := godotenv.Load(explicit); err != nil {
			return fmt.Errorf("load BOSSDESK_ENV_FILE %q: %w", explicit, err)
		}
		return nil
	}
	for _, candidate := range []string{".env", "../.env"} {
		info, err := os.Stat(candidate)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return fmt.Errorf("stat env file %q: %w", candidate, err)
		}
		if info.IsDir() {
			continue
		}
		if err := godotenv.Load(candidate); err != nil {
			return fmt.Errorf("load env file %q: %w", candidate, err)
		}
		return nil
	}
	return nil
}

func getEnv(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}
