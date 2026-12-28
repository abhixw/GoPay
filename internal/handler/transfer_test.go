package handler

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"gopay/internal/middleware"
	"gopay/internal/models"
	"gopay/internal/service"
)

type fakeTransfers struct {
	got      service.TransferRequest
	replayed bool
	err      error
}

func (f *fakeTransfers) Transfer(_ context.Context, req service.TransferRequest) (*models.Transaction, bool, error) {
	f.got = req
	if f.err != nil {
		return nil, false, f.err
	}
	return &models.Transaction{ID: "tx-1", Status: models.StatusCompleted, Amount: req.Amount, Currency: req.Currency, CreatedAt: time.Unix(0, 0)}, f.replayed, nil
}

type tokenIsUserID struct{}

func (tokenIsUserID) Validate(token string) (string, error) { return token, nil }

func postTransfer(f *fakeTransfers, body string) *httptest.ResponseRecorder {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.POST("/transfers", middleware.RequireAuth(tokenIsUserID{}), NewTransferHandler(f).Create)
	req := httptest.NewRequest(http.MethodPost, "/transfers", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer asha")
	req.Header.Set("Idempotency-Key", "key-1")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func TestTransferHandler(t *testing.T) {
	const body = `{"sender_id":"mallory","receiver_email":"bob@example.com","amount":2550,"currency":"INR"}`
	const want = `{"success":true,"data":{"id":"tx-1","status":"completed","amount":{"amount":2550,"currency":"INR","formatted":"25.50"},"created_at":"1970-01-01T00:00:00Z"}}`

	for _, replayed := range []bool{false, true} {
		f := &fakeTransfers{replayed: replayed}
		rec := postTransfer(f, body)
		if rec.Code != http.StatusCreated || rec.Body.String() != want {
			t.Errorf("response = %d %s\nwant 201 %s", rec.Code, rec.Body, want)
		}
		if got := rec.Header().Get("Idempotency-Replayed") == "true"; got != replayed {
			t.Errorf("Idempotency-Replayed = %v, want %v", got, replayed)
		}
		// The sender comes from the token, never from the body.
		if f.got != (service.TransferRequest{IdempotencyKey: "key-1", SenderID: "asha", ReceiverEmail: "bob@example.com", Amount: 2550, Currency: "INR"}) {
			t.Errorf("service received %+v", f.got)
		}
	}
}

func TestErrorResponses(t *testing.T) {
	tests := []struct {
		err    error
		status int
		code   string // Empty means no body.
	}{
		{&service.ValidationError{Message: "bad"}, 400, "VALIDATION_ERROR"},
		{service.ErrSameWallet, 400, "SAME_WALLET"},
		{service.ErrInvalidCredentials, 401, "INVALID_CREDENTIALS"},
		{service.ErrWalletNotFound, 404, "WALLET_NOT_FOUND"},
		{service.ErrReceiverNotFound, 404, "RECEIVER_NOT_FOUND"},
		{service.ErrEmailTaken, 409, "EMAIL_TAKEN"},
		{service.ErrInsufficientBalance, 422, "INSUFFICIENT_BALANCE"},
		{service.ErrIdempotencyKeyReused, 422, "IDEMPOTENCY_KEY_REUSED"},
		{context.Canceled, 499, ""},
		{context.DeadlineExceeded, 503, "TIMEOUT"},
		{errors.New("secret detail"), 500, "INTERNAL_ERROR"},
	}
	for _, tt := range tests {
		t.Run(tt.err.Error(), func(t *testing.T) {
			// Services wrap errors, so the mapping must see through that.
			rec := postTransfer(&fakeTransfers{err: fmt.Errorf("transfer: %w", tt.err)}, `{}`)
			got := rec.Body.String()
			if rec.Code != tt.status || tt.code == "" && got != "" || !strings.Contains(got, tt.code) {
				t.Errorf("response = %d %s, want %d %s", rec.Code, got, tt.status, tt.code)
			}
			if strings.Contains(got, "secret detail") {
				t.Error("response leaks the cause")
			}
		})
	}
}
