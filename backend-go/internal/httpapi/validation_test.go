package httpapi

import (
	"encoding/json"
	"testing"
)

func TestValidateCallDestination(t *testing.T) {
	base := callInput{AgentID: "123e4567-e89b-42d3-a456-426614174000", CallerProfileID: "123e4567-e89b-42d3-a456-426614174001", ToPhoneE164: "+12045551234"}
	if f := validateCall(base); f != nil {
		t.Fatalf("valid input rejected: %v", f)
	}
	base.ContactID = "123e4567-e89b-42d3-a456-426614174003"
	if f := validateCall(base); f == nil {
		t.Fatal("two destinations accepted")
	}
}

func TestNormalizePhoneSearch(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    string
		wantNil bool
		wantErr bool
	}{
		{name: "blank", input: "  ", wantNil: true},
		{name: "formatted", input: "+1 (204) 555-1234", want: "12045551234"},
		// This prefix must remain partial so the SQL LIKE search can match +12048087563.
		{name: "partial", input: "204808", want: "204808"},
		{name: "no digits", input: "not a phone", wantErr: true},
		{name: "too long", input: "+1234567890123456", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := normalizePhoneSearch(tt.input)
			if (err != nil) != tt.wantErr {
				t.Fatalf("error=%v wantErr=%v", err, tt.wantErr)
			}
			if tt.wantNil {
				if got != nil {
					t.Fatalf("got %q, want nil", *got)
				}
				return
			}
			if !tt.wantErr && (got == nil || *got != tt.want) {
				t.Fatalf("got %v, want %q", got, tt.want)
			}
		})
	}
}
func TestProviderConfigRejectsSecrets(t *testing.T) {
	v := versionInput{SystemPrompt: "hello", LLMProvider: "openai", LLMModel: "model", STTProvider: "deepgram", STTModel: "model", TTSProvider: "elevenlabs", TTSModel: "model", DefaultVoiceID: "123e4567-e89b-42d3-a456-426614174000", ProviderConfig: json.RawMessage(`{"api_key":"secret"}`)}
	if f := normalizeVersion(&v); f == nil || f["provider_config"] == "" {
		t.Fatal("secret configuration accepted")
	}
}

func TestNormalizeVersionAllowsEmptyReusablePrompt(t *testing.T) {
	v := versionInput{
		SystemPrompt: "   ", LLMProvider: "openrouter", LLMModel: "model",
		STTProvider: "deepgram", STTModel: "model", TTSProvider: "elevenlabs",
		TTSModel: "model", DefaultVoiceID: "123e4567-e89b-42d3-a456-426614174000",
		ProviderConfig: json.RawMessage(`{}`),
	}
	if fields := normalizeVersion(&v); fields != nil {
		t.Fatalf("empty reusable prompt rejected: %v", fields)
	}
	if v.SystemPrompt != "" {
		t.Fatalf("blank reusable prompt was not normalized: %q", v.SystemPrompt)
	}
}
func TestFingerprintStable(t *testing.T) {
	v := callInput{AgentID: "a", ToPhoneE164: "+12045551234"}
	if fingerprint(v) != fingerprint(v) {
		t.Fatal("fingerprint is unstable")
	}
	v.Instructions = "different"
	if fingerprint(v) == fingerprint(callInput{AgentID: "a", ToPhoneE164: "+12045551234"}) {
		t.Fatal("different requests shared a fingerprint")
	}
}

func TestValidatePlatformSettings(t *testing.T) {
	if fields := validatePlatformSettings("openrouter", "openai/gpt-4.1-mini", "openai/gpt-4.1", "nova-3", "eleven_flash_v2_5", 900, 120, 3600); fields != nil {
		t.Fatalf("valid settings rejected: %#v", fields)
	}

	fields := validatePlatformSettings("other-provider", "voice-model", "analyze-model", "bad model", "also bad", 20, 30, 59)
	for _, name := range []string{"llm_provider", "voice_llm_model", "analyze_llm_model", "stt_model", "tts_model", "max_call_seconds", "max_hold_seconds", "recording_url_ttl_seconds"} {
		if fields[name] == "" {
			t.Fatalf("expected %s validation error, got %#v", name, fields)
		}
	}
}

func TestPlatformSettingsPatchRequiresAField(t *testing.T) {
	if !(platformSettingsInput{}).empty() {
		t.Fatal("empty settings patch was accepted")
	}
	model := "deepseek/deepseek-chat"
	if (platformSettingsInput{AnalyzeLLMModel: &model}).empty() {
		t.Fatal("non-empty settings patch was rejected")
	}
}

func TestCallReservationUsesGlobalMaximum(t *testing.T) {
	minutes, cents, snapshot := callReservation(601, 25)
	if minutes != 11 || cents != 275 {
		t.Fatalf("minutes=%d cents=%d", minutes, cents)
	}
	var decoded struct {
		MaxCallSeconds  int32 `json:"max_call_seconds"`
		ReservedMinutes int64 `json:"reserved_minutes"`
	}
	if err := json.Unmarshal(snapshot, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.MaxCallSeconds != 601 || decoded.ReservedMinutes != 11 {
		t.Fatalf("unexpected snapshot: %+v", decoded)
	}
	rate, err := reservationRate(snapshot)
	if err != nil || rate != 25 {
		t.Fatalf("rate=%d error=%v", rate, err)
	}
}
