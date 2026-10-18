package billing

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/alancj731/lv-go/backend-go/internal/payments"
	"github.com/alancj731/lv-go/backend-go/internal/uuidx"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

type integrationPaymentGateway struct {
	customers, checkouts int
}

func (g *integrationPaymentGateway) CreateCustomer(context.Context, string, string) (string, error) {
	g.customers++
	return "cus_test_signup", nil
}
func (g *integrationPaymentGateway) CreateCheckout(_ context.Context, in payments.CheckoutRequest) (payments.CheckoutSession, error) {
	g.checkouts++
	return payments.CheckoutSession{ID: "cs_test_" + in.PurchaseID, URL: "https://checkout.stripe.test/" + in.PurchaseID}, nil
}
func (g *integrationPaymentGateway) ParseWebhook([]byte, string) (payments.WebhookEvent, error) {
	return payments.WebhookEvent{}, nil
}

// Run against a disposable database with all repository migrations applied.
func TestSignupGrantAndStripeCheckoutAreIdempotentPostgres(t *testing.T) {
	dsn := os.Getenv("CALLPERATOR_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("CALLPERATOR_TEST_DATABASE_URL is not set")
	}
	config, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(config.ConnConfig.Database, "test") {
		t.Fatal("billing integration tests require a database name containing test")
	}
	ctx := context.Background()
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	userID, err := uuidx.New()
	if err != nil {
		t.Fatal(err)
	}
	user := uuidx.String(userID)
	eventID := ""
	t.Cleanup(func() {
		if eventID != "" {
			_, _ = pool.Exec(ctx, `DELETE FROM integration_events WHERE provider = 'stripe' AND external_event_id IN ($1, $2)`, eventID, eventID+"_second")
		}
		_, _ = pool.Exec(ctx, `DELETE FROM credit_ledger_entries WHERE user_id = $1`, userID)
		_, _ = pool.Exec(ctx, `DELETE FROM credit_purchases WHERE user_id = $1`, userID)
		_, _ = pool.Exec(ctx, `DELETE FROM outbox_events WHERE aggregate_id = $1`, userID)
		_, _ = pool.Exec(ctx, `DELETE FROM credit_accounts WHERE user_id = $1`, userID)
		_, _ = pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, userID)
		_, _ = pool.Exec(ctx, `DELETE FROM auth.users WHERE id = $1`, userID)
	})

	if _, err = pool.Exec(ctx, `INSERT INTO auth.users (id, email) VALUES ($1, $2)`, userID, user+"@stripe-test.invalid"); err != nil {
		t.Fatal(err)
	}
	var startingBalance int64
	if err = pool.QueryRow(ctx, `SELECT balance_cents FROM credit_accounts WHERE user_id = $1`, userID).Scan(&startingBalance); err != nil {
		t.Fatal(err)
	}
	if startingBalance != 500 {
		t.Fatalf("signup balance = %d, want 500", startingBalance)
	}
	gateway := &integrationPaymentGateway{}
	first, err := StartCheckout(ctx, pool, gateway, userID, 2500, "stripe-integration-request", "https://calls.example")
	if err != nil {
		t.Fatal(err)
	}
	second, err := StartCheckout(ctx, pool, gateway, userID, 2500, "stripe-integration-request", "https://calls.example")
	if err != nil {
		t.Fatal(err)
	}
	if first != second || gateway.customers != 1 || gateway.checkouts != 1 {
		t.Fatalf("checkout replay=%+v/%+v customer calls=%d checkout calls=%d", first, second, gateway.customers, gateway.checkouts)
	}
	var purchaseID pgtype.UUID
	if err = pool.QueryRow(ctx, `SELECT id FROM credit_purchases WHERE user_id = $1 AND checkout_idempotency_key = $2`, userID, "stripe-integration-request").Scan(&purchaseID); err != nil {
		t.Fatal(err)
	}
	purchase := uuidx.String(purchaseID)
	sessionID := first.ID
	eventID = "evt_test_" + purchase

	event := payments.WebhookEvent{
		ID: eventID, Type: "checkout.session.completed",
		Checkout: &payments.CompletedCheckout{
			SessionID: sessionID, PurchaseID: purchase, UserID: user,
			PaymentIntentID: "pi_test_" + purchase, AmountCents: 2500, Currency: "usd",
		},
	}
	if err = CompleteStripeCheckout(ctx, pool, event, []byte(`{"object":"event"}`)); err != nil {
		t.Fatal(err)
	}
	// Stripe retries the same event ID and can also emit another successful event
	// for the same Checkout Session. Neither replay may grant funds again.
	if err = CompleteStripeCheckout(ctx, pool, event, []byte(`{"object":"event"}`)); err != nil {
		t.Fatal(err)
	}
	event.ID += "_second"
	event.Type = "checkout.session.async_payment_succeeded"
	if err = CompleteStripeCheckout(ctx, pool, event, []byte(`{"object":"event"}`)); err != nil {
		t.Fatal(err)
	}

	var balance int64
	var purchaseEntries, processedEvents int
	if err = pool.QueryRow(ctx, `SELECT balance_cents FROM credit_accounts WHERE user_id = $1`, userID).Scan(&balance); err != nil {
		t.Fatal(err)
	}
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM credit_ledger_entries WHERE purchase_id = $1`, purchaseID).Scan(&purchaseEntries); err != nil {
		t.Fatal(err)
	}
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM integration_events WHERE provider = 'stripe' AND external_event_id IN ($1, $2) AND status = 'processed'`, eventID, eventID+"_second").Scan(&processedEvents); err != nil {
		t.Fatal(err)
	}
	if balance != 3000 || purchaseEntries != 1 || processedEvents != 2 {
		t.Fatalf("balance=%d purchase ledger rows=%d processed events=%d", balance, purchaseEntries, processedEvents)
	}
}
