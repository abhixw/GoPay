package handler

import (
	"context"
	"time"

	"github.com/gin-gonic/gin"

	"gopay/internal/middleware"
	"gopay/internal/models"
	"gopay/internal/response"
	"gopay/internal/service"
)

// Transferrer is what TransferHandler needs from the service layer.
type Transferrer interface {
	Transfer(ctx context.Context, req service.TransferRequest) (*models.Transaction, error)
}

// TransferHandler serves money transfers.
type TransferHandler struct {
	transfers Transferrer
}

// NewTransferHandler returns a TransferHandler that uses transfers.
func NewTransferHandler(transfers Transferrer) *TransferHandler {
	return &TransferHandler{transfers: transfers}
}

// transferRequest has no sender field: the sender is always the caller.
type transferRequest struct {
	ReceiverEmail string `json:"receiver_email"`
	Amount        int64  `json:"amount"` // Minor units (paise).
	Currency      string `json:"currency"`
}

type transferResponse struct {
	ID        string                   `json:"id"`
	Status    models.TransactionStatus `json:"status"`
	Amount    moneyResponse            `json:"amount"`
	CreatedAt time.Time                `json:"created_at"`
}

// Create handles POST /api/v1/transfers.
func (h *TransferHandler) Create(c *gin.Context) {
	var req transferRequest
	if !bindJSON(c, &req) {
		return
	}
	transfer, err := h.transfers.Transfer(c.Request.Context(), service.TransferRequest{
		SenderID:      middleware.UserID(c),
		ReceiverEmail: req.ReceiverEmail,
		Amount:        req.Amount,
		Currency:      req.Currency,
	})
	if err != nil {
		writeError(c, err)
		return
	}
	response.Created(c, transferResponse{
		ID:        transfer.ID,
		Status:    transfer.Status,
		Amount:    newMoneyResponse(transfer.Amount, transfer.Currency),
		CreatedAt: transfer.CreatedAt.UTC(),
	})
}
