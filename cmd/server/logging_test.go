package main

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"testing"
)

func TestLoggerUsesCloudLoggingFields(t *testing.T) {
	for level, want := range map[slog.Level]string{
		slog.LevelInfo: "INFO", slog.LevelWarn: "WARNING", slog.LevelError: "ERROR",
	} {
		var out bytes.Buffer
		newLogger(&out).Log(t.Context(), level, "hello", slog.Int("status", 500))

		var entry map[string]any
		if err := json.Unmarshal(out.Bytes(), &entry); err != nil {
			t.Fatal(err)
		}
		if entry["severity"] != want || entry["message"] != "hello" || entry["status"] != 500.0 {
			t.Errorf("entry = %v, want severity %s", entry, want)
		}
	}
}
