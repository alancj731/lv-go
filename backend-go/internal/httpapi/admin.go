package httpapi

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/alancj731/lv-go/backend-go/internal/database/generated"
	"github.com/alancj731/lv-go/backend-go/internal/uuidx"
	"github.com/jackc/pgx/v5/pgtype"
)

type voiceInput struct {
	ProviderVoiceID  string          `json:"provider_voice_id"`
	DisplayName      string          `json:"display_name"`
	Description      string          `json:"description"`
	SupportedLocales []string        `json:"supported_locales"`
	StyleTags        []string        `json:"style_tags"`
	PreviewURL       string          `json:"preview_url"`
	CompatibleModels []string        `json:"compatible_models"`
	Capabilities     json.RawMessage `json:"capabilities"`
}
type phoneRegistrationInput struct {
	Carrier         string          `json:"carrier"`
	CarrierNumberID string          `json:"carrier_number_id"`
	PhoneE164       string          `json:"phone_e164"`
	Label           string          `json:"label"`
	Status          string          `json:"status"`
	Capabilities    json.RawMessage `json:"capabilities"`
	VerifiedAt      *time.Time      `json:"verified_at"`
}

func (s *Server) syncVoices(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Provider string       `json:"provider"`
		Voices   []voiceInput `json:"voices"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	if in.Provider == "" {
		fail(w, 422, "validation_error", "provider is required", nil)
		return
	}
	started := time.Now()
	tx, e := s.pool.Begin(r.Context())
	if e != nil {
		dbFail(w, e)
		return
	}
	defer tx.Rollback(r.Context())
	q := database.New(tx)
	out := make([]database.Voice, 0, len(in.Voices))
	for _, x := range in.Voices {
		if x.ProviderVoiceID == "" || x.DisplayName == "" {
			fail(w, 422, "validation_error", "voice identifiers and names are required", nil)
			return
		}
		if len(x.Capabilities) == 0 {
			x.Capabilities = json.RawMessage(`{}`)
		}
		var obj map[string]any
		if json.Unmarshal(x.Capabilities, &obj) != nil {
			fail(w, 422, "validation_error", "capabilities must be an object", nil)
			return
		}
		id, _ := uuidx.New()
		v, e := q.UpsertVoice(r.Context(), database.UpsertVoiceParams{ID: id, Provider: in.Provider, ProviderVoiceID: x.ProviderVoiceID, DisplayName: x.DisplayName, Description: optional(x.Description), SupportedLocales: x.SupportedLocales, StyleTags: x.StyleTags, PreviewUrl: optional(x.PreviewURL), CompatibleModels: x.CompatibleModels, Capabilities: x.Capabilities})
		if e != nil {
			dbFail(w, e)
			return
		}
		out = append(out, v)
	}
	if e = q.DeactivateStaleVoices(r.Context(), database.DeactivateStaleVoicesParams{Provider: in.Provider, SyncStartedAt: pgtype.Timestamptz{Time: started, Valid: true}}); e != nil {
		dbFail(w, e)
		return
	}
	if e = tx.Commit(r.Context()); e != nil {
		dbFail(w, e)
		return
	}
	writeJSON(w, 200, map[string]any{"items": out})
}
func (s *Server) registerPhone(w http.ResponseWriter, r *http.Request) {
	var in struct {
		UserID string `json:"user_id"`
		phoneRegistrationInput
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	uid, e := uuidx.Parse(in.UserID)
	if e != nil {
		fail(w, 422, "validation_error", "phone registration is invalid", nil)
		return
	}
	s.createPhoneNumber(w, r, uid, in.phoneRegistrationInput)
}
func (s *Server) adminRegisterPhone(w http.ResponseWriter, r *http.Request) {
	var in phoneRegistrationInput
	if !decodeJSON(w, r, &in) {
		return
	}
	in.Status = "active"
	if in.VerifiedAt == nil {
		now := time.Now()
		in.VerifiedAt = &now
	}
	s.createPhoneNumber(w, r, userID(r), in)
}
func (s *Server) syncTwilioPhone(w http.ResponseWriter, r *http.Request) {
	number, err := s.twilio.firstVoiceNumber(r.Context())
	if err != nil {
		fail(w, http.StatusServiceUnavailable, "phone_discovery_unavailable", err.Error(), nil)
		return
	}
	current, err := s.q.ListPhoneNumbers(r.Context(), userID(r))
	if err != nil {
		dbFail(w, err)
		return
	}
	for _, phone := range current {
		if phone.Carrier == "twilio" && phone.CarrierNumberID == number.SID {
			writeJSON(w, http.StatusOK, phone)
			return
		}
	}
	now := time.Now()
	s.createPhoneNumber(w, r, userID(r), phoneRegistrationInput{
		Carrier: "twilio", CarrierNumberID: number.SID, PhoneE164: number.PhoneNumber,
		Label: number.FriendlyName, Status: "active", VerifiedAt: &now,
	})
}
func (s *Server) createPhoneNumber(w http.ResponseWriter, r *http.Request, uid pgtype.UUID, in phoneRegistrationInput) {
	if message := normalizePhoneRegistration(&in); message != "" {
		fail(w, 422, "validation_error", message, nil)
		return
	}
	id, _ := uuidx.New()
	v, e := s.q.CreatePhoneNumber(r.Context(), database.CreatePhoneNumberParams{ID: id, UserID: uid, Carrier: in.Carrier, CarrierNumberID: in.CarrierNumberID, PhoneE164: in.PhoneE164, Label: optional(in.Label), Status: in.Status, Capabilities: in.Capabilities, VerifiedAt: nullableTime(in.VerifiedAt)})
	if e != nil {
		dbFail(w, e)
		return
	}
	writeJSON(w, 201, v)
}
func normalizePhoneRegistration(in *phoneRegistrationInput) string {
	if !validPhone(in.PhoneE164) || strings.TrimSpace(in.Carrier) == "" || strings.TrimSpace(in.CarrierNumberID) == "" {
		return "phone registration is invalid"
	}
	if in.Status == "" {
		in.Status = "pending"
	}
	if in.Status != "pending" && in.Status != "active" && in.Status != "suspended" {
		return "phone status is invalid"
	}
	if len(in.Capabilities) == 0 {
		in.Capabilities = json.RawMessage(`{"outbound":true,"voice":true}`)
	}
	var capabilities map[string]any
	if json.Unmarshal(in.Capabilities, &capabilities) != nil {
		return "capabilities must be an object"
	}
	return ""
}
func (s *Server) updatePhoneStatus(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r)
	if !ok {
		return
	}
	var in struct {
		UserID       string          `json:"user_id"`
		Status       string          `json:"status"`
		Capabilities json.RawMessage `json:"capabilities"`
		VerifiedAt   *time.Time      `json:"verified_at"`
		ArchivedAt   *time.Time      `json:"archived_at"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	uid, e := uuidx.Parse(in.UserID)
	if e != nil {
		fail(w, 422, "validation_error", "user_id must be a UUID", nil)
		return
	}
	if len(in.Capabilities) == 0 {
		in.Capabilities = json.RawMessage(`{}`)
	}
	v, e := s.q.UpdatePhoneNumberStatus(r.Context(), database.UpdatePhoneNumberStatusParams{Status: in.Status, Capabilities: in.Capabilities, VerifiedAt: nullableTime(in.VerifiedAt), ArchivedAt: nullableTime(in.ArchivedAt), ID: id, UserID: uid})
	if e != nil {
		dbFail(w, e)
		return
	}
	writeJSON(w, 200, v)
}
func (s *Server) createCoupon(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Code                string     `json:"code"`
		Name                string     `json:"name"`
		Description         string     `json:"description"`
		RedemptionMode      string     `json:"redemption_mode"`
		Eligibility         string     `json:"eligibility"`
		CreditAmountCents   int64      `json:"credit_amount_cents"`
		StartsAt            time.Time  `json:"starts_at"`
		EndsAt              *time.Time `json:"ends_at"`
		MaxTotalRedemptions *int32     `json:"max_total_redemptions"`
		Status              string     `json:"status"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	if in.Name == "" || in.CreditAmountCents <= 0 || (in.RedemptionMode != "code" && in.RedemptionMode != "automatic") || (in.RedemptionMode == "code" && strings.TrimSpace(in.Code) == "") {
		fail(w, 422, "validation_error", "coupon is invalid", nil)
		return
	}
	if in.Eligibility != "new_user" && in.Eligibility != "all_users" {
		fail(w, 422, "validation_error", "eligibility is invalid", nil)
		return
	}
	if in.Status == "" {
		in.Status = "active"
	}
	id, _ := uuidx.New()
	v, e := s.q.CreateCoupon(r.Context(), database.CreateCouponParams{ID: id, Code: optional(in.Code), Name: in.Name, Description: optional(in.Description), RedemptionMode: in.RedemptionMode, Eligibility: in.Eligibility, CreditAmountCents: in.CreditAmountCents, StartsAt: pgtype.Timestamptz{Time: in.StartsAt, Valid: true}, EndsAt: nullableTime(in.EndsAt), MaxTotalRedemptions: in.MaxTotalRedemptions, Status: in.Status})
	if e != nil {
		dbFail(w, e)
		return
	}
	writeJSON(w, 201, v)
}
func (s *Server) updateCouponStatus(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r)
	if !ok {
		return
	}
	var in struct {
		Status string `json:"status"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	v, e := s.q.UpdateCouponStatus(r.Context(), database.UpdateCouponStatusParams{ID: id, Status: in.Status})
	if e != nil {
		dbFail(w, e)
		return
	}
	writeJSON(w, 200, v)
}
func (s *Server) internalCallContext(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r)
	if !ok {
		return
	}
	v, e := s.q.GetCallForDispatch(r.Context(), id)
	if e != nil {
		dbFail(w, e)
		return
	}
	context, e := buildCallContext(v)
	if e != nil {
		s.log.Error("build agent call context", "error", e, "call_id", uuidx.String(id))
		fail(w, 500, "invalid_call_context", "call context is invalid", nil)
		return
	}
	writeJSON(w, 200, context)
}

