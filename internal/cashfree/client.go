package cashfree

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	cashfreepg "github.com/cashfree/cashfree-pg/v6"
)

// Client is everything billing needs from Cashfree. A nil Client means
// billing is off.
type Client interface {
	CreatePlan(ctx context.Context, planID, name string, amountCents int, currency string) error
	CreateSubscription(ctx context.Context, in SubscriptionInput) (SubscriptionOutput, error)
	FetchSubscription(ctx context.Context, subscriptionID string) (SubscriptionState, error)
	FetchSubscriptionPayments(ctx context.Context, subscriptionID string) ([]Payment, error)
	CancelSubscription(ctx context.Context, subscriptionID string) error
	VerifyWebhook(timestamp, body, signature string) error
}

type SubscriptionInput struct {
	SubscriptionID  string
	PlanID          string
	PlanName        string
	Currency        string
	AmountCents     int
	CustomerEmail   string
	CustomerName    string
	CustomerPhone   string
	FirstChargeTime *time.Time // nil: charge as soon as the mandate is active
	ReturnURL       string     // where the hosted checkout lands the browser
}

type SubscriptionOutput struct {
	SessionID        string
	CFSubscriptionID string
	Status           string
}

type SubscriptionState struct {
	Status           string
	FirstChargeTime  *time.Time
	NextScheduleDate *time.Time
}

type Payment struct {
	PaymentID        string
	Type             string // CHARGE or AUTH
	Status           string // SUCCESS, FAILED, ...
	AmountCents      int
	Time             *time.Time
	CFSubscriptionID string
}

const (
	cancelAction  = "CANCEL"
	timeFormat    = "2006-01-02 15:04:05"
	webhookWindow = 5 * time.Minute
)

var timeLayouts = []string{time.RFC3339, timeFormat, "2006-01-02"}

// Signature is Cashfree's webhook scheme: Base64(HMAC-SHA256(secret, timestamp + rawBody)).
func Signature(secret, timestamp, body string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(timestamp))
	mac.Write([]byte(body))
	return base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

func verifyWebhook(secret, timestamp, body, signature string) error {
	ts, err := strconv.ParseInt(timestamp, 10, 64)
	if err != nil {
		return errors.New("cashfree: bad webhook timestamp")
	}
	if drift := time.Since(time.Unix(ts, 0)); drift > webhookWindow || drift < -webhookWindow {
		return errors.New("cashfree: webhook timestamp outside the window")
	}
	if subtle.ConstantTimeCompare([]byte(Signature(secret, timestamp, body)), []byte(signature)) != 1 {
		return errors.New("cashfree: webhook signature mismatch")
	}
	return nil
}

func parseTime(s *string) *time.Time {
	if s == nil || *s == "" {
		return nil
	}
	for _, layout := range timeLayouts {
		if t, err := time.Parse(layout, *s); err == nil {
			return &t
		}
	}
	return nil
}

func cents(amount float32) int { return int(amount*100 + 0.5) }

type client struct {
	cf            *cashfreepg.Cashfree
	http          *http.Client
	webhookSecret string
}

func New(clientID, clientSecret, webhookSecret, env string, httpClient *http.Client) Client {
	environment := cashfreepg.SANDBOX
	if strings.EqualFold(env, "production") {
		environment = cashfreepg.PRODUCTION
	}
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 10 * time.Second}
	}
	return &client{
		cf: &cashfreepg.Cashfree{
			XClientId: &clientID, XClientSecret: &clientSecret, XEnvironment: &environment,
		},
		http:          httpClient,
		webhookSecret: webhookSecret,
	}
}

func (c *client) CreatePlan(ctx context.Context, planID, name string, amountCents int, currency string) error {
	amount := float32(amountCents) / 100
	cycles, planType, intervalType := int32(1), "PERIODIC", "MONTH"
	_, _, err := c.cf.SubsCreatePlanWithContext(ctx, &cashfreepg.CreatePlanRequest{
		PlanId: planID, PlanName: name, PlanType: planType, PlanCurrency: &currency,
		PlanRecurringAmount: &amount, PlanMaxAmount: amount, PlanIntervals: &cycles, PlanIntervalType: &intervalType,
	}, nil, nil, c.http)
	return err
}

