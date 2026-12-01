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

	"github.com/sewio/sewio/internal/auth"
	"github.com/sewio/sewio/internal/cache"
	"github.com/sewio/sewio/internal/config"
	"github.com/sewio/sewio/internal/database"
	"github.com/sewio/sewio/internal/httpapi"
	"github.com/sewio/sewio/internal/identity"
	"github.com/sewio/sewio/internal/notifications"
	"github.com/sewio/sewio/internal/notify"
	"github.com/sewio/sewio/internal/ratelimit"
	"github.com/sewio/sewio/internal/scheduler"
	"github.com/sewio/sewio/internal/secrets"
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
	if cfg.SMTPHost != "" && cfg.SMTPFrom != "" {
		senders["email"] = &notify.EmailSMTP{Host: cfg.SMTPHost, Port: cfg.SMTPPort,
			User: cfg.SMTPUser, Pass: cfg.SMTPPass, From: cfg.SMTPFrom}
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
	go notifications.NewWorker(pool, channels...).Run(ctx)
	go notify.NewDeliveryWorker(pool, senders, sealer).Run(ctx)
	go scheduler.NewWorker(pool).Run(ctx)
	go scheduler.NewLifecycleWorker(pool).Run(ctx)

	var limiter ratelimit.Limiter = ratelimit.NewMemory(20, 5*time.Minute)
	var redisLimiter *ratelimit.Redis
	if cfg.RedisURL != "" {
		if configured, err := ratelimit.NewRedis(ctx, cfg.RedisURL, 20, 5*time.Minute); err != nil {
			slog.Warn("redis rate limiter unavailable; using in-process limiter", "error", err)
		} else {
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
