package outbox

import (
	"context"
	"errors"
	"fmt"

	database "github.com/alancj731/lv-go/backend-go/internal/database/generated"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// PostgresCallExpirer fails a call that is still non-terminal long after it
// should have finished and releases any credit still reserved against it. The
// billing worker relies on the LiveKit agent emitting an end-of-call lifecycle
// event; when that event is lost the reservation would otherwise stay held
// forever. The one-off cmd/call-reap tool reuses this same logic.
type PostgresCallExpirer struct {
	Pool *pgxpool.Pool
}

// NewPostgresCallExpirer builds an expirer bound to pool.
func NewPostgresCallExpirer(pool *pgxpool.Pool) *PostgresCallExpirer {
	return &PostgresCallExpirer{Pool: pool}
}

// ExpireStuckCall runs expireStuckCall in its own transaction.
func (e *PostgresCallExpirer) ExpireStuckCall(ctx context.Context, callID pgtype.UUID, reason string) (bool, error) {
	tx, err := e.Pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)

	expired, err := expireStuckCall(ctx, database.New(tx), callID, reason)
	if err != nil {
		return false, err
	}
	if err = tx.Commit(ctx); err != nil {
		return false, fmt.Errorf("commit call expiry: %w", err)
	}
	return expired, nil
}

// expireStuckCall marks callID failed and releases its active reservation when
// the call has not reached a terminal state. It returns expired == false (and
// makes no change) when the call is already terminal, no longer exists, or
// raced to a terminal state under the row lock.
func expireStuckCall(ctx context.Context, q *database.Queries, callID pgtype.UUID, reason string) (bool, error) {
	call, err := q.GetCallForLifecycle(ctx, callID)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("load call for expiry: %w", err)
	}
	if terminal(call.Status) {
		return false, nil
	}

	code := callExpiredCode
	failureReason := reason
	if _, err = q.FailCall(ctx, database.FailCallParams{
		FailureCode:   &code,
		FailureReason: &failureReason,
		ID:            callID,
	}); errors.Is(err, pgx.ErrNoRows) {
		// The call reached a terminal state between the lock and this update.
		return false, nil
	} else if err != nil {
		return false, fmt.Errorf("fail expired call: %w", err)
	}

	reservation, err := q.GetCreditReservationForUpdate(ctx, callID)
	if err == nil && reservation.Status == "active" {
		if _, err = q.ReleaseReservedBalance(ctx, database.ReleaseReservedBalanceParams{
			AmountCents: reservation.ReservedCents,
			UserID:      call.UserID,
		}); err != nil {
			return false, fmt.Errorf("release reserved balance: %w", err)
		}
		if _, err = q.ReleaseCreditReservation(ctx, callID); err != nil {
			return false, fmt.Errorf("release credit reservation: %w", err)
		}
	} else if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return false, fmt.Errorf("load credit reservation: %w", err)
	}

	return true, nil
}

// terminal reports whether a call status is an end state. It mirrors the helper
// in internal/calllifecycle, kept local to avoid a package dependency cycle.
func terminal(status string) bool {
	return status == "completed" || status == "failed" || status == "canceled"
}
