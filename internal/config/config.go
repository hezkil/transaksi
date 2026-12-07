package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/joho/godotenv"
)

type Config struct {
	AppEnv  string
	AppHost string
	AppPort string

	DBHost     string
	DBPort     string
	DBUser     string
	DBPassword string
	DBName     string
	DBSSLMode  string

	KeycloakIssuerURL    string
	KeycloakJWKSURL      string
	KeycloakJWKSCacheTTL time.Duration
}

func Load() (*Config, error) {
	if err := godotenv.Load(); err != nil {
		if !os.IsNotExist(err) {
			return nil, fmt.Errorf("failed to load .env: %w", err)
		}
	}

	ttlSec := 300
	if raw := os.Getenv("KEYCLOAK_JWKS_CACHE_TTL_SECONDS"); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 {
			ttlSec = parsed
		}
	}

	appEnv := strings.ToLower(strings.TrimSpace(getEnv("APP_ENV", "development")))
	issuerURL := getEnv("KEYCLOAK_ISSUER_URL", "http://localhost:8180/realms/developer-portal")
	jwksURL := getEnv("KEYCLOAK_JWKS_URL", issuerURL+"/protocol/openid-connect/certs")

	cfg := &Config{
		AppEnv:  appEnv,
		AppHost: getEnv("APP_HOST", "0.0.0.0"),
		AppPort: getEnv("APP_PORT", "8082"),

		DBHost:     getEnv("DB_HOST", "localhost"),
		DBPort:     getEnv("DB_PORT", "5433"),
		DBUser:     getEnv("DB_USER", "postgres"),
		DBPassword: getEnv("DB_PASSWORD", "transaksi_pass"),
		DBName:     getEnv("DB_NAME", "transaksi_db"),
		DBSSLMode:  getEnv("DB_SSLMODE", "disable"),

		KeycloakIssuerURL:    issuerURL,
		KeycloakJWKSURL:      jwksURL,
		KeycloakJWKSCacheTTL: time.Duration(ttlSec) * time.Second,
	}

	if cfg.AppEnv == "production" {
		if cfg.DBPassword == "" || cfg.DBPassword == "transaksi_pass" {
			return nil, fmt.Errorf("security check failed: DB_PASSWORD must not use default dev password in production")
		}
	}

	return cfg, nil
}

func (c *Config) DatabaseURL() string {
	return fmt.Sprintf(
		"postgres://%s:%s@%s:%s/%s?sslmode=%s",
		c.DBUser,
		c.DBPassword,
		c.DBHost,
		c.DBPort,
		c.DBName,
		c.DBSSLMode,
	)
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