// Bounds mirror the platform_settings check constraint so an invalid value is a 422 with a
// readable message rather than a database error.
const (
	minRecordingTTLSeconds = 60
	maxRecordingTTLSeconds = 7776000
	minGlobalCallSeconds   = 30
	maxGlobalCallSeconds   = 14400
)

var supportedLLMProviders = map[string]bool{
	"openrouter": true,
}

var openRouterModelPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._~-]*/[a-z0-9][a-z0-9._~:-]*$`)

// STT and TTS models are plain Deepgram and ElevenLabs model names such as "nova-3" or
// "eleven_flash_v2_5", not OpenRouter vendor/model slugs, so they allow underscores and
// have no vendor-prefix segment.
var speechModelPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.~-]*$`)

type platformSettingsInput struct {
	RecordingURLTTLSeconds *int32  `json:"recording_url_ttl_seconds"`
	LLMProvider            *string `json:"llm_provider"`
	VoiceLLMModel          *string `json:"voice_llm_model"`
	AnalyzeLLMModel        *string `json:"analyze_llm_model"`
	STTModel               *string `json:"stt_model"`
	TTSModel               *string `json:"tts_model"`
	MaxCallSeconds         *int32  `json:"max_call_seconds"`
	MaxHoldSeconds         *int32  `json:"max_hold_seconds"`
}

