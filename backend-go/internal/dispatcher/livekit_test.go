package dispatcher

import (
	"context"
	"testing"

	"github.com/livekit/protocol/livekit"
)

type fakeAgentClient struct {
	dispatches  []*livekit.AgentDispatch
	createCalls int
	created     *livekit.CreateAgentDispatchRequest
}

func (c *fakeAgentClient) ListDispatch(context.Context, *livekit.ListAgentDispatchRequest) (*livekit.ListAgentDispatchResponse, error) {
	return &livekit.ListAgentDispatchResponse{AgentDispatches: c.dispatches}, nil
}
func (c *fakeAgentClient) CreateDispatch(_ context.Context, request *livekit.CreateAgentDispatchRequest) (*livekit.AgentDispatch, error) {
	c.createCalls++
	c.created = request
	return &livekit.AgentDispatch{}, nil
}

type fakeRoomClient struct {
	createCalls  int
	created      *livekit.CreateRoomRequest
	participants []*livekit.ParticipantInfo
	listCalls    int
}

func (c *fakeRoomClient) CreateRoom(_ context.Context, request *livekit.CreateRoomRequest) (*livekit.Room, error) {
	c.createCalls++
	c.created = request
	return &livekit.Room{Name: request.Name}, nil
}

func (c *fakeRoomClient) ListParticipants(context.Context, *livekit.ListParticipantsRequest) (*livekit.ListParticipantsResponse, error) {
	c.listCalls++
	return &livekit.ListParticipantsResponse{Participants: c.participants}, nil
}

type fakeSIPClient struct {
	createCalls int
	created     *livekit.CreateSIPParticipantRequest
}

func (c *fakeSIPClient) CreateSIPParticipant(_ context.Context, request *livekit.CreateSIPParticipantRequest) (*livekit.SIPParticipantInfo, error) {
	c.createCalls++
	c.created = request
	return &livekit.SIPParticipantInfo{ParticipantId: "PA_created"}, nil
}

func TestLiveKitDialerReusesExistingResources(t *testing.T) {
	agents := &fakeAgentClient{dispatches: []*livekit.AgentDispatch{{AgentName: "agent"}}}
	rooms := &fakeRoomClient{participants: []*livekit.ParticipantInfo{{Identity: "sip-call", Sid: "PA_existing"}}}
	sip := &fakeSIPClient{}
	dialer := &LiveKitDialer{agents: agents, rooms: rooms, sip: sip}

	if err := dialer.EnsureAgent(context.Background(), AgentRequest{Room: "room", AgentName: "agent"}); err != nil {
		t.Fatal(err)
	}
	participantID, err := dialer.EnsureSIPParticipant(context.Background(), SIPRequest{Room: "room", Identity: "sip-call"})
	if err != nil {
		t.Fatal(err)
	}
	if agents.createCalls != 0 || rooms.createCalls != 1 || sip.createCalls != 0 || participantID != "PA_existing" {
		t.Fatalf("agent creates=%d room creates=%d SIP creates=%d participant=%q", agents.createCalls, rooms.createCalls, sip.createCalls, participantID)
	}
	if rooms.created.Name != "room" {
		t.Fatalf("unexpected room creation request: %+v", rooms.created)
	}
}

func TestLiveKitDialerCreatesExpectedResources(t *testing.T) {
	agents := &fakeAgentClient{}
	rooms := &fakeRoomClient{}
	sip := &fakeSIPClient{}
	dialer := &LiveKitDialer{agents: agents, rooms: rooms, sip: sip}

	if err := dialer.EnsureAgent(context.Background(), AgentRequest{Room: "room", AgentName: "agent", Metadata: `{"call_id":"id"}`}); err != nil {
		t.Fatal(err)
	}
	participantID, err := dialer.EnsureSIPParticipant(context.Background(), SIPRequest{
		Room: "room", TrunkID: "ST_trunk", ToPhone: "+12045550100", FromPhone: "+12045550101",
		Identity: "sip-call", Metadata: `{"call_id":"id"}`, MaxCallSeconds: 600,
	})
	if err != nil {
		t.Fatal(err)
	}
	if rooms.createCalls != 1 || rooms.created.Name != "room" {
		t.Fatalf("unexpected room creation request: %+v", rooms.created)
	}
	// Bounds the room lifetime even when the agent dies without cleaning up after itself.
	if rooms.created.EmptyTimeout != emptyRoomTimeoutSeconds || rooms.created.DepartureTimeout != departureTimeoutSeconds {
		t.Fatalf("unexpected room timeouts: %+v", rooms.created)
	}
	if agents.created.Room != "room" || agents.created.AgentName != "agent" {
		t.Fatalf("unexpected agent dispatch: %+v", agents.created)
	}
	if participantID != "PA_created" || sip.created.SipTrunkId != "ST_trunk" || sip.created.SipCallTo != "+12045550100" {
		t.Fatalf("unexpected SIP participant: %+v", sip.created)
	}
	if sip.created.ParticipantIdentity != "sip-call" || sip.created.MaxCallDuration.AsDuration().Seconds() != 600 {
		t.Fatalf("unexpected SIP options: %+v", sip.created)
	}
}

// A redelivery must not be satisfied by a dispatch whose job already ran and exited:
// no agent would ever rejoin the room.
func TestEnsureAgentRedispatchesAfterSpentDispatch(t *testing.T) {
	agents := &fakeAgentClient{dispatches: []*livekit.AgentDispatch{{
		AgentName: "agent",
		State: &livekit.AgentDispatchState{Jobs: []*livekit.Job{
			{State: &livekit.JobState{Status: livekit.JobStatus_JS_FAILED}},
		}},
	}}}
	rooms := &fakeRoomClient{participants: []*livekit.ParticipantInfo{{Identity: "sip-call", Kind: livekit.ParticipantInfo_SIP}}}
	dialer := &LiveKitDialer{agents: agents, rooms: rooms, sip: &fakeSIPClient{}}

	if err := dialer.EnsureAgent(context.Background(), AgentRequest{Room: "room", AgentName: "agent"}); err != nil {
		t.Fatal(err)
	}
	if agents.createCalls != 1 {
		t.Fatalf("expected a fresh dispatch, got %d creates", agents.createCalls)
	}
}

func TestEnsureAgentSkipsDispatchWhenAgentAlreadyJoined(t *testing.T) {
	agents := &fakeAgentClient{}
	rooms := &fakeRoomClient{participants: []*livekit.ParticipantInfo{{Identity: "agent", Kind: livekit.ParticipantInfo_AGENT}}}
	dialer := &LiveKitDialer{agents: agents, rooms: rooms, sip: &fakeSIPClient{}}

	if err := dialer.EnsureAgent(context.Background(), AgentRequest{Room: "room", AgentName: "agent"}); err != nil {
		t.Fatal(err)
	}
	if agents.createCalls != 0 {
		t.Fatalf("dispatched a second agent into an occupied room: %d creates", agents.createCalls)
	}
}
