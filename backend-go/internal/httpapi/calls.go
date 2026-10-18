package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/alancj731/lv-go/backend-go/internal/database/generated"
	"github.com/alancj731/lv-go/backend-go/internal/uuidx"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type callInput struct {
	AgentID                 string   `json:"agent_id"`
	CallerProfileID         string   `json:"caller_profile_id"`
	VoiceID                 string   `json:"voice_id"`
	ContactID               string   `json:"contact_id"`
	ToPhoneE164             string   `json:"to_phone_e164"`
	Instructions            string   `json:"instructions"`
	CallerContextFields     []string `json:"caller_context_fields"`
	DoNotCallOverrideReason string   `json:"do_not_call_override_reason"`
}
type scheduleInput struct {
	ScheduledFor time.Time `json:"scheduled_for"`
	Timezone     string    `json:"timezone"`
	Call         callInput `json:"call"`
}
type callCreation struct {
	Call     database.Call
	Schedule *database.ScheduledCall
	Created  bool
}

func validateCall(in callInput) map[string]string {
	f := map[string]string{}
	for k, v := range map[string]string{"agent_id": in.AgentID, "caller_profile_id": in.CallerProfileID} {
		if _, e := uuidx.Parse(v); e != nil {
			f[k] = "must be a UUID"
		}
	}
	if (in.ContactID == "") == (in.ToPhoneE164 == "") {
		f["destination"] = "provide exactly one of contact_id or to_phone_e164"
	}
	if in.ContactID != "" {
		if _, e := uuidx.Parse(in.ContactID); e != nil {
			f["contact_id"] = "must be a UUID"
		}
	} else if !validPhone(in.ToPhoneE164) {
		f["to_phone_e164"] = "must be E.164"
	}
	if in.VoiceID != "" {
		if _, e := uuidx.Parse(in.VoiceID); e != nil {
			f["voice_id"] = "must be a UUID"
		}
	}
	allowed := map[string]bool{"preferred_name": true, "legal_name": true, "date_of_birth": true, "email": true, "callback_phone": true, "address": true, "business_name": true, "business_description": true, "business_website": true}
	for _, x := range in.CallerContextFields {
		if !allowed[x] {
			f["caller_context_fields"] = "contains an unsupported value"
		}
	}
	if len(f) == 0 {
		return nil
	}
	return f
}
func fingerprint(v any) string {
	b, _ := json.Marshal(v)
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}
func mustJSON(v any) []byte { b, _ := json.Marshal(v); return b }

// callExpiryMargin is added to a call's maximum duration to set the deadline
// after which the outbox worker fails a still-non-terminal call and releases its
// reservation. It absorbs dispatch lag and ring time so a healthy call is never
// caught.
const callExpiryMargin = 15 * time.Minute

func callReservation(maxCallSeconds int32, centsPerMinute int64) (minutes, cents int64, snapshot []byte) {
	minutes = int64((maxCallSeconds + 59) / 60)
	cents = minutes * centsPerMinute
	snapshot = mustJSON(map[string]any{
		"currency":         "USD",
		"cents_per_minute": centsPerMinute,
		"reserved_minutes": minutes,
		"max_call_seconds": maxCallSeconds,
	})
	return
}

func reservationRate(snapshot []byte) (int64, error) {
	var rate struct {
		CentsPerMinute int64 `json:"cents_per_minute"`
	}
	if err := json.Unmarshal(snapshot, &rate); err != nil || rate.CentsPerMinute <= 0 {
		return 0, fmt.Errorf("credit reservation has invalid rate snapshot")
	}
	return rate.CentsPerMinute, nil
}

