package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/alancj731/lv-go/backend-go/internal/callingtemplates"
	"github.com/alancj731/lv-go/backend-go/internal/database/generated"
	"github.com/alancj731/lv-go/backend-go/internal/uuidx"
	"github.com/jackc/pgx/v5/pgtype"
)

type versionInput struct {
	SystemPrompt         string          `json:"system_prompt"`
	FirstMessage         string          `json:"first_message"`
	Language             string          `json:"language"`
	MaxCallSeconds       int32           `json:"max_call_seconds"`
	MaxHoldSeconds       int32           `json:"max_hold_seconds"`
	AllowVoicemail       bool            `json:"allow_voicemail"`
	AllowTransfer        bool            `json:"allow_transfer"`
	AllowAlternativeTime bool            `json:"allow_alternative_time"`
	LLMProvider          string          `json:"llm_provider"`
	LLMModel             string          `json:"llm_model"`
	STTProvider          string          `json:"stt_provider"`
	STTModel             string          `json:"stt_model"`
	TTSProvider          string          `json:"tts_provider"`
	TTSModel             string          `json:"tts_model"`
	DefaultVoiceID       string          `json:"default_voice_id"`
	ProviderConfig       json.RawMessage `json:"provider_config"`
}
type agentInput struct {
	Name        string       `json:"name"`
	Description string       `json:"description"`
	IsDefault   bool         `json:"is_default"`
	Version     versionInput `json:"version"`
}

