package httpapi

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/alancj731/lv-go/backend-go/internal/calllifecycle"
	database "github.com/alancj731/lv-go/backend-go/internal/database/generated"
	"github.com/alancj731/lv-go/backend-go/internal/uuidx"
	lkauth "github.com/livekit/protocol/auth"
	"github.com/livekit/protocol/livekit"
	"github.com/livekit/protocol/utils/protojson"
	"github.com/livekit/protocol/webhook"
)

func TestBuildCallContextFiltersSnapshots(t *testing.T) {
	callID, _ := uuidx.Parse("11111111-1111-4111-8111-111111111111")
	versionID, _ := uuidx.Parse("22222222-2222-4222-8222-222222222222")
	firstMessage := "Hello"
	row := database.GetCallForDispatchRow{
		ID: callID, AgentVersionID: versionID, ToPhoneE164: "+12045550101", FromPhoneE164: "+12045550102",
		CallerContextFields: []string{"preferred_name", "email", "date_of_birth"},
		CallerSnapshot:      []byte(`{"id":"private","user_id":"private","display_name":"Alan","email":"alan@example.com","business_name":"Hidden"}`),
		ContactSnapshot:     []byte(`{"id":"private","user_id":"private","kind":"business","display_name":"Clinic","phone_e164":"+12045550101","do_not_call_reason":"private"}`),
		VoiceSnapshot:       []byte(`{"provider_voice_id":"voice-123","user_id":"private"}`), ProviderConfig: []byte(`{"temperature":0.2}`),
		SystemPrompt: "Be helpful", FirstMessage: &firstMessage, Language: "en", MaxCallSeconds: 900,
		MaxHoldSeconds: 300, LlmProvider: "openrouter", LlmModel: "openai/gpt-4.1-mini",
		SttProvider: "deepgram", SttModel: "nova-3", TtsProvider: "elevenlabs", TtsModel: "eleven_flash_v2_5",
	}

	got, err := buildCallContext(row)
	if err != nil {
		t.Fatal(err)
	}
	if got.SIPParticipantIdentity != "sip-11111111-1111-4111-8111-111111111111" || got.TTS.VoiceID != "voice-123" {
		t.Fatalf("unexpected identity or voice: %+v", got)
	}
	if got.LLM.Provider != "openrouter" || got.LLM.Model != "openai/gpt-4.1-mini" || got.Agent.MaxCallSeconds != 900 || got.Agent.MaxHoldSeconds != 300 {
		t.Fatalf("runtime settings were not included: %+v", got)
	}
	if got.STT.Provider != "deepgram" || got.STT.Model != "nova-3" || got.TTS.Provider != "elevenlabs" || got.TTS.Model != "eleven_flash_v2_5" {
		t.Fatalf("speech settings were not included: %+v", got)
	}
	if len(got.Call.CallerContext) != 2 || got.Call.CallerContext["preferred_name"] != "Alan" || got.Call.CallerContext["email"] != "alan@example.com" {
		t.Fatalf("unexpected caller context: %#v", got.Call.CallerContext)
	}
	encoded, _ := json.Marshal(got)
	for _, private := range []string{"user_id", "do_not_call_reason", "Hidden", "private"} {
		if bytes.Contains(encoded, []byte(private)) {
			t.Fatalf("response leaked %q: %s", private, encoded)
		}
	}
}

func TestWebhookCallRequiresDeterministicRoom(t *testing.T) {
	event := &livekit.WebhookEvent{Room: &livekit.Room{Name: "call-11111111-1111-4111-8111-111111111111"}}
	id, room, ok := webhookCall(event)
	if !ok || uuidx.String(id) != "11111111-1111-4111-8111-111111111111" || room != event.Room.Name {
		t.Fatalf("unexpected webhook call parse: %v %q %v", id, room, ok)
	}
	event.Room.Name = "other-11111111-1111-4111-8111-111111111111"
	if _, _, ok = webhookCall(event); ok {
		t.Fatal("expected unrelated room to be ignored")
	}
}

// Egress webhooks carry their room on the egress info rather than event.Room, so
// roomCall is what decides whether a recording event may touch a call at all.
func TestRoomCallRejectsForeignRooms(t *testing.T) {
	id, room, ok := roomCall("call-11111111-1111-4111-8111-111111111111")
	if !ok || uuidx.String(id) != "11111111-1111-4111-8111-111111111111" || room != "call-11111111-1111-4111-8111-111111111111" {
		t.Fatalf("unexpected parse: %v %q %v", id, room, ok)
	}
	for _, name := range []string{
		"",
		"call-",
		"call-not-a-uuid",
		"lobby-11111111-1111-4111-8111-111111111111",
		// A non-canonical spelling would let the same call be addressed two ways.
		"call-11111111111141118111111111111111",
		"call-11111111-1111-4111-8111-111111111111-extra",
	} {
		if _, _, ok := roomCall(name); ok {
			t.Fatalf("accepted room %q", name)
		}
	}
}

func TestLiveKitWebhookSignatureVerification(t *testing.T) {
	const key, secret = "test-key", "test-secret"
	body, err := protojson.Marshal(&livekit.WebhookEvent{Id: "event-1", Event: webhook.EventRoomFinished})
	if err != nil {
		t.Fatal(err)
	}
	hash := sha256.Sum256(body)
	token, err := lkauth.NewAccessToken(key, secret).SetSha256(base64.StdEncoding.EncodeToString(hash[:])).ToJWT()
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest("POST", "/webhooks/livekit", bytes.NewReader(body))
	request.Header.Set("Authorization", token)
	decoded, err := webhook.ReceiveWebhookEvent(request, lkauth.NewSimpleKeyProvider(key, secret))
	if err != nil || decoded.Id != "event-1" {
		t.Fatalf("verification failed: event=%v err=%v", decoded, err)
	}
}

func TestValidateAgentEventRejectsInvalidTranscript(t *testing.T) {
	transcript := &struct {
		Messages []calllifecycle.TranscriptMessage `json:"messages"`
	}{Messages: []calllifecycle.TranscriptMessage{{Role: "system", Text: "not allowed", TimestampMS: 0}}}
	fields := validateAgentEvent("event-1", "completed", "call-id", "", transcript)
	if fields["transcript"] == "" {
		t.Fatalf("expected transcript error, got %#v", fields)
	}
}

func TestValidateAgentEventAcceptsHumanConfirmation(t *testing.T) {
	if fields := validateAgentEvent("call:human-confirmed", calllifecycle.EventHumanConfirmed, "call-id", "", nil); fields != nil {
		t.Fatalf("human confirmation rejected: %#v", fields)
	}
}
