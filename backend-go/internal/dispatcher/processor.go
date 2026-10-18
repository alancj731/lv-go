package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/alancj731/lv-go/backend-go/internal/uuidx"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type Call struct {
	ID, AgentVersionID pgtype.UUID
	Status             string
	ToPhoneE164        string
	FromPhoneE164      string
	LiveKitRoom        string
	SIPParticipantID   string
}

type Store interface {
	GetCall(context.Context, pgtype.UUID) (Call, error)
	ClaimCall(context.Context, pgtype.UUID, string, int32) (Call, error)
}

type AgentRequest struct {
	Room, AgentName, Metadata string
}

type SIPRequest struct {
	Room, TrunkID, ToPhone, FromPhone, Identity, Metadata string
	MaxCallSeconds                                        int32
}

// Dialer covers only what dispatch needs. Placing the SIP call is the API's job, driven
// by the agent once it is in the room.
type Dialer interface {
	EnsureAgent(context.Context, AgentRequest) error
}

type Processor struct {
	store          Store
	dialer         Dialer
	agentName      string
	reclaimSeconds int32
}

func NewProcessor(store Store, dialer Dialer, agentName string, reclaimSeconds int32) *Processor {
	return &Processor{store: store, dialer: dialer, agentName: agentName, reclaimSeconds: reclaimSeconds}
}

// Process returns true only when the SQS message can be deleted.
func (p *Processor) Process(ctx context.Context, body string) (bool, error) {
	var message struct {
		CallID string `json:"call_id"`
	}
	if err := json.Unmarshal([]byte(body), &message); err != nil {
		return false, fmt.Errorf("decode outbound call message: %w", err)
	}
	callID, err := uuidx.Parse(message.CallID)
	if err != nil {
		return false, fmt.Errorf("invalid call_id: %w", err)
	}

	call, err := p.store.GetCall(ctx, callID)
	if err != nil {
		return false, fmt.Errorf("load call: %w", err)
	}
	if terminal(call.Status) {
		return true, nil
	}
	if call.Status != "queued" && call.Status != "scheduled" && call.Status != "starting" {
		return false, fmt.Errorf("call %s has unsupported dispatch status %q", message.CallID, call.Status)
	}

	room := call.LiveKitRoom
	if room == "" {
		room = "call-" + uuidx.String(callID)
	}
	call, err = p.store.ClaimCall(ctx, callID, room, p.reclaimSeconds)
	if errors.Is(err, pgx.ErrNoRows) {
		// Another delivery still owns a fresh starting lease. Keep this message for retry.
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("claim call: %w", err)
	}
	metadata, err := json.Marshal(struct {
		CallID         string `json:"call_id"`
		AgentVersionID string `json:"agent_version_id"`
	}{CallID: uuidx.String(call.ID), AgentVersionID: uuidx.String(call.AgentVersionID)})
	if err != nil {
		return false, fmt.Errorf("encode agent metadata: %w", err)
	}
	// Dispatch is the whole job. The agent asks the API to dial once it has joined the
	// room, so nobody is ever rung into a room with no agent in it, and a slow agent
	// start delays the call instead of breaking it.
	if err = p.dialer.EnsureAgent(ctx, AgentRequest{Room: room, AgentName: p.agentName, Metadata: string(metadata)}); err != nil {
		return false, fmt.Errorf("ensure LiveKit agent dispatch: %w", err)
	}
	return true, nil
}

func terminal(status string) bool {
	switch status {
	case "ringing", "active", "completed", "failed", "canceled":
		return true
	default:
		return false
	}
}
