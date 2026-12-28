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
	Transfer(ctx context.Context, req service.TransferRequest) (transfer *models.Transaction, replayed bool, err error)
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

// Create handles POST /api/v1/transfers. A replayed response is the same as the
// original, plus an Idempotency-Replayed header.
func (h *TransferHandler) Create(c *gin.Context) {
	keys := c.Request.Header.Values("Idempotency-Key")
	if len(keys) > 1 {
		writeError(c, &service.ValidationError{Message: "send only one Idempotency-Key header"})
		return
	}
	var req transferRequest
	if !bindJSON(c, &req) {
		return
	}
	transfer, replayed, err := h.transfers.Transfer(c.Request.Context(), service.TransferRequest{
		IdempotencyKey: c.GetHeader("Idempotency-Key"),
		SenderID:       middleware.UserID(c),
		ReceiverEmail:  req.ReceiverEmail,
		Amount:         req.Amount,
		Currency:       req.Currency,
	})
	if err != nil {
		writeError(c, err)
		return
	}
	if replayed {
		c.Header("Idempotency-Replayed", "true")
	}
	response.Created(c, transferResponse{
		ID:        transfer.ID,
		Status:    transfer.Status,
		Amount:    newMoneyResponse(models.Money{Amount: transfer.Amount, Currency: transfer.Currency}),
		CreatedAt: transfer.CreatedAt.UTC(),
	})
}
