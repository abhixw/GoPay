package service

import (
	"context"
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"

	"gopay/internal/models"
	"gopay/internal/repository"
)

// PasswordCost is the bcrypt work factor. Each step up doubles the time to
// compute a hash, for us and for an attacker.
const PasswordCost = 12

const (
	minPasswordChars = 12
	maxPasswordBytes = 72 // bcrypt cannot hash more than this.
	maxEmailBytes    = 254
	maxNameChars     = 100
)

// TokenGenerator creates access tokens.
type TokenGenerator interface {
	Generate(userID string) (token string, ttl time.Duration, err error)
}

// AuthService registers users and logs them in.
type AuthService struct {
	users     repository.UserRepository
	tx        repository.Transactor
	tokens    TokenGenerator
	cost      int
	dummyHash []byte
}

// NewAuthService returns an AuthService that hashes with the given bcrypt
// cost. Use PasswordCost outside tests.
func NewAuthService(users repository.UserRepository, tx repository.Transactor, tokens TokenGenerator, cost int) (*AuthService, error) {
	dummyHash, err := bcrypt.GenerateFromPassword([]byte("not a real password"), cost)
	if err != nil {
		return nil, fmt.Errorf("hash dummy password: %w", err)
	}
	return &AuthService{users: users, tx: tx, tokens: tokens, cost: cost, dummyHash: dummyHash}, nil
}

// Register creates a user and their empty wallet. It returns a
// *ValidationError for bad input and ErrEmailTaken if the email is in use.
func (s *AuthService) Register(ctx context.Context, email, fullName, password string) (*models.User, error) {
	email = normalizeEmail(email)
	fullName = strings.TrimSpace(fullName)
	if err := validateRegistration(email, fullName, password); err != nil {
		return nil, err
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(password), s.cost)
	if err != nil {
		return nil, fmt.Errorf("hash password: %w", err)
	}

	user := &models.User{Email: email, FullName: fullName, PasswordHash: string(hash)}
	// One transaction, so there can never be a user without a wallet.
	err = s.tx.WithinTx(ctx, func(repos repository.Repositories) error {
		// The unique index decides. Checking first with a SELECT would let
		// two simultaneous requests both pass the check.
		if err := repos.Users.Create(ctx, user); err != nil {
			if errors.Is(err, repository.ErrAlreadyExists) {
				return ErrEmailTaken
			}
			return err
		}
		return repos.Wallets.Create(ctx, &models.Wallet{UserID: user.ID, Currency: models.CurrencyINR})
	})
	if err != nil {
		return nil, fmt.Errorf("register: %w", err)
	}
	return user, nil
}

// Login returns an access token and how long it lasts. An unknown email and a
// wrong password both return ErrInvalidCredentials.
func (s *AuthService) Login(ctx context.Context, email, password string) (string, time.Duration, error) {
	email = normalizeEmail(email)
	// Nobody can have registered with these. The password length matters:
	// bcrypt would silently ignore everything after maxPasswordBytes.
	if !validEmail(email) || len(password) > maxPasswordBytes {
		return "", 0, s.rejectLogin(password)
	}

	user, err := s.users.GetByEmail(ctx, email)
	if errors.Is(err, repository.ErrNotFound) {
		return "", 0, s.rejectLogin(password)
	}
	if err != nil {
		return "", 0, fmt.Errorf("login: %w", err)
	}

	err = bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(password))
	if errors.Is(err, bcrypt.ErrMismatchedHashAndPassword) {
		return "", 0, ErrInvalidCredentials
	}
	if err != nil {
		return "", 0, fmt.Errorf("compare password: %w", err)
	}

	token, ttl, err := s.tokens.Generate(user.ID)
	if err != nil {
		return "", 0, fmt.Errorf("login: %w", err)
	}
	return token, ttl, nil
}

// rejectLogin does the same slow work as checking a real password, so the
// response time does not reveal which emails are registered.
func (s *AuthService) rejectLogin(password string) error {
	_ = bcrypt.CompareHashAndPassword(s.dummyHash, []byte(password))
	return ErrInvalidCredentials
}

func normalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

// validEmail expects a normalized email.
func validEmail(email string) bool {
	// ParseAddress also accepts "Name <a@b.com>", so require an exact match.
	addr, err := mail.ParseAddress(email)
	return err == nil && addr.Address == email && len(email) <= maxEmailBytes && !hasControl(email)
}

func validateRegistration(email, fullName, password string) error {
	if !validEmail(email) {
		return &ValidationError{Message: "email must be a valid email address"}
	}
	if fullName == "" || utf8.RuneCountInString(fullName) > maxNameChars || hasControl(fullName) {
		return &ValidationError{Message: fmt.Sprintf("full_name must be 1 to %d characters", maxNameChars)}
	}
	if utf8.RuneCountInString(password) < minPasswordChars || len(password) > maxPasswordBytes {
		return &ValidationError{Message: fmt.Sprintf("password must be at least %d characters and at most %d bytes", minPasswordChars, maxPasswordBytes)}
	}
	return nil
}

func hasControl(s string) bool {
	return strings.ContainsFunc(s, unicode.IsControl)
}
