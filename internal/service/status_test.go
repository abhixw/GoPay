package service

import (
	"testing"
	"time"
)

func TestStatusServiceStatus(t *testing.T) {
	startedAt := time.Now().Add(-90 * time.Second)

	got := NewStatusService("gopay", "test", startedAt).Status()

	if got.Service != "gopay" || got.Environment != "test" {
		t.Errorf("got %q/%q, want gopay/test", got.Service, got.Environment)
	}
	if !got.StartedAt.Equal(startedAt) {
		t.Errorf("StartedAt = %v, want %v", got.StartedAt, startedAt)
	}
	if got.UptimeSeconds < 90 || got.UptimeSeconds > 100 {
		t.Errorf("UptimeSeconds = %d, want about 90", got.UptimeSeconds)
	}
}
