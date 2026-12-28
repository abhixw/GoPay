// Package models holds the domain types shared across layers.
package models

import (
	"encoding/json"
	"time"
)

// User is a GoPay customer.
type User struct {
	ID           string
	Email        string
	FullName     string
	PasswordHash string `json:"-"` // bcrypt hash: never log or return it.
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// Wallet holds one user's balance in one currency.
type Wallet struct {
	ID        string
	UserID    string
	Currency  string // ISO 4217 code, such as INR.
	Balance   int64  // Minor units, such as paise.
	CreatedAt time.Time
	UpdatedAt time.Time
}

// TransactionType says how money moves.
type TransactionType string

// Transaction types.
const (
	TransactionDeposit    TransactionType = "deposit"
	TransactionWithdrawal TransactionType = "withdrawal"
	TransactionTransfer   TransactionType = "transfer"
)

// TransactionStatus is the progress of a transaction.
type TransactionStatus string

// Transaction statuses.
const (
	StatusPending   TransactionStatus = "pending"
	StatusCompleted TransactionStatus = "completed"
	StatusFailed    TransactionStatus = "failed"
)

// Transaction records money moving into, out of or between wallets.
type Transaction struct {
	ID           string
	Type         TransactionType
	Status       TransactionStatus
	FromWalletID *string // Nil for deposits.
	ToWalletID   *string // Nil for withdrawals.
	Amount       int64   // Minor units, always positive.
	Currency     string
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// LedgerEntry records one change to one wallet's balance.
type LedgerEntry struct {
	ID            int64
	TransactionID string
	WalletID      string
	Amount        int64 // Minor units: negative for a debit, positive for a credit.
	BalanceAfter  int64
	CreatedAt     time.Time
}

// IdempotencyKey remembers the response to a request, so a client can retry
// it safely.
type IdempotencyKey struct {
	UserID         string
	Key            string
	RequestHash    string
	ResponseStatus *int            // Nil until the request completes.
	ResponseBody   json.RawMessage // Nil until the request completes.
	CreatedAt      time.Time
	ExpiresAt      time.Time
}
