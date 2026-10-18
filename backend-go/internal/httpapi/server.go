package httpapi

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/alancj731/lv-go/backend-go/internal/auth"
	"github.com/alancj731/lv-go/backend-go/internal/calllifecycle"
	"github.com/alancj731/lv-go/backend-go/internal/database/generated"
	"github.com/alancj731/lv-go/backend-go/internal/dispatcher"
	"github.com/alancj731/lv-go/backend-go/internal/payments"
	"github.com/alancj731/lv-go/backend-go/internal/recording"
	"github.com/alancj731/lv-go/backend-go/internal/storage"
	"github.com/alancj731/lv-go/backend-go/internal/supabaseadmin"
	"github.com/alancj731/lv-go/backend-go/internal/uuidx"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	lkauth "github.com/livekit/protocol/auth"
)

type Server struct {
	pool           *pgxpool.Pool
	q              *database.Queries
	auth           *auth.Verifier
	lifecycle      *calllifecycle.Service
	livekitKeys    *lkauth.SimpleKeyProvider
	internalToken  string
	twilio         *twilioClient
	openRouter     *openRouterClient
	recordings     *storage.Client
	authAdmin      *supabaseadmin.Client
	egress         *recording.Egress
	dialer         *dispatcher.LiveKitDialer
	trunkID        string
	rate           int64
	paymentGateway payments.Gateway
	webAppURL      string
	cors           map[string]bool
	log            *slog.Logger
}
type identityKey struct{}
type requestIdentity struct {
	UserID  pgtype.UUID
	IsAdmin bool
}
type apiError struct {
	Code    string            `json:"code"`
	Message string            `json:"message"`
	Fields  map[string]string `json:"fields,omitempty"`
}

func New(pool *pgxpool.Pool, verifier *auth.Verifier, recordings *storage.Client, authAdmin *supabaseadmin.Client, egress *recording.Egress, dialer *dispatcher.LiveKitDialer, trunkID, internalToken, livekitAPIKey, livekitAPISecret, openRouterAPIKey, twilioAccountSID, twilioAuthToken, stripeSecretKey, stripeWebhookSecret, webAppURL string, rate int64, origins []string, logger *slog.Logger) http.Handler {
	s := &Server{
		pool: pool, q: database.New(pool), auth: verifier, lifecycle: calllifecycle.New(pool),
		livekitKeys:   lkauth.NewSimpleKeyProvider(livekitAPIKey, livekitAPISecret),
		internalToken: internalToken, rate: rate, cors: map[string]bool{}, log: logger,
		twilio: newTwilioClient(twilioAccountSID, twilioAuthToken), recordings: recordings, authAdmin: authAdmin,
		openRouter:     newOpenRouterClient(openRouterAPIKey),
		paymentGateway: payments.NewStripeGateway(stripeSecretKey, stripeWebhookSecret), webAppURL: webAppURL,
		egress: egress, dialer: dialer, trunkID: trunkID,
	}
	for _, o := range origins {
		s.cors[o] = true
	}
	m := http.NewServeMux()
	m.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, 200, map[string]string{"status": "ok"}) })
	m.HandleFunc("GET /readyz", s.ready)
	m.HandleFunc("POST /webhooks/livekit", s.livekitWebhook)
	m.HandleFunc("POST /webhooks/stripe", s.stripeWebhook)
	m.Handle("/v1/", s.authenticated(s.publicMux()))
	m.Handle("/internal/v1/", s.internal(s.internalMux()))
	return s.recoverer(s.requestID(s.corsMiddleware(m)))
}

