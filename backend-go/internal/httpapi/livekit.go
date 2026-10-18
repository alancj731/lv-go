package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/alancj731/lv-go/backend-go/internal/calllifecycle"
	database "github.com/alancj731/lv-go/backend-go/internal/database/generated"
	"github.com/alancj731/lv-go/backend-go/internal/dispatcher"
	"github.com/alancj731/lv-go/backend-go/internal/recording"
	"github.com/alancj731/lv-go/backend-go/internal/uuidx"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/livekit/protocol/livekit"
	"github.com/livekit/protocol/utils/protojson"
	"github.com/livekit/protocol/webhook"
)

type callContextResponse struct {
	CallID                 string           `json:"call_id"`
	AgentVersionID         string           `json:"agent_version_id"`
	SIPParticipantIdentity string           `json:"sip_participant_identity"`
	Agent                  callContextAgent `json:"agent"`
	Call                   callContextCall  `json:"call"`
	LLM                    callContextModel `json:"llm"`
	STT                    callContextModel `json:"stt"`
	TTS                    callContextTTS   `json:"tts"`
	ProviderConfig         map[string]any   `json:"provider_config"`
}

type callContextAgent struct {
	SystemPrompt   string  `json:"system_prompt"`
	FirstMessage   *string `json:"first_message"`
	Language       string  `json:"language"`
	MaxCallSeconds int32   `json:"max_call_seconds"`
	MaxHoldSeconds int32   `json:"max_hold_seconds"`
}

type callContextCall struct {
	ToPhoneE164   string         `json:"to_phone_e164"`
	FromPhoneE164 string         `json:"from_phone_e164"`
	Instructions  *string        `json:"instructions"`
	CallerContext map[string]any `json:"caller_context"`
	Contact       map[string]any `json:"contact"`
}

type callContextModel struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
}

type callContextTTS struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
	VoiceID  string `json:"voice_id"`
}

func buildCallContext(row database.GetCallForDispatchRow) (callContextResponse, error) {
	caller, err := decodeObject(row.CallerSnapshot)
	if err != nil {
		return callContextResponse{}, fmt.Errorf("decode caller snapshot: %w", err)
	}
	contact, err := decodeObject(row.ContactSnapshot)
	if err != nil {
		return callContextResponse{}, fmt.Errorf("decode contact snapshot: %w", err)
	}
	voice, err := decodeObject(row.VoiceSnapshot)
	if err != nil {
		return callContextResponse{}, fmt.Errorf("decode voice snapshot: %w", err)
	}
	providerConfig, err := decodeObject(row.ProviderConfig)
	if err != nil {
		return callContextResponse{}, fmt.Errorf("decode provider config: %w", err)
	}
	voiceID, ok := voice["provider_voice_id"].(string)
	if !ok || strings.TrimSpace(voiceID) == "" {
		return callContextResponse{}, fmt.Errorf("voice snapshot has no provider voice ID")
	}

	return callContextResponse{
		CallID: uuidx.String(row.ID), AgentVersionID: uuidx.String(row.AgentVersionID),
		SIPParticipantIdentity: "sip-" + uuidx.String(row.ID),
		Agent: callContextAgent{
			SystemPrompt: row.SystemPrompt, FirstMessage: row.FirstMessage, Language: row.Language,
			MaxCallSeconds: row.MaxCallSeconds, MaxHoldSeconds: row.MaxHoldSeconds,
		},
		Call: callContextCall{
			ToPhoneE164: row.ToPhoneE164, FromPhoneE164: row.FromPhoneE164,
			Instructions: row.Instructions, CallerContext: filterCallerContext(caller, row.CallerContextFields),
			Contact: selectFields(contact, []string{
				"kind", "display_name", "business_category", "description", "phone_e164",
				"website", "timezone", "formatted_address",
			}),
		},
		LLM:            callContextModel{Provider: row.LlmProvider, Model: row.LlmModel},
		STT:            callContextModel{Provider: row.SttProvider, Model: row.SttModel},
		TTS:            callContextTTS{Provider: row.TtsProvider, Model: row.TtsModel, VoiceID: voiceID},
		ProviderConfig: providerConfig,
	}, nil
}

func decodeObject(data []byte) (map[string]any, error) {
	var object map[string]any
	if err := json.Unmarshal(data, &object); err != nil {
		return nil, err
	}
	if object == nil {
		return nil, fmt.Errorf("expected JSON object")
	}
	return object, nil
}

