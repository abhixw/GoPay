// Package config loads application settings from environment variables.
package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"time"
)

// Supported values for APP_ENV.
const (
	EnvDevelopment = "development"
	EnvProduction  = "production"
)

// Config holds all settings the application needs to start.
type Config struct {
	AppName         string
	Env             string
	Port            string
	ShutdownTimeout time.Duration
	Database        Database
	Auth            Auth
	Redis           Redis
}

// Redis holds the cache settings.
type Redis struct {
	URL        string // Empty turns caching off. May contain a password: never log it.
	BalanceTTL time.Duration
}

// Auth holds the access token settings.
type Auth struct {
	JWTSecret string // Never log it.
	TokenTTL  time.Duration
}

// minJWTSecretBytes matches the output size of HMAC-SHA256.
const minJWTSecretBytes = 32

// Database holds the PostgreSQL connection and pool settings.
type Database struct {
	URL             string // Contains a password: never log it.
	MaxConns        int32
	MinConns        int32
	MaxConnLifetime time.Duration
	MaxConnIdleTime time.Duration
	ConnectTimeout  time.Duration
}

// Load reads the environment, applies defaults and validates the result.
func Load() (Config, error) {
	cfg := Config{
		AppName: getEnv("APP_NAME", "gopay"),
		Env:     getEnv("APP_ENV", EnvDevelopment),
		Port:    getEnv("PORT", "8080"),
	}

	if cfg.Env != EnvDevelopment && cfg.Env != EnvProduction {
		return Config{}, fmt.Errorf("APP_ENV must be %q or %q, got %q", EnvDevelopment, EnvProduction, cfg.Env)
	}

	if port, err := strconv.Atoi(cfg.Port); err != nil || port < 1 || port > 65535 {
		return Config{}, fmt.Errorf("PORT must be a number from 1 to 65535, got %q", cfg.Port)
	}

	var err error
	if cfg.ShutdownTimeout, err = getDuration("SHUTDOWN_TIMEOUT", 10*time.Second); err != nil {
		return Config{}, err
	}
	if cfg.Database, err = LoadDatabase(); err != nil {
		return Config{}, err
	}

	if cfg.Auth, err = loadAuth(); err != nil {
		return Config{}, err
	}
	cfg.Redis.URL = os.Getenv("REDIS_URL")
	if cfg.Redis.BalanceTTL, err = getDuration("BALANCE_CACHE_TTL", 30*time.Second); err != nil {
		return Config{}, err
	}

	return cfg, nil
}

func loadAuth() (Auth, error) {
	secret := os.Getenv("JWT_SECRET")
	if len(secret) < minJWTSecretBytes {
		return Auth{}, fmt.Errorf("JWT_SECRET is required and must be at least %d bytes", minJWTSecretBytes)
	}
	ttl, err := getDuration("JWT_ACCESS_TTL", 15*time.Minute)
	if err != nil {
		return Auth{}, err
	}
	return Auth{JWTSecret: secret, TokenTTL: ttl}, nil
}

// LoadDatabase reads only the database settings, for tools such as migrate
// that should not need the application's other secrets.
func LoadDatabase() (Database, error) {
	db := Database{URL: os.Getenv("DATABASE_URL")}
	if db.URL == "" {
		return Database{}, errors.New("DATABASE_URL is required")
	}

	var err error
	if db.MaxConns, err = getInt32("DB_MAX_CONNS", 10); err != nil {
		return Database{}, err
	}
	if db.MinConns, err = getInt32("DB_MIN_CONNS", 2); err != nil {
		return Database{}, err
	}
	if db.MaxConns < 1 || db.MinConns < 0 || db.MinConns > db.MaxConns {
		return Database{}, fmt.Errorf("need DB_MAX_CONNS >= 1 and 0 <= DB_MIN_CONNS <= DB_MAX_CONNS, got max %d, min %d", db.MaxConns, db.MinConns)
	}
	if db.MaxConnLifetime, err = getDuration("DB_MAX_CONN_LIFETIME", time.Hour); err != nil {
		return Database{}, err
	}
	if db.MaxConnIdleTime, err = getDuration("DB_MAX_CONN_IDLE_TIME", 30*time.Minute); err != nil {
		return Database{}, err
	}
	if db.ConnectTimeout, err = getDuration("DB_CONNECT_TIMEOUT", 5*time.Second); err != nil {
		return Database{}, err
	}
	return db, nil
}

// IsProduction reports whether the app runs in production.
func (c Config) IsProduction() bool {
	return c.Env == EnvProduction
}

// getEnv returns the value of key, or fallback if it is unset or empty.
func getEnv(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

// getDuration parses key as a positive duration such as "10s".
func getDuration(key string, fallback time.Duration) (time.Duration, error) {
	value := os.Getenv(key)
	if value == "" {
		return fallback, nil
	}
	d, err := time.ParseDuration(value)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", key, err)
	}
	if d <= 0 {
		return 0, fmt.Errorf("%s must be positive, got %s", key, d)
	}
	return d, nil
}

// getInt32 parses key as a whole number.
func getInt32(key string, fallback int32) (int32, error) {
	value := os.Getenv(key)
	if value == "" {
		return fallback, nil
	}
	n, err := strconv.ParseInt(value, 10, 32)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", key, err)
	}
	return int32(n), nil
}
