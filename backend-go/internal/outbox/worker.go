package outbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/alancj731/lv-go/backend-go/internal/billing"
	"github.com/alancj731/lv-go/backend-go/internal/callingtemplates"
	"github.com/alancj731/lv-go/backend-go/internal/database/generated"
	"github.com/alancj731/lv-go/backend-go/internal/uuidx"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Worker struct {
	pool         *pgxpool.Pool
	q            eventStore
	interval     time.Duration
	batch, lease int32
	log          *slog.Logger
	calls        CallPublisher
	schedules    CallScheduler
	missed       MissedScheduleExpirer
	expirer      CallExpirer
	templates    CallingTemplateProvisioner
	now          func() time.Time
}

type eventStore interface {
	ClaimOutboxEvents(context.Context, database.ClaimOutboxEventsParams) ([]database.OutboxEvent, error)
	FailOutboxEvent(context.Context, database.FailOutboxEventParams) error
	GetCallScheduleForOutbox(context.Context, pgtype.UUID) (database.GetCallScheduleForOutboxRow, error)
	PublishOutboxEvent(context.Context, pgtype.UUID) error
	SetEventBridgeSchedule(context.Context, database.SetEventBridgeScheduleParams) (database.ScheduledCall, error)
}

type CallPublisher interface {
	PublishCall(context.Context, string) error
}

type CallScheduler interface {
	ScheduleCall(context.Context, string, time.Time) (string, error)
}

type MissedScheduleExpirer interface {
	ExpireMissedSchedule(context.Context, pgtype.UUID, pgtype.UUID, pgtype.UUID, string) error
}

type CallExpirer interface {
	ExpireStuckCall(context.Context, pgtype.UUID, string) (bool, error)
}

type CallingTemplateProvisioner interface {
	EnsureDefault(context.Context, pgtype.UUID) error
}

const (
	maxScheduleCatchUp   = 15 * time.Minute
	missedScheduleCode   = "schedule_missed"
	missedScheduleReason = "scheduled call missed its dispatch window"
	callExpiredCode      = "call_expired"
	callExpiredReason    = "call exceeded its maximum duration without a lifecycle result"
)

