package cashfree

import "context"

// Fake records what billing asked Cashfree to do. VerifyWebhook is real, so
// webhook tests sign bodies with Signature and the same secret.
type Fake struct {
	WebhookSecret string
	Err           error
	CancelErr     error
	Created       []SubscriptionInput
	Cancelled     []string
	Plans         []string
	Subscription  SubscriptionState
	Payments      []Payment
}

func NewFake(webhookSecret string) *Fake {
	return &Fake{WebhookSecret: webhookSecret}
}

func (f *Fake) CreatePlan(_ context.Context, planID, _ string, _ int, _ string) error {
	f.Plans = append(f.Plans, planID)
	return f.Err
}

func (f *Fake) CreateSubscription(_ context.Context, in SubscriptionInput) (SubscriptionOutput, error) {
	f.Created = append(f.Created, in)
	return SubscriptionOutput{
		SessionID: "sess-" + in.SubscriptionID, CFSubscriptionID: "cf-" + in.SubscriptionID, Status: "INITIALIZED",
	}, f.Err
}

func (f *Fake) FetchSubscription(_ context.Context, _ string) (SubscriptionState, error) {
	return f.Subscription, f.Err
}

func (f *Fake) FetchSubscriptionPayments(_ context.Context, _ string) ([]Payment, error) {
	return f.Payments, f.Err
}

func (f *Fake) CancelSubscription(_ context.Context, subscriptionID string) error {
	f.Cancelled = append(f.Cancelled, subscriptionID)
	return f.CancelErr
}

func (f *Fake) VerifyWebhook(timestamp, body, signature string) error {
	return verifyWebhook(f.WebhookSecret, timestamp, body, signature)
}
