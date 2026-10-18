package httpapi

import (
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/alancj731/lv-go/backend-go/internal/billing"
	"github.com/alancj731/lv-go/backend-go/internal/database/generated"
	"github.com/alancj731/lv-go/backend-go/internal/payments"
	"github.com/alancj731/lv-go/backend-go/internal/uuidx"
)

const maxStripeWebhookBytes = 1 << 20

func (s *Server) getCredits(w http.ResponseWriter, r *http.Request) {
	v, e := s.q.GetCreditAccount(r.Context(), userID(r))
	if e != nil {
		dbFail(w, e)
		return
	}
	writeJSON(w, 200, v)
}
func (s *Server) listLedger(w http.ResponseWriter, r *http.Request) {
	limit, offset := page(r)
	history, err := ledgerHistory(r.URL.Query().Get("history"))
	if err != nil {
		fail(w, 422, "invalid_history", "history must be usage or payment", map[string]string{"history": "must be usage or payment"})
		return
	}

	// Usage rows carry the dialed number and billed length so each charge is
	// identifiable; the other histories keep the plain ledger-entry shape.
	if history == "usage" {
		rows, e := s.q.ListCreditUsageLedger(r.Context(), database.ListCreditUsageLedgerParams{UserID: userID(r), Limit: limit + 1, Offset: offset})
		if e != nil {
			dbFail(w, e)
			return
		}
		hasMore := len(rows) > int(limit)
		if hasMore {
			rows = rows[:limit]
		}
		writeJSON(w, 200, map[string]any{
			"items":      rows,
			"pagination": map[string]any{"limit": limit, "offset": offset, "has_more": hasMore},
		})
		return
	}

	var v []database.CreditLedgerEntry
	var e error
	switch history {
	case "payment":
		v, e = s.q.ListCreditPaymentLedger(r.Context(), database.ListCreditPaymentLedgerParams{UserID: userID(r), Limit: limit + 1, Offset: offset})
	default:
		v, e = s.q.ListCreditLedger(r.Context(), database.ListCreditLedgerParams{UserID: userID(r), Limit: limit + 1, Offset: offset})
	}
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

func ledgerHistory(raw string) (string, error) {
	history := strings.TrimSpace(raw)
	if history == "" || history == "usage" || history == "payment" {
		return history, nil
	}
	return "", errors.New("unsupported billing history")
}
func (s *Server) redeemCoupon(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Code string `json:"code"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	if strings.TrimSpace(in.Code) == "" {
		fail(w, 422, "validation_error", "code is required", nil)
		return
	}
	v, e := billing.RedeemCode(r.Context(), s.pool, userID(r), in.Code)
	if errors.Is(e, billing.ErrInvalidCoupon) {
		fail(w, 422, "invalid_coupon", "coupon is invalid, unavailable, or ineligible", nil)
		return
	}
	if e != nil {
		dbFail(w, e)
		return
	}
	writeJSON(w, 200, v)
}

func (s *Server) createCreditCheckout(w http.ResponseWriter, r *http.Request) {
	var in struct {
		AmountCents int64 `json:"amount_cents"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	if !billing.ValidCreditAmount(in.AmountCents) {
		fail(w, 422, "invalid_credit_amount", "choose a supported credit amount", map[string]string{"amount_cents": "must be a whole dollar amount between $5 and $500"})
		return
	}
	idempotencyKey := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if idempotencyKey == "" || len(idempotencyKey) > 200 {
		fail(w, 422, "invalid_idempotency_key", "a valid Idempotency-Key header is required", nil)
		return
	}
	session, err := billing.StartCheckout(r.Context(), s.pool, s.paymentGateway, userID(r), in.AmountCents, idempotencyKey, s.webAppURL)
	if errors.Is(err, billing.ErrPurchaseConflict) {
		fail(w, 409, "purchase_conflict", "this purchase request conflicts with an earlier attempt", nil)
		return
	}
	if err != nil {
		s.log.Error("Stripe checkout creation failed", "error", err, "user_id", uuidx.String(userID(r)))
		fail(w, 502, "payment_unavailable", "secure checkout is temporarily unavailable; please try again", nil)
		return
	}
	writeJSON(w, 201, map[string]string{"checkout_session_id": session.ID, "checkout_url": session.URL})
}

func (s *Server) stripeWebhook(w http.ResponseWriter, r *http.Request) {
	payload, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxStripeWebhookBytes))
	if err != nil {
		fail(w, 400, "invalid_webhook", "webhook payload is invalid", nil)
		return
	}
	event, err := s.paymentGateway.ParseWebhook(payload, r.Header.Get("Stripe-Signature"))
	if errors.Is(err, payments.ErrInvalidWebhook) {
		fail(w, 400, "invalid_webhook", "webhook signature or payload is invalid", nil)
		return
	}
	if err != nil {
		s.log.Error("Stripe webhook parsing failed", "error", err)
		fail(w, 500, "webhook_error", "webhook could not be processed", nil)
		return
	}
	err = billing.CompleteStripeCheckout(r.Context(), s.pool, event, payload)
	if errors.Is(err, billing.ErrPurchaseMismatch) {
		// A paid Checkout that can never reconcile with its purchase. Retrying
		// will not fix it, and Stripe disables endpoints that keep failing, so
		// acknowledge the delivery and rely on the log for follow-up.
		s.log.Error("Stripe webhook purchase mismatch", "error", err, "stripe_event_id", event.ID)
		writeJSON(w, 200, map[string]bool{"received": true})
		return
	}
	if err != nil {
		s.log.Error("Stripe webhook processing failed", "error", err, "stripe_event_id", event.ID)
		fail(w, 500, "webhook_error", "webhook could not be processed", nil)
		return
	}
	writeJSON(w, 200, map[string]bool{"received": true})
}
