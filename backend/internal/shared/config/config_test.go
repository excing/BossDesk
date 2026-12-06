package config_test

import (
	"os"
	"path/filepath"
	"testing"

	"bossdesk/internal/shared/config"
)

func clearBossDeskEnv(t *testing.T) {
	t.Helper()
	keys := []string{
		"BOSSDESK_ENV",
		"BOSSDESK_ENV_FILE",
		"BOSSDESK_LISTEN_ADDR",
		"BOSSDESK_DB_DRIVER",
		"BOSSDESK_DB_DSN",
		"BOSSDESK_STORAGE_DIR",
		"BOSSDESK_MAX_UPLOAD_BYTES",
		"BOSSDESK_JWT_SECRET",
		"BOSSDESK_MASTER_KEY",
		"BOSSDESK_ADMIN_USER",
		"BOSSDESK_ADMIN_PASSWORD",
		"BOSSDESK_PUBLIC_BASE_URL",
		"BOSSDESK_CORS_ORIGINS",
		"BOSSDESK_WEB_DIR",
	}
	for _, k := range keys {
		t.Setenv(k, "")
		_ = os.Unsetenv(k)
	}
}

func TestLoadProductionRejectsDefaultSecrets(t *testing.T) {
	clearBossDeskEnv(t)
	t.Chdir(t.TempDir())

	t.Setenv("BOSSDESK_ENV", "production")
	t.Setenv("BOSSDESK_DB_DRIVER", "sqlite")
	t.Setenv("BOSSDESK_DB_DSN", ":memory:")

	if _, err := config.Load(); err == nil {
		t.Fatalf("expected error in production mode when default secrets are used")
	}

	t.Setenv("BOSSDESK_JWT_SECRET", "prod-jwt-secret-0123456789")
	t.Setenv("BOSSDESK_MASTER_KEY", "prod-master-key-0123456789")
	t.Setenv("BOSSDESK_ADMIN_PASSWORD", "super-strong-pass-99")

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("expected production config with explicit secrets to succeed: %v", err)
	}
	if cfg.Env != "production" {
		t.Fatalf("expected Env=production, got %q", cfg.Env)
	}
}

func TestLoadDotEnvFromCWDAndEnvOverride(t *testing.T) {
	clearBossDeskEnv(t)
	dir := t.TempDir()
	envContent := "BOSSDESK_LISTEN_ADDR=:9090\nBOSSDESK_PUBLIC_BASE_URL=https://bossdesk.example.com/\nBOSSDESK_DB_DSN=./custom.db\n"
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte(envContent), 0o600); err != nil {
		t.Fatalf("write .env: %v", err)
	}
	t.Chdir(dir)
	// Process env var must override .env value
	t.Setenv("BOSSDESK_LISTEN_ADDR", ":7777")

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("load config with .env: %v", err)
	}
	if cfg.ListenAddr != ":7777" {
		t.Fatalf("expected process env to override .env, got %q", cfg.ListenAddr)
	}
	if cfg.PublicBaseURL != "https://bossdesk.example.com" {
		t.Fatalf("expected PublicBaseURL from .env, got %q", cfg.PublicBaseURL)
	}
	if cfg.DBDSN != "./custom.db" {
		t.Fatalf("expected DBDSN from .env, got %q", cfg.DBDSN)
	}
}

func TestLoadDotEnvFromParentDir(t *testing.T) {
	clearBossDeskEnv(t)
	root := t.TempDir()
	sub := filepath.Join(root, "backend")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatalf("mkdir sub: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, ".env"), []byte("BOSSDESK_ADMIN_USER=rootboss\n"), 0o600); err != nil {
		t.Fatalf("write parent .env: %v", err)
	}
	t.Chdir(sub)

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("load config with ../.env: %v", err)
	}
	if cfg.DefaultAdminUser != "rootboss" {
		t.Fatalf("expected DefaultAdminUser=rootboss from ../.env, got %q", cfg.DefaultAdminUser)
	}
}