func New(pool *pgxpool.Pool, calls CallPublisher, schedules CallScheduler, preferredVoiceID string, interval time.Duration, batch, lease int32, log *slog.Logger) *Worker {
	return &Worker{pool: pool, q: database.New(pool), calls: calls, schedules: schedules, missed: &postgresMissedScheduleExpirer{pool: pool}, expirer: NewPostgresCallExpirer(pool), templates: callingtemplates.New(pool, preferredVoiceID), interval: interval, batch: batch, lease: lease, log: log, now: time.Now}
}
func (w *Worker) Run(ctx context.Context) error {
	timer := time.NewTicker(w.interval)
	defer timer.Stop()
	for {
		if err := w.tick(ctx); err != nil {
			w.log.Error("outbox poll failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-timer.C:
		}
	}
}
func (w *Worker) tick(ctx context.Context) error {
	events, e := w.q.ClaimOutboxEvents(ctx, database.ClaimOutboxEventsParams{EventTypes: []string{"user.onboarded", "calling_template.provision_default", "call.dispatch_requested", "call.schedule_requested", "call.expiry_check"}, LeaseSeconds: w.lease, BatchSize: w.batch})
	if e != nil {
		return e
	}
	if len(events) > 0 {
		w.log.Info("outbox events claimed", "count", len(events))
	}
	for _, ev := range events {
		args := outboxEventLogArgs(ev)
		w.log.Info("outbox event processing", args...)
		if e = w.process(ctx, ev); e != nil {
			delay := time.Duration(1<<min(ev.AttemptCount, 8)) * time.Second
			retryAt := w.currentTime().Add(delay)
			message := e.Error()
			if failErr := w.q.FailOutboxEvent(ctx, database.FailOutboxEventParams{RetryAt: pgtype.Timestamptz{Time: retryAt, Valid: true}, LastError: &message, ID: ev.ID}); failErr != nil {
				w.log.Error("outbox event failure could not be recorded", append(args, "process_error", e, "error", failErr)...)
			} else {
				w.log.Warn("outbox event failed; scheduled for retry", append(args, "error", e, "retry_at", retryAt)...)
			}
			continue
		}
		if e = w.q.PublishOutboxEvent(ctx, ev.ID); e != nil {
			w.log.Error("outbox event publish status update failed", append(args, "error", e)...)
			return e
		}
		w.log.Info("outbox event published", args...)
	}
	return nil
}

func outboxEventLogArgs(ev database.OutboxEvent) []any {
	return []any{
		"event_id", uuidx.String(ev.ID),
		"event_type", ev.EventType,
		"aggregate_type", ev.AggregateType,
		"aggregate_id", uuidx.String(ev.AggregateID),
		"attempt_count", ev.AttemptCount,
	}
}
func (w *Worker) process(ctx context.Context, ev database.OutboxEvent) error {
	switch ev.EventType {
	case "user.onboarded":
		return w.processOnboarded(ctx, ev.Payload)
	case "calling_template.provision_default":
		return w.processCallingTemplateDefault(ctx, ev.Payload)
	case "call.dispatch_requested":
		return w.processCallDispatch(ctx, ev.Payload)
	case "call.schedule_requested":
		return w.processCallSchedule(ctx, ev.Payload)
	case "call.expiry_check":
		return w.processCallExpiry(ctx, ev.Payload)
	default:
		return fmt.Errorf("unsupported outbox event type %q", ev.EventType)
	}
}

func (w *Worker) processCallingTemplateDefault(ctx context.Context, payload []byte) error {
	var p struct {
		UserID string `json:"user_id"`
	}
	if err := json.Unmarshal(payload, &p); err != nil {
		return fmt.Errorf("decode calling template payload: %w", err)
	}
	id, err := uuidx.Parse(p.UserID)
	if err != nil {
		return fmt.Errorf("invalid calling template user_id: %w", err)
	}
	if w.templates == nil {
		return fmt.Errorf("calling template provisioner is not configured")
	}
	return w.templates.EnsureDefault(ctx, id)
}

func (w *Worker) processOnboarded(ctx context.Context, payload []byte) error {
	var p struct {
		UserID string `json:"user_id"`
	}
	if e := json.Unmarshal(payload, &p); e != nil {
		return e
	}
	id, e := uuidx.Parse(p.UserID)
	if e != nil {
		return e
	}
	_, e = billing.RedeemAutomatic(ctx, w.pool, id)
	return e
}

func (w *Worker) processCallDispatch(ctx context.Context, payload []byte) error {
	id, err := callIDFromPayload(payload)
	if err != nil {
		return fmt.Errorf("decode call dispatch payload: %w", err)
	}
	if w.calls == nil {
		return fmt.Errorf("call publisher is not configured")
	}
	return w.calls.PublishCall(ctx, uuidx.String(id))
}

// processCallExpiry runs at a call's worst-case deadline. The common case is a
// no-op: the call has long since finished. When the call is still non-terminal
// its lifecycle result was lost, so it is failed and any held credit released.
func (w *Worker) processCallExpiry(ctx context.Context, payload []byte) error {
	id, err := callIDFromPayload(payload)
	if err != nil {
		return fmt.Errorf("decode call expiry payload: %w", err)
	}
	if w.expirer == nil {
		return fmt.Errorf("call expirer is not configured")
	}
	expired, err := w.expirer.ExpireStuckCall(ctx, id, callExpiredReason)
	if err != nil {
		return fmt.Errorf("expire stuck call: %w", err)
	}
	if expired {
		w.log.Warn("stuck call expired and reservation released", "call_id", uuidx.String(id), "failure_code", callExpiredCode)
	}
	return nil
}

func (w *Worker) processCallSchedule(ctx context.Context, payload []byte) error {
	callID, err := callIDFromPayload(payload)
	if err != nil {
		return fmt.Errorf("decode call schedule payload: %w", err)
	}
	schedule, err := w.q.GetCallScheduleForOutbox(ctx, callID)
	if err != nil {
		return fmt.Errorf("load call schedule: %w", err)
	}
	canonicalCallID := uuidx.String(callID)
	if schedule.Status != "pending" || schedule.CallStatus != "scheduled" {
		w.log.Info("call schedule no longer pending", "call_id", canonicalCallID, "schedule_status", schedule.Status, "call_status", schedule.CallStatus)
		return nil
	}
	if schedule.EventbridgeScheduleID != nil {
		w.log.Info("call schedule already registered", "call_id", canonicalCallID, "schedule_name", *schedule.EventbridgeScheduleID)
		return nil
	}
	if !schedule.ScheduledFor.Valid {
		return fmt.Errorf("scheduled call has no execution time")
	}
	now := w.currentTime()
	if !schedule.ScheduledFor.Time.After(now) {
		lateness := now.Sub(schedule.ScheduledFor.Time)
		if lateness > maxScheduleCatchUp {
			if w.missed == nil {
				return fmt.Errorf("missed schedule expirer is not configured")
			}
			if err := w.missed.ExpireMissedSchedule(ctx, schedule.ID, schedule.UserID, callID, missedScheduleReason); err != nil {
				return fmt.Errorf("expire missed call schedule: %w", err)
			}
			w.log.Warn("call schedule missed dispatch window", "call_id", canonicalCallID, "scheduled_for", schedule.ScheduledFor.Time, "lateness", lateness, "failure_code", missedScheduleCode)
			return nil
		}
		if w.calls == nil {
			return fmt.Errorf("call publisher is not configured")
		}
		w.log.Warn("call schedule is overdue but within catch-up window; publishing immediately", "call_id", canonicalCallID, "scheduled_for", schedule.ScheduledFor.Time, "lateness", lateness)
		return w.calls.PublishCall(ctx, canonicalCallID)
	}
	if w.schedules == nil {
		return fmt.Errorf("call scheduler is not configured")
	}
	name, err := w.schedules.ScheduleCall(ctx, canonicalCallID, schedule.ScheduledFor.Time)
	if err != nil {
		return err
	}
	_, err = w.q.SetEventBridgeSchedule(ctx, database.SetEventBridgeScheduleParams{
		EventbridgeScheduleID: &name,
		ID:                    schedule.ID,
		UserID:                schedule.UserID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		// Cancellation may win after AWS accepted the schedule. The call row is already
		// terminal, so even a later SQS delivery is discarded by the dispatcher.
		w.log.Info("call schedule canceled while being registered", "call_id", canonicalCallID, "schedule_name", name)
		return nil
	}
	if err != nil {
		return fmt.Errorf("record EventBridge schedule: %w", err)
	}
	w.log.Info("call schedule registered", "call_id", canonicalCallID, "schedule_name", name, "scheduled_for", schedule.ScheduledFor.Time)
	return nil
}

func callIDFromPayload(payload []byte) (pgtype.UUID, error) {
	var p struct {
		CallID string `json:"call_id"`
	}
	if err := json.Unmarshal(payload, &p); err != nil {
		return pgtype.UUID{}, err
	}
	id, err := uuidx.Parse(p.CallID)
	if err != nil {
		return pgtype.UUID{}, fmt.Errorf("invalid call_id: %w", err)
	}
	return id, nil
}

func (w *Worker) currentTime() time.Time {
	if w.now != nil {
		return w.now()
	}
	return time.Now()
}
func min(a, b int32) int32 {
	if a < b {
		return a
	}
	return b
}
