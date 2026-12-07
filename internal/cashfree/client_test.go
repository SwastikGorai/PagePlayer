package cashfree

import (
	"context"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"
)

func respond(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Body:       io.NopCloser(strings.NewReader(body)),
		Header:     http.Header{"Content-Type": []string{"application/json"}},
	}
}

type roundTrip struct {
	bodies  []string
	paths   []string
	headers []http.Header
	reply   func(n int) *http.Response
}

func (rt *roundTrip) RoundTrip(req *http.Request) (*http.Response, error) {
	var body string
	if req.Body != nil {
		raw, _ := io.ReadAll(req.Body)
		body = string(raw)
	}
	rt.bodies = append(rt.bodies, body)
	rt.paths = append(rt.paths, req.URL.Path)
	rt.headers = append(rt.headers, req.Header.Clone())
	return rt.reply(len(rt.bodies)), nil
}

func header(h http.Header, key string) string {
	if v := h[key]; len(v) > 0 {
		return v[0]
	}
	return ""
}

func newTestClient(rt *roundTrip) Client {
	return New("TEST1000", "test-client-secret", "whsec_test", "sandbox", &http.Client{Transport: rt})
}

func TestSignatureVectors(t *testing.T) {
	if got := Signature("key", "", "The quick brown fox jumps over the lazy dog"); got != "97yD9DBThCSxMpjmqm+xQ+9NWaFJRhdZl0edvC0aPNg=" {
		t.Fatalf("rfc vector = %s", got)
	}
	body := `{"type":"PAYMENT_SUCCESS","data":{}}`
	if got := Signature("whsec_test", "1701697478", body); got != "RPSR49L9syQTMQG6qOcQLnIKsyWVt19JRgmvcyOvEtI=" {
		t.Fatalf("webhook vector = %s", got)
	}
}

func TestVerifyWebhook(t *testing.T) {
	body := `{"type":"SUBSCRIPTION_STATUS"}`
	now := time.Now().Unix()
	cases := []struct {
		name      string
		timestamp string
		signature string
	}{
		{"valid", itoa(now), Signature("whsec_test", itoa(now), body)},
		{"wrong signature", itoa(now), Signature("other", itoa(now), body)},
		{"wrong body", itoa(now), Signature("whsec_test", itoa(now), body+" ")},
		{"stale timestamp", itoa(now - 11*60), Signature("whsec_test", itoa(now-11*60), body)},
		{"future timestamp", itoa(now + 11*60), Signature("whsec_test", itoa(now+11*60), body)},
		{"not a timestamp", "yesterday", Signature("whsec_test", "yesterday", body)},
		{"empty signature", itoa(now), ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := verifyWebhook("whsec_test", tc.timestamp, body, tc.signature)
			if tc.name == "valid" && err != nil {
				t.Fatalf("valid webhook = %v", err)
			}
			if tc.name != "valid" && err == nil {
				t.Fatal("an invalid webhook passed")
			}
		})
	}
	// just inside the window
	err := verifyWebhook("whsec_test", itoa(now-4*60), body, Signature("whsec_test", itoa(now-4*60), body))
	if err != nil {
		t.Fatalf("4 minutes old = %v", err)
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

func TestCancelIsIdempotent(t *testing.T) {
	rt := &roundTrip{reply: func(n int) *http.Response {
		if n == 1 {
			return respond(400, `{"message":"subscription is already cancelled"}`)
		}
		return respond(200, `{"subscription_status":"CUSTOMER_CANCELLED"}`)
	}}
	c := newTestClient(rt)

	if err := c.CancelSubscription(context.Background(), "pp-sub-1"); err != nil {
		t.Fatalf("cancel of an already cancelled mandate = %v", err)
	}
	if len(rt.paths) != 2 || rt.paths[0] != "/pg/subscriptions/pp-sub-1/manage" || rt.paths[1] != "/pg/subscriptions/pp-sub-1" {
		t.Fatalf("paths = %v", rt.paths)
	}
	if rt.bodies[0] == "" || !strings.Contains(rt.bodies[0], `"action":"CANCEL"`) {
		t.Fatalf("cancel body = %s", rt.bodies[0])
	}

	rt = &roundTrip{reply: func(n int) *http.Response {
		if n == 1 {
			return respond(400, `{"message":"subscription is already cancelled"}`)
		}
		return respond(200, `{"subscription_status":"ACTIVE"}`)
	}}
	c = newTestClient(rt)
	if err := c.CancelSubscription(context.Background(), "pp-sub-1"); err == nil {
		t.Fatal("a live mandate that failed to cancel must be an error")
	}
}

func TestCreateSubscriptionRequest(t *testing.T) {
	rt := &roundTrip{reply: func(int) *http.Response {
		return respond(200, `{"subscription_id":"pp-sub-1","subscription_session_id":"sess-123",
			"subscription_status":"INITIALIZED","cf_subscription_id":"cf-9"}`)
	}}
	c := newTestClient(rt)
	fcd := time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)
	out, err := c.CreateSubscription(context.Background(), SubscriptionInput{
		SubscriptionID: "pp-sub-1", PlanID: "pp-plan-pro-500-1", PlanName: "Pro", Currency: "USD",
		AmountCents: 500, CustomerEmail: "a@example.com", CustomerName: "A", CustomerPhone: "+15550001111",
		FirstChargeTime: &fcd, ReturnURL: "http://pod.test/app/?billing=return",
	})
	if err != nil {
		t.Fatal(err)
	}
	if out.SessionID != "sess-123" || out.Status != "INITIALIZED" || out.CFSubscriptionID != "cf-9" {
		t.Fatalf("out = %+v", out)
	}
	body := rt.bodies[0]
	for _, want := range []string{
		`"subscription_id":"pp-sub-1"`, `"customer_email":"a@example.com"`, `"customer_phone":"+15550001111"`,
		`"plan_id":"pp-plan-pro-500-1"`, `"subscription_first_charge_time":"2026-12-13T10:00:00Z"`,
		`"return_url":"http://pod.test/app/?billing=return"`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("body misses %s: %s", want, body)
		}
	}
	if strings.Contains(body, "authorization_details") {
		t.Fatalf("authorization details sent: %s", body)
	}
	if h := rt.headers[0]; header(h, "x-client-id") != "TEST1000" || header(h, "x-client-secret") != "test-client-secret" || header(h, "x-api-version") == "" {
		t.Fatalf("headers = %v", h)
	}
	if rt.paths[0] != "/pg/subscriptions" {
		t.Fatalf("path = %s", rt.paths[0])
	}

	// without a first charge time the field is omitted: Cashfree charges as
	// soon as the mandate is active
	if _, err := c.CreateSubscription(context.Background(), SubscriptionInput{
		SubscriptionID: "pp-sub-2", PlanID: "p", PlanName: "Pro", Currency: "USD", AmountCents: 500,
		CustomerEmail: "b@example.com", CustomerPhone: "+15550001112",
	}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(rt.bodies[1], "subscription_first_charge_time") {
		t.Fatalf("unexpected first charge time: %s", rt.bodies[1])
	}
}

