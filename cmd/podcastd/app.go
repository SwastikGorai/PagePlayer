package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/markbates/goth"
	"github.com/markbates/goth/providers/github"
	"github.com/markbates/goth/providers/google"

	"github.com/SwastikGorai/PagePlayer/internal/cashfree"
	"github.com/SwastikGorai/PagePlayer/internal/config"
	"github.com/SwastikGorai/PagePlayer/internal/extract"
	"github.com/SwastikGorai/PagePlayer/internal/mailer"
	"github.com/SwastikGorai/PagePlayer/internal/queue"
	"github.com/SwastikGorai/PagePlayer/internal/service"
	"github.com/SwastikGorai/PagePlayer/internal/store"
	"github.com/SwastikGorai/PagePlayer/internal/worker"
)

type app struct {
	cfg      *config.Config
	db       *store.DB
	queue    *queue.Queue
	blobs    *store.S3
	submit   *worker.Submitter
	mail     mailer.Sender
	cashfree cashfree.Client
}

func signalContext() (context.Context, context.CancelFunc) {
	return signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
}

func openApp(ctx context.Context) (*app, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, fmt.Errorf("invalid configuration:\n%w", err)
	}
	var mail mailer.Sender
	switch {
	case cfg.ResendAPIKey != "":
		if mail, err = mailer.NewResend(cfg.ResendAPIKey.Reveal(), cfg.MailFrom); err != nil {
			return nil, fmt.Errorf("invalid configuration:\n%w", err)
		}
	case cfg.SMTPURL != "":
		if mail, err = mailer.NewSMTP(cfg.SMTPURL.Reveal(), cfg.MailFrom); err != nil {
			return nil, fmt.Errorf("invalid configuration:\n%w", err)
		}
	}
	db, err := store.Open(ctx, cfg.DatabaseURL.Reveal())
	if err != nil {
		return nil, err
	}
	if err := db.Migrate(ctx); err != nil {
		db.Close()
		return nil, err
	}
	blobs, err := store.NewS3(cfg)
	if err != nil {
		db.Close()
		return nil, err
	}
	q := queue.New(db.Pool)
	var cf cashfree.Client
	if cfg.BillingEnabled() {
		cf = cashfree.New(cfg.CashfreeClientID, cfg.CashfreeClientSecret.Reveal(),
			cfg.CashfreeWebhookSecret.Reveal(), cfg.CashfreeEnv, nil)
	}
	return &app{cfg: cfg, db: db, queue: q, blobs: blobs, mail: mail, cashfree: cf,
		submit: &worker.Submitter{DB: db, Queue: q, DefaultCap: cfg.MaxNewPostsPerSitePerDay, BillingGrace: cfg.BillingGrace}}, nil
}

func (a *app) service(pool *worker.Pool) *service.Service {
	svc := &service.Service{
		DB: a.db, Queue: a.queue, Blobs: a.blobs, Submit: a.submit, Pool: pool,
		Fetcher: &extract.Fetcher{AllowPrivate: a.cfg.AllowPrivateFetch}, Mail: a.mail,
		MinWords: a.cfg.MinArticleWords, Logins: a.logins(), Cashfree: a.cashfree,
		Cfg: service.Config{
			PublicBaseURL: a.cfg.PublicBaseURL, AudioBaseURL: a.cfg.AudioBaseURL, PlaybackMode: a.cfg.PlaybackMode,
			RevalidateTTL: a.cfg.RevalidateTTL, Version: version,
			SignupMode: a.cfg.SignupMode, SessionTTL: a.cfg.SessionTTL,
			TermsURL: a.cfg.TermsURL, PrivacyURL: a.cfg.PrivacyURL, BlockedEmailDomains: a.cfg.BlockedEmailDomains,
			BillingOn: a.cfg.BillingEnabled(), BillingTrial: a.cfg.BillingTrial, BillingGrace: a.cfg.BillingGrace,
			CashfreeEnv: a.cfg.CashfreeEnv, CashfreeCurrency: a.cfg.CashfreeCurrency,
		},
	}
	return svc
}

func (a *app) logins() map[string]goth.Provider {
	callback := func(name string) string {
		return strings.TrimRight(a.cfg.PublicBaseURL, "/") + "/v1/auth/" + name + "/callback"
	}
	logins, client := map[string]goth.Provider{}, &http.Client{Timeout: 10 * time.Second}
	if a.cfg.GoogleClientID != "" {
		p := google.New(a.cfg.GoogleClientID, a.cfg.GoogleClientSecret.Reveal(), callback("google"), "email")
		p.HTTPClient = client
		logins["google"] = p
	}
	if a.cfg.GitHubClientID != "" {
		p := github.New(a.cfg.GitHubClientID, a.cfg.GitHubClientSecret.Reveal(), callback("github"), "read:user", "user:email")
		p.HTTPClient = client
		logins["github"] = p
	}
	return logins
}

func (a *app) retention() time.Duration {
	return time.Duration(a.cfg.RetentionDays) * 24 * time.Hour
}

func (a *app) pool(ctx context.Context) *worker.Pool {
	endpoints := make([]worker.Endpoint, len(a.cfg.TTSEndpoints))
	for i, e := range a.cfg.TTSEndpoints {
		endpoints[i] = worker.Endpoint{URL: e.URL, Engine: e.Engine, Limit: e.Concurrency}
	}
	return worker.NewPool(ctx, endpoints)
}

func (a *app) worker(pool *worker.Pool, log *slog.Logger) *worker.Worker {
	host, _ := os.Hostname()
	return &worker.Worker{
		ID: fmt.Sprintf("%s-%d", host, os.Getpid()), DB: a.db, Queue: a.queue, Blobs: a.blobs, Pool: pool,
		Fetcher:   &extract.Fetcher{AllowPrivate: a.cfg.AllowPrivateFetch},
		Extractor: extract.Readability{},
		Submit:    a.submit,
		Cfg: worker.Config{
			MinWords: a.cfg.MinArticleWords, Lease: 2 * time.Minute, PollInterval: a.cfg.QueuePollInterval,
			MaxAttempts: 3, RetryBackoff: 30 * time.Second, Retention: a.retention(), SweepInterval: 6 * time.Hour,
			BillingGrace: a.cfg.BillingGrace,
		},
		Log: log,
	}
}
