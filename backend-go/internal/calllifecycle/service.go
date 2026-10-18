package calllifecycle

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	database "github.com/alancj731/lv-go/backend-go/internal/database/generated"
	"github.com/alancj731/lv-go/backend-go/internal/uuidx"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	EventAnswered       = "answered"
	EventHumanConfirmed = "human_confirmed"
	EventCompleted      = "completed"
	EventFailed         = "failed"
	EventEnded          = "ended"
)

var ErrHumanConfirmationNotAllowed = errors.New("human confirmation requires an active answered call")

type TranscriptMessage struct {
	Role        string `json:"role"`
	Text        string `json:"text"`
	TimestampMS int64  `json:"timestamp_ms"`
}

type Event struct {
	Provider    string
	ExternalID  string
	Type        string
	Room        string
	FailureCode string
	Reason      string
	Payload     []byte
	Transcript  []TranscriptMessage
	ReceivedAt  time.Time
}

type Result struct {
	Duplicate bool   `json:"duplicate"`
	Status    string `json:"status,omitempty"`
}

type Service struct {
	pool *pgxpool.Pool
}

func New(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool}
}

func (s *Service) Process(ctx context.Context, callID pgtype.UUID, event Event) (Result, error) {
	if err := validateEvent(event); err != nil {
		return Result{}, err
	}
	if event.ReceivedAt.IsZero() {
		event.ReceivedAt = time.Now().UTC()
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Result{}, fmt.Errorf("begin lifecycle transaction: %w", err)
	}
	defer tx.Rollback(ctx)
	q := database.New(tx)

	eventID, err := uuidx.New()
	if err != nil {
		return Result{}, err
	}
	row, err := q.InsertIntegrationEvent(ctx, database.InsertIntegrationEventParams{
		ID: eventID, Provider: event.Provider, ExternalEventID: event.ExternalID,
		EventType: event.Type, Payload: event.Payload,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		// A retried confirmation must not authorize speech on an already-ended
		// call. Also verify the call/room before acknowledging this event ID.
		if event.Type == EventHumanConfirmed {
			call, loadErr := q.GetCallForLifecycle(ctx, callID)
			if loadErr != nil {
				return Result{}, loadErr
			}
			if call.LivekitRoom == nil || *call.LivekitRoom != event.Room ||
				call.Status != "active" || !call.HumanConfirmedAt.Valid {
				return Result{}, ErrHumanConfirmationNotAllowed
			}
			return Result{Duplicate: true, Status: call.Status}, nil
		}
		return Result{Duplicate: true}, nil
	}
	if err != nil {
		return Result{}, fmt.Errorf("insert lifecycle event: %w", err)
	}
	if _, err = q.ClaimIntegrationEvent(ctx, row.ID); err != nil {
		return Result{}, fmt.Errorf("claim lifecycle event: %w", err)
	}

	call, err := q.GetCallForLifecycle(ctx, callID)
	if err != nil {
		return Result{}, fmt.Errorf("load call for lifecycle: %w", err)
	}
	if call.LivekitRoom == nil || *call.LivekitRoom != event.Room {
		return Result{}, fmt.Errorf("event room does not match call")
	}

	status := call.Status
	switch event.Type {
	case EventAnswered:
		if call.Status == "starting" || call.Status == "ringing" {
			call, err = q.MarkCallActiveFromLifecycle(ctx, database.MarkCallActiveFromLifecycleParams{
				AnsweredAt: pgtype.Timestamptz{Time: event.ReceivedAt, Valid: true}, ID: call.ID,
			})
			if err != nil {
				return Result{}, fmt.Errorf("mark call active: %w", err)
			}
			status = call.Status
		}
	case EventHumanConfirmed:
		if call.Status != "active" || !call.AnsweredAt.Valid {
			return Result{}, ErrHumanConfirmationNotAllowed
		}
		call, err = q.ConfirmCallHuman(ctx, database.ConfirmCallHumanParams{
			ID: call.ID, ConfirmedAt: pgtype.Timestamptz{Time: event.ReceivedAt, Valid: true},
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return Result{}, ErrHumanConfirmationNotAllowed
		}
		if err != nil {
			return Result{}, fmt.Errorf("confirm live person: %w", err)
		}
		status = call.Status
	case EventCompleted, EventFailed, EventEnded:
		if !terminal(call.Status) {
			status, err = s.finalize(ctx, q, call, event)
			if err != nil {
				return Result{}, err
			}
		}
	default:
		return Result{}, fmt.Errorf("unsupported lifecycle event type %q", event.Type)
	}

	if len(event.Transcript) > 0 {
		document, marshalErr := json.Marshal(map[string]any{"messages": event.Transcript})
		if marshalErr != nil {
			return Result{}, fmt.Errorf("encode transcript: %w", marshalErr)
		}
		if _, err = q.UpsertCallTranscript(ctx, database.UpsertCallTranscriptParams{
			CallID: call.ID, UserID: call.UserID, SchemaVersion: 1, Source: "livekit-agent",
			Document: document, FinalizedAt: pgtype.Timestamptz{Time: event.ReceivedAt, Valid: true},
		}); err != nil {
			return Result{}, fmt.Errorf("store transcript: %w", err)
		}
	}
	if err = q.CompleteIntegrationEvent(ctx, row.ID); err != nil {
		return Result{}, fmt.Errorf("complete lifecycle event: %w", err)
	}
	if err = tx.Commit(ctx); err != nil {
		return Result{}, fmt.Errorf("commit lifecycle transaction: %w", err)
	}
	return Result{Status: status}, nil
}

func (s *Service) finalize(ctx context.Context, q *database.Queries, call database.Call, event Event) (string, error) {
	durations := calculateDurations(call, event.ReceivedAt)
	answered := call.AnsweredAt.Valid || call.Status == "active"
	status := "completed"
	var failureCode, failureReason *string
	if event.Type == EventFailed || !answered {
		status = "failed"
		code := strings.TrimSpace(event.FailureCode)
		if code == "" {
			code = "call_failed"
		}
		reason := strings.TrimSpace(event.Reason)
		if reason == "" {
			reason = "call ended before completion"
		}
		failureCode, failureReason = &code, &reason
	}
	zero := int32(0)
	updated, err := q.FinalizeCallFromLifecycle(ctx, database.FinalizeCallFromLifecycleParams{
		Status: status, EndedAt: pgtype.Timestamptz{Time: event.ReceivedAt, Valid: true},
		DurationSeconds: &durations.Total, RingSeconds: &durations.Ring,
		ConversationSeconds: &durations.Conversation, HoldSeconds: &zero, HoldCount: &zero,
		FailureCode: failureCode, FailureReason: failureReason, ID: call.ID,
	})
	if err != nil {
		return "", fmt.Errorf("finalize call: %w", err)
	}
	if err = settle(ctx, q, updated, durations.Conversation, answered, event.ReceivedAt); err != nil {
		return "", err
	}
	return updated.Status, nil
}

type Durations struct {
	Total        int32
	Ring         int32
	Conversation int32
}

func calculateDurations(call database.Call, endedAt time.Time) Durations {
	var result Durations
	if call.DialedAt.Valid {
		result.Total = elapsedSeconds(call.DialedAt.Time, endedAt)
		result.Ring = result.Total
	}
	if call.AnsweredAt.Valid {
		result.Conversation = elapsedSeconds(call.AnsweredAt.Time, endedAt)
		if call.DialedAt.Valid {
			result.Ring = elapsedSeconds(call.DialedAt.Time, call.AnsweredAt.Time)
		}
	}
	return result
}

func elapsedSeconds(start, end time.Time) int32 {
	if !end.After(start) {
		return 0
	}
	return int32(math.Ceil(end.Sub(start).Seconds()))
}

func settle(ctx context.Context, q *database.Queries, call database.Call, conversationSeconds int32, answered bool, finalizedAt time.Time) error {
	billableSeconds, billable, err := billableDuration(call, conversationSeconds, answered, finalizedAt)
	if err != nil {
		return err
	}
	reservation, err := q.GetCreditReservationForUpdate(ctx, call.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("lock credit reservation: %w", err)
	}
	if reservation.Status != "active" {
		return nil
	}
	if !billable {
		if _, err = q.ReleaseReservedBalance(ctx, database.ReleaseReservedBalanceParams{AmountCents: reservation.ReservedCents, UserID: call.UserID}); err != nil {
			return fmt.Errorf("release reserved balance: %w", err)
		}
		if _, err = q.ReleaseCreditReservation(ctx, call.ID); err != nil {
			return fmt.Errorf("release credit reservation: %w", err)
		}
		return nil
	}

	charge, err := calculateCharge(reservation, billableSeconds)
	if err != nil {
		return err
	}
	account, err := q.DebitSettledCall(ctx, database.DebitSettledCallParams{
		ChargedCents: charge, ReservedCents: reservation.ReservedCents, UserID: call.UserID,
	})
	if err != nil {
		return fmt.Errorf("debit settled call: %w", err)
	}
	if _, err = q.SettleCreditReservation(ctx, database.SettleCreditReservationParams{SettledCents: &charge, CallID: call.ID}); err != nil {
		return fmt.Errorf("settle credit reservation: %w", err)
	}

	ledgerID, err := uuidx.New()
	if err != nil {
		return err
	}
	metadata, _ := json.Marshal(map[string]any{
		"conversation_seconds": conversationSeconds, "billable_seconds": billableSeconds,
		"billing_policy": call.BillingPolicy,
	})
	ledger, err := q.CreateLedgerEntry(ctx, database.CreateLedgerEntryParams{
		ID: ledgerID, UserID: call.UserID, EntryType: "call_debit", AmountCents: -charge,
		BalanceAfterCents: account.BalanceCents, CallID: call.ID,
		IdempotencyKey: "call-debit:" + uuidx.String(call.ID), Metadata: metadata,
	})
	if err != nil {
		return fmt.Errorf("create call ledger entry: %w", err)
	}
	usageID, err := uuidx.New()
	if err != nil {
		return err
	}
	if _, err = q.CreateUsageRecord(ctx, database.CreateUsageRecordParams{
		ID: usageID, CallID: call.ID, UserID: call.UserID, LedgerEntryID: ledger.ID,
		BillableSeconds: billableSeconds, ChargedCents: charge, ProviderCurrency: "USD",
		ConversionSnapshot: []byte(`{}`), RateSnapshot: reservation.RateSnapshot,
		FinalizedAt: pgtype.Timestamptz{Time: finalizedAt, Valid: true},
	}); err != nil {
		return fmt.Errorf("create usage record: %w", err)
	}
	return nil
}

// Connection and call outcome are deliberately separate from billing eligibility.
// Every terminal event, including provider webhooks, uses this persisted policy.
func billableDuration(call database.Call, conversationSeconds int32, answered bool, endedAt time.Time) (int32, bool, error) {
	switch call.BillingPolicy {
	case "connected":
		return conversationSeconds, answered, nil
	case "confirmed_human":
		if !call.HumanConfirmedAt.Valid {
			return 0, false, nil
		}
		if !endedAt.After(call.HumanConfirmedAt.Time) {
			return 0, false, nil
		}
		return elapsedSeconds(call.HumanConfirmedAt.Time, endedAt), true, nil
	default:
		return 0, false, fmt.Errorf("unsupported call billing policy %q", call.BillingPolicy)
	}
}

func calculateCharge(reservation database.CreditReservation, conversationSeconds int32) (int64, error) {
	var rate struct {
		CentsPerMinute int64 `json:"cents_per_minute"`
	}
	if err := json.Unmarshal(reservation.RateSnapshot, &rate); err != nil || rate.CentsPerMinute <= 0 {
		return 0, fmt.Errorf("credit reservation has invalid rate snapshot")
	}
	minutes := int64((conversationSeconds + 59) / 60)
	if minutes < 1 {
		minutes = 1
	}
	charge := minutes * rate.CentsPerMinute
	if charge > reservation.ReservedCents {
		charge = reservation.ReservedCents
	}
	return charge, nil
}

func validateEvent(event Event) error {
	if event.Type == EventHumanConfirmed && event.Provider != "livekit-agent" {
		return fmt.Errorf("only the trusted agent can confirm a live person")
	}
	if strings.TrimSpace(event.Provider) == "" || strings.TrimSpace(event.ExternalID) == "" {
		return fmt.Errorf("event provider and external ID are required")
	}
	if strings.TrimSpace(event.Room) == "" {
		return fmt.Errorf("event room is required")
	}
	if !json.Valid(event.Payload) {
		return fmt.Errorf("event payload must be valid JSON")
	}
	return nil
}

func terminal(status string) bool {
	return status == "completed" || status == "failed" || status == "canceled"
}
