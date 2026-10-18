package callingtemplates

import (
	"context"
	"errors"
	"fmt"

	database "github.com/alancj731/lv-go/backend-go/internal/database/generated"
	"github.com/alancj731/lv-go/backend-go/internal/uuidx"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	RestaurantBookingKind = "restaurant_booking"
	CustomKind            = "custom"
)

type Service struct {
	pool             *pgxpool.Pool
	preferredVoiceID string
}

func New(pool *pgxpool.Pool, preferredVoiceID string) *Service {
	return &Service{pool: pool, preferredVoiceID: preferredVoiceID}
}

// EnsureDefault creates the account-owned restaurant booking template once. The
// owner row lock serializes this with user-created templates and default changes.
func (s *Service) EnsureDefault(ctx context.Context, userID pgtype.UUID) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin restaurant template provisioning: %w", err)
	}
	defer tx.Rollback(ctx)

	q := database.New(tx)
	if _, err = q.LockAgentOwner(ctx, userID); err != nil {
		return fmt.Errorf("lock template owner: %w", err)
	}
	if _, err = q.GetRestaurantBookingTemplateForUpdate(ctx, userID); err == nil {
		return tx.Commit(ctx)
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("find restaurant template: %w", err)
	}

	voice, err := q.GetDefaultCallingTemplateVoice(ctx, s.preferredVoiceID)
	if err != nil {
		return fmt.Errorf("choose restaurant template voice: %w", err)
	}
	agentID, err := uuidx.New()
	if err != nil {
		return fmt.Errorf("create restaurant template id: %w", err)
	}
	versionID, err := uuidx.New()
	if err != nil {
		return fmt.Errorf("create restaurant template version id: %w", err)
	}

	if err = q.ClearDefaultAgents(ctx, userID); err != nil {
		return fmt.Errorf("clear current default template: %w", err)
	}
	description := "Book a table using ranked date and time preferences."
	if _, err = q.CreateAgent(ctx, database.CreateAgentParams{
		ID: agentID, UserID: userID, Name: "Restaurant Booking", Description: &description,
		IsDefault: true, TemplateKind: RestaurantBookingKind,
	}); err != nil {
		return fmt.Errorf("create restaurant template: %w", err)
	}
	// A fixed opening line is spoken instantly on answer (session.say) instead of waiting on
	// an LLM round trip (session.generateReply), which cuts the silence the callee hears at
	// the start of the call. It stays generic because it is set once at provisioning time,
	// with no per-call context; the call instructions carry the reservation details.
	firstMessage := "Hi, I'm calling for booking a table. How are you doing?"
	if _, err = q.CreateAgentVersion(ctx, database.CreateAgentVersionParams{
		ID: versionID, AgentID: agentID, UserID: userID, VersionNumber: 1,
		SystemPrompt: "", FirstMessage: &firstMessage, Language: "en", MaxCallSeconds: 600, MaxHoldSeconds: 120,
		AllowVoicemail: true, AllowTransfer: false, AllowAlternativeTime: true,
		LlmProvider: "openrouter", LlmModel: "openai/gpt-4.1-mini",
		SttProvider: "deepgram", SttModel: "nova-3",
		TtsProvider: "elevenlabs", TtsModel: "eleven_flash_v2_5",
		DefaultVoiceID: voice.ID, ProviderConfig: []byte(`{}`),
	}); err != nil {
		return fmt.Errorf("publish restaurant template: %w", err)
	}
	if _, err = q.ActivateAgentVersion(ctx, database.ActivateAgentVersionParams{
		VersionID: versionID, AgentID: agentID, UserID: userID,
	}); err != nil {
		return fmt.Errorf("activate restaurant template: %w", err)
	}
	if err = tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit restaurant template provisioning: %w", err)
	}
	return nil
}
