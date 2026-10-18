package httpapi

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/alancj731/lv-go/backend-go/internal/payments"
)

type fakePaymentGateway struct {
	webhook payments.WebhookEvent
	err     error
}

func (f *fakePaymentGateway) CreateCustomer(context.Context, string, string) (string, error) {
	return "cus_test", f.err
}
func (f *fakePaymentGateway) CreateCheckout(context.Context, payments.CheckoutRequest) (payments.CheckoutSession, error) {
	return payments.CheckoutSession{ID: "cs_test", URL: "https://checkout.stripe.test/session"}, f.err
}
func (f *fakePaymentGateway) ParseWebhook([]byte, string) (payments.WebhookEvent, error) {
	return f.webhook, f.err
}

func TestCreateCreditCheckoutValidatesAmountAndIdempotencyBeforeDatabase(t *testing.T) {
	server := &Server{log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	for _, test := range []struct {
		name, body, key string
	}{
		{name: "unsupported amount", body: `{"amount_cents":1150}`, key: "request-1"},
		{name: "missing key", body: `{"amount_cents":1000}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/v1/billing/checkout", strings.NewReader(test.body))
			if test.key != "" {
				req.Header.Set("Idempotency-Key", test.key)
			}
			response := httptest.NewRecorder()
			server.createCreditCheckout(response, req)
			if response.Code != http.StatusUnprocessableEntity {
				t.Fatalf("status = %d, want %d", response.Code, http.StatusUnprocessableEntity)
			}
		})
	}
}

func TestLedgerHistory(t *testing.T) {
	for _, test := range []struct {
		name    string
		input   string
		want    string
		wantErr bool
	}{
		{name: "unfiltered", input: "", want: ""},
		{name: "usage", input: "usage", want: "usage"},
		{name: "payment", input: "payment", want: "payment"},
		{name: "trimmed", input: " payment ", want: "payment"},
		{name: "unsupported", input: "all", wantErr: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, err := ledgerHistory(test.input)
			if (err != nil) != test.wantErr {
				t.Fatalf("error=%v wantErr=%v", err, test.wantErr)
			}
			if got != test.want {
				t.Fatalf("history=%q want %q", got, test.want)
			}
		})
	}
}

func TestListLedgerRejectsUnsupportedHistoryBeforeDatabase(t *testing.T) {
	server := &Server{}
	request := httptest.NewRequest(http.MethodGet, "/v1/billing/ledger?history=all", nil)
	response := httptest.NewRecorder()

	server.listLedger(response, request)

	if response.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusUnprocessableEntity)
	}
	if !strings.Contains(response.Body.String(), `"code":"invalid_history"`) {
		t.Fatalf("response = %s, want invalid_history error", response.Body.String())
	}
}

func TestStripeWebhookRejectsInvalidSignature(t *testing.T) {
	server := &Server{
		paymentGateway: &fakePaymentGateway{err: payments.ErrInvalidWebhook},
		log:            slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	req := httptest.NewRequest(http.MethodPost, "/webhooks/stripe", strings.NewReader(`{}`))
	response := httptest.NewRecorder()
	server.stripeWebhook(response, req)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusBadRequest)
	}
}

func TestStripeWebhookAcksPermanentMismatch(t *testing.T) {
	// A malformed purchase reference makes CompleteStripeCheckout return
	// ErrPurchaseMismatch before it touches the database, so a nil pool is fine.
	server := &Server{
		paymentGateway: &fakePaymentGateway{webhook: payments.WebhookEvent{
			ID: "evt_mismatch", Type: "checkout.session.completed",
			Checkout: &payments.CompletedCheckout{
				SessionID: "cs_mismatch", PurchaseID: "not-a-uuid", UserID: "user-1",
				PaymentIntentID: "pi_mismatch", AmountCents: 2500, Currency: "usd",
			},
		}},
		log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	req := httptest.NewRequest(http.MethodPost, "/webhooks/stripe", strings.NewReader(`{}`))
	response := httptest.NewRecorder()
	server.stripeWebhook(response, req)
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusOK)
	}
}
