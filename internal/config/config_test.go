package config

import (
	"testing"
	"time"
)

func TestLoad(t *testing.T) {
	defaults := Config{AppName: "gopay", Env: EnvDevelopment, Port: "8080", ShutdownTimeout: 10 * time.Second}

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
			want: Config{AppName: "pay", Env: EnvProduction, Port: "9090", ShutdownTimeout: 3 * time.Second},
		},
		{name: "unknown environment", env: map[string]string{"APP_ENV": "prod"}, wantErr: true},
		{name: "port not a number", env: map[string]string{"PORT": "abc"}, wantErr: true},
		{name: "port out of range", env: map[string]string{"PORT": "70000"}, wantErr: true},
		{name: "timeout without unit", env: map[string]string{"SHUTDOWN_TIMEOUT": "10"}, wantErr: true},
		{name: "negative timeout", env: map[string]string{"SHUTDOWN_TIMEOUT": "-1s"}, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Clear variables that may be set in the developer's shell.
			for _, key := range []string{"APP_NAME", "APP_ENV", "PORT", "SHUTDOWN_TIMEOUT"} {
				t.Setenv(key, tt.env[key])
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