func (s *Server) createCall(w http.ResponseWriter, r *http.Request) {
	var in callInput
	if !decodeJSON(w, r, &in) {
		return
	}
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if key == "" {
		fail(w, 422, "validation_error", "Idempotency-Key is required", nil)
		return
	}
	if f := validateCall(in); f != nil {
		fail(w, 422, "validation_error", "call is invalid", f)
		return
	}
	v, e := s.createCallTx(r, in, key, nil)
	if e != nil {
		s.callError(w, e)
		return
	}
	status := 201
	if !v.Created {
		status = 200
	}
	writeJSON(w, status, v.Call)
}
func (s *Server) createSchedule(w http.ResponseWriter, r *http.Request) {
	var in scheduleInput
	if !decodeJSON(w, r, &in) {
		return
	}
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if key == "" {
		fail(w, 422, "validation_error", "Idempotency-Key is required", nil)
		return
	}
	if in.ScheduledFor.Before(time.Now().Add(time.Minute)) || in.Timezone == "" {
		fail(w, 422, "validation_error", "scheduled_for must be at least one minute in the future and timezone is required", nil)
		return
	}
	if _, e := time.LoadLocation(in.Timezone); e != nil {
		fail(w, 422, "validation_error", "timezone must be an IANA timezone", nil)
		return
	}
	if f := validateCall(in.Call); f != nil {
		fail(w, 422, "validation_error", "call is invalid", f)
		return
	}
	v, e := s.createCallTx(r, in.Call, key, &in)
	if e != nil {
		s.callError(w, e)
		return
	}
	status := 201
	if !v.Created {
		status = 200
	}
	writeJSON(w, status, map[string]any{"schedule": v.Schedule, "call": v.Call})
}

var errInsufficient = errors.New("insufficient credit")
var errIdempotency = errors.New("idempotency conflict")
var errDNC = errors.New("destination is do-not-call")

