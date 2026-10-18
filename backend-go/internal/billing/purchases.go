package billing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/alancj731/lv-go/backend-go/internal/database/generated"
	"github.com/alancj731/lv-go/backend-go/internal/payments"
	"github.com/alancj731/lv-go/backend-go/internal/uuidx"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrInvalidCreditAmount = errors.New("invalid credit amount")
	ErrPurchaseConflict    = errors.New("credit purchase conflicts with an existing request")
	ErrPurchaseMismatch    = errors.New("Stripe checkout does not match the credit purchase")
	ErrPurchaseNotReady    = errors.New("credit purchase is not linked to a Stripe checkout yet")
)

// Credit purchases must be a whole number of US dollars within this range. The
// web app offers $5 / $15 / $50 quick picks plus a custom amount; the server is
// the authority on the bounds so a crafted request cannot buy an unsupported
// amount.
const (
	MinCreditAmountCents = 500
	MaxCreditAmountCents = 50000
)

func ValidCreditAmount(amount int64) bool {
	return amount >= MinCreditAmountCents && amount <= MaxCreditAmountCents && amount%100 == 0
}

func StartCheckout(ctx context.Context, pool *pgxpool.Pool, gateway payments.Gateway, userID pgtype.UUID, amount int64, idempotencyKey, appURL string) (payments.CheckoutSession, error) {
	if !ValidCreditAmount(amount) {
		return payments.CheckoutSession{}, ErrInvalidCreditAmount
	}
	if strings.TrimSpace(idempotencyKey) == "" || len(idempotencyKey) > 200 {
		return payments.CheckoutSession{}, ErrPurchaseConflict
	}

	q := database.New(pool)
	user, err := q.GetUser(ctx, userID)
	if err != nil {
		return payments.CheckoutSession{}, err
	}
	purchaseID, err := uuidx.New()
	if err != nil {
		return payments.CheckoutSession{}, err
	}
	purchase, err := q.CreateCreditPurchase(ctx, database.CreateCreditPurchaseParams{
		ID: purchaseID, UserID: userID, AmountCents: amount, CheckoutIdempotencyKey: &idempotencyKey,
	})
	if err != nil {
		return payments.CheckoutSession{}, err
	}
	if purchase.AmountCents != amount || purchase.Status != "pending" {
		return payments.CheckoutSession{}, ErrPurchaseConflict
	}
	if purchase.StripeCheckoutSessionID != nil && purchase.StripeCheckoutUrl != nil {
		return payments.CheckoutSession{ID: *purchase.StripeCheckoutSessionID, URL: *purchase.StripeCheckoutUrl}, nil
	}

	customerID := ""
	if user.StripeCustomerID != nil {
		customerID = *user.StripeCustomerID
	} else {
		customerID, err = gateway.CreateCustomer(ctx, user.Email, uuidx.String(userID))
		if err != nil {
			return payments.CheckoutSession{}, err
		}
		user, err = q.SetStripeCustomerID(ctx, database.SetStripeCustomerIDParams{StripeCustomerID: &customerID, ID: userID})
		if errors.Is(err, pgx.ErrNoRows) {
			user, err = q.GetUser(ctx, userID)
			if err == nil && user.StripeCustomerID != nil {
				customerID = *user.StripeCustomerID
			}
		}
		if err != nil {
			return payments.CheckoutSession{}, err
		}
	}

	successURL, cancelURL, err := checkoutReturnURLs(appURL)
	if err != nil {
		return payments.CheckoutSession{}, err
	}
	session, err := gateway.CreateCheckout(ctx, payments.CheckoutRequest{
		PurchaseID: uuidx.String(purchase.ID), UserID: uuidx.String(userID), CustomerID: customerID,
		AmountCents: amount, SuccessURL: successURL, CancelURL: cancelURL,
	})
	if err != nil {
		return payments.CheckoutSession{}, err
	}
	purchase, err = q.SetCreditPurchaseCheckoutSession(ctx, database.SetCreditPurchaseCheckoutSessionParams{
		StripeCheckoutSessionID: &session.ID, StripeCheckoutUrl: &session.URL, ID: purchase.ID, UserID: userID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		purchase, err = q.GetCreditPurchaseByIdempotencyKey(ctx, database.GetCreditPurchaseByIdempotencyKeyParams{UserID: userID, CheckoutIdempotencyKey: &idempotencyKey})
		if err == nil && purchase.StripeCheckoutSessionID != nil && purchase.StripeCheckoutUrl != nil {
			return payments.CheckoutSession{ID: *purchase.StripeCheckoutSessionID, URL: *purchase.StripeCheckoutUrl}, nil
		}
	}
	if err != nil {
		return payments.CheckoutSession{}, err
	}
	return session, nil
}

func checkoutReturnURLs(appURL string) (string, string, error) {
	base, err := url.Parse(appURL)
	if err != nil || (base.Scheme != "http" && base.Scheme != "https") || base.Host == "" {
		return "", "", errors.New("WEB_APP_URL must be an absolute HTTP(S) URL")
	}
	base.RawQuery = ""
	base.Fragment = ""
	success := *base
	query := success.Query()
	query.Set("billing", "success")
	query.Set("session_id", "{CHECKOUT_SESSION_ID}")
	success.RawQuery = query.Encode()
	// Stripe replaces this exact literal after payment; url.Values correctly escapes
	// arbitrary data, so restore only Stripe's documented template token.
	successURL := strings.ReplaceAll(success.String(), "%7BCHECKOUT_SESSION_ID%7D", "{CHECKOUT_SESSION_ID}")
	cancel := *base
	query = cancel.Query()
	query.Set("billing", "canceled")
	cancel.RawQuery = query.Encode()
	return successURL, cancel.String(), nil
}

func CompleteStripeCheckout(ctx context.Context, pool *pgxpool.Pool, event payments.WebhookEvent, payload []byte) error {
	if event.Checkout == nil {
		return nil
	}
	purchaseID, err := uuidx.Parse(event.Checkout.PurchaseID)
	if err != nil {
		return ErrPurchaseMismatch
	}

	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	q := database.New(tx)
	eventID, err := uuidx.New()
	if err != nil {
		return err
	}
	storedEvent, err := q.InsertIntegrationEvent(ctx, database.InsertIntegrationEventParams{
		ID: eventID, Provider: "stripe", ExternalEventID: event.ID, EventType: event.Type, Payload: payload,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	storedEvent, err = q.ClaimIntegrationEvent(ctx, storedEvent.ID)
	if err != nil {
		return err
	}

	purchase, err := q.GetCreditPurchaseForUpdate(ctx, purchaseID)
	if err != nil {
		return err
	}
	if purchase.Status == "paid" {
		if err = q.CompleteIntegrationEvent(ctx, storedEvent.ID); err != nil {
			return err
		}
		return tx.Commit(ctx)
	}
	if purchase.StripeCheckoutSessionID == nil {
		// The /v1/billing/checkout request has not committed the Checkout Session
		// link yet; retrying the webhook lets it reconcile once that lands.
		return ErrPurchaseNotReady
	}
	if purchase.Status != "pending" ||
		*purchase.StripeCheckoutSessionID != event.Checkout.SessionID ||
		purchase.AmountCents != event.Checkout.AmountCents || strings.ToUpper(event.Checkout.Currency) != purchase.Currency ||
		uuidx.String(purchase.UserID) != event.Checkout.UserID {
		return ErrPurchaseMismatch
	}

	paid, err := q.MarkCreditPurchasePaid(ctx, database.MarkCreditPurchasePaidParams{
		StripePaymentIntentID: &event.Checkout.PaymentIntentID,
		PaidAt:                pgtype.Timestamptz{Time: time.Now(), Valid: true},
		ID:                    purchase.ID, StripeCheckoutSessionID: purchase.StripeCheckoutSessionID,
	})
	if err != nil {
		return err
	}
	account, err := q.AddCreditBalance(ctx, database.AddCreditBalanceParams{AmountCents: paid.AmountCents, UserID: paid.UserID})
	if err != nil {
		return err
	}
	metadata, _ := json.Marshal(map[string]string{"stripe_event_id": event.ID, "stripe_checkout_session_id": event.Checkout.SessionID})
	ledgerID, err := uuidx.New()
	if err != nil {
		return err
	}
	if _, err = q.CreateLedgerEntry(ctx, database.CreateLedgerEntryParams{
		ID: ledgerID, UserID: paid.UserID, EntryType: "purchase", AmountCents: paid.AmountCents,
		BalanceAfterCents: account.BalanceCents, PurchaseID: paid.ID,
		IdempotencyKey: "stripe-checkout:" + event.Checkout.SessionID, Metadata: metadata,
	}); err != nil {
		return err
	}
	if err = q.CompleteIntegrationEvent(ctx, storedEvent.ID); err != nil {
		return err
	}
	if err = tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit Stripe credit purchase: %w", err)
	}
	return nil
}
