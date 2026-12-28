package handler

import (
	"context"
	"time"

	"github.com/gin-gonic/gin"

	"gopay/internal/middleware"
	"gopay/internal/models"
	"gopay/internal/response"
)

// WalletGetter is what WalletHandler needs from the service layer.
type WalletGetter interface {
	GetForUser(ctx context.Context, userID string) (*models.Wallet, error)
	Balance(ctx context.Context, userID string) (models.Money, error)
}

// WalletHandler serves the caller's own wallet.
type WalletHandler struct {
	wallets WalletGetter
}

// NewWalletHandler returns a WalletHandler that uses wallets.
func NewWalletHandler(wallets WalletGetter) *WalletHandler {
	return &WalletHandler{wallets: wallets}
}

// moneyResponse is how every endpoint returns an amount of money.
type moneyResponse struct {
	Amount    int64  `json:"amount"` // Minor units (paise). Use this for calculations.
	Currency  string `json:"currency"`
	Formatted string `json:"formatted"` // For display only.
}

func newMoneyResponse(m models.Money) moneyResponse {
	return moneyResponse{Amount: m.Amount, Currency: m.Currency, Formatted: models.FormatMinor(m.Amount)}
}

type walletResponse struct {
	ID        string        `json:"id"`
	Balance   moneyResponse `json:"balance"`
	CreatedAt time.Time     `json:"created_at"`
	UpdatedAt time.Time     `json:"updated_at"`
}

// Get handles GET /api/v1/wallet.
func (h *WalletHandler) Get(c *gin.Context) {
	wallet, err := h.wallets.GetForUser(c.Request.Context(), middleware.UserID(c))
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, walletResponse{
		ID:        wallet.ID,
		Balance:   newMoneyResponse(models.Money{Amount: wallet.Balance, Currency: wallet.Currency}),
		CreatedAt: wallet.CreatedAt.UTC(),
		UpdatedAt: wallet.UpdatedAt.UTC(),
	})
}

// Balance handles GET /api/v1/wallet/balance.
func (h *WalletHandler) Balance(c *gin.Context) {
	balance, err := h.wallets.Balance(c.Request.Context(), middleware.UserID(c))
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, newMoneyResponse(balance))
}