func (s *Server) callError(w http.ResponseWriter, e error) {
	switch {
	case errors.Is(e, errInsufficient):
		fail(w, 402, "insufficient_credit", "available credit is insufficient", nil)
	case errors.Is(e, errIdempotency):
		fail(w, 409, "idempotency_conflict", "Idempotency-Key was used with different input", nil)
	case errors.Is(e, errDNC):
		fail(w, 409, "do_not_call", "destination is marked do-not-call", nil)
	default:
		s.log.Error("call database operation failed", "error", e)
		dbFail(w, e)
	}
}
func (s *Server) createCallTx(r *http.Request, in callInput, key string, schedule *scheduleInput) (callCreation, error) {
	uid := userID(r)
	fpInput := any(in)
	if schedule != nil {
		fpInput = schedule
	}
	fp := fingerprint(fpInput)
	tx, e := s.pool.Begin(r.Context())
	if e != nil {
		return callCreation{}, e
	}
	defer tx.Rollback(r.Context())
	q := database.New(tx)
	if existing, e := q.GetCallByIdempotencyKey(r.Context(), database.GetCallByIdempotencyKeyParams{UserID: uid, IdempotencyKey: key}); e == nil {
		if existing.RequestFingerprint != fp {
			return callCreation{}, errIdempotency
		}
		out := callCreation{Call: existing}
		if existing.ScheduledCallID.Valid {
			sc, e := q.GetScheduledCall(r.Context(), database.GetScheduledCallParams{ID: existing.ScheduledCallID, UserID: uid})
			if e == nil {
				out.Schedule = &sc
			}
		}
		return out, nil
	} else if !errors.Is(e, pgx.ErrNoRows) {
		return callCreation{}, e
	}
	agentID, _ := uuidx.Parse(in.AgentID)
	av, e := q.GetActiveAgentVersion(r.Context(), database.GetActiveAgentVersionParams{ID: agentID, UserID: uid})
	if e != nil {
		return callCreation{}, e
	}
	settings, e := q.GetPlatformSettings(r.Context())
	if e != nil {
		return callCreation{}, e
	}
	profileID, _ := uuidx.Parse(in.CallerProfileID)
	profile, e := q.GetCallerProfile(r.Context(), database.GetCallerProfileParams{ID: profileID, UserID: uid})
	if e != nil {
		return callCreation{}, e
	}
	phone, e := q.GetDefaultOutboundPhoneNumber(r.Context())
	if e != nil {
		return callCreation{}, e
	}
	voiceID := av.DefaultVoiceID
	if in.VoiceID != "" {
		voiceID, _ = uuidx.Parse(in.VoiceID)
	}
	voice, e := q.GetVoice(r.Context(), voiceID)
	if e != nil {
		return callCreation{}, e
	}
	var contactID pgtype.UUID
	var contactSnapshot any
	to := in.ToPhoneE164
	if in.ContactID != "" {
		contactID, _ = uuidx.Parse(in.ContactID)
		c, e := q.GetContact(r.Context(), database.GetContactParams{ID: contactID, UserID: uid})
		if e != nil {
			return callCreation{}, e
		}
		if c.DoNotCallAt.Valid && strings.TrimSpace(in.DoNotCallOverrideReason) == "" {
			return callCreation{}, errDNC
		}
		to = c.PhoneE164
		contactSnapshot = c
	} else {
		if c, e := q.GetContactByPhone(r.Context(), database.GetContactByPhoneParams{UserID: uid, PhoneE164: to}); e == nil && c.DoNotCallAt.Valid && strings.TrimSpace(in.DoNotCallOverrideReason) == "" {
			return callCreation{}, errDNC
		}
		contactSnapshot = map[string]any{"kind": "person", "display_name": to, "phone_e164": to}
	}
	callID, _ := uuidx.New()
	var scheduleID pgtype.UUID
	var sc *database.ScheduledCall
	status, eventType := "queued", "call.dispatch_requested"
	available := time.Now()
	if schedule != nil {
		scheduleID, _ = uuidx.New()
		v, e := q.CreateScheduledCall(r.Context(), database.CreateScheduledCallParams{ID: scheduleID, UserID: uid, ScheduledFor: pgtype.Timestamptz{Time: schedule.ScheduledFor, Valid: true}, Timezone: schedule.Timezone})
		if e != nil {
			return callCreation{}, e
		}
		sc = &v
		status = "scheduled"
		eventType = "call.schedule_requested"
		available = time.Now()
	}
	_, reserved, rate := callReservation(settings.MaxCallSeconds, s.rate)
	if _, e = q.ReserveCreditBalance(r.Context(), database.ReserveCreditBalanceParams{AmountCents: reserved, UserID: uid}); errors.Is(e, pgx.ErrNoRows) {
		return callCreation{}, errInsufficient
	} else if e != nil {
		return callCreation{}, e
	}
	call, e := q.CreateCall(r.Context(), database.CreateCallParams{ID: callID, UserID: uid, AgentVersionID: av.ID, CallerProfileID: profileID, VoiceID: voiceID, ContactID: contactID, OutboundPhoneNumberID: phone.ID, ScheduledCallID: scheduleID, ToPhoneE164: to, FromPhoneE164: phone.PhoneE164, Instructions: optional(in.Instructions), CallerContextFields: in.CallerContextFields, CallerSnapshot: mustJSON(profile), ContactSnapshot: mustJSON(contactSnapshot), VoiceSnapshot: mustJSON(voice), IdempotencyKey: key, RequestFingerprint: fp, Status: status, DoNotCallOverrideReason: optional(in.DoNotCallOverrideReason)})
	if e != nil {
		return callCreation{}, e
	}
	rid, _ := uuidx.New()
	if _, e = q.CreateCreditReservation(r.Context(), database.CreateCreditReservationParams{ID: rid, UserID: uid, CallID: callID, ReservedCents: reserved, RateSnapshot: rate}); e != nil {
		return callCreation{}, e
	}
	oid, _ := uuidx.New()
	if _, e = q.CreateOutboxEvent(r.Context(), database.CreateOutboxEventParams{ID: oid, EventType: eventType, AggregateType: "call", AggregateID: callID, Payload: mustJSON(map[string]string{"call_id": uuidx.String(callID)}), AvailableAt: pgtype.Timestamptz{Time: available, Valid: true}, IdempotencyKey: eventType + ":" + uuidx.String(callID)}); e != nil {
		return callCreation{}, e
	}
	expiryBase := available
	if schedule != nil {
		expiryBase = schedule.ScheduledFor
	}
	expiryAt := expiryBase.Add(time.Duration(settings.MaxCallSeconds)*time.Second + callExpiryMargin)
	eid, _ := uuidx.New()
	if _, e = q.CreateOutboxEvent(r.Context(), database.CreateOutboxEventParams{ID: eid, EventType: "call.expiry_check", AggregateType: "call", AggregateID: callID, Payload: mustJSON(map[string]string{"call_id": uuidx.String(callID)}), AvailableAt: pgtype.Timestamptz{Time: expiryAt, Valid: true}, IdempotencyKey: "call.expiry_check:" + uuidx.String(callID)}); e != nil {
		return callCreation{}, e
	}
	if e = tx.Commit(r.Context()); e != nil {
		return callCreation{}, e
	}
	return callCreation{Call: call, Schedule: sc, Created: true}, nil
}