func TestFetchSubscriptionAndPayments(t *testing.T) {
	rt := &roundTrip{reply: func(n int) *http.Response {
		if n == 1 {
			return respond(200, `{"subscription_status":"ACTIVE","subscription_first_charge_time":"2026-12-13 10:00:00","next_schedule_date":"2027-01-13"}`)
		}
		return respond(200, `[{"payment_id":"pay-1","payment_type":"CHARGE","payment_status":"SUCCESS",
			"payment_amount":5,"payment_schedule_date":"2026-12-13 12:00:00","cf_subscription_id":"cf-9"},
			{"payment_id":"pay-2","payment_type":"AUTH","payment_status":"SUCCESS","payment_amount":1,"cf_subscription_id":"cf-9"}]`)
	}}
	c := newTestClient(rt)

	state, err := c.FetchSubscription(context.Background(), "pp-sub-1")
	if err != nil || state.Status != "ACTIVE" {
		t.Fatalf("state = %+v, %v", state, err)
	}
	if state.FirstChargeTime == nil || !state.FirstChargeTime.Equal(time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)) {
		t.Fatalf("first charge = %v", state.FirstChargeTime)
	}
	if state.NextScheduleDate == nil || state.NextScheduleDate.Format("2006-01-02") != "2027-01-13" {
		t.Fatalf("next schedule = %v", state.NextScheduleDate)
	}

	payments, err := c.FetchSubscriptionPayments(context.Background(), "pp-sub-1")
	if err != nil || len(payments) != 2 {
		t.Fatalf("payments = %v, %v", payments, err)
	}
	if payments[0].PaymentID != "pay-1" || payments[0].Type != "CHARGE" || payments[0].Status != "SUCCESS" || payments[0].AmountCents != 500 {
		t.Fatalf("payment 1 = %+v", payments[0])
	}
	if payments[0].Time == nil || payments[0].Time.Format("2006-01-02") != "2026-12-13" {
		t.Fatalf("payment 1 time = %v", payments[0].Time)
	}
	if payments[1].Type != "AUTH" || payments[1].AmountCents != 100 {
		t.Fatalf("payment 2 = %+v", payments[1])
	}
}

func TestCreatePlanRequest(t *testing.T) {
	rt := &roundTrip{reply: func(int) *http.Response {
		return respond(200, `{"plan_id":"pp-plan-pro-500-1","plan_status":"ACTIVE"}`)
	}}
	c := newTestClient(rt)
	if err := c.CreatePlan(context.Background(), "pp-plan-pro-500-1", "Pro", 500, "USD"); err != nil {
		t.Fatal(err)
	}
	body := rt.bodies[0]
	for _, want := range []string{
		`"plan_id":"pp-plan-pro-500-1"`, `"plan_name":"Pro"`, `"plan_type":"PERIODIC"`,
		`"plan_currency":"USD"`, `"plan_recurring_amount":5`, `"plan_max_amount":5`, `"plan_interval_type":"MONTH"`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("body misses %s: %s", want, body)
		}
	}
	if rt.paths[0] != "/pg/plans" {
		t.Fatalf("path = %s", rt.paths[0])
	}
}
