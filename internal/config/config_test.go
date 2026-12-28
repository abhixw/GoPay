package config

import (
	"testing"
	"time"
)

func TestLoad(t *testing.T) {
	const dbURL = "postgres://localhost/gopay"
	const secret = "0123456789abcdef0123456789abcdef"
	defaultAuth := Auth{JWTSecret: secret, TokenTTL: 15 * time.Minute}
	defaultDB := Database{
		URL: dbURL, MaxConns: 10, MinConns: 2,
		MaxConnLifetime: time.Hour, MaxConnIdleTime: 30 * time.Minute, ConnectTimeout: 5 * time.Second,
	}
	defaults := Config{AppName: "gopay", Env: EnvDevelopment, Port: "8080", ShutdownTimeout: 10 * time.Second, Database: defaultDB, Auth: defaultAuth, Redis: Redis{BalanceTTL: 30 * time.Second}}

	tests := []struct {
		name    string
		env     map[string]string
		want    Config
		wantErr bool
	}{
		{name: "defaults", want: defaults},
		{
			name: "overrides",
			env:  map[string]string{"APP_NAME": "pay", "APP_ENV": "production", "PORT": "9090", "SHUTDOWN_TIMEOUT": "3s"},
			want: Config{AppName: "pay", Env: EnvProduction, Port: "9090", ShutdownTimeout: 3 * time.Second, Database: defaultDB, Auth: defaultAuth, Redis: Redis{BalanceTTL: 30 * time.Second}},
		},
		{name: "unknown environment", env: map[string]string{"APP_ENV": "prod"}, wantErr: true},
		{name: "port not a number", env: map[string]string{"PORT": "abc"}, wantErr: true},
		{name: "port out of range", env: map[string]string{"PORT": "70000"}, wantErr: true},
		{name: "timeout without unit", env: map[string]string{"SHUTDOWN_TIMEOUT": "10"}, wantErr: true},
		{name: "negative timeout", env: map[string]string{"SHUTDOWN_TIMEOUT": "-1s"}, wantErr: true},
		{
			name: "database overrides",
			env: map[string]string{
				"DB_MAX_CONNS": "4", "DB_MIN_CONNS": "0", "DB_MAX_CONN_LIFETIME": "1m",
				"DB_MAX_CONN_IDLE_TIME": "2m", "DB_CONNECT_TIMEOUT": "3s",
			},
			want: Config{
				AppName: "gopay", Env: EnvDevelopment, Port: "8080", ShutdownTimeout: 10 * time.Second,
				Database: Database{URL: dbURL, MaxConns: 4, MaxConnLifetime: time.Minute, MaxConnIdleTime: 2 * time.Minute, ConnectTimeout: 3 * time.Second},
				Auth:     defaultAuth,
				Redis:    Redis{BalanceTTL: 30 * time.Second},
			},
		},
		{name: "zero cache lifetime", env: map[string]string{"BALANCE_CACHE_TTL": "0s"}, wantErr: true},
		{name: "missing JWT secret", env: map[string]string{"JWT_SECRET": ""}, wantErr: true},
		{name: "short JWT secret", env: map[string]string{"JWT_SECRET": secret[1:]}, wantErr: true},
		{name: "zero token lifetime", env: map[string]string{"JWT_ACCESS_TTL": "0s"}, wantErr: true},
		{name: "missing database URL", env: map[string]string{"DATABASE_URL": ""}, wantErr: true},
		{name: "zero max connections", env: map[string]string{"DB_MAX_CONNS": "0", "DB_MIN_CONNS": "0"}, wantErr: true},
		{name: "min above max connections", env: map[string]string{"DB_MAX_CONNS": "2", "DB_MIN_CONNS": "3"}, wantErr: true},
		{name: "max connections not a number", env: map[string]string{"DB_MAX_CONNS": "many"}, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Clear variables that may be set in the developer's shell.
			for _, key := range []string{
				"APP_NAME", "APP_ENV", "PORT", "SHUTDOWN_TIMEOUT", "DB_MAX_CONNS", "DB_MIN_CONNS",
				"DB_MAX_CONN_LIFETIME", "DB_MAX_CONN_IDLE_TIME", "DB_CONNECT_TIMEOUT", "JWT_ACCESS_TTL", "REDIS_URL", "BALANCE_CACHE_TTL",
			} {
				t.Setenv(key, "")
			}
			t.Setenv("DATABASE_URL", dbURL)
			t.Setenv("JWT_SECRET", secret)
			for key, value := range tt.env {
				t.Setenv(key, value)
			}

			got, err := Load()
			if (err != nil) != tt.wantErr {
				t.Fatalf("Load() error = %v, wantErr %v", err, tt.wantErr)
			}
			if got != tt.want {
				t.Errorf("Load() = %+v, want %+v", got, tt.want)
			}
		})
	}
}