func (c *client) CreateSubscription(ctx context.Context, in SubscriptionInput) (SubscriptionOutput, error) {
	amount := float32(in.AmountCents) / 100
	name, planID, currency, planType := in.PlanName, in.PlanID, in.Currency, "PERIODIC"
	req := cashfreepg.CreateSubscriptionRequest{
		SubscriptionId: in.SubscriptionID,
		CustomerDetails: cashfreepg.SubscriptionCustomerDetails{
			CustomerEmail: in.CustomerEmail, CustomerPhone: in.CustomerPhone, CustomerName: &in.CustomerName,
		},
		PlanDetails: cashfreepg.CreateSubscriptionRequestPlanDetails{
			PlanId: &planID, PlanName: &name, PlanType: &planType, PlanCurrency: &currency, PlanAmount: &amount,
		},
	}
	if in.FirstChargeTime != nil {
		first := in.FirstChargeTime.UTC().Format(time.RFC3339) // the API demands ISO8601, not "2006-01-02 15:04:05"
		req.SubscriptionFirstChargeTime = &first
	}
	if in.ReturnURL != "" {
		req.SubscriptionMeta = &cashfreepg.CreateSubscriptionRequestSubscriptionMeta{ReturnUrl: &in.ReturnURL}
	}
	entity, _, err := c.cf.SubsCreateSubscriptionWithContext(ctx, &req, nil, nil, c.http)
	if err != nil {
		return SubscriptionOutput{}, err
	}
	return SubscriptionOutput{
		SessionID:        str(entity.SubscriptionSessionId),
		CFSubscriptionID: str(entity.CfSubscriptionId),
		Status:           str(entity.SubscriptionStatus),
	}, nil
}

func (c *client) FetchSubscription(ctx context.Context, subscriptionID string) (SubscriptionState, error) {
	entity, _, err := c.cf.SubsFetchSubscriptionWithContext(ctx, subscriptionID, nil, nil, c.http)
	if err != nil {
		return SubscriptionState{}, err
	}
	return SubscriptionState{
		Status:           str(entity.SubscriptionStatus),
		FirstChargeTime:  parseTime(entity.SubscriptionFirstChargeTime),
		NextScheduleDate: parseTime(entity.NextScheduleDate),
	}, nil
}

func (c *client) FetchSubscriptionPayments(ctx context.Context, subscriptionID string) ([]Payment, error) {
	entities, _, err := c.cf.SubsFetchSubscriptionPaymentsWithContext(ctx, subscriptionID, nil, nil, c.http)
	if err != nil {
		return nil, err
	}
	payments := make([]Payment, 0, len(entities))
	for _, e := range entities {
		at := parseTime(e.PaymentScheduleDate)
		if at == nil {
			at = parseTime(e.PaymentInitiatedDate)
		}
		payments = append(payments, Payment{
			PaymentID:        str(e.PaymentId),
			Type:             str(e.PaymentType),
			Status:           str(e.PaymentStatus),
			AmountCents:      cents(ptrFloat(e.PaymentAmount)),
			Time:             at,
			CFSubscriptionID: str(e.CfSubscriptionId),
		})
	}
	return payments, nil
}

// CancelSubscription is idempotent: a mandate that is already cancelled at
// Cashfree counts as cancelled.
func (c *client) CancelSubscription(ctx context.Context, subscriptionID string) error {
	req := cashfreepg.ManageSubscriptionRequest{SubscriptionId: subscriptionID, Action: cancelAction}
	_, _, err := c.cf.SubsManageSubscriptionWithContext(ctx, subscriptionID, &req, nil, nil, c.http)
	if err == nil {
		return nil
	}
	if state, ferr := c.FetchSubscription(ctx, subscriptionID); ferr == nil && isCancelled(state.Status) {
		return nil
	}
	return err
}

func isCancelled(status string) bool {
	return status == "CANCELLED" || status == "CUSTOMER_CANCELLED"
}

func (c *client) VerifyWebhook(timestamp, body, signature string) error {
	return verifyWebhook(c.webhookSecret, timestamp, body, signature)
}

func str(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func ptrFloat(f *float32) float32 {
	if f == nil {
		return 0
	}
	return *f
}
