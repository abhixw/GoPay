// Package postgres implements the repository interfaces with PostgreSQL.
package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"gopay/internal/repository"
)

// DB is what the repositories need to run queries. Both *pgxpool.Pool and
// pgx.Tx satisfy it, so several repositories can share one transaction.
type DB interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// PostgreSQL error codes:
// https://www.postgresql.org/docs/current/errcodes-appendix.html
const (
	codeForeignKeyViolation = "23503"
	codeUniqueViolation     = "23505"
	codeCheckViolation      = "23514"
)

// wrapError adds the operation to err and translates database errors into
// repository errors, so callers never depend on pgx.
func wrapError(op string, err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("%s: %w", op, repository.ErrNotFound)
	}

	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		var target error
		switch pgErr.Code {
		case codeUniqueViolation:
			target = repository.ErrAlreadyExists
		case codeForeignKeyViolation:
			target = repository.ErrInvalidReference
		case codeCheckViolation:
			target = repository.ErrInvalidData
		}
		if target != nil {
			return fmt.Errorf("%s: %w (%s)", op, target, pgErr.ConstraintName)
		}
	}
	return fmt.Errorf("%s: %w", op, err)
}

// requireRow returns ErrNotFound when an update matched nothing.
func requireRow(op string, tag pgconn.CommandTag, err error) error {
	if err == nil && tag.RowsAffected() == 0 {
		err = pgx.ErrNoRows
	}
	return wrapError(op, err)
}