func (s *Server) publicMux() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("GET /v1/me", s.getMe)
	m.HandleFunc("PATCH /v1/me", s.patchMe)
	m.HandleFunc("GET /v1/addresses", s.listAddresses)
	m.HandleFunc("POST /v1/addresses", s.createAddress)
	m.HandleFunc("PATCH /v1/addresses/{id}", s.updateAddress)
	m.HandleFunc("DELETE /v1/addresses/{id}", s.deleteAddress)
	m.HandleFunc("PUT /v1/addresses/{id}/default", s.defaultAddress)
	m.HandleFunc("GET /v1/caller-profiles", s.listCallerProfiles)
	m.HandleFunc("POST /v1/caller-profiles", s.createCallerProfile)
	m.HandleFunc("PATCH /v1/caller-profiles/{id}", s.updateCallerProfile)
	m.HandleFunc("DELETE /v1/caller-profiles/{id}", s.deleteCallerProfile)
	m.HandleFunc("PUT /v1/caller-profiles/{id}/default", s.defaultCallerProfile)
	m.HandleFunc("GET /v1/contacts", s.listContacts)
	m.HandleFunc("POST /v1/contacts", s.createContact)
	m.HandleFunc("GET /v1/contacts/{id}", s.getContact)
	m.HandleFunc("PATCH /v1/contacts/{id}", s.updateContact)
	m.HandleFunc("DELETE /v1/contacts/{id}", s.deleteContact)
	m.HandleFunc("PUT /v1/contacts/{id}/do-not-call", s.markDNC)
	m.HandleFunc("DELETE /v1/contacts/{id}/do-not-call", s.clearDNC)
	m.HandleFunc("GET /v1/voices", s.listVoices)
	m.HandleFunc("GET /v1/phone-numbers", s.listPhoneNumbers)
	m.HandleFunc("GET /v1/agents", s.listAgents)
	m.HandleFunc("POST /v1/agents", s.createAgent)
	m.HandleFunc("GET /v1/agents/{id}", s.getAgent)
	m.HandleFunc("PATCH /v1/agents/{id}", s.updateAgent)
	m.HandleFunc("DELETE /v1/agents/{id}", s.deleteAgent)
	m.HandleFunc("PUT /v1/agents/{id}/default", s.defaultAgent)
	m.HandleFunc("GET /v1/agents/{id}/versions", s.listAgentVersions)
	m.HandleFunc("POST /v1/agents/{id}/versions", s.createAgentVersion)
	m.Handle("GET /v1/admin/agents", s.admin(http.HandlerFunc(s.listAgents)))
	m.Handle("POST /v1/admin/agents", s.admin(http.HandlerFunc(s.createAgent)))
	m.Handle("GET /v1/admin/agents/{id}", s.admin(http.HandlerFunc(s.getAgent)))
	m.Handle("PUT /v1/admin/agents/{id}/default", s.admin(http.HandlerFunc(s.defaultAgent)))
	m.Handle("GET /v1/admin/agents/{id}/versions", s.admin(http.HandlerFunc(s.listAgentVersions)))
	m.Handle("POST /v1/admin/agents/{id}/versions", s.admin(http.HandlerFunc(s.createAgentVersion)))
	m.Handle("POST /v1/admin/phone-numbers", s.admin(http.HandlerFunc(s.adminRegisterPhone)))
	m.Handle("POST /v1/admin/phone-numbers/sync", s.admin(http.HandlerFunc(s.syncTwilioPhone)))
	m.Handle("GET /v1/admin/settings", s.admin(http.HandlerFunc(s.getPlatformSettings)))
	m.Handle("PATCH /v1/admin/settings", s.admin(http.HandlerFunc(s.updatePlatformSettings)))
	m.Handle("GET /v1/admin/settings/models", s.admin(http.HandlerFunc(s.searchOpenRouterModels)))
	m.Handle("POST /v1/admin/settings/verify-model", s.admin(http.HandlerFunc(s.verifyOpenRouterModel)))
	m.Handle("GET /v1/admin/users", s.admin(http.HandlerFunc(s.searchUsers)))
	m.Handle("DELETE /v1/admin/users/{id}", s.admin(http.HandlerFunc(s.deleteUser)))
	m.HandleFunc("GET /v1/calls", s.listCalls)
	m.HandleFunc("POST /v1/calls", s.createCall)
	m.HandleFunc("GET /v1/calls/{id}", s.getCall)
	m.HandleFunc("GET /v1/calls/{id}/recording", s.getCallRecordingURL)
	m.HandleFunc("POST /v1/calls/{id}/cancel", s.cancelCall)
	m.HandleFunc("GET /v1/schedules", s.listSchedules)
	m.HandleFunc("POST /v1/schedules", s.createSchedule)
	m.HandleFunc("GET /v1/schedules/{id}", s.getSchedule)
	m.HandleFunc("DELETE /v1/schedules/{id}", s.cancelSchedule)
	m.HandleFunc("GET /v1/billing/credits", s.getCredits)
	m.HandleFunc("GET /v1/billing/ledger", s.listLedger)
	m.HandleFunc("POST /v1/billing/checkout", s.createCreditCheckout)
	m.HandleFunc("POST /v1/billing/coupons/redeem", s.redeemCoupon)
	return m
}
func (s *Server) internalMux() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("POST /internal/v1/voices/sync", s.syncVoices)
	m.HandleFunc("POST /internal/v1/phone-numbers", s.registerPhone)
	m.HandleFunc("PATCH /internal/v1/phone-numbers/{id}", s.updatePhoneStatus)
	m.HandleFunc("POST /internal/v1/coupons", s.createCoupon)
	m.HandleFunc("PATCH /internal/v1/coupons/{id}", s.updateCouponStatus)
	m.HandleFunc("GET /internal/v1/calls/{id}/context", s.internalCallContext)
	m.HandleFunc("POST /internal/v1/calls/{id}/dial", s.internalDial)
	m.HandleFunc("POST /internal/v1/calls/{id}/events", s.internalCallEvent)
	return m
}

