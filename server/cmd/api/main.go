package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/joho/godotenv"

	"github.com/sewio/sewio/internal/alerts"
	"github.com/sewio/sewio/internal/auth"
	"github.com/sewio/sewio/internal/billing"
	"github.com/sewio/sewio/internal/cache"
	"github.com/sewio/sewio/internal/config"
	"github.com/sewio/sewio/internal/crm"
	"github.com/sewio/sewio/internal/database"
	"github.com/sewio/sewio/internal/httpapi"
	"github.com/sewio/sewio/internal/identity"
	"github.com/sewio/sewio/internal/notifications"
	"github.com/sewio/sewio/internal/notify"
	"github.com/sewio/sewio/internal/ratelimit"
	"github.com/sewio/sewio/internal/scheduler"
	"github.com/sewio/sewio/internal/secrets"
	"github.com/sewio/sewio/internal/webhooks"
)

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo})))

	// Local development convenience; production uses real environment variables.
	_ = godotenv.Load()

	cfg, err := config.Load()
	if err != nil {
		slog.Error("load config", "error", err)
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := database.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		slog.Error("open database", "error", err)
		os.Exit(1)
	}
	defer pool.Close()

	if err := database.Migrate(ctx, pool); err != nil {
		slog.Error("run migrations", "error", err)
		os.Exit(1)
	}

	for _, email := range cfg.PlatformAdminEmails {
		_, _ = pool.Exec(ctx, `
			INSERT INTO platform_admins (user_id)
			SELECT id FROM users WHERE email=$1
			ON CONFLICT (user_id) DO NOTHING`, email)
	}

	sealer, err := secrets.New(cfg.IntegrationEncryptionKey)
	if err != nil {
		slog.Error("configure integration encryption", "error", err)
		os.Exit(1)
	}
	if sealer == nil {
		slog.Warn("INTEGRATION_ENCRYPTION_KEY is not set; tenant integration credentials and MFA secrets will be stored as plaintext")
	}
	idSvc := identity.NewService(pool, cfg.SessionTTL, sealer)

	var (
		oauthClient *auth.GoogleOAuth
		verifier    auth.GoogleVerifier
	)
	if cfg.GoogleEnabled() {
		oauthClient = auth.NewGoogleOAuth(
			cfg.GoogleClientID, cfg.GoogleClientSecret, cfg.GoogleRedirectURL,
			cfg.GoogleAuthURL, cfg.GoogleTokenURL,
		)
		verifier = auth.NewGoogleOIDC(cfg.GoogleClientID, cfg.GoogleIssuer, cfg.GoogleJWKSURL)
		slog.Info("google sso enabled")
	} else {
		slog.Warn("google sso disabled: set GOOGLE_CLIENT_ID and GOOGLE_CLIENT_SECRET")
	}

	senders := map[string]notify.Sender{}
	switch {
	case cfg.MailjetEnabled():
		mailjet := notify.NewMailjet(cfg.MailjetAPIKey, cfg.MailjetAPISecret,
			cfg.MailjetFromEmail, cfg.MailjetFromName, cfg.MailjetSandbox)
		if cfg.MailjetEndpoint != "" {
			mailjet.Endpoint = cfg.MailjetEndpoint
		}
		senders["email"] = mailjet
		slog.Info("mailjet email delivery enabled", "from", cfg.MailjetFromEmail, "sandbox", cfg.MailjetSandbox)
	case cfg.SMTPHost != "" && cfg.SMTPFrom != "":
		senders["email"] = &notify.EmailSMTP{Host: cfg.SMTPHost, Port: cfg.SMTPPort,
			User: cfg.SMTPUser, Pass: cfg.SMTPPass, From: cfg.SMTPFrom}
		slog.Info("smtp email delivery enabled", "host", cfg.SMTPHost, "from", cfg.SMTPFrom)
	case cfg.MailjetAPIKey != "" || cfg.MailjetAPISecret != "" || cfg.MailjetFromEmail != "":
		slog.Warn("mailjet is partially configured; set MAILJET_API_KEY, MAILJET_API_SECRET and MAILJET_FROM_EMAIL")
	}
	if cfg.SMSWebhookURL != "" {
		senders["sms"] = notify.NewWebhook("sms", cfg.SMSWebhookURL, cfg.SMSToken)
	}
	if cfg.WhatsAppWebhookURL != "" {
		senders["whatsapp"] = notify.NewWebhook("whatsapp", cfg.WhatsAppWebhookURL, cfg.WhatsAppToken)
	}
	channels := make([]string, 0, len(senders))
	for channel := range senders {
		channels = append(channels, channel)
	}
	providerResolver := &notify.ProviderResolver{Pool: pool, Sealer: sealer, Fallback: senders}
	go notifications.NewWorker(pool, channels...).WithAppURL(cfg.FrontendURL).Run(ctx)
	go notify.NewDeliveryWorker(pool, senders, sealer).WithResolver(providerResolver).Run(ctx)
	go notifications.NewQueueWorker(pool, providerResolver, cfg.FrontendURL).Run(ctx)
	if emailSender, ok := senders["email"]; ok {
		go notify.NewBuyerEmailWorker(pool, emailSender, cfg.StorefrontURL).Run(ctx)
	} else {
		slog.Warn("email delivery disabled: no email provider configured (set MAILJET_API_KEY, MAILJET_API_SECRET and MAILJET_FROM_EMAIL, or SMTP_HOST and SMTP_FROM)")
	}
	var crmEmailSender notify.Sender
	if s, ok := senders["email"]; ok {
		crmEmailSender = s
	}
	go crm.NewWorker(pool, crm.WithSender(crmEmailSender), crm.WithBaseURL(cfg.FrontendURL)).Run(ctx)
	go scheduler.NewWorker(pool, scheduler.WithBaseURL(cfg.FrontendURL)).Run(ctx)
	go scheduler.NewDunningWorker(pool).Run(ctx)
	go scheduler.NewExpiryWorker(pool).Run(ctx)
	go scheduler.NewProductionRiskWorker(pool).Run(ctx)
	go scheduler.NewTenantHealthWorker(pool).Run(ctx)
	go scheduler.NewUsageMeterWorker(pool).Run(ctx)
	go scheduler.NewMachineTelemetryWorker(pool).Run(ctx)
	go scheduler.NewPartnerCommissionWorker(pool).Run(ctx)
	go scheduler.NewLifecycleWorker(pool,
		scheduler.WithCharger(billing.New(pool, sealer, cfg.FrontendURL)),
		scheduler.WithSupplierState(cfg.PlatformGSTStateCode)).Run(ctx)
	go scheduler.NewRetentionWorker(pool).Run(ctx)
	go alerts.NewWorker(pool, cfg.AlertWebhookURL, cfg.AlertWebhookSecret).Run(ctx)
	go webhooks.NewWorker(pool, sealer).Run(ctx)

	var limiter ratelimit.Limiter = ratelimit.NewMemory(20, 5*time.Minute).WithName("auth")
	var redisLimiter *ratelimit.Redis
	if cfg.RedisURL != "" {
		if configured, err := ratelimit.NewRedis(ctx, cfg.RedisURL, 20, 5*time.Minute); err != nil {
			slog.Warn("redis rate limiter unavailable; using in-process limiter", "error", err)
		} else {
			configured.WithName("auth")
			redisLimiter = configured
			limiter = configured
			defer redisLimiter.Close()
			slog.Info("redis rate limiting enabled")
		}
	}

	var responseCache cache.Cache = cache.NewMemory(5000)
	if cfg.RedisURL != "" {
		if configured, err := cache.NewRedis(ctx, cfg.RedisURL, 5000); err != nil {
			slog.Warn("redis cache unavailable; using in-process cache", "error", err)
		} else {
			responseCache = configured
			defer configured.Close()
			slog.Info("redis response cache enabled", "ttl", cfg.CacheTTL)
		}
	}
	handler := httpapi.New(cfg, limiter, pool, idSvc, oauthClient, verifier, responseCache)

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}

	go func() {
		slog.Info("api listening", "addr", srv.Addr, "environment", cfg.Environment)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("http server", "error", err)
			stop()
		}
	}()

	<-ctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		slog.Error("graceful shutdown", "error", err)
	}
	slog.Info("api stopped")
}
