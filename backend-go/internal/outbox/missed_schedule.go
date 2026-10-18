package outbox

import (
	"context"
	"errors"
	"fmt"

	"github.com/alancj731/lv-go/backend-go/internal/database/generated"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

type postgresMissedScheduleExpirer struct {
	pool *pgxpool.Pool
}

func (e *postgresMissedScheduleExpirer) ExpireMissedSchedule(ctx context.Context, scheduleID, userID, callID pgtype.UUID, reason string) error {
	tx, err := e.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	q := database.New(tx)
	code := missedScheduleCode
	call, err := q.ExpireMissedScheduledCall(ctx, database.ExpireMissedScheduledCallParams{
		FailureCode:   &code,
		FailureReason: &reason,
		CallID:        callID,
		UserID:        userID,
		ScheduleID:    scheduleID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		// Dispatch or cancellation won the race, so there is no pending schedule
		// left for this worker to expire.
		return nil
	}
	if err != nil {
		return fmt.Errorf("mark call and schedule failed: %w", err)
	}

	reservation, err := q.GetCreditReservationForUpdate(ctx, call.ID)
	if err == nil && reservation.Status == "active" {
		if _, err = q.ReleaseReservedBalance(ctx, database.ReleaseReservedBalanceParams{
			AmountCents: reservation.ReservedCents,
			UserID:      call.UserID,
		}); err != nil {
			return fmt.Errorf("release reserved balance: %w", err)
		}
		if _, err = q.ReleaseCreditReservation(ctx, call.ID); err != nil {
			return fmt.Errorf("release credit reservation: %w", err)
		}
	} else if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("load credit reservation: %w", err)
	}

	if err = tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit missed schedule expiration: %w", err)
	}
	return nil
}
