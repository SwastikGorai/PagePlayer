package config

import (
	"fmt"
	"io/fs"
	"strings"
	"testing"
	"time"
)

func validEnv() map[string]string {
	return map[string]string{
		"PUBLIC_BASE_URL":      "http://localhost:8080",
		"DATABASE_URL":         "postgres://pp:dbpass@postgres:5432/pp?sslmode=disable",
		"S3_ENDPOINT":          "http://garage:3900",
		"S3_BUCKET":            "audio",
		"S3_ACCESS_KEY_ID":     "GKabc",
		"S3_SECRET_ACCESS_KEY": "s3-secret-value",
		"TTS_ENDPOINTS":        "http://tts:8000|kokoro|1",
	}
}

func load(t *testing.T, env map[string]string, files map[string]string) (*Config, error) {
	t.Helper()
	lookup := func(k string) (string, bool) { v, ok := env[k]; return v, ok }
	read := func(name string) ([]byte, error) {
		if v, ok := files[name]; ok {
			return []byte(v), nil
		}
		return nil, fs.ErrNotExist
	}
	return LoadFrom(lookup, read)
}

func mustFailWith(t *testing.T, err error, want string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected an error mentioning %q, got nil", want)
	}
	if !strings.Contains(err.Error(), want) {
		t.Fatalf("error %q does not mention %q", err, want)
	}
}

