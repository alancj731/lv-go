package calllifecycle

import (
	"testing"
	"time"

	database "github.com/alancj731/lv-go/backend-go/internal/database/generated"
	"github.com/jackc/pgx/v5/pgtype"
)

func TestElapsedSecondsRoundsStartedSecondsUp(t *testing.T) {
	start := time.Date(2026, 8, 15, 12, 0, 0, 0, time.UTC)
	for _, test := range []struct {
		name string
		end  time.Time
		want int32
	}{
		{name: "zero", end: start, want: 0},
		{name: "fraction", end: start.Add(time.Millisecond), want: 1},
		{name: "whole", end: start.Add(time.Second), want: 1},
		{name: "next", end: start.Add(time.Second + time.Millisecond), want: 2},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := elapsedSeconds(start, test.end); got != test.want {
				t.Fatalf("elapsedSeconds() = %d, want %d", got, test.want)
			}
		})
	}
}

func TestCalculateDurations(t *testing.T) {
	dialed := time.Date(2026, 8, 15, 12, 0, 0, 0, time.UTC)
	answered := dialed.Add(10*time.Second + time.Millisecond)
	ended := answered.Add(61*time.Second + time.Millisecond)
	got := calculateDurations(database.Call{
		DialedAt:   pgtype.Timestamptz{Time: dialed, Valid: true},
		AnsweredAt: pgtype.Timestamptz{Time: answered, Valid: true},
	}, ended)
	if got.Total != 72 || got.Ring != 11 || got.Conversation != 62 {
		t.Fatalf("unexpected durations: %+v", got)
	}
}

func TestCalculateChargeUsesStartedMinuteAndReservationCap(t *testing.T) {
	reservation := database.CreditReservation{ReservedCents: 75, RateSnapshot: []byte(`{"cents_per_minute":25}`)}
	for _, test := range []struct {
		seconds int32
		want    int64
	}{
		{seconds: 0, want: 25},
		{seconds: 1, want: 25},
		{seconds: 59, want: 25},
		{seconds: 60, want: 25},
		{seconds: 61, want: 50},
		{seconds: 999, want: 75},
	} {
		got, err := calculateCharge(reservation, test.seconds)
		if err != nil {
			t.Fatal(err)
		}
		if got != test.want {
			t.Errorf("calculateCharge(%d) = %d, want %d", test.seconds, got, test.want)
		}
	}
}

func TestBillableDurationRequiresConfirmedHumanForNewCalls(t *testing.T) {
	answered := time.Date(2026, 9, 6, 12, 0, 0, 0, time.UTC)
	ended := answered.Add(90 * time.Second)

	seconds, billable, err := billableDuration(database.Call{
		BillingPolicy: "confirmed_human",
		AnsweredAt:    pgtype.Timestamptz{Time: answered, Valid: true},
	}, 90, true, ended)
	if err != nil || billable || seconds != 0 {
		t.Fatalf("unconfirmed call: seconds=%d billable=%v err=%v", seconds, billable, err)
	}

	confirmed := answered.Add(20 * time.Second)
	seconds, billable, err = billableDuration(database.Call{
		BillingPolicy:    "confirmed_human",
		AnsweredAt:       pgtype.Timestamptz{Time: answered, Valid: true},
		HumanConfirmedAt: pgtype.Timestamptz{Time: confirmed, Valid: true},
	}, 90, true, ended)
	if err != nil || !billable || seconds != 70 {
		t.Fatalf("confirmed call: seconds=%d billable=%v err=%v", seconds, billable, err)
	}
}

func TestBillableDurationPreservesLegacyConnectedCalls(t *testing.T) {
	seconds, billable, err := billableDuration(database.Call{BillingPolicy: "connected"}, 9, true, time.Now())
	if err != nil || !billable || seconds != 9 {
		t.Fatalf("legacy call: seconds=%d billable=%v err=%v", seconds, billable, err)
	}
}

func TestBillableDurationDoesNotChargeConfirmationAtOrAfterEnd(t *testing.T) {
	ended := time.Date(2026, 9, 6, 12, 0, 0, 0, time.UTC)
	for _, confirmed := range []time.Time{ended, ended.Add(time.Millisecond)} {
		seconds, billable, err := billableDuration(database.Call{
			BillingPolicy:    "confirmed_human",
			HumanConfirmedAt: pgtype.Timestamptz{Time: confirmed, Valid: true},
		}, 1, true, ended)
		if err != nil || billable || seconds != 0 {
			t.Fatalf("late confirmation: seconds=%d billable=%v err=%v", seconds, billable, err)
		}
	}
}

func TestValidateEventOnlyAllowsTrustedHumanConfirmation(t *testing.T) {
	event := Event{Provider: "livekit", ExternalID: "event", Type: EventHumanConfirmed, Room: "call-id", Payload: []byte(`{}`)}
	if err := validateEvent(event); err == nil {
		t.Fatal("expected provider validation error")
	}
	event.Provider = "livekit-agent"
	if err := validateEvent(event); err != nil {
		t.Fatalf("trusted confirmation rejected: %v", err)
	}
}

func TestValidateEvent(t *testing.T) {
	valid := Event{Provider: "livekit-agent", ExternalID: "call:answered", Room: "call-id", Payload: []byte(`{}`)}
	if err := validateEvent(valid); err != nil {
		t.Fatal(err)
	}
	valid.Payload = []byte(`not-json`)
	if err := validateEvent(valid); err == nil {
		t.Fatal("expected invalid payload error")
	}
}
