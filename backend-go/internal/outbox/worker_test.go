package outbox

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	database "github.com/alancj731/lv-go/backend-go/internal/database/generated"
	"github.com/alancj731/lv-go/backend-go/internal/uuidx"
	"github.com/jackc/pgx/v5/pgtype"
)

type fakeCallPublisher struct {
	callID string
	calls  int
	err    error
}

func (p *fakeCallPublisher) PublishCall(_ context.Context, callID string) error {
	p.calls++
	p.callID = callID
	return p.err
}

type fakeEventStore struct {
	events    []database.OutboxEvent
	claimed   database.ClaimOutboxEventsParams
	published []pgtype.UUID
	failed    []database.FailOutboxEventParams
	schedule  database.GetCallScheduleForOutboxRow
	saved     []database.SetEventBridgeScheduleParams
}

func (s *fakeEventStore) ClaimOutboxEvents(_ context.Context, params database.ClaimOutboxEventsParams) ([]database.OutboxEvent, error) {
	s.claimed = params
	return s.events, nil
}

func (s *fakeEventStore) PublishOutboxEvent(_ context.Context, id pgtype.UUID) error {
	s.published = append(s.published, id)
	return nil
}

func (s *fakeEventStore) FailOutboxEvent(_ context.Context, params database.FailOutboxEventParams) error {
	s.failed = append(s.failed, params)
	return nil
}

func (s *fakeEventStore) GetCallScheduleForOutbox(context.Context, pgtype.UUID) (database.GetCallScheduleForOutboxRow, error) {
	return s.schedule, nil
}

func (s *fakeEventStore) SetEventBridgeSchedule(_ context.Context, params database.SetEventBridgeScheduleParams) (database.ScheduledCall, error) {
	s.saved = append(s.saved, params)
	return database.ScheduledCall{}, nil
}

type fakeCallScheduler struct {
	callID string
	at     time.Time
	calls  int
	err    error
}

type fakeMissedScheduleExpirer struct {
	scheduleID pgtype.UUID
	userID     pgtype.UUID
	callID     pgtype.UUID
	reason     string
	calls      int
	err        error
}

type fakeCallingTemplateProvisioner struct {
	userID pgtype.UUID
	calls  int
	err    error
}

func (p *fakeCallingTemplateProvisioner) EnsureDefault(_ context.Context, userID pgtype.UUID) error {
	p.calls++
	p.userID = userID
	return p.err
}

func (e *fakeMissedScheduleExpirer) ExpireMissedSchedule(_ context.Context, scheduleID, userID, callID pgtype.UUID, reason string) error {
	e.calls++
	e.scheduleID, e.userID, e.callID, e.reason = scheduleID, userID, callID, reason
	return e.err
}

type fakeCallExpirer struct {
	callID  pgtype.UUID
	reason  string
	calls   int
	expired bool
	err     error
}

func (e *fakeCallExpirer) ExpireStuckCall(_ context.Context, callID pgtype.UUID, reason string) (bool, error) {
	e.calls++
	e.callID, e.reason = callID, reason
	return e.expired, e.err
}

func (s *fakeCallScheduler) ScheduleCall(_ context.Context, callID string, at time.Time) (string, error) {
	s.calls++
	s.callID, s.at = callID, at
	return "call-" + callID, s.err
}

