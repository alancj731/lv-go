package dispatcher

import (
	"context"
	"fmt"
	"time"

	"github.com/livekit/protocol/livekit"
	lksdk "github.com/livekit/server-sdk-go/v2"
	"github.com/twitchtv/twirp"
	"google.golang.org/protobuf/types/known/durationpb"
)

type agentDispatchClient interface {
	ListDispatch(context.Context, *livekit.ListAgentDispatchRequest) (*livekit.ListAgentDispatchResponse, error)
	CreateDispatch(context.Context, *livekit.CreateAgentDispatchRequest) (*livekit.AgentDispatch, error)
}

type roomClient interface {
	CreateRoom(context.Context, *livekit.CreateRoomRequest) (*livekit.Room, error)
	ListParticipants(context.Context, *livekit.ListParticipantsRequest) (*livekit.ListParticipantsResponse, error)
}

type sipClient interface {
	CreateSIPParticipant(context.Context, *livekit.CreateSIPParticipantRequest) (*livekit.SIPParticipantInfo, error)
}

type LiveKitDialer struct {
	agents agentDispatchClient
	rooms  roomClient
	sip    sipClient
}

func NewLiveKitDialer(api *lksdk.LiveKitAPI) *LiveKitDialer {
	return &LiveKitDialer{agents: api.AgentDispatch(), rooms: api.Room(), sip: api.SIP()}
}

const (
	// Room lifetime backstop. Cleanup normally happens in the agent, but the agent is exactly the
	// component that may have died, so bound it server-side too: emptyRoomTimeoutSeconds reaps a
	// room whose agent never joined, departureTimeoutSeconds closes one after the last participant
	// leaves.
	//
	// The room is now created before the agent exists and stays empty until it joins, so this
	// timeout has to cover a cold worker start — observed at roughly a minute on LiveKit Cloud
	// scaling up from zero. Reaping early would destroy a room whose agent is still booting, and
	// the room ending is what fails the call and releases the credit reservation.
	emptyRoomTimeoutSeconds = 300
	departureTimeoutSeconds = 10
)

func (d *LiveKitDialer) EnsureAgent(ctx context.Context, request AgentRequest) error {
	if _, err := d.rooms.CreateRoom(ctx, &livekit.CreateRoomRequest{
		Name:             request.Room,
		EmptyTimeout:     emptyRoomTimeoutSeconds,
		DepartureTimeout: departureTimeoutSeconds,
	}); err != nil {
		if twerr, ok := err.(twirp.Error); !ok || twerr.Code() != twirp.AlreadyExists {
			return fmt.Errorf("create room: %w", err)
		}
	}
	// An agent already in the room satisfies the request outright, whichever delivery
	// dispatched it.
	joined, err := d.agentJoined(ctx, request.Room)
	if err != nil {
		return err
	}
	if joined {
		return nil
	}
	dispatches, err := d.agents.ListDispatch(ctx, &livekit.ListAgentDispatchRequest{Room: request.Room})
	if err != nil {
		return fmt.Errorf("list agent dispatches: %w", err)
	}
	for _, dispatch := range dispatches.AgentDispatches {
		// A spent dispatch must not satisfy a redelivery: its job already ran and exited,
		// so returning early here would dial SIP into a room no agent will ever rejoin.
		if dispatch.AgentName == request.AgentName && live(dispatch) {
			return nil
		}
	}
	_, err = d.agents.CreateDispatch(ctx, &livekit.CreateAgentDispatchRequest{
		Room: request.Room, AgentName: request.AgentName, Metadata: request.Metadata,
	})
	if err != nil {
		return fmt.Errorf("create agent dispatch: %w", err)
	}
	return nil
}

// live reports whether a dispatch may still produce an agent: it has not been deleted
// and none of its jobs has finished.
func live(dispatch *livekit.AgentDispatch) bool {
	state := dispatch.GetState()
	if state.GetDeletedAt() != 0 {
		return false
	}
	for _, job := range state.GetJobs() {
		switch job.GetState().GetStatus() {
		case livekit.JobStatus_JS_SUCCESS, livekit.JobStatus_JS_FAILED:
			return false
		}
	}
	return true
}

func (d *LiveKitDialer) agentJoined(ctx context.Context, room string) (bool, error) {
	participants, err := d.rooms.ListParticipants(ctx, &livekit.ListParticipantsRequest{Room: room})
	if err != nil {
		if twerr, ok := err.(twirp.Error); ok && twerr.Code() == twirp.NotFound {
			// The room does not exist yet, or the agent aborted and deleted it.
			return false, nil
		}
		return false, fmt.Errorf("list room participants: %w", err)
	}
	for _, participant := range participants.Participants {
		if participant.Kind == livekit.ParticipantInfo_AGENT {
			return true, nil
		}
	}
	return false, nil
}

// EnsureSIPParticipant places the outbound leg. The agent calls this through the API
// once it is in the room, so it never rings anyone into an agent-less room.
func (d *LiveKitDialer) EnsureSIPParticipant(ctx context.Context, request SIPRequest) (string, error) {
	participants, err := d.rooms.ListParticipants(ctx, &livekit.ListParticipantsRequest{Room: request.Room})
	if err != nil {
		return "", fmt.Errorf("list room participants: %w", err)
	}
	for _, participant := range participants.Participants {
		if participant.Identity == request.Identity {
			return participant.Sid, nil
		}
	}
	input := &livekit.CreateSIPParticipantRequest{
		SipTrunkId: request.TrunkID, SipCallTo: request.ToPhone, SipNumber: request.FromPhone,
		RoomName: request.Room, ParticipantIdentity: request.Identity, ParticipantMetadata: request.Metadata,
		WaitUntilAnswered: false,
	}
	if request.MaxCallSeconds > 0 {
		input.MaxCallDuration = durationpb.New(time.Duration(request.MaxCallSeconds) * time.Second)
	}
	participant, err := d.sip.CreateSIPParticipant(ctx, input)
	if err != nil {
		return "", fmt.Errorf("create SIP participant: %w", err)
	}
	return participant.ParticipantId, nil
}
