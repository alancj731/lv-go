package config

import (
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	APIAddr, DatabaseURL, SupabaseURL, SupabaseAnonKey, InternalAPIToken string
	SupabaseServiceRoleKey, RecordingsBucket                             string
	// LiveKit egress writes recordings into the Supabase bucket over its
	// S3-compatible endpoint, so these credentials address Supabase, not AWS.
	RecordingsS3Endpoint, RecordingsS3Region                string
	RecordingsS3AccessKeyID, RecordingsS3SecretAccessKey    string
	CORSOrigins                                             []string
	CallRateCentsPerMinute                                  int64
	OutboxPollInterval                                      time.Duration
	OutboxBatchSize, OutboxLeaseSeconds                     int32
	AWSRegion, OutboundCallsQueueURL, OutboundCallsQueueARN string
	EventBridgeSchedulerRoleARN, EventBridgeScheduleGroup   string
	LiveKitURL, LiveKitAPIKey, LiveKitAPISecret             string
	LiveKitAgentName, LiveKitSIPOutboundTrunkID             string
	OpenRouterAPIKey                                        string
	TwilioAccountSID, TwilioAuthToken                       string
	StripeSecretKey, StripeWebhookSecret, WebAppURL         string
	DefaultCallingTemplateVoiceID                           string
	CallDispatcherWaitSeconds, CallDispatchReclaimSeconds   int32
}

func Load() (Config, error) {
	supabaseURL := strings.TrimRight(os.Getenv("SUPABASE_URL"), "/")
	if supabaseURL == "" {
		if projectRef := strings.TrimSpace(os.Getenv("SUPABASE_PROJECT_REF")); validProjectRef(projectRef) {
			supabaseURL = "https://" + projectRef + ".supabase.co"
		}
	}
	c := Config{
		APIAddr: env("API_ADDR", ":8080"), DatabaseURL: os.Getenv("DATABASE_URL"),
		SupabaseURL:     supabaseURL,
		SupabaseAnonKey: os.Getenv("SUPABASE_ANON_KEY"), InternalAPIToken: os.Getenv("INTERNAL_API_TOKEN"),
		SupabaseServiceRoleKey: os.Getenv("SUPABASE_SERVICE_ROLE_KEY"), RecordingsBucket: env("RECORDINGS_BUCKET", "call-recordings"),
		RecordingsS3Endpoint:        strings.TrimRight(strings.TrimSpace(os.Getenv("RECORDINGS_S3_ENDPOINT")), "/"),
		RecordingsS3Region:          env("RECORDINGS_S3_REGION", "us-east-1"),
		RecordingsS3AccessKeyID:     os.Getenv("RECORDINGS_S3_ACCESS_KEY_ID"),
		RecordingsS3SecretAccessKey: os.Getenv("RECORDINGS_S3_SECRET_ACCESS_KEY"),
		CORSOrigins:                 split(os.Getenv("CORS_ALLOWED_ORIGINS")), OutboxPollInterval: 2 * time.Second,
		OutboxBatchSize: 20, OutboxLeaseSeconds: 60,
		AWSRegion: env("AWS_REGION", "us-east-1"), OutboundCallsQueueURL: os.Getenv("OUTBOUND_CALLS_QUEUE_URL"),
		OutboundCallsQueueARN:       os.Getenv("OUTBOUND_CALLS_QUEUE_ARN"),
		EventBridgeSchedulerRoleARN: os.Getenv("EVENTBRIDGE_SCHEDULER_ROLE_ARN"),
		EventBridgeScheduleGroup:    env("EVENTBRIDGE_SCHEDULE_GROUP", "default"),
		LiveKitURL:                  os.Getenv("LIVEKIT_URL"), LiveKitAPIKey: os.Getenv("LIVEKIT_API_KEY"),
		LiveKitAPISecret: os.Getenv("LIVEKIT_API_SECRET"), LiveKitAgentName: env("LIVEKIT_AGENT_NAME", "outbound-calling-agent"),
		LiveKitSIPOutboundTrunkID: os.Getenv("LIVEKIT_SIP_OUTBOUND_TRUNK_ID"),
		OpenRouterAPIKey:          os.Getenv("OPENROUTER_API_KEY"),
		TwilioAccountSID:          os.Getenv("TWILIO_ACCOUNT_SID"), TwilioAuthToken: os.Getenv("TWILIO_AUTH_TOKEN"),
		StripeSecretKey: os.Getenv("STRIPE_SECRET_KEY"), StripeWebhookSecret: os.Getenv("STRIPE_WEBHOOK_SECRET"),
		WebAppURL:                     env("WEB_APP_URL", "http://localhost:3000"),
		DefaultCallingTemplateVoiceID: os.Getenv("DEFAULT_CALLING_TEMPLATE_VOICE_ID"),
		CallDispatcherWaitSeconds:     20, CallDispatchReclaimSeconds: 90,
	}
	var err error
	if c.CallRateCentsPerMinute, err = int64env("CALL_RATE_CENTS_PER_MINUTE", 0); err != nil {
		return c, err
	}
	if v := os.Getenv("OUTBOX_POLL_INTERVAL"); v != "" {
		c.OutboxPollInterval, err = time.ParseDuration(v)
		if err != nil {
			return c, fmt.Errorf("OUTBOX_POLL_INTERVAL: %w", err)
		}
	}
	if v, e := int64env("OUTBOX_BATCH_SIZE", 20); e != nil {
		return c, e
	} else {
		c.OutboxBatchSize = int32(v)
	}
	if v, e := int64env("OUTBOX_LEASE_SECONDS", 60); e != nil {
		return c, e
	} else {
		c.OutboxLeaseSeconds = int32(v)
	}
	if v, e := int64env("CALL_DISPATCHER_WAIT_SECONDS", 20); e != nil {
		return c, e
	} else {
		c.CallDispatcherWaitSeconds = int32(v)
	}
	if v, e := int64env("CALL_DISPATCH_RECLAIM_SECONDS", 90); e != nil {
		return c, e
	} else {
		c.CallDispatchReclaimSeconds = int32(v)
	}
	if strings.TrimSpace(c.DatabaseURL) == "" {
		return c, fmt.Errorf("DATABASE_URL is required")
	}
	if c.OutboxBatchSize <= 0 || c.OutboxLeaseSeconds <= 0 {
		return c, fmt.Errorf("outbox limits must be positive")
	}
	if c.CallDispatcherWaitSeconds < 0 || c.CallDispatcherWaitSeconds > 20 || c.CallDispatchReclaimSeconds <= 0 {
		return c, fmt.Errorf("dispatcher limits are invalid")
	}
	return c, nil
}

