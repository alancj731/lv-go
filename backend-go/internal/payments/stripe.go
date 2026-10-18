package payments

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/stripe/stripe-go/v86"
	"github.com/stripe/stripe-go/v86/webhook"
)

var ErrInvalidWebhook = errors.New("invalid Stripe webhook")

type CheckoutRequest struct {
	PurchaseID, UserID, CustomerID string
	AmountCents                    int64
	SuccessURL, CancelURL          string
}

type CheckoutSession struct {
	ID  string
	URL string
}

type CompletedCheckout struct {
	SessionID, PurchaseID, UserID, PaymentIntentID string
	AmountCents                                    int64
	Currency                                       string
}

type WebhookEvent struct {
	ID       string
	Type     string
	Checkout *CompletedCheckout
}

type Gateway interface {
	CreateCustomer(context.Context, string, string) (string, error)
	CreateCheckout(context.Context, CheckoutRequest) (CheckoutSession, error)
	ParseWebhook([]byte, string) (WebhookEvent, error)
}

type StripeGateway struct {
	client        *stripe.Client
	webhookSecret string
}

func NewStripeGateway(secretKey, webhookSecret string) *StripeGateway {
	return &StripeGateway{client: stripe.NewClient(secretKey), webhookSecret: webhookSecret}
}

func (g *StripeGateway) CreateCustomer(ctx context.Context, email, userID string) (string, error) {
	params := &stripe.CustomerCreateParams{
		Email:    stripe.String(email),
		Metadata: map[string]string{"user_id": userID},
	}
	params.SetIdempotencyKey("callperator-customer:" + userID)
	customer, err := g.client.V1Customers.Create(ctx, params)
	if err != nil {
		return "", fmt.Errorf("create Stripe customer: %w", err)
	}
	return customer.ID, nil
}

func (g *StripeGateway) CreateCheckout(ctx context.Context, in CheckoutRequest) (CheckoutSession, error) {
	metadata := map[string]string{"purchase_id": in.PurchaseID, "user_id": in.UserID}
	params := &stripe.CheckoutSessionCreateParams{
		Mode:              stripe.String(stripe.CheckoutSessionModePayment),
		Customer:          stripe.String(in.CustomerID),
		ClientReferenceID: stripe.String(in.PurchaseID),
		SuccessURL:        stripe.String(in.SuccessURL),
		CancelURL:         stripe.String(in.CancelURL),
		PaymentMethodTypes: stripe.StringSlice([]string{
			"card",
		}),
		LineItems: []*stripe.CheckoutSessionCreateLineItemParams{{
			Quantity: stripe.Int64(1),
			PriceData: &stripe.CheckoutSessionCreateLineItemPriceDataParams{
				Currency:   stripe.String("usd"),
				UnitAmount: stripe.Int64(in.AmountCents),
				ProductData: &stripe.CheckoutSessionCreateLineItemPriceDataProductDataParams{
					Name:        stripe.String(fmt.Sprintf("$%d Callperator call credit", in.AmountCents/100)),
					Description: stripe.String("Prepaid credit for outbound AI calls"),
				},
			},
		}},
		Metadata: metadata,
		PaymentIntentData: &stripe.CheckoutSessionCreatePaymentIntentDataParams{
			Metadata:         metadata,
			ReceiptEmail:     nil,
			SetupFutureUsage: stripe.String("on_session"),
		},
	}
	params.SetIdempotencyKey("callperator-checkout:" + in.PurchaseID)
	session, err := g.client.V1CheckoutSessions.Create(ctx, params)
	if err != nil {
		return CheckoutSession{}, fmt.Errorf("create Stripe Checkout Session: %w", err)
	}
	if session.ID == "" || session.URL == "" {
		return CheckoutSession{}, errors.New("Stripe returned an incomplete Checkout Session")
	}
	return CheckoutSession{ID: session.ID, URL: session.URL}, nil
}

func (g *StripeGateway) ParseWebhook(payload []byte, signature string) (WebhookEvent, error) {
	event, err := webhook.ConstructEvent(payload, signature, g.webhookSecret)
	if err != nil {
		return WebhookEvent{}, fmt.Errorf("%w: %v", ErrInvalidWebhook, err)
	}
	out := WebhookEvent{ID: event.ID, Type: string(event.Type)}
	if event.Type != stripe.EventTypeCheckoutSessionCompleted && event.Type != stripe.EventTypeCheckoutSessionAsyncPaymentSucceeded {
		return out, nil
	}
	var session stripe.CheckoutSession
	if event.Data == nil || json.Unmarshal(event.Data.Raw, &session) != nil {
		return WebhookEvent{}, fmt.Errorf("%w: checkout session payload is invalid", ErrInvalidWebhook)
	}
	if session.PaymentStatus != stripe.CheckoutSessionPaymentStatusPaid {
		return out, nil
	}
	paymentIntentID := ""
	if session.PaymentIntent != nil {
		paymentIntentID = session.PaymentIntent.ID
	}
	out.Checkout = &CompletedCheckout{
		SessionID:       session.ID,
		PurchaseID:      session.Metadata["purchase_id"],
		UserID:          session.Metadata["user_id"],
		PaymentIntentID: paymentIntentID,
		AmountCents:     session.AmountTotal,
		Currency:        string(session.Currency),
	}
	if out.ID == "" || out.Checkout.SessionID == "" || out.Checkout.PurchaseID == "" || out.Checkout.UserID == "" || out.Checkout.PaymentIntentID == "" {
		return WebhookEvent{}, fmt.Errorf("%w: checkout session identifiers are missing", ErrInvalidWebhook)
	}
	return out, nil
}