func TestProcessCallDispatchPublishesCanonicalID(t *testing.T) {
	publisher := &fakeCallPublisher{}
	worker := &Worker{calls: publisher}
	err := worker.process(context.Background(), database.OutboxEvent{
		EventType: "call.dispatch_requested",
		Payload:   []byte(`{"call_id":"123E4567-E89B-42D3-A456-426614174000"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if publisher.calls != 1 || publisher.callID != "123e4567-e89b-42d3-a456-426614174000" {
		t.Fatalf("unexpected publication: calls=%d id=%q", publisher.calls, publisher.callID)
	}
}

func TestProcessCallDispatchRejectsInvalidPayload(t *testing.T) {
	publisher := &fakeCallPublisher{}
	worker := &Worker{calls: publisher}
	err := worker.process(context.Background(), database.OutboxEvent{EventType: "call.dispatch_requested", Payload: []byte(`{}`)})
	if err == nil || publisher.calls != 0 {
		t.Fatalf("err=%v calls=%d", err, publisher.calls)
	}
}

func TestProcessCallingTemplateDefaultProvisionsAccountTemplate(t *testing.T) {
	provisioner := &fakeCallingTemplateProvisioner{}
	worker := &Worker{templates: provisioner}
	err := worker.process(context.Background(), database.OutboxEvent{
		EventType: "calling_template.provision_default",
		Payload:   []byte(`{"user_id":"123E4567-E89B-42D3-A456-426614174000"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if provisioner.calls != 1 || uuidx.String(provisioner.userID) != "123e4567-e89b-42d3-a456-426614174000" {
		t.Fatalf("unexpected provisioning: calls=%d user_id=%q", provisioner.calls, uuidx.String(provisioner.userID))
	}
}

func TestProcessCallingTemplateDefaultRejectsInvalidPayload(t *testing.T) {
	provisioner := &fakeCallingTemplateProvisioner{}
	worker := &Worker{templates: provisioner}
	if err := worker.process(context.Background(), database.OutboxEvent{EventType: "calling_template.provision_default", Payload: []byte(`{}`)}); err == nil {
		t.Fatal("expected invalid payload error")
	}
	if provisioner.calls != 0 {
		t.Fatalf("provisioner called %d times", provisioner.calls)
	}
}

func TestTickLogsClaimedAndPublishedEvent(t *testing.T) {
	eventID, _ := uuidx.Parse("123e4567-e89b-42d3-a456-426614174010")
	callID, _ := uuidx.Parse("123e4567-e89b-42d3-a456-426614174000")
	store := &fakeEventStore{events: []database.OutboxEvent{{
		ID: eventID, EventType: "call.dispatch_requested", AggregateType: "call", AggregateID: callID,
		Payload: []byte(`{"call_id":"123e4567-e89b-42d3-a456-426614174000"}`), AttemptCount: 1,
	}}}
	var logs bytes.Buffer
	worker := &Worker{q: store, calls: &fakeCallPublisher{}, log: slog.New(slog.NewTextHandler(&logs, nil))}

	if err := worker.tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(store.published) != 1 || len(store.failed) != 0 {
		t.Fatalf("published=%d failed=%d", len(store.published), len(store.failed))
	}
	if !contains(store.claimed.EventTypes, "calling_template.provision_default") {
		t.Fatalf("provisioning event type was not claimed: %v", store.claimed.EventTypes)
	}
	for _, expected := range []string{"outbox events claimed", "outbox event processing", "outbox event published", "event_type=call.dispatch_requested", "event_id=123e4567-e89b-42d3-a456-426614174010"} {
		if !strings.Contains(logs.String(), expected) {
			t.Fatalf("missing %q in logs:\n%s", expected, logs.String())
		}
	}
}

func contains(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func TestTickLogsFailedEventRetry(t *testing.T) {
	eventID, _ := uuidx.Parse("123e4567-e89b-42d3-a456-426614174010")
	store := &fakeEventStore{events: []database.OutboxEvent{{
		ID: eventID, EventType: "call.dispatch_requested", AggregateType: "call",
		Payload: []byte(`{"call_id":"123e4567-e89b-42d3-a456-426614174000"}`), AttemptCount: 1,
	}}}
	var logs bytes.Buffer
	worker := &Worker{q: store, calls: &fakeCallPublisher{err: errors.New("SQS unavailable")}, log: slog.New(slog.NewTextHandler(&logs, nil))}

	if err := worker.tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(store.published) != 0 || len(store.failed) != 1 || !store.failed[0].RetryAt.Valid {
		t.Fatalf("published=%d failed=%d retry_valid=%v", len(store.published), len(store.failed), len(store.failed) == 1 && store.failed[0].RetryAt.Valid)
	}
	for _, expected := range []string{"outbox event failed; scheduled for retry", "SQS unavailable"} {
		if !strings.Contains(logs.String(), expected) {
			t.Fatalf("missing %q in logs:\n%s", expected, logs.String())
		}
	}
}

func TestProcessCallScheduleRegistersFutureEventBridgeSchedule(t *testing.T) {
	callID, _ := uuidx.Parse("123e4567-e89b-42d3-a456-426614174000")
	scheduleID, _ := uuidx.Parse("123e4567-e89b-42d3-a456-426614174020")
	userID, _ := uuidx.Parse("123e4567-e89b-42d3-a456-426614174030")
	now := time.Date(2026, 8, 23, 13, 50, 0, 0, time.UTC)
	scheduledFor := now.Add(5 * time.Minute)
	store := &fakeEventStore{schedule: database.GetCallScheduleForOutboxRow{
		ID: scheduleID, UserID: userID, ScheduledFor: pgtype.Timestamptz{Time: scheduledFor, Valid: true},
		Status: "pending", CallID: callID, CallStatus: "scheduled",
	}}
	publisher := &fakeCallPublisher{}
	scheduler := &fakeCallScheduler{}
	worker := &Worker{q: store, calls: publisher, schedules: scheduler, now: func() time.Time { return now }, log: slog.Default()}

	err := worker.process(context.Background(), database.OutboxEvent{
		EventType: "call.schedule_requested", Payload: []byte(`{"call_id":"123e4567-e89b-42d3-a456-426614174000"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if scheduler.calls != 1 || scheduler.callID != uuidx.String(callID) || !scheduler.at.Equal(scheduledFor) {
		t.Fatalf("unexpected scheduler call: %+v", scheduler)
	}
	if publisher.calls != 0 || len(store.saved) != 1 || store.saved[0].EventbridgeScheduleID == nil || *store.saved[0].EventbridgeScheduleID != "call-"+uuidx.String(callID) {
		t.Fatalf("publisher_calls=%d saved=%+v", publisher.calls, store.saved)
	}
}

func TestProcessCallSchedulePublishesOverdueCallImmediately(t *testing.T) {
	callID, _ := uuidx.Parse("123e4567-e89b-42d3-a456-426614174000")
	now := time.Date(2026, 8, 23, 14, 0, 0, 0, time.UTC)
	store := &fakeEventStore{schedule: database.GetCallScheduleForOutboxRow{
		ScheduledFor: pgtype.Timestamptz{Time: now.Add(-5 * time.Minute), Valid: true},
		Status:       "pending", CallID: callID, CallStatus: "scheduled",
	}}
	publisher := &fakeCallPublisher{}
	scheduler := &fakeCallScheduler{}
	worker := &Worker{q: store, calls: publisher, schedules: scheduler, now: func() time.Time { return now }, log: slog.Default()}

	err := worker.process(context.Background(), database.OutboxEvent{
		EventType: "call.schedule_requested", Payload: []byte(`{"call_id":"123e4567-e89b-42d3-a456-426614174000"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if publisher.calls != 1 || publisher.callID != uuidx.String(callID) || scheduler.calls != 0 || len(store.saved) != 0 {
		t.Fatalf("publisher=%+v scheduler=%+v saved=%v", publisher, scheduler, store.saved)
	}
}

func TestProcessCallScheduleExpiresStaleCallWithoutPublishing(t *testing.T) {
	callID, _ := uuidx.Parse("123e4567-e89b-42d3-a456-426614174000")
	scheduleID, _ := uuidx.Parse("123e4567-e89b-42d3-a456-426614174020")
	userID, _ := uuidx.Parse("123e4567-e89b-42d3-a456-426614174030")
	now := time.Date(2026, 8, 23, 15, 0, 0, 0, time.UTC)
	store := &fakeEventStore{schedule: database.GetCallScheduleForOutboxRow{
		ID: scheduleID, UserID: userID, ScheduledFor: pgtype.Timestamptz{Time: now.Add(-time.Hour), Valid: true},
		Status: "pending", CallID: callID, CallStatus: "scheduled",
	}}
	publisher := &fakeCallPublisher{}
	scheduler := &fakeCallScheduler{}
	expirer := &fakeMissedScheduleExpirer{}
	worker := &Worker{q: store, calls: publisher, schedules: scheduler, missed: expirer, now: func() time.Time { return now }, log: slog.Default()}

	err := worker.process(context.Background(), database.OutboxEvent{
		EventType: "call.schedule_requested", Payload: []byte(`{"call_id":"123e4567-e89b-42d3-a456-426614174000"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if publisher.calls != 0 || scheduler.calls != 0 || expirer.calls != 1 {
		t.Fatalf("publisher=%+v scheduler=%+v expirer=%+v", publisher, scheduler, expirer)
	}
	if expirer.scheduleID != scheduleID || expirer.userID != userID || expirer.callID != callID || expirer.reason != missedScheduleReason {
		t.Fatalf("unexpected expiration: %+v", expirer)
	}
}

func TestProcessCallExpiryDelegatesToExpirer(t *testing.T) {
	expirer := &fakeCallExpirer{expired: true}
	worker := &Worker{expirer: expirer, log: slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil))}

	err := worker.process(context.Background(), database.OutboxEvent{
		EventType: "call.expiry_check",
		Payload:   []byte(`{"call_id":"123E4567-E89B-42D3-A456-426614174000"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if expirer.calls != 1 || uuidx.String(expirer.callID) != "123e4567-e89b-42d3-a456-426614174000" {
		t.Fatalf("unexpected expiry call: calls=%d id=%q", expirer.calls, uuidx.String(expirer.callID))
	}
	if expirer.reason != callExpiredReason {
		t.Fatalf("reason = %q", expirer.reason)
	}
}

func TestProcessCallExpiryRejectsInvalidPayload(t *testing.T) {
	expirer := &fakeCallExpirer{}
	worker := &Worker{expirer: expirer, log: slog.Default()}
	if err := worker.process(context.Background(), database.OutboxEvent{EventType: "call.expiry_check", Payload: []byte(`{}`)}); err == nil {
		t.Fatal("expected invalid payload error")
	}
	if expirer.calls != 0 {
		t.Fatalf("expirer called %d times", expirer.calls)
	}
}

func TestProcessCallExpiryPropagatesError(t *testing.T) {
	expirer := &fakeCallExpirer{err: errors.New("db down")}
	worker := &Worker{expirer: expirer, log: slog.Default()}
	err := worker.process(context.Background(), database.OutboxEvent{
		EventType: "call.expiry_check",
		Payload:   []byte(`{"call_id":"123e4567-e89b-42d3-a456-426614174000"}`),
	})
	if err == nil {
		t.Fatal("expected the expirer error to propagate so the event retries")
	}
}

func TestTickClaimsCallExpiryEventType(t *testing.T) {
	store := &fakeEventStore{}
	worker := &Worker{q: store, log: slog.Default()}
	if err := worker.tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !contains(store.claimed.EventTypes, "call.expiry_check") {
		t.Fatalf("call.expiry_check was not claimed: %v", store.claimed.EventTypes)
	}
}

func TestProcessCallScheduleSkipsCanceledCall(t *testing.T) {
	store := &fakeEventStore{schedule: database.GetCallScheduleForOutboxRow{Status: "canceled", CallStatus: "canceled"}}
	publisher := &fakeCallPublisher{}
	scheduler := &fakeCallScheduler{}
	worker := &Worker{q: store, calls: publisher, schedules: scheduler, log: slog.Default()}

	err := worker.process(context.Background(), database.OutboxEvent{
		EventType: "call.schedule_requested", Payload: []byte(`{"call_id":"123e4567-e89b-42d3-a456-426614174000"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if publisher.calls != 0 || scheduler.calls != 0 || len(store.saved) != 0 {
		t.Fatalf("publisher=%+v scheduler=%+v saved=%v", publisher, scheduler, store.saved)
	}
}