func (in platformSettingsInput) empty() bool {
	return in.RecordingURLTTLSeconds == nil && in.LLMProvider == nil &&
		in.VoiceLLMModel == nil && in.AnalyzeLLMModel == nil &&
		in.STTModel == nil && in.TTSModel == nil &&
		in.MaxCallSeconds == nil && in.MaxHoldSeconds == nil
}

func validatePlatformSettings(provider, voiceModel, analyzeModel, sttModel, ttsModel string, maxCall, maxHold, recordingTTL int32) map[string]string {
	fields := map[string]string{}
	if !supportedLLMProviders[provider] {
		fields["llm_provider"] = "is unsupported"
	}
	for name, model := range map[string]string{
		"voice_llm_model": voiceModel, "analyze_llm_model": analyzeModel,
	} {
		if len(model) < 3 || len(model) > 200 || !openRouterModelPattern.MatchString(model) {
			fields[name] = "must be a model name or an OpenRouter vendor/model ID"
		}
	}
	for name, model := range map[string]string{
		"stt_model": sttModel, "tts_model": ttsModel,
	} {
		if len(model) < 1 || len(model) > 200 || !speechModelPattern.MatchString(model) {
			fields[name] = "must be a Deepgram or ElevenLabs model name"
		}
	}
	if maxCall < minGlobalCallSeconds || maxCall > maxGlobalCallSeconds {
		fields["max_call_seconds"] = "must be between 30 and 14400"
	}
	if maxHold < 0 || maxHold > maxCall {
		fields["max_hold_seconds"] = "must be between 0 and maximum call time"
	}
	if recordingTTL < minRecordingTTLSeconds || recordingTTL > maxRecordingTTLSeconds {
		fields["recording_url_ttl_seconds"] = "must be between 60 seconds and 90 days"
	}
	if len(fields) == 0 {
		return nil
	}
	return fields
}

