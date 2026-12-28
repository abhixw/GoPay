package routes

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"gopay/internal/auth"
	"gopay/internal/handler"
	"gopay/internal/response"
	"gopay/internal/service"
)

// newTestRouter returns the real router, plus routes that panic, and the
// buffer its logs are written to.
func newTestRouter(t *testing.T) (*gin.Engine, *bytes.Buffer) {
	t.Helper()
	gin.SetMode(gin.TestMode)

	var logs bytes.Buffer
	router, err := New(slog.New(slog.NewJSONHandler(&logs, nil)), auth.NewTokenManager("test", time.Minute), Handlers{
		Health: handler.NewHealthHandler(service.NewHealthService("gopay", "test")),
		Status: handler.NewStatusHandler(service.NewStatusService("gopay", "test", time.Now())),
	})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	router.GET("/panic", func(*gin.Context) { panic("secret detail") })
	router.GET("/deadline", func(c *gin.Context) {
		if _, ok := c.Request.Context().Deadline(); ok {
			response.OK(c, "has a deadline")
		}
	})
	router.GET("/panic-late", func(c *gin.Context) {
		c.String(http.StatusOK, "partial")
		panic("too late")
	})
	return router, &logs
}

func TestRouter(t *testing.T) {
	tests := []struct {
		name       string
		method     string
		path       string
		wantStatus int
		wantCode   string // Empty means success.
	}{
		{"health", http.MethodGet, "/health", http.StatusOK, ""},
		{"status", http.MethodGet, "/api/v1/status", http.StatusOK, ""},
		{"requests have a deadline", http.MethodGet, "/deadline", http.StatusOK, ""},
		{"unknown path", http.MethodGet, "/nope", http.StatusNotFound, response.CodeNotFound},
		{"status without version prefix", http.MethodGet, "/status", http.StatusNotFound, response.CodeNotFound},
		{"wrong method", http.MethodPost, "/health", http.StatusMethodNotAllowed, response.CodeMethodNotAllowed},
		{"protected without token", http.MethodGet, "/api/v1/users/me", http.StatusUnauthorized, response.CodeUnauthorized},
		{"panic", http.MethodGet, "/panic", http.StatusInternalServerError, response.CodeInternal},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			router, logs := newTestRouter(t)
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, httptest.NewRequest(tt.method, tt.path+"?token=hidden", nil))

			if rec.Code != tt.wantStatus {
				t.Errorf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
			if got := rec.Header().Get("Content-Type"); !strings.HasPrefix(got, "application/json") {
				t.Errorf("Content-Type = %q, want JSON", got)
			}
			if strings.Contains(rec.Body.String(), "secret detail") {
				t.Error("response leaks the panic message")
			}

			var body response.Body
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatalf("decode body %q: %v", rec.Body, err)
			}
			if tt.wantCode == "" {
				if !body.Success || body.Data == nil || body.Error != nil {
					t.Errorf("body = %s, want success", rec.Body)
				}
			} else if body.Success || body.Error == nil || body.Error.Code != tt.wantCode {
				t.Errorf("body = %s, want error code %s", rec.Body, tt.wantCode)
			}

			// The request log is always the last line, even after a panic.
			lines := strings.Split(strings.TrimSpace(logs.String()), "\n")
			var entry struct {
				Msg, Method, Path, Level string
				Status                   int
			}
			if err := json.Unmarshal([]byte(lines[len(lines)-1]), &entry); err != nil {
				t.Fatalf("decode log: %v", err)
			}
			if entry.Msg != "request" || entry.Method != tt.method || entry.Path != tt.path || entry.Status != tt.wantStatus {
				t.Errorf("unexpected log entry: %+v", entry)
			}
			if isError := entry.Level == "ERROR"; isError != (tt.wantStatus >= 500) {
				t.Errorf("log level = %s for status %d", entry.Level, tt.wantStatus)
			}
			if strings.Contains(logs.String(), "hidden") {
				t.Error("log contains the query string")
			}
			if tt.path == "/panic" && !strings.Contains(logs.String(), "secret detail") {
				t.Error("panic was not logged")
			}
		})
	}
}

func TestPanicAfterResponseStarted(t *testing.T) {
	router, logs := newTestRouter(t)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/panic-late", nil))

	if got := rec.Body.String(); got != "partial" {
		t.Errorf("body = %q, want the partial response untouched", got)
	}
	if !strings.Contains(logs.String(), "panic recovered") {
		t.Error("panic was not logged")
	}
}