func filterCallerContext(snapshot map[string]any, requested []string) map[string]any {
	sourceKeys := map[string]string{
		"preferred_name": "display_name", "legal_name": "legal_name", "email": "email",
		"callback_phone": "callback_phone_e164", "business_name": "business_name",
		"business_description": "description", "business_website": "website",
	}
	result := make(map[string]any, len(requested))
	for _, field := range requested {
		if source, ok := sourceKeys[field]; ok {
			if value, exists := snapshot[source]; exists && value != nil && value != "" {
				result[field] = value
			}
		}
	}
	return result
}

func selectFields(snapshot map[string]any, fields []string) map[string]any {
	result := make(map[string]any, len(fields))
	for _, field := range fields {
		if value, ok := snapshot[field]; ok && value != nil && value != "" {
			result[field] = value
		}
	}
	return result
}

// internalDial places the outbound leg. The agent calls this once it has joined the
// room, which is the whole point: the phone rings only when an agent is provably there,
// so a slow agent start delays a call instead of ringing someone into silence. It is
// idempotent, because the agent retries and a duplicate must not place a second call.
func (s *Server) internalDial(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r)
	if !ok {
		return
	}
	call, err := s.q.GetCallForDispatch(r.Context(), id)
	if err != nil {
		dbFail(w, err)
		return
	}
	if call.LivekitRoom == nil || *call.LivekitRoom == "" {
		fail(w, 409, "call_not_dispatched", "the call has no LiveKit room", nil)
		return
	}
	switch call.Status {
	case "starting":
	case "ringing", "active":
		// Already dialed by an earlier attempt; report success so the agent proceeds.
		writeJSON(w, 200, map[string]any{"sip_participant_id": value(call.SipParticipantID), "already_dialed": true})
		return
	default:
		fail(w, 409, "call_not_dialable", "the call is not waiting to be dialed", map[string]string{"status": call.Status})
		return
	}
	if s.dialer == nil {
		fail(w, 503, "telephony_unavailable", "outbound telephony is not configured", nil)
		return
	}
	maxCallSeconds := call.MaxCallSeconds
	if r.ContentLength != 0 {
		var input struct {
			MaxCallSeconds *int32 `json:"max_call_seconds"`
		}
		if !decodeJSON(w, r, &input) {
			return
		}
		if input.MaxCallSeconds == nil || *input.MaxCallSeconds < minGlobalCallSeconds || *input.MaxCallSeconds > maxGlobalCallSeconds {
			fail(w, 422, "validation_error", "dial settings are invalid", map[string]string{
				"max_call_seconds": "must be between 30 and 14400",
			})
			return
		}
		maxCallSeconds = *input.MaxCallSeconds
	}
	err = s.reconcileCallReservation(r.Context(), id, maxCallSeconds)
	if errors.Is(err, errInsufficient) {
		fail(w, 402, "insufficient_credit", "available credit is insufficient for the current global call limit", nil)
		return
	}
	if err != nil {
		dbFail(w, err)
		return
	}

	room := *call.LivekitRoom
	metadata := mustJSON(map[string]string{"call_id": uuidx.String(id)})
	participantID, err := s.dialer.EnsureSIPParticipant(r.Context(), dispatcher.SIPRequest{
		Room: room, TrunkID: s.trunkID, ToPhone: call.ToPhoneE164, FromPhone: call.FromPhoneE164,
		Identity: "sip-" + uuidx.String(id), Metadata: string(metadata), MaxCallSeconds: maxCallSeconds,
	})
	if err != nil {
		s.log.Error("dial outbound leg", "error", err, "call_id", uuidx.String(id), "room", room)
		fail(w, 502, "dial_failed", "the outbound call could not be placed", nil)
		return
	}
	if participantID == "" {
		s.log.Error("LiveKit returned an empty SIP participant ID", "call_id", uuidx.String(id), "room", room)
		fail(w, 502, "dial_failed", "the outbound call could not be placed", nil)
		return
	}
	if _, err = s.q.MarkCallRinging(r.Context(), database.MarkCallRingingParams{
		LivekitRoom: &room, SipParticipantID: &participantID, ID: id,
	}); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		// The leg is already dialing, so never report failure here: the agent would tear
		// the room down on a live call.
		s.log.Error("mark call ringing", "error", err, "call_id", uuidx.String(id))
	}
	writeJSON(w, 200, map[string]any{"sip_participant_id": participantID, "already_dialed": false})
}

