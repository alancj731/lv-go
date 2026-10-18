package dispatcher

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/alancj731/lv-go/backend-go/internal/uuidx"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const testCallID = "123e4567-e89b-42d3-a456-426614174000"
const testAgentVersionID = "123e4567-e89b-42d3-a456-426614174001"

type fakeStore struct {
	call         Call
	claim        Call
	claimErr     error
	claimRoom    string
	claimReclaim int32
}

func (s *fakeStore) GetCall(context.Context, pgtype.UUID) (Call, error) { return s.call, nil }
func (s *fakeStore) ClaimCall(_ context.Context, _ pgtype.UUID, room string, reclaim int32) (Call, error) {
	s.claimRoom, s.claimReclaim = room, reclaim
	return s.claim, s.claimErr
}

type fakeDialer struct {
	agentCalls   int
	agentRequest AgentRequest
	agentErr     error
}

func (d *fakeDialer) EnsureAgent(_ context.Context, request AgentRequest) error {
	d.agentCalls++
	d.agentRequest = request
	return d.agentErr
}

func TestProcessorDispatchesClaimedCall(t *testing.T) {
	id := mustUUID(t, testCallID)
	agentVersionID := mustUUID(t, testAgentVersionID)
	store := &fakeStore{
		call:  Call{ID: id, AgentVersionID: agentVersionID, Status: "queued"},
		claim: Call{ID: id, AgentVersionID: agentVersionID, Status: "starting", ToPhoneE164: "+12045550100", FromPhoneE164: "+12045550101"},
	}
	dialer := &fakeDialer{}
	processor := NewProcessor(store, dialer, "outbound-agent", 90)

	remove, err := processor.Process(context.Background(), `{"call_id":"`+testCallID+`"}`)
	if err != nil {
		t.Fatal(err)
	}
	if !remove || dialer.agentCalls != 1 {
		t.Fatalf("unexpected dispatch result: remove=%v agent=%d", remove, dialer.agentCalls)
	}
	if store.claimRoom != "call-"+testCallID || store.claimReclaim != 90 {
		t.Fatalf("unexpected claim: room=%q reclaim=%d", store.claimRoom, store.claimReclaim)
	}
	if dialer.agentRequest.Room != "call-"+testCallID || dialer.agentRequest.AgentName != "outbound-agent" {
		t.Fatalf("unexpected agent request: %+v", dialer.agentRequest)
	}
	// The agent needs both IDs to load the call and prove the dispatch matches it.
	if !strings.Contains(dialer.agentRequest.Metadata, testCallID) || !strings.Contains(dialer.agentRequest.Metadata, testAgentVersionID) {
		t.Fatalf("unexpected dispatch metadata: %q", dialer.agentRequest.Metadata)
	}
}

// Dispatch is the whole job now: the agent asks the API to dial once it has joined, so
// the dispatcher must never place the SIP call itself.
func TestProcessorDoesNotDial(t *testing.T) {
	id := mustUUID(t, testCallID)
	store := &fakeStore{
		call:  Call{ID: id, Status: "queued"},
		claim: Call{ID: id, Status: "starting", ToPhoneE164: "+12045550100"},
	}
	dialer := &fakeDialer{}
	remove, err := NewProcessor(store, dialer, "agent", 90).Process(context.Background(), `{"call_id":"`+testCallID+`"}`)
	if err != nil || !remove {
		t.Fatalf("remove=%v err=%v", remove, err)
	}
	// The call stays "starting" until the agent dials, however long its cold start takes.
	if dialer.agentCalls != 1 {
		t.Fatalf("unexpected agent dispatches: %d", dialer.agentCalls)
	}
}

func TestProcessorDeletesTerminalDuplicateWithoutDialing(t *testing.T) {
	store := &fakeStore{call: Call{ID: mustUUID(t, testCallID), Status: "ringing"}}
	dialer := &fakeDialer{}
	remove, err := NewProcessor(store, dialer, "agent", 90).Process(context.Background(), `{"call_id":"`+testCallID+`"}`)
	if err != nil || !remove {
		t.Fatalf("remove=%v err=%v", remove, err)
	}
	if dialer.agentCalls != 0 {
		t.Fatal("terminal duplicate invoked LiveKit")
	}
}

func TestProcessorKeepsFreshStartingDelivery(t *testing.T) {
	store := &fakeStore{call: Call{ID: mustUUID(t, testCallID), Status: "starting"}, claimErr: pgx.ErrNoRows}
	remove, err := NewProcessor(store, &fakeDialer{}, "agent", 90).Process(context.Background(), `{"call_id":"`+testCallID+`"}`)
	if err != nil || remove {
		t.Fatalf("remove=%v err=%v", remove, err)
	}
}

func TestProcessorKeepsMessageWhenProviderFails(t *testing.T) {
	id := mustUUID(t, testCallID)
	store := &fakeStore{call: Call{ID: id, Status: "queued"}, claim: Call{ID: id, Status: "starting"}}
	dialer := &fakeDialer{agentErr: errors.New("provider unavailable")}
	remove, err := NewProcessor(store, dialer, "agent", 90).Process(context.Background(), `{"call_id":"`+testCallID+`"}`)
	if err == nil || remove {
		t.Fatalf("remove=%v err=%v", remove, err)
	}
}

func TestProcessorRejectsMalformedMessage(t *testing.T) {
	remove, err := NewProcessor(&fakeStore{}, &fakeDialer{}, "agent", 90).Process(context.Background(), `{}`)
	if err == nil || remove {
		t.Fatalf("remove=%v err=%v", remove, err)
	}
}

func mustUUID(t *testing.T, value string) pgtype.UUID {
	t.Helper()
	id, err := uuidx.Parse(value)
	if err != nil {
		t.Fatal(err)
	}
	return id
}
