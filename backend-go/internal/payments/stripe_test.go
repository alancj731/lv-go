package payments

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/stripe/stripe-go/v86"
	"github.com/stripe/stripe-go/v86/webhook"
)

type recordingStripeBackend struct{ t *testing.T }

func (b *recordingStripeBackend) Call(method, path, key string, params stripe.ParamsContainer, result stripe.LastResponseSetter) error {
	b.t.Helper()
	if method != http.MethodPost || key != "sk_test" {
		b.t.Fatalf("method=%q key=%q", method, key)
	}
	switch path {
	case "/v1/customers":
		in := params.(*stripe.CustomerCreateParams)
		if stripe.StringValue(in.Email) != "person@example.com" || in.Metadata["user_id"] != "user-1" || stripe.StringValue(in.IdempotencyKey) != "callperator-customer:user-1" {
			b.t.Fatalf("unexpected customer params: %+v", in)
		}
		*result.(*stripe.Customer) = stripe.Customer{ID: "cus_test"}
	case "/v1/checkout/sessions":
		in := params.(*stripe.CheckoutSessionCreateParams)
		if stripe.StringValue(in.Customer) != "cus_test" || stripe.StringValue(in.Mode) != "payment" ||
			len(in.PaymentMethodTypes) != 1 || stripe.StringValue(in.PaymentMethodTypes[0]) != "card" ||
			in.PaymentIntentData == nil || stripe.StringValue(in.PaymentIntentData.SetupFutureUsage) != "on_session" ||
			len(in.LineItems) != 1 || in.LineItems[0].PriceData == nil || stripe.Int64Value(in.LineItems[0].PriceData.UnitAmount) != 2500 ||
			in.Metadata["purchase_id"] != "purchase-1" || in.PaymentIntentData.Metadata["purchase_id"] != "purchase-1" ||
			stripe.StringValue(in.IdempotencyKey) != "callperator-checkout:purchase-1" {
			b.t.Fatalf("unexpected Checkout params: %+v", in)
		}
		*result.(*stripe.CheckoutSession) = stripe.CheckoutSession{ID: "cs_test", URL: "https://checkout.stripe.test/session"}
	default:
		b.t.Fatalf("unexpected Stripe path %q", path)
	}
	return nil
}

func (*recordingStripeBackend) CallStreaming(string, string, string, stripe.ParamsContainer, stripe.StreamingLastResponseSetter) error {
	return errors.New("unexpected streaming call")
}
func (*recordingStripeBackend) CallRaw(string, string, string, []byte, *stripe.Params, stripe.LastResponseSetter) error {
	return errors.New("unexpected raw call")
}
func (*recordingStripeBackend) CallMultipart(string, string, string, string, *bytes.Buffer, *stripe.Params, stripe.LastResponseSetter) error {
	return errors.New("unexpected multipart call")
}
func (*recordingStripeBackend) SetMaxNetworkRetries(int64) {}

func TestStripeGatewayCreatesCustomerAndCardCheckout(t *testing.T) {
	backend := &recordingStripeBackend{t: t}
	gateway := NewStripeGateway("sk_test", "whsec_test")
	gateway.client = stripe.NewClient("sk_test", stripe.WithBackends(&stripe.Backends{API: backend, Connect: backend, Uploads: backend, MeterEvents: backend}))

	customerID, err := gateway.CreateCustomer(context.Background(), "person@example.com", "user-1")
	if err != nil || customerID != "cus_test" {
		t.Fatalf("customer=%q error=%v", customerID, err)
	}
	session, err := gateway.CreateCheckout(context.Background(), CheckoutRequest{
		PurchaseID: "purchase-1", UserID: "user-1", CustomerID: customerID, AmountCents: 2500,
		SuccessURL: "https://calls.example?billing=success", CancelURL: "https://calls.example?billing=canceled",
	})
	if err != nil || session.ID != "cs_test" || session.URL == "" {
		t.Fatalf("session=%+v error=%v", session, err)
	}
}

func TestParseWebhookVerifiesAndMapsPaidCheckout(t *testing.T) {
	const secret = "whsec_test"
	payload := []byte(fmt.Sprintf(`{
  "id":"evt_paid","object":"event","api_version":%q,"type":"checkout.session.completed",
  "data":{"object":{"id":"cs_test","object":"checkout.session","amount_total":2500,
  "currency":"usd","payment_status":"paid","payment_intent":"pi_test",
  "metadata":{"purchase_id":"11111111-1111-4111-8111-111111111111","user_id":"22222222-2222-4222-8222-222222222222"}}}
}`, stripe.APIVersion))
	signed := webhook.GenerateTestSignedPayload(&webhook.UnsignedPayload{Payload: payload, Secret: secret, Timestamp: time.Now()})

	event, err := NewStripeGateway("sk_test", secret).ParseWebhook(payload, signed.Header)
	if err != nil {
		t.Fatal(err)
	}
	if event.ID != "evt_paid" || event.Checkout == nil || event.Checkout.AmountCents != 2500 || event.Checkout.PaymentIntentID != "pi_test" {
		t.Fatalf("unexpected event: %+v", event)
	}
}

func TestParseWebhookRejectsInvalidSignature(t *testing.T) {
	_, err := NewStripeGateway("sk_test", "whsec_right").ParseWebhook([]byte(`{"id":"evt_bad"}`), "t=1,v1=bad")
	if !errors.Is(err, ErrInvalidWebhook) {
		t.Fatalf("error = %v, want ErrInvalidWebhook", err)
	}
}

func TestParseWebhookIgnoresUnpaidCheckout(t *testing.T) {
	const secret = "whsec_test"
	payload := []byte(fmt.Sprintf(`{"id":"evt_unpaid","object":"event","api_version":%q,"type":"checkout.session.completed","data":{"object":{"id":"cs_test","object":"checkout.session","payment_status":"unpaid"}}}`, stripe.APIVersion))
	signed := webhook.GenerateTestSignedPayload(&webhook.UnsignedPayload{Payload: payload, Secret: secret, Timestamp: time.Now()})
	event, err := NewStripeGateway("sk_test", secret).ParseWebhook(payload, signed.Header)
	if err != nil || event.Checkout != nil {
		t.Fatalf("event=%+v error=%v", event, err)
	}
}
