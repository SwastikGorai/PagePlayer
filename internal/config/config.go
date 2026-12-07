package config

import (
	"bufio"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

type PlaybackMode string

const (
	PlaybackAuto        PlaybackMode = "auto"
	PlaybackProgressive PlaybackMode = "progressive"
	PlaybackBackground  PlaybackMode = "background"
)

func PlaybackModeFor(engine string) PlaybackMode {
	if engine == "kokoro" {
		return PlaybackProgressive
	}
	return PlaybackBackground
}

type SignupMode string

const (
	SignupClosed   SignupMode = "closed"
	SignupApproval SignupMode = "approval"
	SignupOpen     SignupMode = "open"
)

type TTSEndpoint struct {
	URL         string
	Engine      string
	Concurrency int
}

type Secret string

func (s Secret) String() string {
	if s == "" {
		return ""
	}
	return "[redacted]"
}

func (s Secret) GoString() string { return s.String() }

func (s Secret) Reveal() string { return string(s) }

type Config struct {
	PublicBaseURL string
	AudioBaseURL  string
	DatabaseURL   Secret

	S3Endpoint        string
	S3Region          string
	S3Bucket          string
	S3AccessKeyID     string
	S3SecretAccessKey Secret
	S3ForcePathStyle  bool

	TTSEndpoints []TTSEndpoint
	TTSThreads   int

	AllowPrivateFetch        bool
	TrustProxyHeaders        bool
	PlaybackMode             PlaybackMode
	QueuePollInterval        time.Duration
	RevalidateTTL            time.Duration
	MaxNewPostsPerSitePerDay int
	MinArticleWords          int
	RetentionDays            int
	AdminToken               Secret
	SignupMode               SignupMode
	SessionTTL               time.Duration

	SMTPURL             Secret
	ResendAPIKey        Secret
	MailFrom            string
	TermsURL            string
	PrivacyURL          string
	BlockedEmailDomains []string

	GoogleClientID     string
	GoogleClientSecret Secret
	GitHubClientID     string
	GitHubClientSecret Secret

	CashfreeClientID      string
	CashfreeClientSecret  Secret
	CashfreeWebhookSecret Secret
	CashfreeEnv           string
	CashfreeCurrency      string
	BillingTrial          time.Duration
	BillingGrace          time.Duration
	BillingAlertEmail     string
}

func (c *Config) BillingEnabled() bool {
	return c.CashfreeClientID != "" && c.CashfreeClientSecret != "" && c.CashfreeWebhookSecret != ""
}

func Load() (*Config, error) {
	return LoadFrom(os.LookupEnv, os.ReadFile)
}

type LookupFunc func(key string) (string, bool)

type ReadFileFunc func(name string) ([]byte, error)

func LoadFrom(lookup LookupFunc, readFile ReadFileFunc) (*Config, error) {
	l := &loader{lookup: lookup, readFile: readFile}
	c := &Config{}

	c.PublicBaseURL = l.url("PUBLIC_BASE_URL", true)
	c.AudioBaseURL = l.url("AUDIO_BASE_URL", false)
	if c.AudioBaseURL == "" && c.PublicBaseURL != "" {
		c.AudioBaseURL = strings.TrimRight(c.PublicBaseURL, "/") + "/audio"
	}
	c.DatabaseURL = l.secret("DATABASE_URL", true)

	c.S3Endpoint = l.url("S3_ENDPOINT", true)
	c.S3Region = l.str("S3_REGION", "garage")
	c.S3Bucket = l.required("S3_BUCKET")
	c.S3ForcePathStyle = l.boolean("S3_FORCE_PATH_STYLE", true)
	c.S3AccessKeyID, c.S3SecretAccessKey = l.s3Credentials()

	c.TTSEndpoints = l.ttsEndpoints("TTS_ENDPOINTS")
	c.TTSThreads = l.positiveInt("TTS_THREADS", 4)

	c.AllowPrivateFetch = l.boolean("ALLOW_PRIVATE_FETCH", false)
	c.TrustProxyHeaders = l.boolean("TRUST_PROXY_HEADERS", false)
	c.PlaybackMode = l.playbackMode("PLAYBACK_MODE")
	c.QueuePollInterval = l.duration("QUEUE_POLL_INTERVAL", 5*time.Second)
	c.RevalidateTTL = l.duration("REVALIDATE_TTL", 6*time.Hour)
	c.MaxNewPostsPerSitePerDay = l.positiveInt("MAX_NEW_POSTS_PER_SITE_PER_DAY", 200)
	c.MinArticleWords = l.positiveInt("MIN_ARTICLE_WORDS", 150)
	c.RetentionDays = l.positiveInt("RETENTION_DAYS", 30)
	c.AdminToken = l.secret("ADMIN_TOKEN", false)
	c.SignupMode = l.signupMode("SIGNUP_MODE")
	c.SessionTTL = l.duration("SESSION_TTL", 720*time.Hour)
	c.SMTPURL = l.secret("SMTP_URL", false)
	c.ResendAPIKey = l.secret("RESEND_API_KEY", false)
	c.MailFrom = l.str("MAIL_FROM", "")
	c.TermsURL = l.url("TERMS_URL", false)
	c.PrivacyURL = l.url("PRIVACY_URL", false)
	for _, d := range strings.Split(strings.ToLower(l.str("SIGNUP_EMAIL_DOMAINS_BLOCKED", "")), ",") {
		if d = strings.TrimSpace(d); d != "" {
			c.BlockedEmailDomains = append(c.BlockedEmailDomains, d)
		}
	}
	c.GoogleClientID = l.str("GOOGLE_CLIENT_ID", "")
	c.GoogleClientSecret = l.secret("GOOGLE_CLIENT_SECRET", false)
	c.GitHubClientID = l.str("GITHUB_CLIENT_ID", "")
	c.GitHubClientSecret = l.secret("GITHUB_CLIENT_SECRET", false)
	c.CashfreeClientID = l.str("CASHFREE_CLIENT_ID", "")
	c.CashfreeClientSecret = l.secret("CASHFREE_CLIENT_SECRET", false)
	c.CashfreeWebhookSecret = l.secret("CASHFREE_WEBHOOK_SECRET", false)
	c.CashfreeEnv = l.cashfreeEnv("CASHFREE_ENV")
	c.CashfreeCurrency = l.currency("CASHFREE_CURRENCY")
	c.BillingTrial = l.duration("BILLING_TRIAL", 168*time.Hour)
	c.BillingGrace = l.duration("BILLING_GRACE", 72*time.Hour)
	c.BillingAlertEmail = l.str("BILLING_ALERT_EMAIL", "")
	if set := countSet(c.CashfreeClientID != "", c.CashfreeClientSecret != "", c.CashfreeWebhookSecret != ""); set != 0 && set != 3 {
		l.fail("CASHFREE_CLIENT_ID", "CASHFREE_CLIENT_ID, CASHFREE_CLIENT_SECRET and CASHFREE_WEBHOOK_SECRET must be set together")
	}
	if (c.GoogleClientID == "") != (c.GoogleClientSecret == "") {
		l.fail("GOOGLE_CLIENT_ID", "and GOOGLE_CLIENT_SECRET must be set together")
	}
	if (c.GitHubClientID == "") != (c.GitHubClientSecret == "") {
		l.fail("GITHUB_CLIENT_ID", "and GITHUB_CLIENT_SECRET must be set together")
	}
	switch {
	case (c.ResendAPIKey != "" || c.SMTPURL != "") && c.MailFrom == "":
		l.fail("MAIL_FROM", "is required when RESEND_API_KEY or SMTP_URL is set")
	case c.ResendAPIKey == "" && c.SMTPURL == "" && c.SignupMode == SignupOpen:
		l.fail("RESEND_API_KEY", "or SMTP_URL is required when SIGNUP_MODE=open, so new accounts can confirm their email")
	case c.MailFrom != "" && c.ResendAPIKey == "" && c.SMTPURL == "":
		l.fail("MAIL_FROM", "is set but neither RESEND_API_KEY nor SMTP_URL reached the server, so no mail would be sent")
	}

	if len(l.errs) > 0 {
		return nil, errors.Join(l.errs...)
	}
	return c, nil
}

func (c *Config) Redacted() string {
	var b strings.Builder
	w := func(k string, v any) { fmt.Fprintf(&b, "  %s=%v\n", k, v) }
	w("PUBLIC_BASE_URL", c.PublicBaseURL)
	w("AUDIO_BASE_URL", c.AudioBaseURL)
	w("DATABASE_URL", c.DatabaseURL)
	w("S3_ENDPOINT", c.S3Endpoint)
	w("S3_REGION", c.S3Region)
	w("S3_BUCKET", c.S3Bucket)
	w("S3_FORCE_PATH_STYLE", c.S3ForcePathStyle)
	w("S3_ACCESS_KEY_ID", c.S3AccessKeyID)
	w("S3_SECRET_ACCESS_KEY", c.S3SecretAccessKey)
	for i, e := range c.TTSEndpoints {
		w(fmt.Sprintf("TTS_ENDPOINTS[%d]", i), fmt.Sprintf("%s engine=%s concurrency=%d", e.URL, e.Engine, e.Concurrency))
	}
	w("TTS_THREADS", c.TTSThreads)
	w("ALLOW_PRIVATE_FETCH", c.AllowPrivateFetch)
	w("TRUST_PROXY_HEADERS", c.TrustProxyHeaders)
	w("PLAYBACK_MODE", c.PlaybackMode)
	w("QUEUE_POLL_INTERVAL", c.QueuePollInterval)
	w("REVALIDATE_TTL", c.RevalidateTTL)
	w("MAX_NEW_POSTS_PER_SITE_PER_DAY", c.MaxNewPostsPerSitePerDay)
	w("MIN_ARTICLE_WORDS", c.MinArticleWords)
	w("RETENTION_DAYS", c.RetentionDays)
	w("ADMIN_TOKEN", c.AdminToken)
	w("SIGNUP_MODE", c.SignupMode)
	w("SESSION_TTL", c.SessionTTL)
	w("SMTP_URL", c.SMTPURL)
	w("RESEND_API_KEY", c.ResendAPIKey)
	w("MAIL_FROM", c.MailFrom)
	w("TERMS_URL", c.TermsURL)
	w("PRIVACY_URL", c.PrivacyURL)
	w("SIGNUP_EMAIL_DOMAINS_BLOCKED", strings.Join(c.BlockedEmailDomains, ","))
	w("GOOGLE_CLIENT_ID", c.GoogleClientID)
	w("GOOGLE_CLIENT_SECRET", c.GoogleClientSecret)
	w("GITHUB_CLIENT_ID", c.GitHubClientID)
	w("GITHUB_CLIENT_SECRET", c.GitHubClientSecret)
	w("CASHFREE_CLIENT_ID", c.CashfreeClientID)
	w("CASHFREE_CLIENT_SECRET", c.CashfreeClientSecret)
	w("CASHFREE_WEBHOOK_SECRET", c.CashfreeWebhookSecret)
	w("CASHFREE_ENV", c.CashfreeEnv)
	w("CASHFREE_CURRENCY", c.CashfreeCurrency)
	w("BILLING_TRIAL", c.BillingTrial)
	w("BILLING_GRACE", c.BillingGrace)
	w("BILLING_ALERT_EMAIL", c.BillingAlertEmail)
	return b.String()
}

type loader struct {
	lookup   LookupFunc
	readFile ReadFileFunc
	errs     []error
}

func (l *loader) fail(key, msg string) {
	l.errs = append(l.errs, fmt.Errorf("%s: %s", key, msg))
}

func (l *loader) get(key string) (string, bool) {
	v, ok := l.lookup(key)
	v = strings.TrimSpace(v)
	return v, ok && v != ""
}

func (l *loader) str(key, def string) string {
	if v, ok := l.get(key); ok {
		return v
	}
	return def
}

func (l *loader) required(key string) string {
	v, ok := l.get(key)
	if !ok {
		l.fail(key, "is required")
	}
	return v
}

func (l *loader) url(key string, required bool) string {
	v, ok := l.get(key)
	if !ok {
		if required {
			l.fail(key, "is required")
		}
		return ""
	}
	u, err := url.Parse(v)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		l.fail(key, fmt.Sprintf("must be an absolute http(s) URL, got %q", v))
		return ""
	}
	return v
}

