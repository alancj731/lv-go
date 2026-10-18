package callingtemplates

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/alancj731/lv-go/backend-go/internal/uuidx"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Run against a disposable database with all repository migrations applied.
func TestEnsureDefaultPostgres(t *testing.T) {
	dsn := os.Getenv("CALLPERATOR_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("CALLPERATOR_TEST_DATABASE_URL is not set")
	}
	config, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(config.ConnConfig.Database, "test") {
		t.Fatal("calling template integration tests require a database name containing test")
	}
	ctx := context.Background()
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	userID, _ := uuidx.New()
	voiceID, _ := uuidx.New()
	providerVoiceID := "calling-template-test-" + uuidx.String(voiceID)
	defer func() {
		_, _ = pool.Exec(ctx, `UPDATE agents SET active_version_id = NULL WHERE user_id = $1`, userID)
		_, _ = pool.Exec(ctx, `DELETE FROM agent_versions WHERE user_id = $1`, userID)
		_, _ = pool.Exec(ctx, `DELETE FROM agents WHERE user_id = $1`, userID)
		_, _ = pool.Exec(ctx, `DELETE FROM outbox_events WHERE aggregate_type = 'user' AND aggregate_id = $1`, userID)
		_, _ = pool.Exec(ctx, `DELETE FROM credit_accounts WHERE user_id = $1`, userID)
		_, _ = pool.Exec(ctx, `DELETE FROM auth.users WHERE id = $1`, userID)
		_, _ = pool.Exec(ctx, `DELETE FROM voices WHERE id = $1`, voiceID)
	}()

	if _, err = pool.Exec(ctx, `INSERT INTO voices (id, provider, provider_voice_id, display_name)
		VALUES ($1, 'elevenlabs', $2, 'Elise')`, voiceID, providerVoiceID); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `INSERT INTO auth.users (id, email) VALUES ($1, $2)`, userID, uuidx.String(userID)+"@calling-template-test.invalid"); err != nil {
		t.Fatal(err)
	}

	service := New(pool, providerVoiceID)
	if err = service.EnsureDefault(ctx, userID); err != nil {
		t.Fatal(err)
	}
	if err = service.EnsureDefault(ctx, userID); err != nil {
		t.Fatal(err)
	}

	var count int
	var name, kind, reusablePrompt string
	var isDefault bool
	var selectedVoiceID string
	if err = pool.QueryRow(ctx, `SELECT count(*), min(a.name), min(a.template_kind), bool_and(a.is_default), min(av.default_voice_id::text), min(av.system_prompt)
		FROM agents a JOIN agent_versions av ON av.id = a.active_version_id
		WHERE a.user_id = $1`, userID).Scan(&count, &name, &kind, &isDefault, &selectedVoiceID, &reusablePrompt); err != nil {
		t.Fatal(err)
	}
	if count != 1 || name != "Restaurant Booking" || kind != RestaurantBookingKind || !isDefault || selectedVoiceID != uuidx.String(voiceID) || reusablePrompt != "" {
		t.Fatalf("unexpected template: count=%d name=%q kind=%q default=%v voice=%q prompt=%q", count, name, kind, isDefault, selectedVoiceID, reusablePrompt)
	}
}