func (c Config) ValidateAPI() error {
	for name, value := range map[string]string{
		"SUPABASE_URL": c.SupabaseURL, "SUPABASE_ANON_KEY": c.SupabaseAnonKey,
		"INTERNAL_API_TOKEN": c.InternalAPIToken, "LIVEKIT_API_KEY": c.LiveKitAPIKey,
		"LIVEKIT_API_SECRET": c.LiveKitAPISecret,
		"OPENROUTER_API_KEY": c.OpenRouterAPIKey,
		"STRIPE_SECRET_KEY":  c.StripeSecretKey, "STRIPE_WEBHOOK_SECRET": c.StripeWebhookSecret,
		"WEB_APP_URL": c.WebAppURL,
		// The agent asks the API to place the outbound leg, so the API needs the trunk.
		"LIVEKIT_URL": c.LiveKitURL, "LIVEKIT_SIP_OUTBOUND_TRUNK_ID": c.LiveKitSIPOutboundTrunkID,
	} {
		if strings.TrimSpace(value) == "" || (name == "INTERNAL_API_TOKEN" && value == "replace-me") {
			return fmt.Errorf("%s is required", name)
		}
	}
	if c.CallRateCentsPerMinute <= 0 {
		return fmt.Errorf("CALL_RATE_CENTS_PER_MINUTE must be positive")
	}
	webURL, err := url.Parse(c.WebAppURL)
	if err != nil || (webURL.Scheme != "http" && webURL.Scheme != "https") || webURL.Host == "" {
		return fmt.Errorf("WEB_APP_URL must be an absolute HTTP(S) URL")
	}
	return nil
}

func (c Config) ValidateOutbox() error {
	return require(map[string]string{
		"AWS_REGION":                     c.AWSRegion,
		"OUTBOUND_CALLS_QUEUE_URL":       c.OutboundCallsQueueURL,
		"OUTBOUND_CALLS_QUEUE_ARN":       c.OutboundCallsQueueARN,
		"EVENTBRIDGE_SCHEDULER_ROLE_ARN": c.EventBridgeSchedulerRoleARN,
		"EVENTBRIDGE_SCHEDULE_GROUP":     c.EventBridgeScheduleGroup,
	})
}

func (c Config) ValidateDispatcher() error {
	return require(map[string]string{
		"AWS_REGION":                    c.AWSRegion,
		"OUTBOUND_CALLS_QUEUE_URL":      c.OutboundCallsQueueURL,
		"LIVEKIT_URL":                   c.LiveKitURL,
		"LIVEKIT_API_KEY":               c.LiveKitAPIKey,
		"LIVEKIT_API_SECRET":            c.LiveKitAPISecret,
		"LIVEKIT_AGENT_NAME":            c.LiveKitAgentName,
		"LIVEKIT_SIP_OUTBOUND_TRUNK_ID": c.LiveKitSIPOutboundTrunkID,
	})
}

func require(values map[string]string) error {
	for name, value := range values {
		if strings.TrimSpace(value) == "" {
			return fmt.Errorf("%s is required", name)
		}
	}
	return nil
}

func validProjectRef(value string) bool {
	if value == "" {
		return false
	}
	for _, r := range value {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') {
			return false
		}
	}
	return true
}

func env(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}
func split(v string) []string {
	var out []string
	for _, s := range strings.Split(v, ",") {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}
func int64env(k string, d int64) (int64, error) {
	v := os.Getenv(k)
	if v == "" {
		return d, nil
	}
	n, e := strconv.ParseInt(v, 10, 64)
	if e != nil {
		return 0, fmt.Errorf("%s must be an integer", k)
	}
	return n, nil
}