func (s *Server) ready(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := s.pool.Ping(ctx); err != nil {
		fail(w, 503, "not_ready", "database unavailable", nil)
		return
	}
	writeJSON(w, 200, map[string]string{"status": "ready"})
}
func (s *Server) authenticated(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := r.Header.Get("Authorization")
		if !strings.HasPrefix(h, "Bearer ") {
			fail(w, 401, "unauthorized", "a bearer access token is required", nil)
			return
		}
		identity, err := s.auth.VerifyIdentity(r.Context(), strings.TrimPrefix(h, "Bearer "))
		if err != nil {
			fail(w, 401, "unauthorized", "the access token is invalid", nil)
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), identityKey{}, requestIdentity{
			UserID: identity.UserID, IsAdmin: identity.IsAdmin,
		})))
	})
}
func (s *Server) admin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		identity, ok := r.Context().Value(identityKey{}).(requestIdentity)
		if !ok || !identity.IsAdmin {
			fail(w, 403, "forbidden", "administrator access is required", nil)
			return
		}
		next.ServeHTTP(w, r)
	})
}
func (s *Server) internal(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !auth.InternalTokenOK(got, s.internalToken) {
			fail(w, 401, "unauthorized", "invalid internal token", nil)
			return
		}
		next.ServeHTTP(w, r)
	})
}
func userID(r *http.Request) pgtype.UUID {
	return r.Context().Value(identityKey{}).(requestIdentity).UserID
}
func (s *Server) corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		o := r.Header.Get("Origin")
		if o != "" && s.cors[o] {
			w.Header().Set("Access-Control-Allow-Origin", o)
			w.Header().Set("Vary", "Origin")
			w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, Idempotency-Key, X-Request-ID")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PATCH, PUT, DELETE, OPTIONS")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(204)
			return
		}
		next.ServeHTTP(w, r)
	})
}
func (s *Server) requestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get("X-Request-ID")
		if id == "" {
			var b [12]byte
			_, _ = rand.Read(b[:])
			id = hex.EncodeToString(b[:])
		}
		w.Header().Set("X-Request-ID", id)
		next.ServeHTTP(w, r)
	})
}
func (s *Server) recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				s.log.Error("panic recovered", "panic", v, "path", r.URL.Path)
				fail(w, 500, "internal_error", "an internal error occurred", nil)
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func decodeJSON(w http.ResponseWriter, r *http.Request, d any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(d); err != nil {
		fail(w, 422, "invalid_json", err.Error(), nil)
		return false
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		fail(w, 422, "invalid_json", "request body must contain one JSON value", nil)
		return false
	}
	return true
}
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func fail(w http.ResponseWriter, status int, code, msg string, fields map[string]string) {
	writeJSON(w, status, map[string]any{"error": apiError{Code: code, Message: msg, Fields: fields}})
}
func dbFail(w http.ResponseWriter, err error) {
	if errors.Is(err, pgx.ErrNoRows) {
		fail(w, 404, "not_found", "resource not found", nil)
		return
	}
	fail(w, 500, "database_error", "database operation failed", nil)
}
func pathUUID(w http.ResponseWriter, r *http.Request) (pgtype.UUID, bool) {
	id, e := uuidx.Parse(r.PathValue("id"))
	if e != nil {
		fail(w, 422, "invalid_id", "id must be a UUID", nil)
		return pgtype.UUID{}, false
	}
	return id, true
}
func page(r *http.Request) (int32, int32) {
	limit := int64(25)
	offset := int64(0)
	if v, e := strconv.ParseInt(r.URL.Query().Get("limit"), 10, 32); e == nil && v > 0 {
		limit = v
	}
	if limit > 100 {
		limit = 100
	}
	if v, e := strconv.ParseInt(r.URL.Query().Get("offset"), 10, 32); e == nil && v >= 0 {
		offset = v
	}
	return int32(limit), int32(offset)
}
func optional(s string) *string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	v := strings.TrimSpace(s)
	return &v
}
func nullableUUID(s string) (pgtype.UUID, error) {
	if strings.TrimSpace(s) == "" {
		return pgtype.UUID{}, nil
	}
	return uuidx.Parse(s)
}
func nullableTime(v *time.Time) pgtype.Timestamptz {
	if v == nil {
		return pgtype.Timestamptz{}
	}
	return pgtype.Timestamptz{Time: *v, Valid: true}
}