func (s *Server) getPlatformSettings(w http.ResponseWriter, r *http.Request) {
	settings, e := s.q.GetPlatformSettings(r.Context())
	if e != nil {
		dbFail(w, e)
		return
	}
	writeJSON(w, 200, settings)
}

// updatePlatformSettings changes settings that would otherwise need a redeploy. Calls read
// the latest runtime settings before dialing; the recording TTL is read when a link is issued.
// Every bound is enforced here and again by database constraints.
func (s *Server) updatePlatformSettings(w http.ResponseWriter, r *http.Request) {
	var in platformSettingsInput
	if !decodeJSON(w, r, &in) {
		return
	}
	if in.empty() {
		fail(w, 422, "validation_error", "settings are invalid", map[string]string{
			"settings": "provide at least one setting",
		})
		return
	}
	current, e := s.q.GetPlatformSettings(r.Context())
	if e != nil {
		dbFail(w, e)
		return
	}
	if in.RecordingURLTTLSeconds != nil {
		current.RecordingUrlTtlSeconds = *in.RecordingURLTTLSeconds
	}
	if in.LLMProvider != nil {
		current.LlmProvider = strings.ToLower(strings.TrimSpace(*in.LLMProvider))
	}
	if in.VoiceLLMModel != nil {
		current.VoiceLlmModel = normalizeOpenRouterModelID(*in.VoiceLLMModel)
	}
	if in.AnalyzeLLMModel != nil {
		current.AnalyzeLlmModel = normalizeOpenRouterModelID(*in.AnalyzeLLMModel)
	}
	if in.STTModel != nil {
		current.SttModel = strings.TrimSpace(*in.STTModel)
	}
	if in.TTSModel != nil {
		current.TtsModel = strings.TrimSpace(*in.TTSModel)
	}
	if in.MaxCallSeconds != nil {
		current.MaxCallSeconds = *in.MaxCallSeconds
	}
	if in.MaxHoldSeconds != nil {
		current.MaxHoldSeconds = *in.MaxHoldSeconds
	}
	if fields := validatePlatformSettings(current.LlmProvider, current.VoiceLlmModel, current.AnalyzeLlmModel, current.SttModel, current.TtsModel, current.MaxCallSeconds, current.MaxHoldSeconds, current.RecordingUrlTtlSeconds); fields != nil {
		fail(w, 422, "validation_error", "settings are invalid", fields)
		return
	}
	settings, e := s.q.UpdatePlatformSettings(r.Context(), database.UpdatePlatformSettingsParams{
		RecordingUrlTtlSeconds: current.RecordingUrlTtlSeconds,
		LlmProvider:            current.LlmProvider,
		VoiceLlmModel:          current.VoiceLlmModel,
		AnalyzeLlmModel:        current.AnalyzeLlmModel,
		SttModel:               current.SttModel,
		TtsModel:               current.TtsModel,
		MaxCallSeconds:         current.MaxCallSeconds,
		MaxHoldSeconds:         current.MaxHoldSeconds,
	})
	if e != nil {
		dbFail(w, e)
		return
	}
	writeJSON(w, 200, settings)
}