func (s *Server) listCalls(w http.ResponseWriter, r *http.Request) {
	limit, offset := page(r)
	phoneSearch, e := normalizePhoneSearch(r.URL.Query().Get("phone"))
	if e != nil {
		fail(w, 422, "invalid_phone_search", e.Error(), nil)
		return
	}
	// Fetch one extra row so the response can report whether a next page exists without running a
	// separate count over the user's full call history.
	v, e := s.q.ListCalls(r.Context(), database.ListCallsParams{UserID: userID(r), Status: optional(r.URL.Query().Get("status")), PhoneSearch: phoneSearch, PageSize: limit + 1, PageOffset: offset})
	if e != nil {
		dbFail(w, e)
		return
	}
	hasMore := len(v) > int(limit)
	if hasMore {
		v = v[:limit]
	}
	writeJSON(w, 200, map[string]any{
		"items":      v,
		"pagination": map[string]any{"limit": limit, "offset": offset, "has_more": hasMore},
	})
}

func normalizePhoneSearch(raw string) (*string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	var digits strings.Builder
	for _, r := range raw {
		if r >= '0' && r <= '9' {
			digits.WriteRune(r)
		}
	}
	if digits.Len() == 0 {
		return nil, errors.New("phone search must contain at least one digit")
	}
	if digits.Len() > 15 {
		return nil, errors.New("phone search must contain no more than 15 digits")
	}
	v := digits.String()
	return &v, nil
}
func (s *Server) getCall(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r)
	if !ok {
		return
	}
	v, e := s.q.GetCallForUser(r.Context(), database.GetCallForUserParams{ID: id, UserID: userID(r)})
	if e != nil {
		dbFail(w, e)
		return
	}
	out := map[string]any{"call": v}
	if x, e := s.q.GetCallTranscript(r.Context(), database.GetCallTranscriptParams{CallID: id, UserID: userID(r)}); e == nil {
		out["transcript"] = x
	}
	if x, e := s.q.GetCallAnalysis(r.Context(), database.GetCallAnalysisParams{CallID: id, UserID: userID(r)}); e == nil {
		out["analysis"] = x
	}
	if x, e := s.q.GetCallRecording(r.Context(), database.GetCallRecordingParams{CallID: id, UserID: userID(r)}); e == nil {
		out["recording"] = x
	}
	writeJSON(w, 200, out)
}

// recordingURLTTLFallback applies only when the settings row cannot be read. A signed URL
// is unauthenticated for its whole lifetime, so failing closed to a short link is safer
// than failing open to whatever the caller hoped for.
const recordingURLTTLFallback = 15 * time.Minute

// recordingURLTTL resolves the administrator-configured lifetime for signed recording links.
func (s *Server) recordingURLTTL(ctx context.Context) time.Duration {
	settings, err := s.q.GetPlatformSettings(ctx)
	if err != nil || settings.RecordingUrlTtlSeconds <= 0 {
		if err != nil {
			s.log.Error("read platform settings", "error", err)
		}
		return recordingURLTTLFallback
	}
	return time.Duration(settings.RecordingUrlTtlSeconds) * time.Second
}

// getCallRecordingURL returns a temporary Supabase Storage download URL for a call
// recording owned by the requesting user. Recording objects are never public.
func (s *Server) getCallRecordingURL(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r)
	if !ok {
		return
	}
	rec, e := s.q.GetCallRecording(r.Context(), database.GetCallRecordingParams{CallID: id, UserID: userID(r)})
	if e != nil {
		dbFail(w, e)
		return
	}
	if rec.Status != "ready" {
		fail(w, 409, "recording_not_ready", "the recording is not available yet", map[string]string{"status": rec.Status})
		return
	}
	if s.recordings == nil {
		fail(w, 503, "recording_storage_unavailable", "recording storage is not configured", nil)
		return
	}
	ttl := s.recordingURLTTL(r.Context())
	url, e := s.recordings.SignedURL(r.Context(), rec.ObjectKey, ttl)
	if e != nil {
		s.log.Error("recording signing failed", "call_id", uuidx.String(id), "error", e)
		fail(w, 502, "recording_unavailable", "the recording link could not be generated", nil)
		return
	}
	writeJSON(w, 200, map[string]any{
		"url":              url,
		"expires_in":       int(ttl.Seconds()),
		"mime_type":        rec.MimeType,
		"duration_seconds": rec.DurationSeconds,
		"size_bytes":       rec.SizeBytes,
	})
}

