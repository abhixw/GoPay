package tests

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"

	"gopay/internal/auth"
	"gopay/internal/cache"
	"gopay/internal/handler"
	"gopay/internal/repository/postgres"
	"gopay/internal/routes"
	"gopay/internal/service"
)

const (
	jwtSecret = "integration-test-secret-32-bytes!"
	password  = "correct horse battery"
)

type api struct {
	t      *testing.T
	router http.Handler
	db     *pgxpool.Pool
	logs   *syncBuffer
}

// syncBuffer lets concurrent requests share one log buffer.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// newAPI wires the real application to a new database schema.
func newAPI(t *testing.T) *api {
	t.Helper()
	return newAPIOn(t, newDB(t))
}

// newAPIOn wires the application to an existing database, without a cache.
func newAPIOn(t *testing.T, db *pgxpool.Pool) *api {
	t.Helper()
	return newAPIWith(t, db, cache.Disabled{})
}

func newAPIWith(t *testing.T, db *pgxpool.Pool, balances service.BalanceCache) *api {
	t.Helper()
	logs := &syncBuffer{}
	logger := slog.New(slog.NewJSONHandler(logs, nil))
	users := postgres.NewUserRepository(db)
	tokens := auth.NewTokenManager(jwtSecret, time.Minute)
	authService, err := service.NewAuthService(users, postgres.NewTransactor(db), tokens, bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	router, err := routes.New(logger, tokens, routes.Handlers{
		Auth:     handler.NewAuthHandler(authService),
		User:     handler.NewUserHandler(service.NewUserService(users)),
		Wallet:   handler.NewWalletHandler(service.NewWalletService(postgres.NewWalletRepository(db), balances, logger)),
		Transfer: handler.NewTransferHandler(service.NewTransferService(postgres.NewTransactor(db), balances, logger)),
	})
	if err != nil {
		t.Fatal(err)
	}
	return &api{t: t, router: router, db: db, logs: logs}
}

type reply struct {
	status int
	header http.Header
	raw    string
	Data   map[string]any
	Error  struct{ Code string }
}

func (a *api) do(method, path, authorization, body string) reply {
	a.t.Helper()
	header := http.Header{}
	if authorization != "" {
		header.Set("Authorization", authorization)
	}
	return a.send(method, path, header, body)
}

func (a *api) send(method, path string, header http.Header, body string) reply {
	a.t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header = header
	rec := httptest.NewRecorder()
	a.router.ServeHTTP(rec, req)
	r := reply{status: rec.Code, header: rec.Header(), raw: rec.Body.String()}
	if err := json.Unmarshal(rec.Body.Bytes(), &r); err != nil {
		a.t.Errorf("%s %s: body is not JSON: %s", method, path, r.raw)
	}
	return r
}

func (a *api) expect(name string, r reply, status int, code string) {
	a.t.Helper()
	if r.status != status || r.Error.Code != code {
		a.t.Errorf("%s: got %d %s, want %d %q", name, r.status, r.raw, status, code)
	}
	if status == http.StatusUnauthorized && r.header.Get("WWW-Authenticate") == "" {
		a.t.Errorf("%s: 401 without WWW-Authenticate", name)
	}
}

const (
	registerPath = "/api/v1/auth/register"
	loginPath    = "/api/v1/auth/login"
	mePath       = "/api/v1/users/me"
	ashaJSON     = `{"email":"Asha@Example.com","full_name":"Asha Rao","password":"` + password + `"}`
)

func TestAuthFlow(t *testing.T) {
	t.Parallel()
	gin.SetMode(gin.TestMode)
	a := newAPI(t)

	registered := a.do("POST", registerPath, "", ashaJSON)
	a.expect("register", registered, 201, "")
	a.expect("duplicate email", a.do("POST", registerPath, "", strings.ToLower(ashaJSON)), 409, "EMAIL_TAKEN")

	var stored string
	if err := a.db.QueryRow(context.Background(), "SELECT password_hash FROM users").Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if bcrypt.CompareHashAndPassword([]byte(stored), []byte(password)) != nil {
		t.Error("stored value is not a bcrypt hash of the password")
	}

	wrong := a.do("POST", loginPath, "", `{"email":"asha@example.com","password":"wrong password"}`)
	unknown := a.do("POST", loginPath, "", `{"email":"nobody@example.com","password":"wrong password"}`)
	a.expect("wrong password", wrong, 401, "INVALID_CREDENTIALS")
	if wrong.status != unknown.status || wrong.raw != unknown.raw {
		t.Errorf("login reveals whether an email exists: %s vs %s", wrong.raw, unknown.raw)
	}

	login := a.do("POST", loginPath, "", `{"email":"asha@example.com","password":"`+password+`"}`)
	a.expect("login", login, 200, "")
	token, _ := login.Data["access_token"].(string)
	if token == "" || login.Data["token_type"] != "Bearer" || login.Data["expires_in"] != 60.0 || login.header.Get("Cache-Control") != "no-store" {
		t.Fatalf("unexpected login response: %s", login.raw)
	}

	me := a.do("GET", mePath, "Bearer "+token, "")
	a.expect("me", me, 200, "")
	if me.Data["id"] != registered.Data["id"] || me.Data["email"] != "asha@example.com" || me.Data["full_name"] != "Asha Rao" {
		t.Errorf("unexpected profile: %s", me.raw)
	}

	for name, r := range map[string]reply{"register": registered, "login": login, "me": me} {
		if strings.Contains(strings.ToLower(r.raw), "password") || strings.Contains(r.raw, stored) {
			t.Errorf("%s response exposes the password: %s", name, r.raw)
		}
	}
	for name, secret := range map[string]string{"password": password, "hash": stored, "token": token} {
		if strings.Contains(a.logs.String(), secret) {
			t.Errorf("logs contain the %s", name)
		}
	}

	// A genuine token stops working once its user is gone.
	if _, err := a.db.Exec(context.Background(), "WITH w AS (DELETE FROM wallets) DELETE FROM users"); err != nil {
		t.Fatal(err)
	}
	a.expect("deleted user", a.do("GET", mePath, "Bearer "+token, ""), 401, "UNAUTHORIZED")
}

func TestAuthRejections(t *testing.T) {
	t.Parallel()
	gin.SetMode(gin.TestMode)
	a := newAPI(t)

	expired, _, err := auth.NewTokenManager(jwtSecret, -time.Minute).Generate(missingID)
	if err != nil {
		t.Fatal(err)
	}
	forged, _, err := auth.NewTokenManager("attacker-secret", time.Minute).Generate(missingID)
	if err != nil {
		t.Fatal(err)
	}
	a.expect("no header", a.do("GET", mePath, "", ""), 401, "UNAUTHORIZED")
	a.expect("wrong scheme", a.do("GET", mePath, "Basic abc", ""), 401, "UNAUTHORIZED")
	a.expect("empty token", a.do("GET", mePath, "Bearer ", ""), 401, "UNAUTHORIZED")
	a.expect("garbage token", a.do("GET", mePath, "Bearer abc", ""), 401, "UNAUTHORIZED")
	a.expect("forged token", a.do("GET", mePath, "Bearer "+forged, ""), 401, "UNAUTHORIZED")
	a.expect("expired token", a.do("GET", mePath, "Bearer "+expired, ""), 401, "TOKEN_EXPIRED")

	a.expect("empty body", a.do("POST", registerPath, "", ""), 400, "INVALID_REQUEST")
	a.expect("broken JSON", a.do("POST", loginPath, "", "{"), 400, "INVALID_REQUEST")
	a.expect("weak password", a.do("POST", registerPath, "", `{"email":"a@example.com","full_name":"A","password":"short"}`), 400, "VALIDATION_ERROR")
	a.expect("huge body", a.do("POST", registerPath, "", `{"email":"`+strings.Repeat("a", 2<<20)+`"}`), 413, "REQUEST_TOO_LARGE")
}

// The unique index must let exactly one of several simultaneous requests win.
func TestConcurrentRegistration(t *testing.T) {
	t.Parallel()
	gin.SetMode(gin.TestMode)
	a := newAPI(t)

	const n = 8
	statuses := make(chan int, n)
	for range n {
		go func() { statuses <- a.do("POST", registerPath, "", ashaJSON).status }()
	}
	counts := map[int]int{}
	for range n {
		counts[<-statuses]++
	}
	if counts[201] != 1 || counts[409] != n-1 {
		t.Errorf("statuses = %v, want one 201 and %d 409s", counts, n-1)
	}
}

func TestDatabaseFailureReturns500(t *testing.T) {
	t.Parallel()
	gin.SetMode(gin.TestMode)
	a := newAPI(t)
	a.db.Close()

	r := a.do("POST", loginPath, "", `{"email":"a@example.com","password":"x"}`)
	a.expect("database down", r, 500, "INTERNAL_ERROR")
	if strings.Contains(r.raw, "pool") {
		t.Errorf("response leaks the cause: %s", r.raw)
	}
	if !strings.Contains(a.logs.String(), "closed pool") {
		t.Errorf("cause was not logged: %s", a.logs)
	}
}
