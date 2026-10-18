package calllifecycle

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	database "github.com/alancj731/lv-go/backend-go/internal/database/generated"
	"github.com/alancj731/lv-go/backend-go/internal/uuidx"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// Run against a disposable database with all repository migrations applied.
// Each case rolls back its fixtures and billing writes, including on failure.
func TestFinalizeBillingPostgres(t *testing.T) {
	dsn := os.Getenv("CALLPERATOR_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("CALLPERATOR_TEST_DATABASE_URL is not set")
	}
	config, err := pgx.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(config.Database, "test") {
		t.Fatal("billing integration tests require a database name containing test")
	}
	ctx := context.Background()
	conn, err := pgx.ConnectConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)

	for _, tc := range []struct {
		name, policy, eventType, failure string
		confirm                          bool
		seconds                          int32
		wantCharge                       int64
		wantBillable                     int32
	}{
		{name: "reported eight second voicemail", eventType: EventFailed, failure: "voicemail_detected", seconds: 8},
		{name: "mailbox unavailable", eventType: EventFailed, failure: "voicemail_unavailable", seconds: 8},
		{name: "webhook ends before voicemail report", eventType: EventEnded, seconds: 8},
		{name: "unconfirmed completed call", eventType: EventCompleted, seconds: 90},
		{name: "confirmed human", eventType: EventCompleted, confirm: true, seconds: 90, wantCharge: 50, wantBillable: 70},
		{name: "legacy connected policy", policy: "connected", eventType: EventFailed, failure: "voicemail_detected", seconds: 8, wantCharge: 25, wantBillable: 8},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tx, err := conn.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback(ctx)
			id, err := uuidx.New()
			if err != nil {
				t.Fatal(err)
			}
			exec := func(sql string, args ...any) {
				t.Helper()
				if _, err := tx.Exec(ctx, sql, args...); err != nil {
					t.Fatal(err)
				}
			}
			// IDs may be shared across these separate tables; all data is synthetic.
			exec(`INSERT INTO auth.users (id, email) VALUES ($1, $2)`, id, uuidx.String(id)+"@billing-test.invalid")
			exec(`INSERT INTO voices (id, provider, provider_voice_id, display_name)
				VALUES ($1, 'elevenlabs', $2, 'Billing test')`, id, uuidx.String(id))
			exec(`INSERT INTO caller_profiles (id, user_id, kind, display_name)
				VALUES ($1, $1, 'personal', 'Billing test')`, id)
			exec(`INSERT INTO agents (id, user_id, name) VALUES ($1, $1, 'Billing test')`, id)
			exec(`INSERT INTO agent_versions (id, agent_id, user_id, version_number, system_prompt,
				llm_provider, llm_model, stt_provider, stt_model, tts_provider, tts_model, default_voice_id)
				VALUES ($1, $1, $1, 1, 'Billing test', 'openrouter', 'test', 'deepgram', 'test', 'elevenlabs', 'test', $1)`, id)
			answered := time.Date(2026, 9, 6, 21, 53, 39, 0, time.UTC)
			exec(`INSERT INTO calls (id, user_id, agent_version_id, caller_profile_id, voice_id,
				to_phone_e164, from_phone_e164, caller_snapshot, contact_snapshot, voice_snapshot,
				idempotency_key, request_fingerprint, status, livekit_room, dialed_at, answered_at)
				VALUES ($1, $1, $1, $1, $1, '+12045550100', '+12045550101', '{}', '{}', '{}',
				$2, $2, 'active', $2, $3, $4)`, id, "billing-test-"+uuidx.String(id), answered.Add(-18*time.Second), answered)
			exec(`UPDATE credit_accounts SET balance_cents = 1000, reserved_cents = 250 WHERE user_id = $1`, id)
			exec(`INSERT INTO credit_reservations (id, user_id, call_id, reserved_cents, rate_snapshot)
				VALUES ($1, $1, $1, 250, '{"currency":"USD","cents_per_minute":25}')`, id)
			if tc.policy != "" {
				exec(`UPDATE calls SET billing_policy = $2 WHERE id = $1`, id, tc.policy)
			}
			q := database.New(tx)
			if tc.confirm {
				if _, err := q.ConfirmCallHuman(ctx, database.ConfirmCallHumanParams{
					ID: id, ConfirmedAt: pgtype.Timestamptz{Time: answered.Add(20 * time.Second), Valid: true},
				}); err != nil {
					t.Fatal(err)
				}
			}
			call, err := q.GetCallForLifecycle(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			if tc.policy == "" && call.BillingPolicy != "confirmed_human" {
				t.Fatalf("new call default policy = %q", call.BillingPolicy)
			}
			ended := answered.Add(time.Duration(tc.seconds) * time.Second)
			if _, err := New(nil).finalize(ctx, q, call, Event{
				Type: tc.eventType, FailureCode: tc.failure, ReceivedAt: ended,
			}); err != nil {
				t.Fatal(err)
			}
			// A repeated settlement must neither debit nor release the balance twice.
			if err := settle(ctx, q, call, tc.seconds, true, ended); err != nil {
				t.Fatal(err)
			}
			account, err := q.GetCreditAccount(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			if account.BalanceCents != 1000-tc.wantCharge || account.ReservedCents != 0 {
				t.Fatalf("balance=%d reserved=%d; expected balance=%d reserved=0", account.BalanceCents, account.ReservedCents, 1000-tc.wantCharge)
			}
			reservation, err := q.GetCreditReservationForUpdate(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			wantStatus := "released"
			wantRows := 0
			if tc.wantCharge > 0 {
				wantStatus, wantRows = "settled", 1
				if reservation.SettledCents == nil || *reservation.SettledCents != tc.wantCharge {
					t.Fatalf("unexpected settled amount: %+v", reservation.SettledCents)
				}
			}
			if reservation.Status != wantStatus {
				t.Fatalf("reservation status=%s; expected %s", reservation.Status, wantStatus)
			}
			var ledgerCount, usageCount int
			if err := tx.QueryRow(ctx, `SELECT
				(SELECT count(*) FROM credit_ledger_entries WHERE call_id = $1),
				(SELECT count(*) FROM usage_records WHERE call_id = $1)`, id).Scan(&ledgerCount, &usageCount); err != nil {
				t.Fatal(err)
			}
			if ledgerCount != wantRows || usageCount != wantRows {
				t.Fatalf("ledger rows=%d usage rows=%d; expected %d each", ledgerCount, usageCount, wantRows)
			}
			if wantRows > 0 {
				var seconds int32
				var charge, debit int64
				var rawMetadata []byte
				if err := tx.QueryRow(ctx, `SELECT u.billable_seconds, u.charged_cents, l.amount_cents, l.metadata
					FROM usage_records u JOIN credit_ledger_entries l ON l.id = u.ledger_entry_id
					WHERE u.call_id = $1`, id).Scan(&seconds, &charge, &debit, &rawMetadata); err != nil {
					t.Fatal(err)
				}
				var metadata struct {
					Policy string `json:"billing_policy"`
				}
				if err := json.Unmarshal(rawMetadata, &metadata); err != nil {
					t.Fatal(err)
				}
				if seconds != tc.wantBillable || charge != tc.wantCharge || debit != -tc.wantCharge || metadata.Policy != call.BillingPolicy {
					t.Fatalf("unexpected usage/ledger: seconds=%d charge=%d debit=%d policy=%s", seconds, charge, debit, metadata.Policy)
				}
			}
		})
	}
}
