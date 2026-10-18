package config

import "testing"

func validEnv(t *testing.T) {
	t.Helper()
	t.Setenv("DATABASE_URL", "postgres://test")
	t.Setenv("SUPABASE_URL", "http://localhost:54321")
	t.Setenv("SUPABASE_ANON_KEY", "anon")
	t.Setenv("INTERNAL_API_TOKEN", "long-test-token")
	t.Setenv("CALL_RATE_CENTS_PER_MINUTE", "25")
	t.Setenv("LIVEKIT_API_KEY", "key")
	t.Setenv("LIVEKIT_API_SECRET", "secret")
	// The API places the outbound leg on the agent's behalf, so it needs LiveKit and the trunk.
	t.Setenv("LIVEKIT_URL", "wss://test.livekit.cloud")
	t.Setenv("LIVEKIT_SIP_OUTBOUND_TRUNK_ID", "ST_test")
	t.Setenv("OPENROUTER_API_KEY", "openrouter-key")
	t.Setenv("STRIPE_SECRET_KEY", "sk_test_example")
	t.Setenv("STRIPE_WEBHOOK_SECRET", "whsec_example")
	t.Setenv("WEB_APP_URL", "http://localhost:3000")
}

func TestValidateAPIRequiresOutboundTrunk(t *testing.T) {
	validEnv(t)
	t.Setenv("LIVEKIT_SIP_OUTBOUND_TRUNK_ID", "")
	c, e := Load()
	if e != nil {
		t.Fatal(e)
	}
	if e = c.ValidateAPI(); e == nil {
		t.Fatal("expected the API to reject a missing outbound trunk")
	}
}
func TestLoad(t *testing.T) {
	validEnv(t)
	t.Setenv("CORS_ALLOWED_ORIGINS", "http://localhost:3000, https://example.com")
	c, e := Load()
	if e != nil {
		t.Fatal(e)
	}
	if e = c.ValidateAPI(); e != nil {
		t.Fatal(e)
	}
	if c.CallRateCentsPerMinute != 25 || len(c.CORSOrigins) != 2 {
		t.Fatalf("unexpected config: %+v", c)
	}
	// No env override, so the restaurant template voice is chosen by name ("Elise") rather
	// than pinned to a provider voice ID.
	if c.DefaultCallingTemplateVoiceID != "" {
		t.Fatalf("unexpected default calling template voice: %q", c.DefaultCallingTemplateVoiceID)
	}
	t.Setenv("DEFAULT_CALLING_TEMPLATE_VOICE_ID", "voice-override")
	if override, e := Load(); e != nil || override.DefaultCallingTemplateVoiceID != "voice-override" {
		t.Fatalf("env override not applied: %q err=%v", override.DefaultCallingTemplateVoiceID, e)
	}
}
func TestLoadRejectsMissingRate(t *testing.T) {
	validEnv(t)
	t.Setenv("CALL_RATE_CENTS_PER_MINUTE", "0")
	c, e := Load()
	if e != nil {
		t.Fatal(e)
	}
	if e = c.ValidateAPI(); e == nil {
		t.Fatal("expected error")
	}
}

func TestValidateAPIRequiresOpenRouterKey(t *testing.T) {
	validEnv(t)
	t.Setenv("OPENROUTER_API_KEY", "")
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if err = c.ValidateAPI(); err == nil {
		t.Fatal("expected the API to reject a missing OpenRouter key")
	}
}

func TestValidateAPIRejectsInvalidWebAppURL(t *testing.T) {
	validEnv(t)
	t.Setenv("WEB_APP_URL", "javascript:alert(1)")
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if err = c.ValidateAPI(); err == nil {
		t.Fatal("expected the API to reject an invalid web app URL")
	}
}

func TestLoadDerivesSupabaseURLFromProjectRef(t *testing.T) {
	validEnv(t)
	t.Setenv("SUPABASE_URL", "")
	t.Setenv("SUPABASE_PROJECT_REF", "project123")
	c, e := Load()
	if e != nil {
		t.Fatal(e)
	}
	if c.SupabaseURL != "https://project123.supabase.co" {
		t.Fatalf("unexpected Supabase URL: %q", c.SupabaseURL)
	}
}

func TestLoadRejectsInvalidSupabaseProjectRefFallback(t *testing.T) {
	validEnv(t)
	t.Setenv("SUPABASE_URL", "")
	t.Setenv("SUPABASE_PROJECT_REF", "not/a/ref")
	c, e := Load()
	if e != nil {
		t.Fatal(e)
	}
	if e = c.ValidateAPI(); e == nil {
		t.Fatal("expected error")
	}
}

func TestValidateDispatcher(t *testing.T) {
	validEnv(t)
	t.Setenv("AWS_REGION", "ca-central-1")
	t.Setenv("OUTBOUND_CALLS_QUEUE_URL", "https://sqs.ca-central-1.amazonaws.com/123/outbound")
	t.Setenv("LIVEKIT_URL", "wss://example.livekit.cloud")
	t.Setenv("LIVEKIT_API_KEY", "key")
	t.Setenv("LIVEKIT_API_SECRET", "secret")
	t.Setenv("LIVEKIT_AGENT_NAME", "agent")
	t.Setenv("LIVEKIT_SIP_OUTBOUND_TRUNK_ID", "trunk")
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if err = c.ValidateDispatcher(); err != nil {
		t.Fatal(err)
	}
}

func TestValidateOutboxRequiresQueue(t *testing.T) {
	validEnv(t)
	t.Setenv("OUTBOUND_CALLS_QUEUE_URL", "")
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if err = c.ValidateOutbox(); err == nil {
		t.Fatal("expected error")
	}
}

func TestValidateOutboxSchedulerConfiguration(t *testing.T) {
	validEnv(t)
	t.Setenv("AWS_REGION", "ca-central-1")
	t.Setenv("OUTBOUND_CALLS_QUEUE_URL", "https://sqs.ca-central-1.amazonaws.com/123/outbound")
	t.Setenv("OUTBOUND_CALLS_QUEUE_ARN", "arn:aws:sqs:ca-central-1:123:outbound")
	t.Setenv("EVENTBRIDGE_SCHEDULER_ROLE_ARN", "arn:aws:iam::123:role/eventbridge-scheduler")
	t.Setenv("EVENTBRIDGE_SCHEDULE_GROUP", "calls")
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if err = c.ValidateOutbox(); err != nil {
		t.Fatal(err)
	}
	if c.EventBridgeScheduleGroup != "calls" {
		t.Fatalf("unexpected schedule group %q", c.EventBridgeScheduleGroup)
	}
}