func TestDefaults(t *testing.T) {
	c, err := load(t, validEnv(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if c.S3Region != "garage" || !c.S3ForcePathStyle {
		t.Errorf("unexpected defaults: %+v", c)
	}
	if c.AudioBaseURL != "http://localhost:8080/audio" {
		t.Errorf("AUDIO_BASE_URL default = %q", c.AudioBaseURL)
	}
	if c.PlaybackMode != PlaybackAuto || c.AllowPrivateFetch {
		t.Errorf("PLAYBACK_MODE=%q ALLOW_PRIVATE_FETCH=%v", c.PlaybackMode, c.AllowPrivateFetch)
	}
	if c.QueuePollInterval != 5*time.Second || c.RevalidateTTL != 6*time.Hour {
		t.Errorf("durations: %v %v", c.QueuePollInterval, c.RevalidateTTL)
	}
	if c.TTSThreads != 4 || c.MaxNewPostsPerSitePerDay != 200 || c.MinArticleWords != 150 || c.RetentionDays != 30 {
		t.Errorf("ints: %+v", c)
	}
	if c.SignupMode != SignupClosed || c.SessionTTL != 720*time.Hour {
		t.Errorf("SIGNUP_MODE=%q SESSION_TTL=%v", c.SignupMode, c.SessionTTL)
	}
	want := TTSEndpoint{URL: "http://tts:8000", Engine: "kokoro", Concurrency: 1}
	if len(c.TTSEndpoints) != 1 || c.TTSEndpoints[0] != want {
		t.Errorf("TTS_ENDPOINTS = %+v", c.TTSEndpoints)
	}
}

func TestMissingRequired(t *testing.T) {
	for _, key := range []string{"PUBLIC_BASE_URL", "DATABASE_URL", "S3_ENDPOINT", "S3_BUCKET", "S3_ACCESS_KEY_ID", "S3_SECRET_ACCESS_KEY", "TTS_ENDPOINTS"} {
		t.Run(key, func(t *testing.T) {
			env := validEnv()
			delete(env, key)
			_, err := load(t, env, nil)
			mustFailWith(t, err, key)
		})
	}
}

func TestInvalidValues(t *testing.T) {
	cases := map[string]string{
		"PUBLIC_BASE_URL":                "not a url",
		"AUDIO_BASE_URL":                 "ftp://x/audio",
		"S3_ENDPOINT":                    "garage:3900",
		"S3_FORCE_PATH_STYLE":            "maybe",
		"ALLOW_PRIVATE_FETCH":            "yes please",
		"PLAYBACK_MODE":                  "streaming",
		"QUEUE_POLL_INTERVAL":            "5",
		"REVALIDATE_TTL":                 "-1h",
		"TTS_THREADS":                    "four",
		"MAX_NEW_POSTS_PER_SITE_PER_DAY": "0",
		"MIN_ARTICLE_WORDS":              "-3",
		"RETENTION_DAYS":                 "1.5",
		"SIGNUP_MODE":                    "invite",
		"SESSION_TTL":                    "30",
	}
	for key, val := range cases {
		t.Run(key, func(t *testing.T) {
			env := validEnv()
			env[key] = val
			_, err := load(t, env, nil)
			mustFailWith(t, err, key)
		})
	}
}

func TestInvalidTTSEndpoints(t *testing.T) {
	for _, val := range []string{
		"http://tts:8000|kokoro",
		"http://tts:8000|kokoro|abc",
		"http://tts:8000|kokoro|0",
		"tts:8000|kokoro|1",
		"http://tts:8000||1",
		"http://tts:8000|kokoro|1,bogus",
	} {
		t.Run(val, func(t *testing.T) {
			env := validEnv()
			env["TTS_ENDPOINTS"] = val
			_, err := load(t, env, nil)
			mustFailWith(t, err, "TTS_ENDPOINTS")
		})
	}
}

func TestMultipleTTSEndpoints(t *testing.T) {
	env := validEnv()
	env["TTS_ENDPOINTS"] = "http://tts:8000|kokoro|1, http://chatterbox:8000|chatterbox|1"
	c, err := load(t, env, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.TTSEndpoints) != 2 || c.TTSEndpoints[1].Engine != "chatterbox" {
		t.Errorf("got %+v", c.TTSEndpoints)
	}
}

func TestErrorsAreAllReported(t *testing.T) {
	env := validEnv()
	delete(env, "S3_BUCKET")
	env["PLAYBACK_MODE"] = "x"
	_, err := load(t, env, nil)
	mustFailWith(t, err, "S3_BUCKET")
	mustFailWith(t, err, "PLAYBACK_MODE")
}

func TestSecretFromFile(t *testing.T) {
	env := validEnv()
	delete(env, "DATABASE_URL")
	env["DATABASE_URL_FILE"] = "/run/secrets/db"
	env["ADMIN_TOKEN_FILE"] = "/run/secrets/admin"
	files := map[string]string{
		"/run/secrets/db":    "postgres://from-file\n",
		"/run/secrets/admin": "a-long-admin-token-value\n",
	}
	c, err := load(t, env, files)
	if err != nil {
		t.Fatal(err)
	}
	if c.DatabaseURL.Reveal() != "postgres://from-file" {
		t.Errorf("DATABASE_URL = %q", c.DatabaseURL.Reveal())
	}
	if c.AdminToken.Reveal() != "a-long-admin-token-value" {
		t.Errorf("ADMIN_TOKEN = %q", c.AdminToken.Reveal())
	}
}

func TestSecretBothFormsIsError(t *testing.T) {
	env := validEnv()
	env["DATABASE_URL_FILE"] = "/run/secrets/db"
	_, err := load(t, env, map[string]string{"/run/secrets/db": "x"})
	mustFailWith(t, err, "not both")
}

func TestSecretFileMissingOrEmpty(t *testing.T) {
	env := validEnv()
	delete(env, "DATABASE_URL")
	env["DATABASE_URL_FILE"] = "/nope"
	_, err := load(t, env, nil)
	mustFailWith(t, err, "DATABASE_URL_FILE")

	_, err = load(t, env, map[string]string{"/nope": "  \n"})
	mustFailWith(t, err, "is empty")
}

func TestS3CredentialsFile(t *testing.T) {
	env := validEnv()
	delete(env, "S3_ACCESS_KEY_ID")
	delete(env, "S3_SECRET_ACCESS_KEY")
	env["S3_CREDENTIALS_FILE"] = "/run/pageplayer/s3-credentials"
	files := map[string]string{
		"/run/pageplayer/s3-credentials": "# written by garage-init\nS3_ACCESS_KEY_ID=GKfile\nS3_SECRET_ACCESS_KEY=filesecret\n",
	}
	c, err := load(t, env, files)
	if err != nil {
		t.Fatal(err)
	}
	if c.S3AccessKeyID != "GKfile" || c.S3SecretAccessKey.Reveal() != "filesecret" {
		t.Errorf("got %q / %q", c.S3AccessKeyID, c.S3SecretAccessKey.Reveal())
	}
}

func TestS3CredentialsFileErrors(t *testing.T) {
	t.Run("mixed with env", func(t *testing.T) {
		env := validEnv()
		env["S3_CREDENTIALS_FILE"] = "/c"
		_, err := load(t, env, map[string]string{"/c": "S3_ACCESS_KEY_ID=a\nS3_SECRET_ACCESS_KEY=b\n"})
		mustFailWith(t, err, "not both")
	})
	t.Run("incomplete", func(t *testing.T) {
		env := validEnv()
		delete(env, "S3_ACCESS_KEY_ID")
		delete(env, "S3_SECRET_ACCESS_KEY")
		env["S3_CREDENTIALS_FILE"] = "/c"
		_, err := load(t, env, map[string]string{"/c": "S3_ACCESS_KEY_ID=a\n"})
		mustFailWith(t, err, "S3_CREDENTIALS_FILE")
	})
	t.Run("unreadable", func(t *testing.T) {
		env := validEnv()
		delete(env, "S3_ACCESS_KEY_ID")
		delete(env, "S3_SECRET_ACCESS_KEY")
		env["S3_CREDENTIALS_FILE"] = "/missing"
		_, err := load(t, env, nil)
		mustFailWith(t, err, "S3_CREDENTIALS_FILE")
	})
}

func TestRedaction(t *testing.T) {
	env := validEnv()
	env["ADMIN_TOKEN"] = "super-secret-admin-token"
	c, err := load(t, env, nil)
	if err != nil {
		t.Fatal(err)
	}
	secrets := []string{"dbpass", "s3-secret-value", "super-secret-admin-token"}
	outputs := map[string]string{
		"Redacted": c.Redacted(),
		"%v":       fmt.Sprintf("%v", c),
		"%+v":      fmt.Sprintf("%+v", c),
		"%#v":      fmt.Sprintf("%#v", c),
	}
	for name, out := range outputs {
		for _, s := range secrets {
			if strings.Contains(out, s) {
				t.Errorf("%s output leaks %q:\n%s", name, s, out)
			}
		}
	}
	if !strings.Contains(c.Redacted(), "[redacted]") || !strings.Contains(c.Redacted(), "GKabc") {
		t.Errorf("redacted output should show [redacted] and the non-secret key ID:\n%s", c.Redacted())
	}
}

func TestSecretZeroValue(t *testing.T) {
	var s Secret
	if s.String() != "" {
		t.Errorf("empty secret prints %q", s.String())
	}
}

func TestBillingDefaults(t *testing.T) {
	c, err := load(t, validEnv(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if c.BillingEnabled() {
		t.Error("billing is on without any CASHFREE_* keys")
	}
	if c.CashfreeEnv != "sandbox" || c.CashfreeCurrency != "USD" || c.BillingTrial != 168*time.Hour || c.BillingGrace != 72*time.Hour || c.BillingAlertEmail != "" {
		t.Errorf("billing defaults: %+v", c)
	}
}

func TestCashfreeKeysMustArriveTogether(t *testing.T) {
	partial := map[string]string{
		"CASHFREE_CLIENT_ID":      "id-only",
		"CASHFREE_CLIENT_SECRET":  "secret-only",
		"CASHFREE_WEBHOOK_SECRET": "webhook-only",
	}
	for key := range partial {
		t.Run(key, func(t *testing.T) {
			env := validEnv()
			env[key] = partial[key]
			_, err := load(t, env, nil)
			mustFailWith(t, err, "must be set together")
		})
	}

	env := validEnv()
	env["CASHFREE_CLIENT_ID"] = "TEST123"
	env["CASHFREE_CLIENT_SECRET"] = "client-secret"
	env["CASHFREE_WEBHOOK_SECRET_FILE"] = "/run/secrets/webhook"
	c, err := load(t, env, map[string]string{"/run/secrets/webhook": "webhook-secret\n"})
	if err != nil {
		t.Fatal(err)
	}
	if !c.BillingEnabled() {
		t.Fatal("billing should be on with all three keys")
	}
	if c.CashfreeWebhookSecret.Reveal() != "webhook-secret" {
		t.Errorf("CASHFREE_WEBHOOK_SECRET = %q", c.CashfreeWebhookSecret.Reveal())
	}
	if c.CashfreeEnv != "sandbox" {
		t.Errorf("CASHFREE_ENV default = %q", c.CashfreeEnv)
	}

	env["CASHFREE_ENV"] = "production"
	env["CASHFREE_CURRENCY"] = "inr"
	env["BILLING_TRIAL"] = "24h"
	env["BILLING_GRACE"] = "48h"
	env["BILLING_ALERT_EMAIL"] = "ops@example.com"
	c, err = load(t, env, map[string]string{"/run/secrets/webhook": "webhook-secret\n"})
	if err != nil {
		t.Fatal(err)
	}
	if c.CashfreeEnv != "production" || c.CashfreeCurrency != "INR" || c.BillingTrial != 24*time.Hour || c.BillingGrace != 48*time.Hour || c.BillingAlertEmail != "ops@example.com" {
		t.Errorf("billing settings = %+v", c)
	}
}

func TestInvalidBillingValues(t *testing.T) {
	for key, val := range map[string]string{
		"CASHFREE_ENV":  "staging",
		"BILLING_TRIAL": "7",
		"BILLING_GRACE": "0s",
	} {
		t.Run(key+"="+val, func(t *testing.T) {
			env := validEnv()
			env[key] = val
			_, err := load(t, env, nil)
			mustFailWith(t, err, key)
		})
	}
}

func TestPlaybackModeFor(t *testing.T) {
	cases := map[string]PlaybackMode{
		"kokoro":     PlaybackProgressive,
		"chatterbox": PlaybackBackground,
		"fake":       PlaybackBackground,
		"":           PlaybackBackground,
	}
	for engine, want := range cases {
		if got := PlaybackModeFor(engine); got != want {
			t.Errorf("PlaybackModeFor(%q) = %q, want %q", engine, got, want)
		}
	}
}

func TestMailSettings(t *testing.T) {
	env := validEnv()
	env["SIGNUP_MODE"] = "open"
	_, err := load(t, env, nil)
	mustFailWith(t, err, "SMTP_URL")

	env["SMTP_URL"] = "smtp://user:pass@mail.test"
	_, err = load(t, env, nil)
	mustFailWith(t, err, "MAIL_FROM")

	env["MAIL_FROM"] = "PagePlayer <noreply@pod.test>"
	env["SIGNUP_EMAIL_DOMAINS_BLOCKED"] = " Mailinator.com, x.test"
	c, err := load(t, env, nil)
	if err != nil || len(c.BlockedEmailDomains) != 2 || c.BlockedEmailDomains[0] != "mailinator.com" {
		t.Fatalf("mail settings = %+v, %v", c, err)
	}
	if strings.Contains(c.Redacted(), "pass@") {
		t.Error("SMTP_URL password is printed")
	}
}

func TestResendSettings(t *testing.T) {
	env := validEnv()
	env["SIGNUP_MODE"] = "open"
	env["RESEND_API_KEY"] = "re-secret-value"
	_, err := load(t, env, nil)
	mustFailWith(t, err, "MAIL_FROM")

	env["MAIL_FROM"] = "PagePlayer <noreply@pod.test>"
	c, err := load(t, env, nil)
	if err != nil {
		t.Fatalf("RESEND_API_KEY alone should satisfy SIGNUP_MODE=open: %v", err)
	}
	if c.ResendAPIKey.Reveal() != "re-secret-value" {
		t.Errorf("RESEND_API_KEY = %q", c.ResendAPIKey.Reveal())
	}
	if strings.Contains(c.Redacted(), "re-secret-value") {
		t.Error("RESEND_API_KEY is printed")
	}
}

func TestMailFromWithoutSender(t *testing.T) {
	env := validEnv()
	env["SIGNUP_MODE"] = "approval"
	env["MAIL_FROM"] = "PagePlayer <noreply@pod.test>"
	_, err := load(t, env, nil)
	mustFailWith(t, err, "MAIL_FROM")
}

func TestLoginProviderNeedsBothHalves(t *testing.T) {
	env := validEnv()
	env["GOOGLE_CLIENT_ID"] = "id"
	_, err := load(t, env, nil)
	mustFailWith(t, err, "GOOGLE_CLIENT_SECRET")
	env = validEnv()
	env["GITHUB_CLIENT_SECRET"] = "secret"
	_, err = load(t, env, nil)
	mustFailWith(t, err, "GITHUB_CLIENT_ID")
}