func (s *Server) cancelCall(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r)
	if !ok {
		return
	}
	v, e := s.cancelCallTx(r, id)
	if e != nil {
		s.callError(w, e)
		return
	}
	writeJSON(w, 200, v)
}
func (s *Server) cancelCallTx(r *http.Request, id pgtype.UUID) (database.Call, error) {
	uid := userID(r)
	tx, e := s.pool.Begin(r.Context())
	if e != nil {
		return database.Call{}, e
	}
	defer tx.Rollback(r.Context())
	q := database.New(tx)
	v, e := q.CancelCall(r.Context(), database.CancelCallParams{ID: id, UserID: uid})
	if e != nil {
		return v, e
	}
	res, e := q.GetCreditReservationForUpdate(r.Context(), id)
	if e == nil && res.Status == "active" {
		if _, e = q.ReleaseReservedBalance(r.Context(), database.ReleaseReservedBalanceParams{AmountCents: res.ReservedCents, UserID: uid}); e != nil {
			return v, e
		}
		if _, e = q.ReleaseCreditReservation(r.Context(), id); e != nil {
			return v, e
		}
	} else if e != nil && !errors.Is(e, pgx.ErrNoRows) {
		return v, e
	}
	if e = tx.Commit(r.Context()); e != nil {
		return v, e
	}
	return v, nil
}
func (s *Server) listSchedules(w http.ResponseWriter, r *http.Request) {
	limit, offset := page(r)
	v, e := s.q.ListScheduledCalls(r.Context(), database.ListScheduledCallsParams{UserID: userID(r), Limit: limit, Offset: offset})
	if e != nil {
		dbFail(w, e)
		return
	}
	writeJSON(w, 200, map[string]any{"items": v, "pagination": map[string]int32{"limit": limit, "offset": offset}})
}
func (s *Server) getSchedule(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r)
	if !ok {
		return
	}
	v, e := s.q.GetScheduledCall(r.Context(), database.GetScheduledCallParams{ID: id, UserID: userID(r)})
	if e != nil {
		dbFail(w, e)
		return
	}
	c, e := s.q.GetCallBySchedule(r.Context(), database.GetCallByScheduleParams{ScheduledCallID: id, UserID: userID(r)})
	if e != nil {
		dbFail(w, e)
		return
	}
	writeJSON(w, 200, map[string]any{"schedule": v, "call": c})
}
func (s *Server) cancelSchedule(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r)
	if !ok {
		return
	}
	uid := userID(r)
	tx, e := s.pool.Begin(r.Context())
	if e != nil {
		dbFail(w, e)
		return
	}
	defer tx.Rollback(r.Context())
	q := database.New(tx)
	c, e := q.GetCallBySchedule(r.Context(), database.GetCallByScheduleParams{ScheduledCallID: id, UserID: uid})
	if e != nil {
		dbFail(w, e)
		return
	}
	sc, e := q.CancelScheduledCall(r.Context(), database.CancelScheduledCallParams{ID: id, UserID: uid})
	if e != nil {
		dbFail(w, e)
		return
	}
	v, e := q.CancelCall(r.Context(), database.CancelCallParams{ID: c.ID, UserID: uid})
	if e != nil {
		dbFail(w, e)
		return
	}
	res, e := q.GetCreditReservationForUpdate(r.Context(), c.ID)
	if e == nil && res.Status == "active" {
		if _, e = q.ReleaseReservedBalance(r.Context(), database.ReleaseReservedBalanceParams{AmountCents: res.ReservedCents, UserID: uid}); e != nil {
			dbFail(w, e)
			return
		}
		if _, e = q.ReleaseCreditReservation(r.Context(), c.ID); e != nil {
			dbFail(w, e)
			return
		}
	} else if e != nil && !errors.Is(e, pgx.ErrNoRows) {
		dbFail(w, e)
		return
	}
	if e = tx.Commit(r.Context()); e != nil {
		dbFail(w, e)
		return
	}
	writeJSON(w, 200, map[string]any{"schedule": sc, "call": v})
}