func normalizeVersion(v *versionInput) map[string]string {
	f := map[string]string{}
	v.SystemPrompt = strings.TrimSpace(v.SystemPrompt)
	if v.Language == "" {
		v.Language = "en"
	}
	if v.MaxCallSeconds == 0 {
		v.MaxCallSeconds = 900
	}
	if v.MaxHoldSeconds == 0 {
		v.MaxHoldSeconds = 300
	}
	if v.MaxCallSeconds < 30 || v.MaxCallSeconds > 14400 {
		f["max_call_seconds"] = "must be between 30 and 14400"
	}
	if v.MaxHoldSeconds < 0 || v.MaxHoldSeconds > v.MaxCallSeconds {
		f["max_hold_seconds"] = "is invalid"
	}
	for k, x := range map[string]string{"llm_provider": v.LLMProvider, "llm_model": v.LLMModel, "stt_provider": v.STTProvider, "stt_model": v.STTModel, "tts_provider": v.TTSProvider, "tts_model": v.TTSModel, "default_voice_id": v.DefaultVoiceID} {
		if strings.TrimSpace(x) == "" {
			f[k] = "is required"
		}
	}
	if len(v.ProviderConfig) == 0 {
		v.ProviderConfig = json.RawMessage(`{}`)
	}
	var cfg map[string]any
	if json.Unmarshal(v.ProviderConfig, &cfg) != nil || hasSecretKey(cfg) {
		f["provider_config"] = "must be an object without credentials"
	}
	if len(f) == 0 {
		return nil
	}
	return f
}
func hasSecretKey(v any) bool {
	m, ok := v.(map[string]any)
	if !ok {
		return false
	}
	for k, v := range m {
		n := strings.ToLower(k)
		if strings.Contains(n, "secret") || strings.Contains(n, "token") || strings.Contains(n, "password") || strings.Contains(n, "api_key") || n == "key" {
			return true
		}
		if hasSecretKey(v) {
			return true
		}
	}
	return false
}
func versionParams(v versionInput, id, agent, user pgtype.UUID, n int32) database.CreateAgentVersionParams {
	voice, _ := uuidx.Parse(v.DefaultVoiceID)
	return database.CreateAgentVersionParams{ID: id, AgentID: agent, UserID: user, VersionNumber: n, SystemPrompt: v.SystemPrompt, FirstMessage: optional(v.FirstMessage), Language: v.Language, MaxCallSeconds: v.MaxCallSeconds, MaxHoldSeconds: v.MaxHoldSeconds, AllowVoicemail: v.AllowVoicemail, AllowTransfer: v.AllowTransfer, AllowAlternativeTime: v.AllowAlternativeTime, LlmProvider: v.LLMProvider, LlmModel: v.LLMModel, SttProvider: v.STTProvider, SttModel: v.STTModel, TtsProvider: v.TTSProvider, TtsModel: v.TTSModel, DefaultVoiceID: voice, ProviderConfig: bytes.Clone(v.ProviderConfig)}
}
func (s *Server) listAgents(w http.ResponseWriter, r *http.Request) {
	v, e := s.q.ListAgents(r.Context(), userID(r))
	if e != nil {
		dbFail(w, e)
		return
	}
	writeJSON(w, 200, map[string]any{"items": v})
}
func (s *Server) getAgent(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r)
	if !ok {
		return
	}
	v, e := s.q.GetAgent(r.Context(), database.GetAgentParams{ID: id, UserID: userID(r)})
	if e != nil {
		dbFail(w, e)
		return
	}
	versions, e := s.q.ListAgentVersions(r.Context(), database.ListAgentVersionsParams{AgentID: id, UserID: userID(r)})
	if e != nil {
		dbFail(w, e)
		return
	}
	writeJSON(w, 200, map[string]any{"agent": v, "versions": versions})
}
func (s *Server) createAgent(w http.ResponseWriter, r *http.Request) {
	var in agentInput
	if !decodeJSON(w, r, &in) {
		return
	}
	if strings.TrimSpace(in.Name) == "" {
		fail(w, 422, "validation_error", "name is required", nil)
		return
	}
	if f := normalizeVersion(&in.Version); f != nil {
		fail(w, 422, "validation_error", "calling template version is invalid", f)
		return
	}
	if _, e := uuidx.Parse(in.Version.DefaultVoiceID); e != nil {
		fail(w, 422, "validation_error", "default_voice_id must be a UUID", nil)
		return
	}
	aid, _ := uuidx.New()
	vid, _ := uuidx.New()
	tx, e := s.pool.Begin(r.Context())
	if e != nil {
		dbFail(w, e)
		return
	}
	defer tx.Rollback(r.Context())
	q := database.New(tx)
	// Serialize default changes per owner, including concurrent first-agent creation.
	if _, e = q.LockAgentOwner(r.Context(), userID(r)); e != nil {
		dbFail(w, e)
		return
	}
	hasAgents, e := q.HasActiveAgents(r.Context(), userID(r))
	if e != nil {
		dbFail(w, e)
		return
	}
	isDefault := in.IsDefault || !hasAgents
	if isDefault {
		if e = q.ClearDefaultAgents(r.Context(), userID(r)); e != nil {
			dbFail(w, e)
			return
		}
	}
	a, e := q.CreateAgent(r.Context(), database.CreateAgentParams{ID: aid, UserID: userID(r), Name: in.Name, Description: optional(in.Description), IsDefault: isDefault, TemplateKind: callingtemplates.CustomKind})
	if e != nil {
		dbFail(w, e)
		return
	}
	v, e := q.CreateAgentVersion(r.Context(), versionParams(in.Version, vid, aid, userID(r), 1))
	if e != nil {
		dbFail(w, e)
		return
	}
	a, e = q.ActivateAgentVersion(r.Context(), database.ActivateAgentVersionParams{VersionID: vid, AgentID: aid, UserID: userID(r)})
	if e != nil {
		dbFail(w, e)
		return
	}
	if e = tx.Commit(r.Context()); e != nil {
		dbFail(w, e)
		return
	}
	writeJSON(w, 201, map[string]any{"agent": a, "active_version": v})
}
func (s *Server) updateAgent(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r)
	if !ok {
		return
	}
	var in struct {
		Name        string `json:"name"`
		Description string `json:"description"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	v, e := s.q.UpdateAgent(r.Context(), database.UpdateAgentParams{Name: in.Name, Description: optional(in.Description), ID: id, UserID: userID(r)})
	if e != nil {
		dbFail(w, e)
		return
	}
	writeJSON(w, 200, v)
}
func (s *Server) deleteAgent(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r)
	if !ok {
		return
	}
	tx, e := s.pool.Begin(r.Context())
	if e != nil {
		dbFail(w, e)
		return
	}
	defer tx.Rollback(r.Context())
	q := database.New(tx)
	if _, e = q.LockAgentOwner(r.Context(), userID(r)); e != nil {
		dbFail(w, e)
		return
	}
	a, e := q.GetAgentForUpdate(r.Context(), database.GetAgentForUpdateParams{ID: id, UserID: userID(r)})
	if e != nil {
		dbFail(w, e)
		return
	}
	if a.TemplateKind == callingtemplates.RestaurantBookingKind {
		fail(w, http.StatusConflict, "protected_template", "The prebuilt Restaurant Booking template cannot be deleted.", nil)
		return
	}
	if a.IsDefault {
		fail(w, http.StatusConflict, "default_template", "Choose another default calling template before deleting this one.", nil)
		return
	}
	n, e := q.ArchiveAgent(r.Context(), database.ArchiveAgentParams{ID: id, UserID: userID(r)})
	if e != nil {
		dbFail(w, e)
		return
	}
	if n == 0 {
		fail(w, 404, "not_found", "agent not found", nil)
		return
	}
	if e = tx.Commit(r.Context()); e != nil {
		dbFail(w, e)
		return
	}
	w.WriteHeader(204)
}

func (s *Server) defaultAgent(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r)
	if !ok {
		return
	}
	tx, e := s.pool.Begin(r.Context())
	if e != nil {
		dbFail(w, e)
		return
	}
	defer tx.Rollback(r.Context())
	q := database.New(tx)
	if _, e = q.LockAgentOwner(r.Context(), userID(r)); e != nil {
		dbFail(w, e)
		return
	}
	if _, e = q.GetAgentForUpdate(r.Context(), database.GetAgentForUpdateParams{ID: id, UserID: userID(r)}); e != nil {
		dbFail(w, e)
		return
	}
	if e = q.ClearDefaultAgents(r.Context(), userID(r)); e != nil {
		dbFail(w, e)
		return
	}
	a, e := q.SetDefaultAgent(r.Context(), database.SetDefaultAgentParams{ID: id, UserID: userID(r)})
	if e != nil {
		dbFail(w, e)
		return
	}
	if e = tx.Commit(r.Context()); e != nil {
		dbFail(w, e)
		return
	}
	writeJSON(w, http.StatusOK, a)
}
func (s *Server) listAgentVersions(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r)
	if !ok {
		return
	}
	v, e := s.q.ListAgentVersions(r.Context(), database.ListAgentVersionsParams{AgentID: id, UserID: userID(r)})
	if e != nil {
		dbFail(w, e)
		return
	}
	writeJSON(w, 200, map[string]any{"items": v})
}
func (s *Server) createAgentVersion(w http.ResponseWriter, r *http.Request) {
	aid, ok := pathUUID(w, r)
	if !ok {
		return
	}
	var in versionInput
	if !decodeJSON(w, r, &in) {
		return
	}
	if f := normalizeVersion(&in); f != nil {
		fail(w, 422, "validation_error", "calling template version is invalid", f)
		return
	}
	if _, e := uuidx.Parse(in.DefaultVoiceID); e != nil {
		fail(w, 422, "validation_error", "default_voice_id must be a UUID", nil)
		return
	}
	vid, _ := uuidx.New()
	tx, e := s.pool.Begin(r.Context())
	if e != nil {
		dbFail(w, e)
		return
	}
	defer tx.Rollback(r.Context())
	q := database.New(tx)
	if _, e = q.GetAgentForUpdate(r.Context(), database.GetAgentForUpdateParams{ID: aid, UserID: userID(r)}); e != nil {
		dbFail(w, e)
		return
	}
	n, e := q.GetNextAgentVersionNumber(r.Context(), database.GetNextAgentVersionNumberParams{AgentID: aid, UserID: userID(r)})
	if e != nil {
		dbFail(w, e)
		return
	}
	v, e := q.CreateAgentVersion(r.Context(), versionParams(in, vid, aid, userID(r), n))
	if e != nil {
		dbFail(w, e)
		return
	}
	if _, e = q.ActivateAgentVersion(r.Context(), database.ActivateAgentVersionParams{VersionID: vid, AgentID: aid, UserID: userID(r)}); e != nil {
		dbFail(w, e)
		return
	}
	if e = tx.Commit(r.Context()); e != nil {
		dbFail(w, e)
		return
	}
	writeJSON(w, 201, v)
}