// reconcileCallReservation makes the billing hold match the global limit loaded into the
// agent's call context before any external dialing side effect. Locks follow the lifecycle
// settlement order: call, reservation, then credit account.
func (s *Server) reconcileCallReservation(ctx context.Context, id pgtype.UUID, maxCallSeconds int32) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	q := database.New(tx)
	call, err := q.GetCallForLifecycle(ctx, id)
	if err != nil {
		return err
	}
	if call.Status != "starting" {
		return fmt.Errorf("call is not waiting to dial")
	}
	reservation, err := q.GetCreditReservationForUpdate(ctx, id)
	if err != nil {
		return err
	}
	if reservation.Status != "active" {
		return fmt.Errorf("call credit reservation is not active")
	}
	centsPerMinute, err := reservationRate(reservation.RateSnapshot)
	if err != nil {
		return err
	}
	_, desired, snapshot := callReservation(maxCallSeconds, centsPerMinute)
	delta := desired - reservation.ReservedCents
	if delta > 0 {
		if _, err = q.ReserveCreditBalance(ctx, database.ReserveCreditBalanceParams{AmountCents: delta, UserID: call.UserID}); errors.Is(err, pgx.ErrNoRows) {
			return errInsufficient
		} else if err != nil {
			return err
		}
	} else if delta < 0 {
		if _, err = q.ReleaseReservedBalance(ctx, database.ReleaseReservedBalanceParams{AmountCents: -delta, UserID: call.UserID}); err != nil {
			return err
		}
	}
	if _, err = q.UpdateActiveCreditReservation(ctx, database.UpdateActiveCreditReservationParams{
		ReservedCents: desired, RateSnapshot: snapshot, CallID: id,
	}); err != nil {
		return err
	}
	if err = tx.Commit(ctx); err != nil {
		return err
	}
	return nil
}

func value(text *string) string {
	if text == nil {
		return ""
	}
	return *text
}

