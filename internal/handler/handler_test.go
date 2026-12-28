package handler

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"gopay/internal/service"
)

// Fakes replace the real services in tests.
type fakeChecker struct{ health service.Health }

func (f fakeChecker) Check() service.Health { return f.health }

type fakeReporter struct{ status service.Status }

func (f fakeReporter) Status() service.Status { return f.status }

type fakePinger struct{ err error }

func (f fakePinger) Ping(context.Context) error { return f.err }

func TestReady(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, tt := range []struct {
		err    error
		status int
		want   string
	}{
		{nil, http.StatusOK, `{"success":true,"data":{"status":"ready"}}`},
		{errors.New("secret detail"), http.StatusServiceUnavailable, `{"success":false,"error":{"code":"NOT_READY","message":"database is unavailable"}}`},
	} {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodGet, "/ready", nil)
		NewReadyHandler(fakePinger{tt.err}).Get(c)
		if rec.Code != tt.status || rec.Body.String() != tt.want {
			t.Errorf("response = %d %s, want %d %s", rec.Code, rec.Body, tt.status, tt.want)
		}
	}
}

func TestHandlers(t *testing.T) {
	gin.SetMode(gin.TestMode)

	health := NewHealthHandler(fakeChecker{service.Health{Status: "ok", Service: "fake", Environment: "test"}})
	status := NewStatusHandler(fakeReporter{service.Status{
		Service:       "fake",
		Environment:   "test",
		StartedAt:     time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
		UptimeSeconds: 42,
	}})

	tests := []struct {
		name    string
		handler gin.HandlerFunc
		want    string
	}{
		{"health", health.Get, `{"success":true,"data":{"status":"ok","service":"fake","environment":"test"}}`},
		{"status", status.Get, `{"success":true,"data":{"service":"fake","environment":"test","started_at":"2026-01-02T03:04:05Z","uptime_seconds":42}}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			c.Request = httptest.NewRequest(http.MethodGet, "/", nil)

			tt.handler(c)

			if rec.Code != http.StatusOK {
				t.Errorf("status = %d, want %d", rec.Code, http.StatusOK)
			}
			if got := rec.Body.String(); got != tt.want {
				t.Errorf("body = %s\nwant   %s", got, tt.want)
			}
		})
	}
}