func (l *loader) boolean(key string, def bool) bool {
	v, ok := l.get(key)
	if !ok {
		return def
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		l.fail(key, fmt.Sprintf("must be true or false, got %q", v))
		return def
	}
	return b
}

func (l *loader) positiveInt(key string, def int) int {
	v, ok := l.get(key)
	if !ok {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil || n <= 0 {
		l.fail(key, fmt.Sprintf("must be a positive integer, got %q", v))
		return def
	}
	return n
}

func (l *loader) duration(key string, def time.Duration) time.Duration {
	v, ok := l.get(key)
	if !ok {
		return def
	}
	d, err := time.ParseDuration(v)
	if err != nil || d <= 0 {
		l.fail(key, fmt.Sprintf("must be a positive duration such as 5s or 6h, got %q", v))
		return def
	}
	return d
}

func (l *loader) playbackMode(key string) PlaybackMode {
	v := PlaybackMode(strings.ToLower(l.str(key, string(PlaybackAuto))))
	switch v {
	case PlaybackAuto, PlaybackProgressive, PlaybackBackground:
		return v
	}
	l.fail(key, fmt.Sprintf("must be auto, progressive or background, got %q", v))
	return PlaybackAuto
}

func (l *loader) signupMode(key string) SignupMode {
	v := SignupMode(strings.ToLower(l.str(key, string(SignupClosed))))
	switch v {
	case SignupClosed, SignupApproval, SignupOpen:
		return v
	}
	l.fail(key, fmt.Sprintf("must be closed, approval or open, got %q", v))
	return SignupClosed
}

func (l *loader) cashfreeEnv(key string) string {
	v := strings.ToLower(l.str(key, "sandbox"))
	switch v {
	case "sandbox", "production":
		return v
	}
	l.fail(key, fmt.Sprintf("must be sandbox or production, got %q", v))
	return "sandbox"
}

func (l *loader) currency(key string) string {
	if v := strings.TrimSpace(l.str(key, "")); v != "" {
		return strings.ToUpper(v)
	}
	return "USD" // the product currency; sandbox can override to INR while international cards await activation
}

func countSet(set ...bool) int {
	n := 0
	for _, s := range set {
		if s {
			n++
		}
	}
	return n
}

func (l *loader) secret(key string, required bool) Secret {
	v, hasVal := l.get(key)
	path, hasFile := l.get(key + "_FILE")
	switch {
	case hasVal && hasFile:
		l.fail(key, fmt.Sprintf("set either %s or %s_FILE, not both", key, key))
		return ""
	case hasFile:
		b, err := l.readFile(path)
		if err != nil {
			l.fail(key+"_FILE", fmt.Sprintf("cannot read %s: %v", path, err))
			return ""
		}
		s := strings.TrimSpace(string(b))
		if s == "" {
			l.fail(key+"_FILE", fmt.Sprintf("%s is empty", path))
		}
		return Secret(s)
	case hasVal:
		return Secret(v)
	}
	if required {
		l.fail(key, fmt.Sprintf("is required (or set %s_FILE)", key))
	}
	return ""
}

func (l *loader) s3Credentials() (string, Secret) {
	credsPath, hasCreds := l.get("S3_CREDENTIALS_FILE")
	_, hasID := l.get("S3_ACCESS_KEY_ID")
	_, hasSecret := l.get("S3_SECRET_ACCESS_KEY")
	_, hasSecretFile := l.get("S3_SECRET_ACCESS_KEY_FILE")

	if hasCreds {
		if hasID || hasSecret || hasSecretFile {
			l.fail("S3_CREDENTIALS_FILE", "set either S3_CREDENTIALS_FILE or S3_ACCESS_KEY_ID/S3_SECRET_ACCESS_KEY, not both")
			return "", ""
		}
		b, err := l.readFile(credsPath)
		if err != nil {
			l.fail("S3_CREDENTIALS_FILE", fmt.Sprintf("cannot read %s: %v", credsPath, err))
			return "", ""
		}
		vals := parseKeyValues(string(b))
		id, secret := vals["S3_ACCESS_KEY_ID"], vals["S3_SECRET_ACCESS_KEY"]
		if id == "" || secret == "" {
			l.fail("S3_CREDENTIALS_FILE", fmt.Sprintf("%s must contain S3_ACCESS_KEY_ID and S3_SECRET_ACCESS_KEY", credsPath))
		}
		return id, Secret(secret)
	}
	id := l.required("S3_ACCESS_KEY_ID")
	return id, l.secret("S3_SECRET_ACCESS_KEY", true)
}

func parseKeyValues(s string) map[string]string {
	out := map[string]string{}
	sc := bufio.NewScanner(strings.NewReader(s))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if ok {
			out[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	return out
}

func (l *loader) ttsEndpoints(key string) []TTSEndpoint {
	v, ok := l.get(key)
	if !ok {
		l.fail(key, "is required (entries of URL|ENGINE|CONCURRENCY, comma-separated)")
		return nil
	}
	var out []TTSEndpoint
	for i, raw := range strings.Split(v, ",") {
		raw = strings.TrimSpace(raw)
		parts := strings.Split(raw, "|")
		if len(parts) != 3 {
			l.fail(key, fmt.Sprintf("entry %d %q must be URL|ENGINE|CONCURRENCY", i, raw))
			continue
		}
		u, err := url.Parse(strings.TrimSpace(parts[0]))
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			l.fail(key, fmt.Sprintf("entry %d has an invalid URL %q", i, parts[0]))
			continue
		}
		engine := strings.TrimSpace(parts[1])
		if engine == "" {
			l.fail(key, fmt.Sprintf("entry %d has an empty engine", i))
			continue
		}
		n, err := strconv.Atoi(strings.TrimSpace(parts[2]))
		if err != nil || n <= 0 {
			l.fail(key, fmt.Sprintf("entry %d concurrency must be a positive integer, got %q", i, parts[2]))
			continue
		}
		out = append(out, TTSEndpoint{URL: u.String(), Engine: engine, Concurrency: n})
	}
	return out
}