func (s *Server) internalCallEvent(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r)
	if !ok {
		return
	}
	var input struct {
		EventID     string    `json:"event_id"`
		Type        string    `json:"type"`
		Room        string    `json:"room"`
		OccurredAt  time.Time `json:"occurred_at"`
		FailureCode string    `json:"failure_code"`
		Reason      string    `json:"reason"`
		Transcript  *struct {
			Messages []calllifecycle.TranscriptMessage `json:"messages"`
		} `json:"transcript"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	if fields := validateAgentEvent(input.EventID, input.Type, input.Room, input.Reason, input.Transcript); fields != nil {
		fail(w, 422, "validation_error", "lifecycle event is invalid", fields)
		return
	}
	messages := []calllifecycle.TranscriptMessage(nil)
	if input.Transcript != nil {
		messages = input.Transcript.Messages
	}
	payload := mustJSON(input)
	result, err := s.lifecycle.Process(r.Context(), id, calllifecycle.Event{
		Provider: "livekit-agent", ExternalID: input.EventID, Type: input.Type, Room: input.Room,
		FailureCode: input.FailureCode, Reason: input.Reason, Payload: payload, Transcript: messages,
	})
	if err != nil {
		if errors.Is(err, calllifecycle.ErrHumanConfirmationNotAllowed) {
			fail(w, 409, "human_confirmation_not_allowed", err.Error(), nil)
			return
		}
		if errors.Is(err, pgx.ErrNoRows) {
			fail(w, 404, "not_found", "call not found", nil)
			return
		}
		if strings.Contains(err.Error(), "does not match") {
			fail(w, 409, "lifecycle_conflict", "event does not match the call", nil)
			return
		}
		s.log.Error("process agent lifecycle event", "error", err, "call_id", uuidx.String(id), "event_type", input.Type)
		fail(w, 500, "lifecycle_error", "could not process lifecycle event", nil)
		return
	}
	if input.Type == calllifecycle.EventAnswered && !result.Duplicate {
		s.startRecording(id, input.Room)
	}
	// Settle the recording from the call's own lifecycle rather than depending on the
	// egress webhook, which needs LiveKit to be able to reach this API.
	if (input.Type == calllifecycle.EventCompleted || input.Type == calllifecycle.EventFailed) && !result.Duplicate {
		s.finishRecordingFromEgress(id, input.Room)
	}
	writeJSON(w, 200, result)
}

// recordingStartTimeout bounds the background egress start. It is deliberately
// generous: nothing waits on it.
const recordingStartTimeout = 20 * time.Second

// When to re-check egress after the call ends. Egress stops with the room, which the
// agent deletes just after reporting the call complete, so the first look is early on
// purpose and the rest cover a slow upload.
var recordingSettleDelays = []time.Duration{10 * time.Second, 20 * time.Second, 60 * time.Second}

// startRecording kicks off the call recording without blocking the response. The agent
// awaits this request before it greets the callee, so any latency added here would land
// as dead air on a live call.
func (s *Server) startRecording(callID pgtype.UUID, room string) {
	if !s.egress.Configured() {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), recordingStartTimeout)
		defer cancel()
		if err := s.recordCall(ctx, callID, room); err != nil {
			s.log.Error("start call recording", "error", err, "call_id", uuidx.String(callID), "room", room)
		}
	}()
}

func (s *Server) recordCall(ctx context.Context, callID pgtype.UUID, room string) error {
	owner, err := s.q.GetCallOwner(ctx, callID)
	if err != nil {
		return fmt.Errorf("load call owner: %w", err)
	}
	objectKey := recording.ObjectKey(uuidx.String(owner.UserID), uuidx.String(callID), time.Now())
	rowID, err := uuidx.New()
	if err != nil {
		return err
	}
	mimeType := recording.MimeType
	// A conflict means another delivery already claimed this call's recording.
	if _, err = s.q.CreateRecording(ctx, database.CreateRecordingParams{
		ID: rowID, CallID: callID, UserID: owner.UserID, ObjectKey: objectKey, MimeType: &mimeType,
	}); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return fmt.Errorf("create recording row: %w", err)
	}
	if _, err = s.egress.Start(ctx, room, objectKey); err != nil {
		// The row exists, so surface the failure instead of leaving it pending forever.
		if _, markErr := s.q.MarkRecordingFailed(ctx, callID); markErr != nil && !errors.Is(markErr, pgx.ErrNoRows) {
			s.log.Error("mark recording failed", "error", markErr, "call_id", uuidx.String(callID))
		}
		return err
	}
	return nil
}

// finishRecording settles the recordings row from a terminal egress webhook.
func (s *Server) finishRecording(ctx context.Context, info *livekit.EgressInfo) bool {
	result, ok := recording.Describe(info)
	if !ok {
		s.log.Warn("egress webhook carried no usable room", "egress_id", info.GetEgressId())
		return false
	}
	callID, _, ok := roomCall(result.Room)
	if !ok {
		s.log.Warn("egress webhook named a foreign room", "room", result.Room)
		return false
	}
	s.settleRecording(ctx, callID, result)
	return true
}

// settleRecording moves a pending recording to its final state. Both the egress webhook
// and the post-call lookup land here, and both may fire for the same call, so it is
// written to be safely repeatable: the queries only match a pending row.
func (s *Server) settleRecording(ctx context.Context, callID pgtype.UUID, result recording.Result) {
	var err error
	if result.Succeeded {
		_, err = s.q.MarkRecordingReady(ctx, database.MarkRecordingReadyParams{
			CallID: callID, SizeBytes: result.SizeBytes, DurationSeconds: result.DurationSeconds,
		})
	} else {
		_, err = s.q.MarkRecordingFailed(ctx, callID)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		// Already settled, or this call was never recorded.
		return
	}
	if err != nil {
		s.log.Error("settle call recording", "error", err, "call_id", uuidx.String(callID))
		return
	}
	s.log.Info("settled call recording", "call_id", uuidx.String(callID), "succeeded", result.Succeeded)
}

// finishRecordingFromEgress settles a recording by asking LiveKit for the egress result
// instead of waiting for the webhook. Runs when the call itself ends, which is an event
// this API always receives because the agent reports it over its own outbound connection.
func (s *Server) finishRecordingFromEgress(callID pgtype.UUID, room string) {
	if !s.egress.Configured() || room == "" {
		return
	}
	go func() {
		// The agent reports the call complete before it deletes the room, and egress only
		// stops once the room ends, so the result is never ready on the first look. Back off
		// rather than poll tightly; nothing is waiting on this.
		for _, delay := range recordingSettleDelays {
			time.Sleep(delay)
			ctx, cancel := context.WithTimeout(context.Background(), recordingStartTimeout)
			result, ok, err := s.egress.Lookup(ctx, room)
			if err != nil {
				s.log.Error("look up call recording", "error", err, "call_id", uuidx.String(callID), "room", room)
				cancel()
				return
			}
			if ok {
				s.settleRecording(ctx, callID, result)
				cancel()
				return
			}
			cancel()
		}
		// The webhook may still settle it later; until then the UI shows "still processing".
		s.log.Warn("call recording did not finish in time", "call_id", uuidx.String(callID), "room", room)
	}()
}

func validateAgentEvent(eventID, eventType, room, reason string, transcript any) map[string]string {
	fields := map[string]string{}
	if strings.TrimSpace(eventID) == "" || len(eventID) > 255 {
		fields["event_id"] = "must contain 1 to 255 characters"
	}
	if eventType != calllifecycle.EventAnswered && eventType != calllifecycle.EventHumanConfirmed && eventType != calllifecycle.EventCompleted && eventType != calllifecycle.EventFailed {
		fields["type"] = "must be answered, human_confirmed, completed, or failed"
	}
	if strings.TrimSpace(room) == "" || len(room) > 255 {
		fields["room"] = "must contain 1 to 255 characters"
	}
	if len(reason) > 1000 {
		fields["reason"] = "must not exceed 1000 characters"
	}
	if value, ok := transcript.(*struct {
		Messages []calllifecycle.TranscriptMessage `json:"messages"`
	}); ok && value != nil {
		if len(value.Messages) > 2000 {
			fields["transcript"] = "must not exceed 2000 messages"
		}
		total := 0
		for _, message := range value.Messages {
			total += len(message.Text)
			if (message.Role != "user" && message.Role != "assistant") || strings.TrimSpace(message.Text) == "" || message.TimestampMS < 0 {
				fields["transcript"] = "messages require a user or assistant role, text, and a non-negative timestamp_ms"
				break
			}
		}
		if total > 500000 {
			fields["transcript"] = "message text must not exceed 500000 characters"
		}
	}
	if len(fields) == 0 {
		return nil
	}
	return fields
}

func (s *Server) livekitWebhook(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	event, err := webhook.ReceiveWebhookEvent(r, s.livekitKeys)
	if err != nil {
		// Logged because a rejected webhook is otherwise invisible: the call still settles
		// from the agent's own reports, so the only symptom is something downstream never
		// happening — a recording stuck pending, or a dead agent's call never failing.
		s.log.Warn("rejected LiveKit webhook", "error", err, "signed", r.Header.Get("Authorization") != "")
		fail(w, 401, "invalid_webhook", "LiveKit webhook signature is invalid", nil)
		return
	}
	s.log.Info("LiveKit webhook received", "event", event.Event, "room", event.Room.GetName())
	// Egress events carry their room on the egress info rather than event.Room, and they
	// settle the recording instead of the call.
	if event.Event == webhook.EventEgressEnded {
		s.finishRecording(r.Context(), event.EgressInfo)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	callID, room, ok := webhookCall(event)
	if !ok {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if event.Event != webhook.EventRoomFinished && event.Event != webhook.EventParticipantLeft {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if event.Event == webhook.EventParticipantLeft {
		if event.Participant == nil || event.Participant.Identity != "sip-"+uuidx.String(callID) {
			w.WriteHeader(http.StatusNoContent)
			return
		}
	}
	payload, err := protojson.Marshal(event)
	if err != nil {
		fail(w, 500, "webhook_error", "could not encode webhook", nil)
		return
	}
	reason := event.Event
	if event.Participant != nil {
		reason = event.Participant.DisconnectReason.String()
	}
	externalID := event.Id
	if externalID == "" {
		externalID = fmt.Sprintf("%s:%s:%d", event.Event, room, event.CreatedAt)
	}
	_, err = s.lifecycle.Process(r.Context(), callID, calllifecycle.Event{
		Provider: "livekit", ExternalID: externalID, Type: calllifecycle.EventEnded,
		Room: room, FailureCode: "livekit_call_ended", Reason: reason, Payload: payload,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		s.log.Error("process LiveKit webhook", "error", err, "event_id", externalID, "room", room)
		fail(w, 500, "webhook_error", "could not process webhook", nil)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func webhookCall(event *livekit.WebhookEvent) (pgtype.UUID, string, bool) {
	if event == nil || event.Room == nil {
		return pgtype.UUID{}, "", false
	}
	return roomCall(event.Room.Name)
}

// roomCall recovers the call ID from a dispatcher-generated room name, rejecting any
// room this platform did not create.
func roomCall(room string) (pgtype.UUID, string, bool) {
	if !strings.HasPrefix(room, "call-") {
		return pgtype.UUID{}, "", false
	}
	id, err := uuidx.Parse(strings.TrimPrefix(room, "call-"))
	if err != nil || room != "call-"+uuidx.String(id) {
		return pgtype.UUID{}, "", false
	}
	return id, room, true
}
