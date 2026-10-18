package httpapi

import (
	"context"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/alancj731/lv-go/backend-go/internal/database/generated"
	"github.com/alancj731/lv-go/backend-go/internal/uuidx"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// Run against a disposable database with all repository migrations applied.
// Fixtures live inside a transaction that is rolled back, so this only exercises
// the ordering of ListContactsByRecentCall against the default alphabetical
// ListContacts.
func TestListContactsByRecentCallPostgres(t *testing.T) {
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

	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)

	mkUUID := func() pgtype.UUID {
		t.Helper()
		id, err := uuidx.New()
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := tx.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("exec %q: %v", sql, err)
		}
	}

	userID := mkUUID()
	voiceID := mkUUID()
	profileID := mkUUID()
	agentID := mkUUID()
	versionID := mkUUID()
	aaronID := mkUUID()
	mariaID := mkUUID()
	zaneID := mkUUID()

	exec(`INSERT INTO auth.users (id, email) VALUES ($1, $2)`,
		userID, uuidx.String(userID)+"@contacts-order-test.invalid")
	exec(`INSERT INTO voices (id, provider, provider_voice_id, display_name)
		VALUES ($1, 'elevenlabs', $2, 'Contacts order test')`,
		voiceID, "contacts-order-"+uuidx.String(voiceID))
	exec(`INSERT INTO caller_profiles (id, user_id, kind, display_name)
		VALUES ($1, $2, 'personal', 'Contacts order test')`, profileID, userID)
	exec(`INSERT INTO agents (id, user_id, name) VALUES ($1, $2, 'Contacts order test')`, agentID, userID)
	exec(`INSERT INTO agent_versions (id, agent_id, user_id, version_number, system_prompt,
		llm_provider, llm_model, stt_provider, stt_model, tts_provider, tts_model, default_voice_id)
		VALUES ($1, $2, $3, 1, 'test', 'openrouter', 'test', 'deepgram', 'test', 'elevenlabs', 'test', $4)`,
		versionID, agentID, userID, voiceID)

	// Names are chosen so alphabetical order (Aaron, Maria, Zane) is the reverse
	// of call-recency order (Zane most recent, Maria older, Aaron never called).
	for i, c := range []struct {
		id   pgtype.UUID
		name string
	}{
		{aaronID, "Aaron Never"},
		{mariaID, "Maria Old"},
		{zaneID, "Zane Recent"},
	} {
		exec(`INSERT INTO contacts (id, user_id, kind, display_name, phone_e164)
			VALUES ($1, $2, 'person', $3, $4)`,
			c.id, userID, c.name, "+120455501"+string(rune('0'+i))+"0")
	}

	insertCall := func(contactID pgtype.UUID, ageExpr string) {
		callID := mkUUID()
		key := "contacts-order-" + uuidx.String(callID)
		exec(`INSERT INTO calls (id, user_id, agent_version_id, caller_profile_id, voice_id, contact_id,
			to_phone_e164, from_phone_e164, caller_snapshot, contact_snapshot, voice_snapshot,
			idempotency_key, request_fingerprint, status, created_at)
			VALUES ($1, $2, $3, $4, $5, $6, '+12045550100', '+12045550101', '{}', '{}', '{}',
			$7, $7, 'completed', `+ageExpr+`)`,
			callID, userID, versionID, profileID, voiceID, contactID, key)
	}
	insertCall(mariaID, "now() - interval '10 days'")
	insertCall(zaneID, "now() - interval '1 hour'")

	names := func(contacts []database.Contact) []string {
		out := make([]string, len(contacts))
		for i, c := range contacts {
			out[i] = c.DisplayName
		}
		return out
	}

	q := database.New(tx)

	recent, err := q.ListContactsByRecentCall(ctx, database.ListContactsByRecentCallParams{
		UserID: userID, PageSize: 100, PageOffset: 0,
	})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := names(recent), []string{"Zane Recent", "Maria Old", "Aaron Never"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("ListContactsByRecentCall order = %v; want %v", got, want)
	}

	alpha, err := q.ListContacts(ctx, database.ListContactsParams{
		UserID: userID, PageSize: 100, PageOffset: 0,
	})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := names(alpha), []string{"Aaron Never", "Maria Old", "Zane Recent"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("ListContacts order = %v; want %v", got, want)
	}
}
