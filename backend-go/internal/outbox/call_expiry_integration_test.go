package outbox

import (
	"context"
	"os"
	"strings"
	"testing"

	database "github.com/alancj731/lv-go/backend-go/internal/database/generated"
	"github.com/alancj731/lv-go/backend-go/internal/uuidx"
	"github.com/jackc/pgx/v5"
)

// Run against a disposable database with all repository migrations applied.
// Each case rolls back its fixtures, so the expirer's core logic is exercised
// through a transaction rather than PostgresCallExpirer's own commit.
func TestExpireStuckCallPostgres(t *testing.T) {
	dsn := os.Getenv("CALLPERATOR_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("CALLPERATOR_TEST_DATABASE_URL is not set")
	}
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(cfg.Database, "test") {
		t.Fatal("integration tests require a database name containing test")
	}
	ctx := context.Background()
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)

	for _, tc := range []struct {
		name              string
		callStatus        string
		reservationStatus string
		wantExpired       bool
		wantCallStatus    string
		wantReserved      int64
		wantReservation   string
	}{
		{
			name: "active call with held reservation", callStatus: "active", reservationStatus: "active",
			wantExpired: true, wantCallStatus: "failed", wantReserved: 0, wantReservation: "released",
		},
		{
			name: "ringing call with held reservation", callStatus: "ringing", reservationStatus: "active",
			wantExpired: true, wantCallStatus: "failed", wantReserved: 0, wantReservation: "released",
		},
		{
			name: "already completed call is left alone", callStatus: "completed", reservationStatus: "settled",
			wantExpired: false, wantCallStatus: "completed", wantReserved: 250, wantReservation: "settled",
		},
		{
			name: "settled reservation is not released twice", callStatus: "active", reservationStatus: "settled",
			wantExpired: true, wantCallStatus: "failed", wantReserved: 250, wantReservation: "settled",
		},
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
			exec(`INSERT INTO auth.users (id, email) VALUES ($1, $2)`, id, uuidx.String(id)+"@expiry-test.invalid")
			exec(`INSERT INTO voices (id, provider, provider_voice_id, display_name)
				VALUES ($1, 'elevenlabs', $2, 'Expiry test')`, id, uuidx.String(id))
			exec(`INSERT INTO caller_profiles (id, user_id, kind, display_name)
				VALUES ($1, $1, 'personal', 'Expiry test')`, id)
			exec(`INSERT INTO agents (id, user_id, name) VALUES ($1, $1, 'Expiry test')`, id)
			exec(`INSERT INTO agent_versions (id, agent_id, user_id, version_number, system_prompt,
				llm_provider, llm_model, stt_provider, stt_model, tts_provider, tts_model, default_voice_id)
				VALUES ($1, $1, $1, 1, 'Expiry test', 'openrouter', 'test', 'deepgram', 'test', 'elevenlabs', 'test', $1)`, id)
			exec(`INSERT INTO calls (id, user_id, agent_version_id, caller_profile_id, voice_id,
				to_phone_e164, from_phone_e164, caller_snapshot, contact_snapshot, voice_snapshot,
				idempotency_key, request_fingerprint, status)
				VALUES ($1, $1, $1, $1, $1, '+12045550100', '+12045550101', '{}', '{}', '{}',
				$2, $2, $3)`, id, "expiry-test-"+uuidx.String(id), tc.callStatus)
			exec(`UPDATE credit_accounts SET balance_cents = 1000, reserved_cents = 250 WHERE user_id = $1`, id)
			exec(`INSERT INTO credit_reservations (id, user_id, call_id, reserved_cents, rate_snapshot, status)
				VALUES ($1, $1, $1, 250, '{"currency":"USD","cents_per_minute":25}', $2)`, id, tc.reservationStatus)

			q := database.New(tx)
			expired, err := expireStuckCall(ctx, q, id, "test reap")
			if err != nil {
				t.Fatal(err)
			}
			if expired != tc.wantExpired {
				t.Fatalf("expired = %v; want %v", expired, tc.wantExpired)
			}

			var callStatus, failureCode string
			var failureCodePtr *string
			if err := tx.QueryRow(ctx, `SELECT status, failure_code FROM calls WHERE id = $1`, id).Scan(&callStatus, &failureCodePtr); err != nil {
				t.Fatal(err)
			}
			if failureCodePtr != nil {
				failureCode = *failureCodePtr
			}
			if callStatus != tc.wantCallStatus {
				t.Fatalf("call status = %q; want %q", callStatus, tc.wantCallStatus)
			}
			if tc.wantCallStatus == "failed" && failureCode != callExpiredCode {
				t.Fatalf("failure_code = %q; want %q", failureCode, callExpiredCode)
			}

			account, err := q.GetCreditAccount(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			if account.BalanceCents != 1000 {
				t.Fatalf("balance = %d; want 1000 (expiry never debits)", account.BalanceCents)
			}
			if account.ReservedCents != tc.wantReserved {
				t.Fatalf("reserved = %d; want %d", account.ReservedCents, tc.wantReserved)
			}

			reservation, err := q.GetCreditReservationForUpdate(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			if reservation.Status != tc.wantReservation {
				t.Fatalf("reservation status = %q; want %q", reservation.Status, tc.wantReservation)
			}

			// A repeat run must be a no-op once the call is terminal.
			again, err := expireStuckCall(ctx, q, id, "test reap")
			if err != nil {
				t.Fatal(err)
			}
			if tc.wantCallStatus == "failed" && again {
				t.Fatal("second expireStuckCall reported a change on an already-failed call")
			}
		})
	}
}