func TestLoadExplicitEnvFile(t *testing.T) {
	clearBossDeskEnv(t)
	dir := t.TempDir()
	t.Chdir(dir)

	customPath := filepath.Join(dir, "prod.env")
	if err := os.WriteFile(customPath, []byte("BOSSDESK_STORAGE_DIR=/tmp/bossdesk-files\n"), 0o600); err != nil {
		t.Fatalf("write prod.env: %v", err)
	}
	t.Setenv("BOSSDESK_ENV_FILE", customPath)

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("load explicit env file: %v", err)
	}
	if cfg.StorageDir != "/tmp/bossdesk-files" {
		t.Fatalf("expected StorageDir from BOSSDESK_ENV_FILE, got %q", cfg.StorageDir)
	}

	t.Setenv("BOSSDESK_ENV_FILE", filepath.Join(dir, "missing.env"))
	if _, err := config.Load(); err == nil {
		t.Fatalf("expected error when explicit BOSSDESK_ENV_FILE does not exist")
	}
}

func TestLoadDotEnvValidationAndEdgeCases(t *testing.T) {
	// 1. Invalid BOSSDESK_ENV typo must fail instead of silently bypassing production checks
	clearBossDeskEnv(t)
	t.Chdir(t.TempDir())
	t.Setenv("BOSSDESK_ENV", "prod")
	if _, err := config.Load(); err == nil {
		t.Fatalf("expected error for invalid BOSSDESK_ENV=prod")
	}

	// 2. Empty/comma-only CORS_ORIGINS must fail instead of falling back to wildcard '*'
	clearBossDeskEnv(t)
	t.Chdir(t.TempDir())
	t.Setenv("BOSSDESK_CORS_ORIGINS", " , , ")
	if _, err := config.Load(); err == nil {
		t.Fatalf("expected error for empty/comma-only BOSSDESK_CORS_ORIGINS")
	}

	// 3. Directory named .env must be skipped cleanly
	clearBossDeskEnv(t)
	dirWithSubdir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dirWithSubdir, ".env"), 0o755); err != nil {
		t.Fatalf("mkdir .env: %v", err)
	}
	t.Chdir(dirWithSubdir)
	if _, err := config.Load(); err != nil {
		t.Fatalf("expected directory .env to be skipped, got error: %v", err)
	}

	// 4. Malformed .env syntax must return an error
	clearBossDeskEnv(t)
	badDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(badDir, ".env"), []byte("INVALID LINE WITHOUT EQUALS\n"), 0o600); err != nil {
		t.Fatalf("write malformed .env: %v", err)
	}
	t.Chdir(badDir)
	if _, err := config.Load(); err == nil {
		t.Fatalf("expected error for malformed .env syntax")
	}

	// 5. Full .env parsing for production + postgres + max upload + multi CORS origins
	clearBossDeskEnv(t)
	prodDir := t.TempDir()
	prodEnv := `
BOSSDESK_ENV=production
BOSSDESK_DB_DRIVER=postgres
BOSSDESK_DB_DSN=postgresql://u:p@localhost:5432/bossdesk?sslmode=require
BOSSDESK_MAX_UPLOAD_BYTES=1048576
BOSSDESK_CORS_ORIGINS=https://a.example.com, https://b.example.com
BOSSDESK_JWT_SECRET=prod-jwt-secret-0123456789
BOSSDESK_MASTER_KEY=prod-master-key-0123456789
BOSSDESK_ADMIN_PASSWORD=super-strong-pass-99
BOSSDESK_WEB_DIR=/tmp/bossdesk-web
`
	if err := os.WriteFile(filepath.Join(prodDir, ".env"), []byte(prodEnv), 0o600); err != nil {
		t.Fatalf("write prod .env: %v", err)
	}
	t.Chdir(prodDir)
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("load full prod .env: %v", err)
	}
	if cfg.Env != "production" || cfg.DBDriver != "postgres" || cfg.MaxUploadBytes != 1048576 {
		t.Fatalf("unexpected parsed prod config: %+v", cfg)
	}
	if len(cfg.CORSOrigins) != 2 || cfg.CORSOrigins[0] != "https://a.example.com" || cfg.CORSOrigins[1] != "https://b.example.com" {
		t.Fatalf("unexpected CORSOrigins: %+v", cfg.CORSOrigins)
	}
	if cfg.WebDir != "/tmp/bossdesk-web" {
		t.Fatalf("expected WebDir=/tmp/bossdesk-web, got %q", cfg.WebDir)
	}
}
