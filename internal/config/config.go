// Package config loads application settings from environment variables.
package config

import (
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

	timeout, err := time.ParseDuration(getEnv("SHUTDOWN_TIMEOUT", "10s"))
	if err != nil {
		return Config{}, fmt.Errorf("SHUTDOWN_TIMEOUT: %w", err)
	}
	if timeout <= 0 {
		return Config{}, fmt.Errorf("SHUTDOWN_TIMEOUT must be positive, got %s", timeout)
	}
	cfg.ShutdownTimeout = timeout

	return cfg, nil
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
