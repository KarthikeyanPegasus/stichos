package httpapi

import (
	"context"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/sewio/sewio/internal/auth"
	"github.com/sewio/sewio/internal/billing"
	"github.com/sewio/sewio/internal/cache"
	"github.com/sewio/sewio/internal/config"
	"github.com/sewio/sewio/internal/identity"
	"github.com/sewio/sewio/internal/observability"
	"github.com/sewio/sewio/internal/ratelimit"
	"github.com/sewio/sewio/internal/secrets"
)

type API struct {
	cfg      config.Config
	pool     *pgxpool.Pool
	identity *identity.Service
	google   *auth.GoogleOAuth
	verifier auth.GoogleVerifier
	limiter  ratelimit.Limiter
	cache    cache.Cache
	sealer   *secrets.Sealer
	metrics  *observability.Metrics
	billing  *billing.Charger

	trackingIPLimiter    ratelimit.Limiter
	trackingTokenLimiter ratelimit.Limiter
}

// Dedicated public tracking buckets are intentionally generous for shared-NAT
// opens/clicks while still bounding token/event write amplification.
var (
	trackingIPLimitPerMinute    = 600
	trackingTokenLimitPerMinute = 120
)

func New(cfg config.Config, limiter ratelimit.Limiter, pool *pgxpool.Pool, id *identity.Service, oauth *auth.GoogleOAuth, verifier auth.GoogleVerifier, caches ...cache.Cache) http.Handler {
	var responseCache cache.Cache
	if len(caches) > 0 {
		responseCache = caches[0]
	}
	sealer, _ := secrets.New(cfg.IntegrationEncryptionKey)
	trackingIP := ratelimit.Limiter(ratelimit.NewMemory(trackingIPLimitPerMinute, time.Minute).WithName("tracking_ip"))
	trackingToken := ratelimit.Limiter(ratelimit.NewMemory(trackingTokenLimitPerMinute, time.Minute).WithName("tracking_token"))
	if cfg.RedisURL != "" {
		if redisIP, err := ratelimit.NewRedis(context.Background(), cfg.RedisURL, trackingIPLimitPerMinute, time.Minute); err == nil {
			trackingIP = redisIP.WithName("tracking_ip")
		}
		if redisToken, err := ratelimit.NewRedis(context.Background(), cfg.RedisURL, trackingTokenLimitPerMinute, time.Minute); err == nil {
			trackingToken = redisToken.WithName("tracking_token")
		}
	}
	a := &API{
		cfg:                  cfg,
		pool:                 pool,
		identity:             id,
		google:               oauth,
		verifier:             verifier,
		limiter:              limiter,
		cache:                responseCache,
		sealer:               sealer,
		metrics:              observability.Default,
		trackingIPLimiter:    trackingIP,
		trackingTokenLimiter: trackingToken,
	}
	chg := billing.New(pool, sealer, cfg.FrontendURL)
	a.billing = chg
	mux := http.NewServeMux()

	// Infrastructure
	mux.HandleFunc("GET /health/live", a.healthLive)
	mux.HandleFunc("GET /health/ready", a.healthReady)
	mux.Handle("GET /metrics", a.metricsAuth(http.HandlerFunc(a.metrics.ServeHTTP)))

	// Authentication
	mux.HandleFunc("POST /api/v1/auth/register", a.rateLimited(a.handleRegister))
	mux.HandleFunc("POST /api/v1/auth/login", a.rateLimited(a.handleLogin))
	mux.HandleFunc("POST /api/v1/auth/logout", a.handleLogout)
	mux.HandleFunc("POST /api/v1/auth/refresh", a.handleRefresh)
	mux.HandleFunc("POST /api/v1/auth/forgot-password", a.rateLimited(a.handleForgotPassword))
	mux.HandleFunc("POST /api/v1/auth/reset-password", a.rateLimited(a.handleResetPassword))
	mux.HandleFunc("POST /api/v1/auth/verify-email", a.rateLimited(a.handleVerifyEmail))
	mux.HandleFunc("POST /api/v1/auth/verify-email/request", a.auth(a.handleVerifyEmailRequest))
	mux.HandleFunc("POST /api/v1/auth/mfa/setup", a.auth(a.handleMFASetup))
	mux.HandleFunc("POST /api/v1/auth/mfa/enable", a.auth(a.handleMFAEnable))
	mux.HandleFunc("POST /api/v1/auth/mfa/disable", a.auth(a.handleMFADisable))
	mux.HandleFunc("GET /api/v1/auth/me", a.auth(a.handleMe))
	mux.HandleFunc("POST /api/v1/auth/select-tenant", a.auth(a.handleSelectTenant))
	mux.HandleFunc("GET /api/v1/auth/config", a.handleAuthConfig)
	mux.HandleFunc("GET /api/v1/public/tenants/{slug}", a.handlePublicTenant)
	mux.HandleFunc("GET /api/v1/public/plans", a.handlePublicPlans)
	mux.HandleFunc("GET /api/v1/public/status", a.handlePublicStatus)
	mux.HandleFunc("GET /api/v1/public/coupons/{code}", a.handlePublicCoupon)

	// Central buyer portal served on order-sewio.<domain>/
	mux.HandleFunc("POST /api/v1/public/portal/login", a.rateLimited(a.handlePortalLogin))
	mux.HandleFunc("POST /api/v1/public/portal/logout", a.handlePortalLogout)
	mux.HandleFunc("GET /api/v1/public/portal", a.handlePortalSummary)
	mux.HandleFunc("GET /api/v1/public/portal/carts", a.handlePortalCarts)
	mux.HandleFunc("POST /api/v1/public/portal/carts", a.handleCreatePortalCart)
	mux.HandleFunc("GET /api/v1/public/portal/carts/{cartID}", a.handlePortalCart)
	mux.HandleFunc("PATCH /api/v1/public/portal/carts/{cartID}", a.handleUpdatePortalCart)
	mux.HandleFunc("DELETE /api/v1/public/portal/carts/{cartID}", a.handleDeletePortalCart)
	mux.HandleFunc("POST /api/v1/public/portal/carts/{cartID}/order", a.handleConvertCartToOrder)
	mux.HandleFunc("POST /api/v1/public/portal/orders/{orderID}/carts", a.handleSaveOrderAsCart)
	mux.HandleFunc("GET /api/v1/public/portal/orders", a.handlePortalOrders)
	mux.HandleFunc("GET /api/v1/public/portal/orders/{orderID}", a.handlePortalOrder)
	mux.HandleFunc("GET /api/v1/public/portal/orders/{orderID}/messages", a.handlePortalOrderMessages)
	mux.HandleFunc("GET /api/v1/public/portal/orders/{orderID}/invoices/{invoiceID}/pdf", a.handlePortalInvoicePDF)
	mux.HandleFunc("GET /api/v1/public/portal/orders/{orderID}/shipments", a.handlePortalShipments)
	mux.HandleFunc("GET /api/v1/public/portal/orders/{orderID}/shipments/{deliveryID}/documents/{docID}/download", a.handlePortalComplianceDocDownload)
	mux.HandleFunc("GET /api/v1/public/portal/orders/{orderID}/change-requests", a.handlePortalOrderChangeRequests)
	mux.HandleFunc("POST /api/v1/public/portal/orders/{orderID}/change-requests", a.handlePortalOrderChangeRequests)
	mux.HandleFunc("POST /api/v1/public/portal/orders/{orderID}/reorder", a.handlePortalReorder)
	mux.HandleFunc("POST /api/v1/public/portal/orders/{orderID}/messages", a.handlePortalOrderMessages)

	// Public storefronts served on order-sewio.<domain>/<slug>
	mux.HandleFunc("GET /api/v1/public/storefront/{slug}", a.handlePublicStorefront)
	mux.HandleFunc("GET /api/v1/public/storefront/{slug}/logo", a.handlePublicStorefrontLogo)
	mux.HandleFunc("GET /api/v1/public/storefront/{slug}/media/{id}", a.handlePublicStorefrontMedia)
	mux.HandleFunc("POST /api/v1/public/storefront/{slug}/orders", a.rateLimited(a.handlePublicStorefrontOrder))
	mux.HandleFunc("POST /api/v1/public/storefront/{slug}/account/register", a.rateLimited(a.handleStorefrontRegister))
	mux.HandleFunc("POST /api/v1/public/storefront/{slug}/account/login", a.rateLimited(a.handleStorefrontLogin))
	mux.HandleFunc("POST /api/v1/public/storefront/{slug}/account/forgot-password", a.rateLimited(a.handleStorefrontForgotPassword))
	mux.HandleFunc("POST /api/v1/public/storefront/{slug}/account/reset-password", a.rateLimited(a.handleStorefrontResetPassword))
	mux.HandleFunc("POST /api/v1/public/storefront/{slug}/account/logout", a.handleStorefrontLogout)
	mux.HandleFunc("GET /api/v1/public/storefront/{slug}/account", a.handleStorefrontAccount)
	mux.HandleFunc("PATCH /api/v1/public/storefront/{slug}/account", a.handleStorefrontAccountUpdate)
	mux.HandleFunc("DELETE /api/v1/public/storefront/{slug}/account", a.handleStorefrontAccountDelete)
	mux.HandleFunc("GET /api/v1/public/storefront/{slug}/account/team", a.handleStorefrontTeam)
	mux.HandleFunc("POST /api/v1/public/storefront/{slug}/account/team/invite", a.rateLimited(a.handleStorefrontTeamInvite))
	mux.HandleFunc("POST /api/v1/public/storefront/{slug}/account/team/invites/{inviteID}/resend", a.handleStorefrontResendTeamInvite)
	mux.HandleFunc("DELETE /api/v1/public/storefront/{slug}/account/team/invites/{inviteID}", a.handleStorefrontRevokeTeamInvite)
	mux.HandleFunc("PATCH /api/v1/public/storefront/{slug}/account/team/{accountID}", a.handleStorefrontTeamUpdate)
	mux.HandleFunc("DELETE /api/v1/public/storefront/{slug}/account/team/{accountID}", a.handleStorefrontTeamRemove)
	mux.HandleFunc("POST /api/v1/public/storefront/{slug}/account/accept-invite", a.rateLimited(a.handleStorefrontAcceptInvite))
	mux.HandleFunc("GET /api/v1/public/storefront/{slug}/account/notifications", a.handleStorefrontNotifications)
	mux.HandleFunc("POST /api/v1/public/storefront/{slug}/account/notifications/read", a.handleStorefrontNotificationsRead)
	mux.HandleFunc("GET /api/v1/public/storefront/{slug}/account/orders", a.handleStorefrontAccountOrders)
	mux.HandleFunc("POST /api/v1/public/storefront/{slug}/account/orders/{orderID}/deposit-link", a.rateLimited(a.handleStorefrontDepositLink))
	mux.HandleFunc("GET /api/v1/public/storefront/{slug}/account/orders/{orderID}", a.handleStorefrontAccountOrder)

	// Worker floor portal
	mux.HandleFunc("POST /api/v1/worker/login", a.rateLimited(a.handleWorkerLogin))
	mux.HandleFunc("POST /api/v1/worker/logout", a.handleWorkerLogout)
	mux.HandleFunc("GET /api/v1/worker/me", a.handleWorkerMe)
	mux.HandleFunc("GET /api/v1/worker/work", a.handleWorkerWork)
	mux.HandleFunc("GET /api/v1/worker/attendance", a.handleWorkerAttendance)
	mux.HandleFunc("GET /api/v1/worker/payslips", a.handleWorkerPayslips)
	mux.HandleFunc("POST /api/v1/worker/production", a.handleWorkerProductionEntry)

	// Status page and incident communication
	mux.HandleFunc("GET /api/v1/platform/incidents", a.auth(a.handleListIncidents))
	mux.HandleFunc("POST /api/v1/platform/incidents", a.auth(a.handleCreateIncident))
	mux.HandleFunc("POST /api/v1/platform/incidents/{id}/updates", a.auth(a.handleAddIncidentUpdate))

	// Security alerts and SIEM export
	mux.HandleFunc("GET /api/v1/platform/alert-rules", a.auth(a.handleListAlertRules))
	mux.HandleFunc("GET /api/v1/platform/alerts", a.auth(a.handleListAlerts))
	mux.HandleFunc("PATCH /api/v1/platform/alerts/{id}", a.auth(a.handleUpdateAlert))
	mux.HandleFunc("GET /api/v1/platform/security-events", a.auth(a.handleSecurityEvents))

	// Table column preferences
	mux.HandleFunc("GET /api/v1/table-preferences/{key}", a.auth(a.handleGetTablePreference))
	mux.HandleFunc("PUT /api/v1/table-preferences/{key}", a.auth(a.handleSetTablePreference))

	// Hardware devices and readings
	mux.HandleFunc("GET /api/v1/hardware/devices", a.auth(a.handleListHardwareDevices))
	mux.HandleFunc("POST /api/v1/hardware/devices", a.auth(a.handleCreateHardwareDevice))
	mux.HandleFunc("PATCH /api/v1/hardware/devices/{id}", a.auth(a.handleUpdateHardwareDevice))
	mux.HandleFunc("DELETE /api/v1/hardware/devices/{id}", a.auth(a.handleDeleteHardwareDevice))
	mux.HandleFunc("POST /api/v1/hardware/devices/{id}/rotate-token", a.auth(a.handleRotateHardwareToken))
	mux.HandleFunc("GET /api/v1/hardware/readings", a.auth(a.handleListHardwareReadings))

	// Commerce order import
	mux.HandleFunc("POST /api/v1/settings/integrations/commerce/{provider}/import", a.auth(a.handleImportCommerceOrders))
	mux.HandleFunc("GET /api/v1/settings/integrations/commerce/{provider}/runs", a.auth(a.handleListCommerceRuns))

	// Courier booking and webhooks
	mux.HandleFunc("POST /api/v1/deliveries/{id}/courier/book", a.auth(a.handleBookCourierShipment))
	mux.HandleFunc("POST /api/v1/deliveries/{id}/courier/track", a.auth(a.handleTrackCourierShipment))
	mux.HandleFunc("GET /api/v1/settings/courier-webhook", a.auth(a.handleGetCourierWebhook))
	mux.HandleFunc("POST /api/v1/settings/courier-webhook/rotate", a.auth(a.handleRotateCourierWebhook))

	// Accounting connectors
	mux.HandleFunc("GET /api/v1/settings/integrations/accounting/{provider}/mappings", a.auth(a.handleListAccountingMappings))
	mux.HandleFunc("PUT /api/v1/settings/integrations/accounting/{provider}/mappings", a.auth(a.handleSaveAccountingMappings))
	mux.HandleFunc("GET /api/v1/settings/integrations/accounting/{provider}/runs", a.auth(a.handleListAccountingRuns))

	// Inbound channels
	mux.HandleFunc("GET /api/v1/inbound-channels", a.auth(a.handleListInboundChannels))
	mux.HandleFunc("POST /api/v1/inbound-channels", a.auth(a.handleCreateInboundChannel))
	mux.HandleFunc("PATCH /api/v1/inbound-channels/{id}", a.auth(a.handleUpdateInboundChannel))
	mux.HandleFunc("DELETE /api/v1/inbound-channels/{id}", a.auth(a.handleDeleteInboundChannel))

	// Vertical route templates
	mux.HandleFunc("GET /api/v1/vertical-templates", a.auth(a.handleListVerticalTemplates))
	mux.HandleFunc("POST /api/v1/vertical-templates/{key}/apply", a.auth(a.handleApplyVerticalTemplate))

	// Payment refunds
	mux.HandleFunc("GET /api/v1/invoices/{id}/payment-attempts", a.auth(a.handleListInvoicePaymentAttempts))
	mux.HandleFunc("GET /api/v1/payment-refunds", a.auth(a.handleListPaymentRefunds))
	mux.HandleFunc("POST /api/v1/payment-refunds", a.auth(a.handleCreatePaymentRefund))
	mux.HandleFunc("POST /api/v1/payment-refunds/{id}/submit", a.auth(a.handleSubmitPaymentRefund))
	mux.HandleFunc("POST /api/v1/payment-refunds/{id}/complete", a.auth(a.handleCompletePaymentRefund))

	// Feature flags
	mux.HandleFunc("GET /api/v1/features", a.auth(a.handleTenantFeatures))
	mux.HandleFunc("GET /api/v1/platform/feature-flags", a.auth(a.handleListFeatureFlags))
	mux.HandleFunc("POST /api/v1/platform/feature-flags", a.auth(a.handleUpsertFeatureFlag))
	mux.HandleFunc("DELETE /api/v1/platform/feature-flags/{key}", a.auth(a.handleDeleteFeatureFlag))
	mux.HandleFunc("PUT /api/v1/platform/tenants/{tenantID}/features/{key}", a.auth(a.handleSetTenantFeatureOverride))

	// Sales budgets and performance
	mux.HandleFunc("GET /api/v1/sales-budgets", a.auth(a.handleListSalesBudgets))
	mux.HandleFunc("POST /api/v1/sales-budgets", a.auth(a.handleUpsertSalesBudget))
	mux.HandleFunc("DELETE /api/v1/sales-budgets/{id}", a.auth(a.handleDeleteSalesBudget))
	mux.HandleFunc("GET /api/v1/reports/sales-performance", a.auth(a.handleSalesPerformance))

	// Custom reports
	mux.HandleFunc("GET /api/v1/custom-reports", a.auth(a.handleListCustomReports))
	mux.HandleFunc("POST /api/v1/custom-reports", a.auth(a.handleCreateCustomReport))
	mux.HandleFunc("POST /api/v1/custom-reports/preview", a.auth(a.handlePreviewCustomReport))
	mux.HandleFunc("POST /api/v1/custom-reports/{id}/run", a.auth(a.handleRunCustomReport))
	mux.HandleFunc("DELETE /api/v1/custom-reports/{id}", a.auth(a.handleDeleteCustomReport))

	// Invoice templates
	mux.HandleFunc("GET /api/v1/invoice-templates", a.auth(a.handleListInvoiceTemplates))
	mux.HandleFunc("POST /api/v1/invoice-templates", a.auth(a.handleCreateInvoiceTemplate))
	mux.HandleFunc("POST /api/v1/invoice-templates/{id}/default", a.auth(a.handleSetDefaultInvoiceTemplate))
	mux.HandleFunc("DELETE /api/v1/invoice-templates/{id}", a.auth(a.handleDeleteInvoiceTemplate))

	// Exchange rates
	mux.HandleFunc("GET /api/v1/exchange-rates", a.auth(a.handleListExchangeRates))
	mux.HandleFunc("POST /api/v1/exchange-rates", a.auth(a.handleUpsertExchangeRate))
	mux.HandleFunc("DELETE /api/v1/exchange-rates/{id}", a.auth(a.handleDeleteExchangeRate))

	// Webhook subscriptions
	mux.HandleFunc("GET /api/v1/webhook-subscriptions", a.auth(a.handleListWebhookSubscriptions))
	mux.HandleFunc("POST /api/v1/webhook-subscriptions", a.auth(a.handleCreateWebhookSubscription))
	mux.HandleFunc("PATCH /api/v1/webhook-subscriptions/{id}", a.auth(a.handleUpdateWebhookSubscription))
	mux.HandleFunc("DELETE /api/v1/webhook-subscriptions/{id}", a.auth(a.handleDeleteWebhookSubscription))
	mux.HandleFunc("GET /api/v1/webhook-subscriptions/{id}/deliveries", a.auth(a.handleListWebhookDeliveries))
	mux.HandleFunc("POST /api/v1/webhook-subscriptions/{id}/test", a.auth(a.handleTestWebhookSubscription))

	// TDS/TCS withholding
	mux.HandleFunc("GET /api/v1/withholding/rules", a.auth(a.handleListWithholdingRules))
	mux.HandleFunc("PATCH /api/v1/withholding/rules/{id}", a.auth(a.handleUpdateWithholdingRule))
	mux.HandleFunc("POST /api/v1/invoices/{id}/withholding", a.auth(a.handleApplyInvoiceTCS))
	mux.HandleFunc("POST /api/v1/supplier-bills/{id}/withholding", a.auth(a.handleApplyBillTDS))
	mux.HandleFunc("GET /api/v1/reports/withholding", a.auth(a.handleWithholdingReport))

	// Bank reconciliation
	mux.HandleFunc("GET /api/v1/bank-statements", a.auth(a.handleListBankStatements))
	mux.HandleFunc("POST /api/v1/bank-statements", a.auth(a.handleImportBankStatement))
	mux.HandleFunc("GET /api/v1/bank-statements/{id}", a.auth(a.handleGetBankStatement))
	mux.HandleFunc("POST /api/v1/bank-statements/{id}/auto-match", a.auth(a.handleAutoMatchBankStatement))
	mux.HandleFunc("POST /api/v1/bank-lines/{id}/ignore", a.auth(a.handleIgnoreBankLine))

	// Opening balances
	mux.HandleFunc("GET /api/v1/opening-balances", a.auth(a.handleListOpeningBalances))
	mux.HandleFunc("GET /api/v1/opening-balances/current", a.auth(a.handleGetOpeningBalance))
	mux.HandleFunc("POST /api/v1/opening-balances", a.auth(a.handleCreateOpeningBalance))
	mux.HandleFunc("POST /api/v1/opening-balances/{id}/lines", a.auth(a.handleAddOpeningBalanceLine))
	mux.HandleFunc("DELETE /api/v1/opening-balances/{id}/lines/{lineID}", a.auth(a.handleDeleteOpeningBalanceLine))
	mux.HandleFunc("POST /api/v1/opening-balances/{id}/post", a.auth(a.handlePostOpeningBalance))

	// Contextual help and role-based onboarding
	mux.HandleFunc("GET /api/v1/help/topics", a.auth(a.handleListHelpTopics))
	mux.HandleFunc("POST /api/v1/help/topics/{key}/complete", a.auth(a.handleCompleteHelpTopic))
	mux.HandleFunc("GET /api/v1/onboarding/guide", a.auth(a.handleOnboardingGuide))
	mux.HandleFunc("POST /api/v1/onboarding/sample-data", a.auth(a.handleSeedSampleData))

	// Sales targets and commission
	mux.HandleFunc("GET /api/v1/sales-targets", a.auth(a.handleListSalesTargets))
	mux.HandleFunc("POST /api/v1/sales-targets", a.auth(a.handleCreateSalesTarget))
	mux.HandleFunc("DELETE /api/v1/sales-targets/{id}", a.auth(a.handleDeleteSalesTarget))

	// Saved list/board views
	mux.HandleFunc("GET /api/v1/saved-views", a.auth(a.handleListSavedViews))
	mux.HandleFunc("POST /api/v1/saved-views", a.auth(a.handleCreateSavedView))
	mux.HandleFunc("DELETE /api/v1/saved-views/{id}", a.auth(a.handleDeleteSavedView))

	// Trust centre: compliance posture, DPAs, subprocessors and DSARs
	mux.HandleFunc("GET /api/v1/compliance/status", a.auth(a.handleComplianceStatus))
	mux.HandleFunc("GET /api/v1/compliance/subprocessors", a.auth(a.handleListSubprocessors))
	mux.HandleFunc("POST /api/v1/compliance/dpa/accept", a.auth(a.handleAcceptDPA))
	mux.HandleFunc("GET /api/v1/compliance/dsar", a.auth(a.handleListDSAR))
	mux.HandleFunc("POST /api/v1/compliance/dsar", a.auth(a.handleCreateDSAR))
	mux.HandleFunc("GET /api/v1/compliance/dsar/{id}", a.auth(a.handleGetDSAR))
	mux.HandleFunc("POST /api/v1/compliance/dsar/{id}/execute", a.auth(a.handleExecuteDSAR))
	mux.HandleFunc("GET /api/v1/platform/dpa-acceptances", a.auth(a.handlePlatformDPAAcceptances))

	// Support tickets
	mux.HandleFunc("GET /api/v1/support/sla", a.auth(a.handleSupportSLA))
	mux.HandleFunc("GET /api/v1/support/tickets", a.auth(a.handleListSupportTickets))
	mux.HandleFunc("POST /api/v1/support/tickets", a.auth(a.handleCreateSupportTicket))
	mux.HandleFunc("GET /api/v1/support/tickets/{id}", a.auth(a.handleGetSupportTicket))
	mux.HandleFunc("POST /api/v1/support/tickets/{id}/messages", a.auth(a.handleReplySupportTicket))
	mux.HandleFunc("PATCH /api/v1/support/tickets/{id}", a.auth(a.handleUpdateSupportTicket))

	// Platform support and impersonation
	mux.HandleFunc("GET /api/v1/platform/support/sla", a.auth(a.handlePlatformSupportSLA))
	mux.HandleFunc("GET /api/v1/platform/support/tickets", a.auth(a.handlePlatformListSupportTickets))
	mux.HandleFunc("GET /api/v1/platform/support/tickets/{id}", a.auth(a.handlePlatformGetSupportTicket))
	mux.HandleFunc("POST /api/v1/platform/support/tickets/{id}/messages", a.auth(a.handlePlatformReplySupportTicket))
	mux.HandleFunc("PATCH /api/v1/platform/support/tickets/{id}", a.auth(a.handlePlatformUpdateSupportTicket))
	mux.HandleFunc("POST /api/v1/platform/impersonate", a.auth(a.handleStartImpersonation))
	mux.HandleFunc("POST /api/v1/platform/impersonate/end", a.auth(a.handleEndImpersonation))
	mux.HandleFunc("GET /api/v1/platform/impersonation-events", a.auth(a.handleListImpersonationEvents))

	// Google SSO (OIDC authorization-code flow with PKCE)
	mux.HandleFunc("GET /api/v1/auth/google/start", a.rateLimited(a.handleGoogleStart))
	mux.HandleFunc("GET /api/v1/auth/google/callback", a.handleGoogleCallback)

	// Onboarding and workspace configuration
	mux.HandleFunc("GET /api/v1/onboarding/status", a.auth(a.handleOnboardingStatus))
	mux.HandleFunc("PUT /api/v1/onboarding/business-profile", a.auth(a.handleBusinessProfile))
	mux.HandleFunc("POST /api/v1/onboarding/complete", a.auth(a.handleOnboardingComplete))
	mux.HandleFunc("GET /api/v1/settings/business", a.auth(a.handleBusinessProfile))
	mux.HandleFunc("GET /api/v1/settings/storefront", a.auth(a.handleGetStorefrontSettings))
	mux.HandleFunc("PUT /api/v1/settings/storefront", a.auth(a.handleUpdateStorefrontSettings))
	mux.HandleFunc("GET /api/v1/locations", a.auth(a.handleListLocations))
	mux.HandleFunc("POST /api/v1/locations", a.auth(a.handleCreateLocation))

	// Customers (first CRM vertical slice)
	mux.HandleFunc("GET /api/v1/customers", a.auth(a.handleListCustomers))
	mux.HandleFunc("POST /api/v1/customers", a.auth(a.handleCreateCustomer))
	mux.HandleFunc("GET /api/v1/customers/{id}", a.auth(a.handleGetCustomer))
	mux.HandleFunc("GET /api/v1/customers/{id}/addresses", a.auth(a.handleListCustomerAddresses))
	mux.HandleFunc("POST /api/v1/customers/{id}/addresses", a.auth(a.handleCreateCustomerAddress))
	mux.HandleFunc("DELETE /api/v1/customers/{id}/addresses/{addressID}", a.auth(a.handleDeleteCustomerAddress))
	mux.HandleFunc("GET /api/v1/customers/{id}/contacts", a.auth(a.handleListCustomerContacts))
	mux.HandleFunc("POST /api/v1/customers/{id}/contacts", a.auth(a.handleCreateCustomerContact))
	mux.HandleFunc("DELETE /api/v1/customers/{id}/contacts/{contactID}", a.auth(a.handleDeleteCustomerContact))
	mux.HandleFunc("GET /api/v1/customers/{id}/communications", a.auth(a.handleListCustomerCommunications))
	mux.HandleFunc("POST /api/v1/customers/{id}/communications", a.auth(a.handleCreateCustomerCommunication))
	mux.HandleFunc("PATCH /api/v1/customers/{id}/communications/{communicationID}", a.auth(a.handleUpdateCustomerCommunication))
	mux.HandleFunc("PATCH /api/v1/customers/{id}", a.auth(a.handleUpdateCustomer))
	mux.HandleFunc("POST /api/v1/customers/{id}/merge", a.auth(a.handleMergeCustomers))
	mux.HandleFunc("POST /api/v1/customers/{id}/archive", a.auth(a.handleArchiveCustomer))
	mux.HandleFunc("POST /api/v1/customers/{id}/unarchive", a.auth(a.handleUnarchiveCustomer))
	mux.HandleFunc("GET /api/v1/customers/{id}/statement", a.auth(a.handleCustomerStatement))
	mux.HandleFunc("GET /api/v1/customers/{id}/statement/pdf", a.auth(a.handleCustomerStatementPDF))
	mux.HandleFunc("GET /api/v1/customers/{id}/prices", a.auth(a.handleListCustomerPrices))
	mux.HandleFunc("POST /api/v1/customers/{id}/prices", a.auth(a.handleCreateCustomerPrice))
	mux.HandleFunc("DELETE /api/v1/customers/{id}/prices/{priceID}", a.auth(a.handleDeleteCustomerPrice))

	// Sales orders, calendar and dashboard
	mux.HandleFunc("GET /api/v1/orders", a.auth(a.handleListOrders))
	mux.HandleFunc("POST /api/v1/orders", a.auth(a.handleCreateOrder))
	mux.HandleFunc("GET /api/v1/orders/{id}", a.auth(a.handleGetOrder))
	mux.HandleFunc("GET /api/v1/orders/{id}/change-requests", a.auth(a.handleListOrderChangeRequests))
	mux.HandleFunc("PATCH /api/v1/orders/{id}/change-requests/{requestID}", a.auth(a.handleDecideOrderChangeRequest))
	mux.HandleFunc("GET /api/v1/orders/{id}/messages", a.auth(a.handleListOrderMessages))
	mux.HandleFunc("POST /api/v1/orders/{id}/messages", a.auth(a.handlePostOrderMessage))
	mux.HandleFunc("GET /api/v1/orders/{id}/confirmation", a.auth(a.handleOrderConfirmationPDF))
	mux.HandleFunc("POST /api/v1/orders/{id}/send-confirmation", a.auth(a.handleSendOrderConfirmation))
	mux.HandleFunc("POST /api/v1/orders/{id}/reschedule", a.auth(a.handleRescheduleOrder))
	mux.HandleFunc("POST /api/v1/orders/{id}/cancel", a.auth(a.handleCancelOrder))
	mux.HandleFunc("POST /api/v1/orders/{id}/revise", a.auth(a.handleReviseOrder))
	mux.HandleFunc("GET /api/v1/orders/{id}/revisions", a.auth(a.handleOrderRevisions))
	mux.HandleFunc("GET /api/v1/orders/{id}/timeline", a.auth(a.handleOrderTimeline))
	mux.HandleFunc("GET /api/v1/calendar/events", a.auth(a.handleCalendarEvents))
	mux.HandleFunc("GET /api/v1/calendar/local-events", a.auth(a.handleListLocalCalendarEvents))
	mux.HandleFunc("POST /api/v1/calendar/local-events", a.auth(a.handleCreateLocalCalendarEvent))
	mux.HandleFunc("PATCH /api/v1/calendar/local-events/{id}", a.auth(a.handleUpdateLocalCalendarEvent))
	mux.HandleFunc("DELETE /api/v1/calendar/local-events/{id}", a.auth(a.handleDeleteLocalCalendarEvent))
	mux.HandleFunc("GET /api/v1/dashboard/summary", a.auth(a.handleDashboardSummary))
	mux.HandleFunc("GET /api/v1/search", a.auth(a.handleGlobalSearch))

	// Deliveries
	mux.HandleFunc("GET /api/v1/deliveries", a.auth(a.handleListDeliveries))
	mux.HandleFunc("POST /api/v1/deliveries", a.auth(a.handleCreateDelivery))
	mux.HandleFunc("GET /api/v1/deliveries/{id}", a.auth(a.handleGetDelivery))
	mux.HandleFunc("GET /api/v1/deliveries/{id}/challan", a.auth(a.handleDeliveryChallanPDF))
	mux.HandleFunc("GET /api/v1/deliveries/{id}/packing-list", a.auth(a.handlePackingListPDF))
	mux.HandleFunc("PUT /api/v1/deliveries/{id}/transport", a.auth(a.handleUpdateDeliveryTransport))
	mux.HandleFunc("GET /api/v1/vehicles", a.auth(a.handleListVehicles))
	mux.HandleFunc("POST /api/v1/vehicles", a.auth(a.handleCreateVehicle))
	mux.HandleFunc("PATCH /api/v1/vehicles/{id}", a.auth(a.handleUpdateVehicle))
	mux.HandleFunc("GET /api/v1/delivery-runs", a.auth(a.handleListDeliveryRuns))
	mux.HandleFunc("POST /api/v1/delivery-runs", a.auth(a.handleCreateDeliveryRun))
	mux.HandleFunc("GET /api/v1/delivery-runs/{id}", a.auth(a.handleGetDeliveryRun))
	mux.HandleFunc("POST /api/v1/delivery-runs/{id}/{action}", a.auth(a.handleDeliveryRunAction))
	mux.HandleFunc("GET /api/v1/deliveries/{id}/compliance-docs", a.auth(a.handleListDeliveryComplianceDocs))
	mux.HandleFunc("POST /api/v1/deliveries/{id}/compliance-docs", a.auth(a.handleCreateDeliveryComplianceDoc))
	mux.HandleFunc("DELETE /api/v1/deliveries/{id}/compliance-docs/{docID}", a.auth(a.handleDeleteDeliveryComplianceDoc))
	mux.HandleFunc("GET /api/v1/deliveries/{id}/tracking", a.auth(a.handleListDeliveryTracking))
	mux.HandleFunc("POST /api/v1/deliveries/{id}/tracking", a.auth(a.handleAddDeliveryEvent))
	mux.HandleFunc("POST /api/v1/deliveries/{id}/pod", a.auth(a.handleRecordPOD))
	mux.HandleFunc("POST /api/v1/deliveries/{id}/dispatch", a.auth(a.handleDispatchDelivery))
	mux.HandleFunc("POST /api/v1/deliveries/{id}/deliver", a.auth(a.handleDeliverDelivery))

	// Catalogue, units and warehouses
	mux.HandleFunc("GET /api/v1/units", a.auth(a.handleListUnits))
	mux.HandleFunc("POST /api/v1/units", a.auth(a.handleCreateUnit))
	mux.HandleFunc("GET /api/v1/product-categories", a.auth(func(w http.ResponseWriter, r *http.Request, p identity.Principal) {
		a.listCategories(w, r, p, "product_categories")
	}))
	mux.HandleFunc("POST /api/v1/product-categories", a.auth(func(w http.ResponseWriter, r *http.Request, p identity.Principal) {
		a.createCategory(w, r, p, "product_categories")
	}))
	mux.HandleFunc("GET /api/v1/material-categories", a.auth(func(w http.ResponseWriter, r *http.Request, p identity.Principal) {
		a.listCategories(w, r, p, "material_categories")
	}))
	mux.HandleFunc("POST /api/v1/material-categories", a.auth(func(w http.ResponseWriter, r *http.Request, p identity.Principal) {
		a.createCategory(w, r, p, "material_categories")
	}))
	mux.HandleFunc("GET /api/v1/products", a.auth(a.handleListProducts))
	mux.HandleFunc("GET /api/v1/products/{id}/variants", a.auth(a.handleListProductVariants))
	mux.HandleFunc("POST /api/v1/products/{id}/variants", a.auth(a.handleCreateProductVariant))
	mux.HandleFunc("PATCH /api/v1/variants/{id}", a.auth(a.handleUpdateProductVariant))
	mux.HandleFunc("DELETE /api/v1/variants/{id}", a.auth(a.handleDeleteProductVariant))
	mux.HandleFunc("POST /api/v1/products", a.auth(a.handleCreateProduct))
	mux.HandleFunc("GET /api/v1/products/{id}", a.auth(a.handleGetProduct))
	mux.HandleFunc("PATCH /api/v1/products/{id}", a.auth(a.handleUpdateProduct))
	mux.HandleFunc("GET /api/v1/products/{id}/boms", a.auth(a.handleListProductBOMs))
	mux.HandleFunc("POST /api/v1/products/{id}/boms", a.auth(a.handleCreateBOM))
	mux.HandleFunc("GET /api/v1/boms/{id}", a.auth(a.handleGetBOM))
	mux.HandleFunc("POST /api/v1/boms/{id}/release", a.auth(a.handleReleaseBOM))
	mux.HandleFunc("GET /api/v1/boms/{id}/requirements", a.auth(a.handleBOMRequirements))
	mux.HandleFunc("GET /api/v1/materials", a.auth(a.handleListMaterials))
	mux.HandleFunc("POST /api/v1/materials", a.auth(a.handleCreateMaterial))
	mux.HandleFunc("GET /api/v1/materials/{id}", a.auth(a.handleGetMaterial))
	mux.HandleFunc("PATCH /api/v1/materials/{id}", a.auth(a.handleUpdateMaterial))
	mux.HandleFunc("GET /api/v1/warehouses", a.auth(a.handleListWarehouses))
	mux.HandleFunc("POST /api/v1/warehouses", a.auth(a.handleCreateWarehouse))

	// Inventory ledger, movements, reservations and stock counts
	mux.HandleFunc("GET /api/v1/barcode/{code}", a.auth(a.handleBarcodeLookup))
	mux.HandleFunc("GET /api/v1/barcodes/labels", a.auth(a.handleBarcodeLabelsPDF))
	mux.HandleFunc("GET /api/v1/inventory/balances", a.auth(a.handleInventoryBalances))
	mux.HandleFunc("GET /api/v1/inventory/ledger", a.auth(a.handleInventoryLedger))
	mux.HandleFunc("POST /api/v1/inventory/receipts", a.auth(a.handleInventoryReceipt))
	mux.HandleFunc("POST /api/v1/inventory/issues", a.auth(a.handleInventoryIssue))
	mux.HandleFunc("POST /api/v1/inventory/scan-issue", a.auth(a.handleScanIssue))
	mux.HandleFunc("POST /api/v1/inventory/transfers", a.auth(a.handleInventoryTransfer))
	mux.HandleFunc("POST /api/v1/inventory/adjustments", a.auth(a.handleInventoryAdjustment))
	mux.HandleFunc("POST /api/v1/inventory/reservations", a.auth(a.handleCreateReservation))
	mux.HandleFunc("POST /api/v1/inventory/reservations/{id}/release", a.auth(a.handleReleaseReservation))
	mux.HandleFunc("GET /api/v1/inventory/low-stock", a.auth(a.handleLowStock))
	mux.HandleFunc("GET /api/v1/inventory/cycle-counts", a.auth(a.handleListCycleCountSchedules))
	mux.HandleFunc("POST /api/v1/inventory/cycle-counts", a.auth(a.handleSaveCycleCountSchedule))
	mux.HandleFunc("PATCH /api/v1/inventory/cycle-counts/{id}", a.auth(a.handleUpdateCycleCountSchedule))
	mux.HandleFunc("DELETE /api/v1/inventory/cycle-counts/{id}", a.auth(a.handleDeleteCycleCountSchedule))
	mux.HandleFunc("POST /api/v1/inventory/cycle-counts/{id}/start", a.auth(a.handleStartCycleCount))
	mux.HandleFunc("GET /api/v1/inventory/stock-counts/{id}/approval", a.auth(a.handleStockCountApprovalStatus))
	mux.HandleFunc("POST /api/v1/inventory/stock-counts/{id}/variance-decision", a.auth(a.handleVarianceDecision))
	mux.HandleFunc("GET /api/v1/inventory/stock-counts", a.auth(a.handleListStockCounts))
	mux.HandleFunc("GET /api/v1/inventory/stock-counts/{id}", a.auth(a.handleGetStockCount))
	mux.HandleFunc("PUT /api/v1/inventory/stock-counts/{id}/lines", a.auth(a.handleUpdateStockCountLines))
	mux.HandleFunc("POST /api/v1/inventory/stock-counts", a.auth(a.handleCreateStockCount))
	mux.HandleFunc("POST /api/v1/inventory/stock-counts/{id}/{action}", a.auth(a.handleStockCountAction))

	// Procurement
	mux.HandleFunc("GET /api/v1/suppliers", a.auth(a.handleListSuppliers))
	mux.HandleFunc("POST /api/v1/suppliers", a.auth(a.handleCreateSupplier))
	mux.HandleFunc("GET /api/v1/suppliers/{id}", a.auth(a.handleGetSupplier))
	mux.HandleFunc("PATCH /api/v1/suppliers/{id}", a.auth(a.handleUpdateSupplier))
	mux.HandleFunc("GET /api/v1/suppliers/{id}/history", a.auth(a.handleSupplierHistory))
	// Lots, expiry alerts and FEFO
	mux.HandleFunc("GET /api/v1/lots", a.auth(a.handleListLots))
	mux.HandleFunc("POST /api/v1/lots", a.auth(a.handleCreateLot))
	mux.HandleFunc("PATCH /api/v1/lots/{id}", a.auth(a.handleUpdateLot))
	mux.HandleFunc("GET /api/v1/inventory/expiry-alerts", a.auth(a.handleExpiryAlerts))
	mux.HandleFunc("GET /api/v1/inventory/fefo", a.auth(a.handleFEFOSuggestions))
	mux.HandleFunc("POST /api/v1/inventory/fefo-issue", a.auth(a.handleFEFOIssue))

	// Legal holds
	mux.HandleFunc("GET /api/v1/compliance/legal-holds", a.auth(a.handleListLegalHolds))
	mux.HandleFunc("POST /api/v1/compliance/legal-holds", a.auth(a.handleCreateLegalHold))
	mux.HandleFunc("POST /api/v1/compliance/legal-holds/{id}/release", a.auth(a.handleReleaseLegalHold))

	// Skills and training
	mux.HandleFunc("GET /api/v1/skills", a.auth(a.handleListSkills))
	mux.HandleFunc("POST /api/v1/skills", a.auth(a.handleCreateSkill))
	mux.HandleFunc("GET /api/v1/workers/{id}/skills", a.auth(a.handleGetWorkerSkills))
	mux.HandleFunc("PUT /api/v1/workers/{id}/skills", a.auth(a.handleSetWorkerSkills))
	mux.HandleFunc("GET /api/v1/workers/{id}/training", a.auth(a.handleListTraining))
	mux.HandleFunc("POST /api/v1/workers/{id}/training", a.auth(a.handleCreateTraining))
	mux.HandleFunc("GET /api/v1/reports/skill-matrix", a.auth(a.handleSkillMatrix))

	// Unit conversions
	mux.HandleFunc("GET /api/v1/units/conversions", a.auth(a.handleListUnitConversions))
	mux.HandleFunc("POST /api/v1/units/conversions", a.auth(a.handleSaveUnitConversion))
	mux.HandleFunc("DELETE /api/v1/units/conversions/{id}", a.auth(a.handleDeleteUnitConversion))
	mux.HandleFunc("GET /api/v1/units/convert", a.auth(a.handleConvertUnit))

	// Sales order approval and credit holds
	mux.HandleFunc("GET /api/v1/settings/order-approval-rules", a.auth(a.handleListOrderApprovalRules))
	mux.HandleFunc("PUT /api/v1/settings/order-approval-rules", a.auth(a.handleSaveOrderApprovalRules))
	mux.HandleFunc("POST /api/v1/orders/{id}/approval", a.auth(a.handleOrderApproval))

	// Discount schemes
	mux.HandleFunc("GET /api/v1/settings/discount-schemes", a.auth(a.handleListDiscountSchemes))
	mux.HandleFunc("POST /api/v1/settings/discount-schemes", a.auth(a.handleSaveDiscountScheme))
	mux.HandleFunc("DELETE /api/v1/settings/discount-schemes/{id}", a.auth(a.handleDeleteDiscountScheme))

	// Contractors, output and settlement
	mux.HandleFunc("GET /api/v1/contractors", a.auth(a.handleListContractors))
	mux.HandleFunc("POST /api/v1/contractors", a.auth(a.handleCreateContractor))
	mux.HandleFunc("GET /api/v1/contractor-outputs", a.auth(a.handleListContractorOutputs))
	mux.HandleFunc("POST /api/v1/contractor-outputs", a.auth(a.handleCreateContractorOutput))
	mux.HandleFunc("POST /api/v1/contractor-outputs/{id}/approve", a.auth(a.handleApproveContractorOutput))
	mux.HandleFunc("GET /api/v1/contractor-settlements", a.auth(a.handleListContractorSettlements))
	mux.HandleFunc("POST /api/v1/contractor-settlements", a.auth(a.handleCreateContractorSettlement))
	mux.HandleFunc("POST /api/v1/contractor-settlements/{id}/action", a.auth(a.handleContractorSettlementDecision))

	// Samples and development tracking
	mux.HandleFunc("GET /api/v1/samples", a.auth(a.handleListSamples))
	mux.HandleFunc("POST /api/v1/samples", a.auth(a.handleCreateSample))
	mux.HandleFunc("GET /api/v1/samples/{id}", a.auth(a.handleGetSample))
	mux.HandleFunc("POST /api/v1/samples/{id}/revisions", a.auth(a.handleCreateSampleRevision))
	mux.HandleFunc("POST /api/v1/samples/{id}/submit", a.auth(a.handleSubmitSampleRevision))
	mux.HandleFunc("POST /api/v1/samples/{id}/decision", a.auth(a.handleSampleDecision))

	// Production Gantt planning
	mux.HandleFunc("GET /api/v1/production/gantt", a.auth(a.handleProductionGantt))
	mux.HandleFunc("PATCH /api/v1/work-order-stages/{id}/schedule", a.auth(a.handleScheduleStage))

	// Rework cost analytics
	mux.HandleFunc("GET /api/v1/quality/rework-reason-codes", a.auth(a.handleListReworkReasonCodes))
	mux.HandleFunc("GET /api/v1/reports/rework-analytics", a.auth(a.handleReworkAnalytics))

	// Subcontract bill reconciliation
	mux.HandleFunc("GET /api/v1/procurement/outsourced-operations", a.auth(a.handleListOutsourcedOperations))
	mux.HandleFunc("GET /api/v1/subcontract-bills", a.auth(a.handleListSubcontractBills))
	mux.HandleFunc("POST /api/v1/subcontract-bills", a.auth(a.handleCreateSubcontractBill))
	mux.HandleFunc("POST /api/v1/subcontract-bills/{id}/reconcile", a.auth(a.handleReconcileSubcontractBill))
	mux.HandleFunc("GET /api/v1/reports/subcontract-quality", a.auth(a.handleSubcontractQualityReport))

	// RFQs and supplier quotes
	mux.HandleFunc("GET /api/v1/rfqs", a.auth(a.handleListRFQs))
	mux.HandleFunc("POST /api/v1/rfqs", a.auth(a.handleCreateRFQ))
	mux.HandleFunc("GET /api/v1/rfqs/{id}", a.auth(a.handleGetRFQ))
	mux.HandleFunc("POST /api/v1/rfqs/{id}/quotes", a.auth(a.handleCreateRFQQuote))
	mux.HandleFunc("POST /api/v1/rfqs/{id}/award", a.auth(a.handleAwardRFQ))
	mux.HandleFunc("GET /api/v1/rfqs/{id}/comparison", a.auth(a.handleRFQComparison))

	// Purchase returns and supplier debit notes
	mux.HandleFunc("GET /api/v1/purchase-returns", a.auth(a.handleListPurchaseReturns))
	mux.HandleFunc("POST /api/v1/purchase-returns", a.auth(a.handleCreatePurchaseReturn))
	mux.HandleFunc("GET /api/v1/purchase-returns/{id}", a.auth(a.handleGetPurchaseReturn))
	mux.HandleFunc("POST /api/v1/purchase-returns/{id}/{action}", a.auth(a.handlePurchaseReturnAction))
	mux.HandleFunc("GET /api/v1/supplier-debit-notes", a.auth(a.handleListSupplierDebitNotes))
	mux.HandleFunc("POST /api/v1/supplier-debit-notes/{id}/apply", a.auth(a.handleApplySupplierDebitNote))

	// Reorder automation
	mux.HandleFunc("GET /api/v1/procurement/reorder-suggestions", a.auth(a.handleReorderSuggestions))
	mux.HandleFunc("POST /api/v1/procurement/reorder-suggestions/generate", a.auth(a.handleGenerateReorderPOs))
	mux.HandleFunc("GET /api/v1/procurement/material-suppliers", a.auth(a.handleListMaterialSuppliers))
	mux.HandleFunc("PUT /api/v1/procurement/material-suppliers", a.auth(a.handleSaveMaterialSupplier))

	mux.HandleFunc("GET /api/v1/procurement/approval-rules", a.auth(a.handleListApprovalRules))
	mux.HandleFunc("PUT /api/v1/procurement/approval-rules", a.auth(a.handleSaveApprovalRules))
	mux.HandleFunc("GET /api/v1/purchase-orders/{id}/approvals", a.auth(a.handleListPurchaseApprovals))
	mux.HandleFunc("GET /api/v1/purchase-orders", a.auth(a.handleListPurchaseOrders))
	mux.HandleFunc("GET /api/v1/purchase-requisitions", a.auth(a.handleListRequisitions))
	mux.HandleFunc("POST /api/v1/purchase-requisitions", a.auth(a.handleCreateRequisition))
	mux.HandleFunc("GET /api/v1/purchase-requisitions/{id}", a.auth(a.handleGetRequisition))
	mux.HandleFunc("POST /api/v1/purchase-requisitions/{id}/submit", a.auth(func(w http.ResponseWriter, r *http.Request, p identity.Principal) {
		a.handleRequisitionAction(w, r, p, "submit")
	}))
	mux.HandleFunc("POST /api/v1/purchase-requisitions/{id}/approve", a.auth(func(w http.ResponseWriter, r *http.Request, p identity.Principal) {
		a.handleRequisitionAction(w, r, p, "approve")
	}))
	mux.HandleFunc("POST /api/v1/purchase-requisitions/{id}/reject", a.auth(func(w http.ResponseWriter, r *http.Request, p identity.Principal) {
		a.handleRequisitionAction(w, r, p, "reject")
	}))
	mux.HandleFunc("POST /api/v1/purchase-requisitions/{id}/cancel", a.auth(func(w http.ResponseWriter, r *http.Request, p identity.Principal) {
		a.handleRequisitionAction(w, r, p, "cancel")
	}))
	mux.HandleFunc("POST /api/v1/purchase-requisitions/{id}/convert", a.auth(a.handleConvertRequisition))
	mux.HandleFunc("POST /api/v1/purchase-orders", a.auth(a.handleCreatePurchaseOrder))
	mux.HandleFunc("GET /api/v1/purchase-orders/{id}", a.auth(a.handleGetPurchaseOrder))
	mux.HandleFunc("POST /api/v1/purchase-orders/{id}/{action}", a.auth(a.handlePurchaseOrderAction))
	mux.HandleFunc("GET /api/v1/goods-receipts", a.auth(a.handleListGRNs))
	mux.HandleFunc("POST /api/v1/goods-receipts", a.auth(a.handleCreateGRN))
	mux.HandleFunc("GET /api/v1/goods-receipts/{id}", a.auth(a.handleGetGRN))
	mux.HandleFunc("GET /api/v1/goods-receipts/{id}/landed-costs", a.auth(a.handleListLandedCosts))
	mux.HandleFunc("POST /api/v1/goods-receipts/{id}/landed-costs", a.auth(a.handleCreateLandedCost))
	mux.HandleFunc("DELETE /api/v1/landed-costs/{id}", a.auth(a.handleDeleteLandedCost))
	mux.HandleFunc("POST /api/v1/goods-receipts/{id}/{action}", a.auth(a.handleGRNAction))
	mux.HandleFunc("GET /api/v1/supplier-bills", a.auth(a.handleListSupplierBills))
	mux.HandleFunc("POST /api/v1/supplier-bills", a.auth(a.handleCreateSupplierBill))
	mux.HandleFunc("POST /api/v1/supplier-bills/{id}/approve", a.auth(a.handleApproveSupplierBill))
	mux.HandleFunc("GET /api/v1/supplier-payments", a.auth(a.handleListSupplierPayments))
	mux.HandleFunc("POST /api/v1/supplier-payments", a.auth(a.handleCreateSupplierPayment))

	// Quality control
	mux.HandleFunc("GET /api/v1/qc/templates", a.auth(a.handleListQCTemplates))
	mux.HandleFunc("POST /api/v1/qc/templates", a.auth(a.handleCreateQCTemplate))
	mux.HandleFunc("GET /api/v1/qc/inspections", a.auth(a.handleListInspections))
	mux.HandleFunc("POST /api/v1/qc/inspections", a.auth(a.handleCreateInspection))
	mux.HandleFunc("GET /api/v1/quality/aql-plans", a.auth(a.handleListAQLPlans))
	mux.HandleFunc("GET /api/v1/quality/aql-plan", a.auth(a.handleResolveAQLPlan))
	mux.HandleFunc("GET /api/v1/qc/inspections/{id}/photos", a.auth(a.handleListInspectionPhotos))
	mux.HandleFunc("POST /api/v1/qc/inspections/{id}/photos", a.auth(a.handleCreateInspectionPhoto))
	mux.HandleFunc("DELETE /api/v1/qc/inspection-photos/{id}", a.auth(a.handleDeleteInspectionPhoto))
	mux.HandleFunc("GET /api/v1/quality/capa", a.auth(a.handleListCAPA))
	mux.HandleFunc("POST /api/v1/quality/capa", a.auth(a.handleCreateCAPA))
	mux.HandleFunc("PATCH /api/v1/quality/capa/{id}", a.auth(a.handleUpdateCAPA))
	mux.HandleFunc("GET /api/v1/qc/inspections/{id}/measurements", a.auth(a.handleListInspectionMeasurements))
	mux.HandleFunc("POST /api/v1/qc/inspections/{id}/measurements", a.auth(a.handleCreateInspectionMeasurements))
	mux.HandleFunc("GET /api/v1/defects", a.auth(a.handleListDefects))
	mux.HandleFunc("POST /api/v1/defects", a.auth(a.handleCreateDefect))
	mux.HandleFunc("GET /api/v1/rework-orders", a.auth(a.handleListRework))
	mux.HandleFunc("POST /api/v1/rework-orders", a.auth(a.handleCreateRework))
	mux.HandleFunc("POST /api/v1/rework-orders/{id}/{action}", a.auth(a.handleReworkAction))

	// Customer returns
	mux.HandleFunc("GET /api/v1/customer-returns", a.auth(a.handleListReturns))
	mux.HandleFunc("POST /api/v1/customer-returns", a.auth(a.handleCreateReturn))
	mux.HandleFunc("POST /api/v1/customer-returns/{id}/{action}", a.auth(a.handleReturnAction))
	mux.HandleFunc("GET /api/v1/customer-complaints", a.auth(a.handleListComplaints))
	mux.HandleFunc("POST /api/v1/customer-complaints", a.auth(a.handleCreateComplaint))
	mux.HandleFunc("PATCH /api/v1/customer-complaints/{id}", a.auth(a.handleUpdateComplaint))
	mux.HandleFunc("GET /api/v1/reports/customer-quality", a.auth(a.handleCustomerQualityAnalytics))

	// Payroll
	mux.HandleFunc("GET /api/v1/payroll/runs", a.auth(a.handleListPayrollRuns))
	mux.HandleFunc("POST /api/v1/payroll/runs", a.auth(a.handleCreatePayrollRun))
	mux.HandleFunc("GET /api/v1/payroll/runs/{id}", a.auth(a.handleGetPayrollRun))
	mux.HandleFunc("GET /api/v1/payroll/runs/{id}/export", a.auth(a.handlePayrollExport))
	mux.HandleFunc("GET /api/v1/payroll/lines/{id}/payslip", a.auth(a.handlePayslipPDF))
	mux.HandleFunc("GET /api/v1/payroll/runs/{id}/adjustments", a.auth(a.handleListPayrollAdjustments))
	mux.HandleFunc("POST /api/v1/payroll/runs/{id}/adjustments", a.auth(a.handleCreatePayrollAdjustment))
	mux.HandleFunc("DELETE /api/v1/payroll/runs/{id}/adjustments/{adjustmentID}", a.auth(a.handleDeletePayrollAdjustment))
	mux.HandleFunc("POST /api/v1/payroll/runs/{id}/{action}", a.auth(a.handlePayrollAction))

	// Workforce
	mux.HandleFunc("GET /api/v1/workers", a.auth(a.handleListWorkers))
	mux.HandleFunc("POST /api/v1/workers", a.auth(a.handleCreateWorker))
	mux.HandleFunc("GET /api/v1/workers/{id}", a.auth(a.handleGetWorker))
	mux.HandleFunc("GET /api/v1/workers/{id}/statement", a.auth(a.handleWorkerStatementPDF))
	mux.HandleFunc("GET /api/v1/workers/{id}/advances", a.auth(a.handleListWorkerAdvances))
	mux.HandleFunc("POST /api/v1/workers/{id}/advances", a.auth(a.handleCreateWorkerAdvance))
	mux.HandleFunc("DELETE /api/v1/workers/{id}/advances/{advanceID}", a.auth(a.handleDeleteWorkerAdvance))
	mux.HandleFunc("PATCH /api/v1/workers/{id}", a.auth(a.handleUpdateWorker))
	mux.HandleFunc("GET /api/v1/attendance", a.auth(a.handleListAttendance))
	mux.HandleFunc("POST /api/v1/attendance", a.auth(a.handleCreateAttendance))

	// Warehouse bins and directed put-away
	mux.HandleFunc("GET /api/v1/warehouses/{id}/bins", a.auth(a.handleListBins))
	mux.HandleFunc("POST /api/v1/warehouses/{id}/bins", a.auth(a.handleCreateBin))
	mux.HandleFunc("PATCH /api/v1/warehouses/{id}/bins/{binID}", a.auth(a.handleUpdateBin))
	mux.HandleFunc("DELETE /api/v1/warehouses/{id}/bins/{binID}", a.auth(a.handleDeleteBin))
	mux.HandleFunc("GET /api/v1/warehouses/{id}/bin-stock", a.auth(a.handleBinStock))
	mux.HandleFunc("GET /api/v1/warehouses/{id}/put-away/suggestions", a.auth(a.handlePutAwaySuggestions))
	mux.HandleFunc("POST /api/v1/warehouses/{id}/put-away", a.auth(a.handlePutAway))

	// Biometric attendance devices
	mux.HandleFunc("GET /api/v1/attendance/devices", a.auth(a.handleListAttendanceDevices))
	mux.HandleFunc("POST /api/v1/attendance/devices", a.auth(a.handleCreateAttendanceDevice))
	mux.HandleFunc("PATCH /api/v1/attendance/devices/{id}", a.auth(a.handleUpdateAttendanceDevice))
	mux.HandleFunc("DELETE /api/v1/attendance/devices/{id}", a.auth(a.handleDeleteAttendanceDevice))
	mux.HandleFunc("POST /api/v1/attendance/devices/{id}/rotate-token", a.auth(a.handleRotateAttendanceDeviceToken))
	mux.HandleFunc("POST /api/v1/attendance/import", a.auth(a.handleImportAttendance))

	// Machines and maintenance
	mux.HandleFunc("GET /api/v1/machines/telemetry", a.auth(a.handleMachineTelemetryOverview))
	mux.HandleFunc("GET /api/v1/machines/{id}/telemetry", a.auth(a.handleMachineTelemetry))
	mux.HandleFunc("PUT /api/v1/machines/{id}/telemetry-rule", a.auth(a.handleSaveMachineTelemetryRule))
	mux.HandleFunc("GET /api/v1/machines", a.auth(a.handleListMachines))
	mux.HandleFunc("POST /api/v1/machines", a.auth(a.handleCreateMachine))
	mux.HandleFunc("GET /api/v1/machines/{id}", a.auth(a.handleGetMachine))
	mux.HandleFunc("PATCH /api/v1/machines/{id}", a.auth(a.handleUpdateMachine))
	mux.HandleFunc("POST /api/v1/machines/{id}/downtime", a.auth(a.handleMachineDowntime))
	mux.HandleFunc("GET /api/v1/maintenance-schedules", a.auth(a.handleListMaintenanceSchedules))
	mux.HandleFunc("POST /api/v1/maintenance-schedules", a.auth(a.handleCreateMaintenanceSchedule))
	mux.HandleFunc("POST /api/v1/maintenance-records", a.auth(a.handleCreateMaintenanceRecord))
	mux.HandleFunc("GET /api/v1/maintenance/due", a.auth(a.handleMaintenanceDue))

	// Plans, subscriptions and invitations
	mux.HandleFunc("GET /api/v1/plans", a.auth(a.handleListPlans))
	mux.HandleFunc("GET /api/v1/settings/subscription", a.auth(a.handleGetSubscription))
	mux.HandleFunc("GET /api/v1/dunning/rules", a.auth(a.handleListDunningRules))
	mux.HandleFunc("PUT /api/v1/dunning/rules", a.auth(a.handleSaveDunningRules))
	mux.HandleFunc("POST /api/v1/dunning/run", a.auth(a.handleRunDunning))
	mux.HandleFunc("GET /api/v1/dunning/log", a.auth(a.handleListDunningLog))
	mux.HandleFunc("GET /api/v1/settings/tax-profile", a.auth(a.handleTaxProfile))
	mux.HandleFunc("GET /api/v1/settings/preferences", a.auth(a.handleGetTenantPreferences))
	mux.HandleFunc("PUT /api/v1/settings/preferences", a.auth(a.handleUpdateTenantPreferences))
	mux.HandleFunc("GET /api/v1/settings/numbering", a.auth(a.handleListNumbering))
	mux.HandleFunc("PUT /api/v1/settings/numbering/{documentType}", a.auth(a.handleUpdateNumbering))
	mux.HandleFunc("GET /api/v1/settings/shifts", a.auth(a.handleListTenantShifts))
	mux.HandleFunc("POST /api/v1/settings/shifts", a.auth(a.handleCreateTenantShift))
	mux.HandleFunc("PATCH /api/v1/settings/shifts/{id}", a.auth(a.handleUpdateTenantShift))
	mux.HandleFunc("DELETE /api/v1/settings/shifts/{id}", a.auth(a.handleDeleteTenantShift))
	mux.HandleFunc("GET /api/v1/settings/working-hours", a.auth(a.handleGetWorkingHours))
	mux.HandleFunc("PUT /api/v1/settings/working-hours", a.auth(a.handleUpdateWorkingHours))
	mux.HandleFunc("GET /api/v1/settings/holidays", a.auth(a.handleListHolidays))
	mux.HandleFunc("POST /api/v1/settings/holidays", a.auth(a.handleCreateHoliday))
	mux.HandleFunc("DELETE /api/v1/settings/holidays/{id}", a.auth(a.handleDeleteHoliday))
	mux.HandleFunc("GET /api/v1/settings/leave-types", a.auth(a.handleListLeaveTypes))
	mux.HandleFunc("POST /api/v1/settings/leave-types", a.auth(a.handleCreateLeaveType))
	mux.HandleFunc("DELETE /api/v1/settings/leave-types/{id}", a.auth(a.handleDeleteLeaveType))
	mux.HandleFunc("GET /api/v1/settings/worker-leaves", a.auth(a.handleListWorkerLeaves))
	mux.HandleFunc("POST /api/v1/settings/worker-leaves", a.auth(a.handleCreateWorkerLeave))
	mux.HandleFunc("PATCH /api/v1/settings/worker-leaves/{id}", a.auth(a.handleUpdateWorkerLeave))
	mux.HandleFunc("DELETE /api/v1/settings/worker-leaves/{id}", a.auth(a.handleDeleteWorkerLeave))
	mux.HandleFunc("GET /api/v1/settings/integrations", a.auth(a.handleListIntegrations))
	mux.HandleFunc("PUT /api/v1/settings/integrations/{category}/{provider}", a.auth(a.handleSaveIntegration))
	mux.HandleFunc("DELETE /api/v1/settings/integrations/{category}/{provider}", a.auth(a.handleDeleteIntegration))
	mux.HandleFunc("POST /api/v1/settings/integrations/{category}/{provider}/test", a.auth(a.handleTestIntegration))
	mux.HandleFunc("POST /api/v1/settings/integrations/calendar/google_calendar/sync", a.auth(a.handleSyncGoogleCalendar))
	mux.HandleFunc("POST /api/v1/settings/integrations/calendar/{provider}/sync-two-way", a.auth(a.handleSyncCalendarWriteback))
	mux.HandleFunc("GET /api/v1/calendar/feed/{file}", a.handleCalendarFeed)
	mux.HandleFunc("POST /api/v1/invoices/{id}/payment-link", a.auth(a.handleCreatePaymentLink))
	mux.HandleFunc("POST /api/v1/webhooks/payments/{provider}", a.handlePaymentWebhook)
	mux.HandleFunc("POST /api/v1/inbound/orders/{token}", a.rateLimited(a.handleInboundOrder))
	mux.HandleFunc("POST /api/v1/webhooks/courier/{token}", a.rateLimited(a.handleCourierWebhook))
	mux.HandleFunc("POST /api/v1/hardware/ingest/{token}", a.rateLimited(a.handleHardwareIngest))
	mux.HandleFunc("POST /api/v1/webhooks/attendance/{token}", a.rateLimited(a.handleBiometricWebhook))
	mux.HandleFunc("POST /api/v1/webhooks/gst/{provider}", a.rateLimited(a.handleGSTProviderCallback))
	mux.HandleFunc("GET /api/v1/settings/api-keys", a.auth(a.handleListAPIKeys))
	mux.HandleFunc("POST /api/v1/settings/api-keys", a.auth(a.handleCreateAPIKey))
	mux.HandleFunc("DELETE /api/v1/settings/api-keys/{id}", a.auth(a.handleRevokeAPIKey))
	mux.HandleFunc("POST /api/v1/mcp", a.handleMCP)
	mux.HandleFunc("POST /api/v1/settings/subscription/change", a.auth(a.handleChangeSubscription))
	mux.HandleFunc("POST /api/v1/settings/subscription/checkout", a.auth(a.handleSubscriptionCheckout))
	mux.HandleFunc("POST /api/v1/settings/subscription/razorpay/order", a.auth(a.handleCreateRazorpaySubscriptionOrder))
	mux.HandleFunc("POST /api/v1/settings/subscription/razorpay/verify", a.auth(a.handleVerifyRazorpaySubscriptionPayment))
	mux.HandleFunc("GET /api/v1/settings/domains", a.auth(a.handleListTenantDomains))
	mux.HandleFunc("POST /api/v1/settings/domains", a.auth(a.handleCreateTenantDomain))
	mux.HandleFunc("POST /api/v1/settings/domains/{id}/verify", a.auth(a.handleVerifyTenantDomain))
	mux.HandleFunc("DELETE /api/v1/settings/domains/{id}", a.auth(a.handleDeleteTenantDomain))
	mux.HandleFunc("GET /api/v1/settings/sender-identity", a.auth(a.handleGetSenderIdentity))
	mux.HandleFunc("PUT /api/v1/settings/sender-identity", a.auth(a.handleSaveSenderIdentity))
	mux.HandleFunc("POST /api/v1/settings/sender-identity/verify", a.auth(a.handleVerifySenderIdentity))
	mux.HandleFunc("GET /api/v1/settings/usage", a.auth(a.handleGetUsage))
	mux.HandleFunc("GET /api/v1/settings/subscription/invoices", a.auth(a.handleListSubscriptionInvoices))
	mux.HandleFunc("GET /api/v1/settings/subscription/invoices/{id}", a.auth(a.handleGetSubscriptionInvoice))
	mux.HandleFunc("GET /api/v1/settings/subscription/invoices/{id}/pdf", a.auth(a.handleSubscriptionInvoicePDF))
	mux.HandleFunc("POST /api/v1/settings/subscription/invoices/{id}/email", a.auth(a.handleEmailSubscriptionInvoice))
	mux.HandleFunc("POST /api/v1/settings/subscription/invoices/{id}/retry", a.auth(a.handleRetrySubscriptionInvoice))
	mux.HandleFunc("GET /api/v1/settings/subscription/charge-attempts", a.auth(a.handleListSubscriptionChargeAttempts))
	mux.HandleFunc("POST /api/v1/settings/subscription/cancel", a.auth(a.handleSubscriptionCancel))
	mux.HandleFunc("POST /api/v1/settings/subscription/resume", a.auth(a.handleSubscriptionResume))
	mux.HandleFunc("GET /api/v1/roles", a.auth(a.handleListRoles))
	mux.HandleFunc("POST /api/v1/roles", a.auth(a.handleCreateRole))
	mux.HandleFunc("PATCH /api/v1/roles/{id}", a.auth(a.handleUpdateRole))
	mux.HandleFunc("DELETE /api/v1/roles/{id}", a.auth(a.handleDeleteRole))
	mux.HandleFunc("GET /api/v1/permissions", a.auth(a.handleListPermissions))
	mux.HandleFunc("GET /api/v1/members", a.auth(a.handleListMembers))
	mux.HandleFunc("POST /api/v1/members/{id}/roles", a.auth(a.handleSetMemberRoles))
	mux.HandleFunc("POST /api/v1/members/{id}/suspend", a.auth(func(w http.ResponseWriter, r *http.Request, p identity.Principal) {
		a.handleSetMemberStatus(w, r, p, "suspended")
	}))
	mux.HandleFunc("POST /api/v1/members/{id}/activate", a.auth(func(w http.ResponseWriter, r *http.Request, p identity.Principal) {
		a.handleSetMemberStatus(w, r, p, "active")
	}))
	mux.HandleFunc("DELETE /api/v1/members/{id}", a.auth(a.handleRemoveMember))
	mux.HandleFunc("GET /api/v1/invitations", a.auth(a.handleListInvitations))
	mux.HandleFunc("POST /api/v1/invitations", a.auth(a.handleCreateInvitation))
	mux.HandleFunc("DELETE /api/v1/invitations/{id}", a.auth(a.handleRevokeInvitation))
	mux.HandleFunc("POST /api/v1/invitations/accept", a.rateLimited(a.handleAcceptInvitation))

	// Platform administration
	mux.HandleFunc("GET /api/v1/platform/tenants", a.auth(a.handlePlatformTenants))
	mux.HandleFunc("GET /api/v1/platform/partners", a.auth(a.handleListPartners))
	mux.HandleFunc("POST /api/v1/platform/partners", a.auth(a.handleCreatePartner))
	mux.HandleFunc("GET /api/v1/platform/partners/{id}", a.auth(a.handleGetPartner))
	mux.HandleFunc("GET /api/v1/platform/partner-commissions", a.auth(a.handleListPartnerCommissions))
	mux.HandleFunc("POST /api/v1/platform/partner-commissions/accrue", a.auth(a.handleAccruePartnerCommissions))
	mux.HandleFunc("GET /api/v1/platform/partner-settlements", a.auth(a.handleListPartnerSettlements))
	mux.HandleFunc("POST /api/v1/platform/partner-settlements", a.auth(a.handleCreatePartnerSettlement))
	mux.HandleFunc("POST /api/v1/platform/partner-settlements/{id}/action", a.auth(a.handlePartnerSettlementAction))
	mux.HandleFunc("GET /api/v1/platform/metrics", a.auth(a.handlePlatformMetrics))
	mux.HandleFunc("GET /api/v1/platform/tenant-health", a.auth(a.handlePlatformTenantHealth))
	mux.HandleFunc("GET /api/v1/platform/tenant-health/{id}", a.auth(a.handlePlatformTenantHealthDetail))
	mux.HandleFunc("GET /api/v1/platform/tenant-funnel", a.auth(a.handlePlatformTenantFunnel))
	mux.HandleFunc("GET /api/v1/platform/coupons", a.auth(a.handlePlatformListCoupons))
	mux.HandleFunc("POST /api/v1/platform/coupons", a.auth(a.handlePlatformCreateCoupon))
	mux.HandleFunc("PATCH /api/v1/platform/coupons/{id}", a.auth(a.handlePlatformUpdateCoupon))
	mux.HandleFunc("DELETE /api/v1/platform/coupons/{id}", a.auth(a.handlePlatformDeleteCoupon))
	mux.HandleFunc("GET /api/v1/platform/signup-defaults", a.auth(a.handlePlatformGetSignupDefaults))
	mux.HandleFunc("PUT /api/v1/platform/signup-defaults", a.auth(a.handlePlatformUpdateSignupDefaults))
	mux.HandleFunc("GET /api/v1/platform/payments/{provider}", a.auth(a.handlePlatformGetPaymentProvider))
	mux.HandleFunc("PUT /api/v1/platform/payments/{provider}", a.auth(a.handlePlatformSavePaymentProvider))
	mux.HandleFunc("POST /api/v1/platform/payments/{provider}/test", a.auth(a.handlePlatformTestPaymentProvider))
	mux.HandleFunc("GET /api/v1/platform/plans", a.auth(a.handlePlatformListPlans))
	mux.HandleFunc("POST /api/v1/platform/plans", a.auth(a.handlePlatformCreatePlan))
	mux.HandleFunc("PATCH /api/v1/platform/plans/{code}", a.auth(a.handlePlatformUpdatePlan))
	mux.HandleFunc("PUT /api/v1/platform/plans/{code}/entitlements/{feature}", a.auth(a.handlePlatformSetEntitlement))
	mux.HandleFunc("PATCH /api/v1/platform/tenants/{id}", a.auth(a.handlePlatformUpdateTenant))
	mux.HandleFunc("GET /api/v1/platform/tenants/{id}", a.auth(a.handlePlatformTenantDetail))

	// Sales & CRM (platform super-admin only)
	mux.HandleFunc("GET /api/v1/platform/crm/overview", a.auth(a.handleCRMOverview))
	mux.HandleFunc("GET /api/v1/platform/crm/filter-options", a.auth(a.handleCRMFilterOptions))
	mux.HandleFunc("GET /api/v1/platform/crm/reports/export", a.auth(a.handleCRMExportLeads))
	mux.HandleFunc("GET /api/v1/platform/crm/audit-logs", a.auth(a.handleCRMListAuditLogs))
	mux.HandleFunc("GET /api/v1/platform/crm/settings", a.auth(a.handleCRMGetSettings))
	mux.HandleFunc("PUT /api/v1/platform/crm/settings", a.auth(a.handleCRMUpdateSettings))
	mux.HandleFunc("GET /api/v1/platform/crm/pipeline-stages", a.auth(a.handleCRMListStages))
	mux.HandleFunc("POST /api/v1/platform/crm/pipeline-stages", a.auth(a.handleCRMCreateStage))
	mux.HandleFunc("PATCH /api/v1/platform/crm/pipeline-stages/{code}", a.auth(a.handleCRMUpdateStage))
	mux.HandleFunc("GET /api/v1/platform/crm/scoring-weights", a.auth(a.handleCRMListScoringWeights))
	mux.HandleFunc("PUT /api/v1/platform/crm/scoring-weights", a.auth(a.handleCRMUpdateScoringWeights))
	mux.HandleFunc("POST /api/v1/platform/crm/imports", a.auth(a.handleCRMCreateImport))
	mux.HandleFunc("GET /api/v1/platform/crm/imports", a.auth(a.handleCRMListImports))
	mux.HandleFunc("GET /api/v1/platform/crm/imports/{id}", a.auth(a.handleCRMImportDetail))
	mux.HandleFunc("PATCH /api/v1/platform/crm/imports/{id}/mapping", a.auth(a.handleCRMUpdateImportMapping))
	mux.HandleFunc("POST /api/v1/platform/crm/imports/{id}/confirm", a.auth(a.handleCRMConfirmImport))
	mux.HandleFunc("POST /api/v1/platform/crm/imports/{id}/cancel", a.auth(a.handleCRMCancelImport))
	mux.HandleFunc("GET /api/v1/platform/crm/leads", a.auth(a.handleCRMListLeads))
	mux.HandleFunc("POST /api/v1/platform/crm/leads", a.auth(a.handleCRMCreateLead))
	mux.HandleFunc("GET /api/v1/platform/crm/leads/{id}", a.auth(a.handleCRMGetLead))
	mux.HandleFunc("PATCH /api/v1/platform/crm/leads/{id}", a.auth(a.handleCRMUpdateLead))
	mux.HandleFunc("POST /api/v1/platform/crm/leads/{id}/status", a.auth(a.handleCRMChangeLeadStatus))
	mux.HandleFunc("POST /api/v1/platform/crm/leads/{id}/activities", a.auth(a.handleCRMAddLeadActivity))
	mux.HandleFunc("POST /api/v1/platform/crm/leads/{id}/score", a.auth(a.handleCRMScoreLead))
	mux.HandleFunc("POST /api/v1/platform/crm/leads/{id}/reply", a.auth(a.handleCRMLeadReply))
	mux.HandleFunc("POST /api/v1/platform/crm/leads/{id}/sequence", a.auth(a.handleCRMLeadSequence))
	mux.HandleFunc("POST /api/v1/platform/crm/leads/{id}/convert", a.auth(a.handleCRMConvertLead))
	mux.HandleFunc("PUT /api/v1/platform/crm/leads/{id}/conversion", a.auth(a.handleCRMUpdateConversion))
	mux.HandleFunc("POST /api/v1/platform/crm/leads/{id}/feature-requests", a.auth(a.handleCRMAddLeadFeatureRequest))
	mux.HandleFunc("DELETE /api/v1/platform/crm/leads/{id}/feature-requests/{linkID}", a.auth(a.handleCRMRemoveLeadFeatureRequest))
	mux.HandleFunc("GET /api/v1/platform/crm/companies", a.auth(a.handleCRMListCompanies))
	mux.HandleFunc("GET /api/v1/platform/crm/companies/{id}", a.auth(a.handleCRMGetCompany))
	mux.HandleFunc("GET /api/v1/platform/crm/follow-ups", a.auth(a.handleCRMListFollowUps))
	mux.HandleFunc("POST /api/v1/platform/crm/follow-ups", a.auth(a.handleCRMCreateFollowUp))
	mux.HandleFunc("PATCH /api/v1/platform/crm/follow-ups/{id}", a.auth(a.handleCRMUpdateFollowUp))
	mux.HandleFunc("POST /api/v1/platform/crm/follow-ups/{id}/complete", a.auth(a.handleCRMCompleteFollowUp))
	mux.HandleFunc("GET /api/v1/platform/crm/meetings", a.auth(a.handleCRMListMeetings))
	mux.HandleFunc("POST /api/v1/platform/crm/meetings", a.auth(a.handleCRMCreateMeeting))
	mux.HandleFunc("PATCH /api/v1/platform/crm/meetings/{id}", a.auth(a.handleCRMUpdateMeeting))
	mux.HandleFunc("POST /api/v1/platform/crm/meetings/{id}/complete", a.auth(a.handleCRMCompleteMeeting))
	mux.HandleFunc("GET /api/v1/platform/crm/feature-requests", a.auth(a.handleCRMListFeatureRequests))
	mux.HandleFunc("POST /api/v1/platform/crm/feature-requests", a.auth(a.handleCRMCreateFeatureRequest))
	mux.HandleFunc("PATCH /api/v1/platform/crm/feature-requests/{id}", a.auth(a.handleCRMUpdateFeatureRequest))
	mux.HandleFunc("GET /api/v1/platform/crm/offers", a.auth(a.handleCRMListOffers))
	mux.HandleFunc("POST /api/v1/platform/crm/offers", a.auth(a.handleCRMCreateOffer))
	mux.HandleFunc("PATCH /api/v1/platform/crm/offers/{id}", a.auth(a.handleCRMUpdateOffer))
	mux.HandleFunc("POST /api/v1/platform/crm/offers/{id}/status", a.auth(a.handleCRMSetOfferStatus))
	mux.HandleFunc("GET /api/v1/platform/crm/email-templates", a.auth(a.handleCRMListEmailTemplates))
	mux.HandleFunc("POST /api/v1/platform/crm/email-templates", a.auth(a.handleCRMCreateEmailTemplate))
	mux.HandleFunc("PATCH /api/v1/platform/crm/email-templates/{id}", a.auth(a.handleCRMUpdateEmailTemplate))
	mux.HandleFunc("DELETE /api/v1/platform/crm/email-templates/{id}", a.auth(a.handleCRMDeleteEmailTemplate))
	mux.HandleFunc("POST /api/v1/platform/crm/email-templates/{id}/preview", a.auth(a.handleCRMPreviewEmailTemplate))
	mux.HandleFunc("POST /api/v1/platform/crm/email-templates/{id}/test", a.auth(a.handleCRMTestEmailTemplate))
	mux.HandleFunc("GET /api/v1/platform/crm/campaigns", a.auth(a.handleCRMListCampaigns))
	mux.HandleFunc("POST /api/v1/platform/crm/campaigns", a.auth(a.handleCRMCreateCampaign))
	mux.HandleFunc("GET /api/v1/platform/crm/campaigns/{id}", a.auth(a.handleCRMGetCampaign))
	mux.HandleFunc("PATCH /api/v1/platform/crm/campaigns/{id}", a.auth(a.handleCRMUpdateCampaign))
	mux.HandleFunc("POST /api/v1/platform/crm/campaigns/{id}/{action}", a.auth(a.handleCRMCampaignAction))
	mux.HandleFunc("GET /api/v1/platform/crm/email-logs", a.auth(a.handleCRMListEmailLogs))
	mux.HandleFunc("POST /api/v1/platform/crm/email-logs/{id}/bounce", a.auth(a.handleCRMBounceEmailLog))
	mux.HandleFunc("POST /api/v1/platform/crm/email-logs/{id}/delivered", a.auth(a.handleCRMMarkEmailDelivered))
	mux.HandleFunc("GET /api/v1/platform/crm/suppressions", a.auth(a.handleCRMListSuppressions))
	mux.HandleFunc("POST /api/v1/platform/crm/suppressions", a.auth(a.handleCRMCreateSuppression))
	mux.HandleFunc("DELETE /api/v1/platform/crm/suppressions/{id}", a.auth(a.handleCRMDeleteSuppression))

	// Super Admin notification management
	mux.HandleFunc("GET /api/v1/platform/notifications/overview", a.auth(a.handlePlatformNotificationOverview))
	mux.HandleFunc("GET /api/v1/platform/notifications/events", a.auth(a.handlePlatformNotificationEvents))
	mux.HandleFunc("POST /api/v1/platform/notifications/events", a.auth(a.handlePlatformCreateNotificationEvent))
	mux.HandleFunc("PATCH /api/v1/platform/notifications/events/{key}", a.auth(a.handlePlatformUpdateNotificationEvent))
	mux.HandleFunc("GET /api/v1/platform/notifications/templates", a.auth(a.handlePlatformNotificationTemplates))
	mux.HandleFunc("POST /api/v1/platform/notifications/templates", a.auth(a.handlePlatformCreateNotificationTemplate))
	mux.HandleFunc("GET /api/v1/platform/notifications/templates/{id}", a.auth(a.handlePlatformGetNotificationTemplate))
	mux.HandleFunc("PATCH /api/v1/platform/notifications/templates/{id}", a.auth(a.handlePlatformUpdateNotificationTemplate))
	mux.HandleFunc("POST /api/v1/platform/notifications/templates/{id}/duplicate", a.auth(a.handlePlatformDuplicateNotificationTemplate))
	mux.HandleFunc("POST /api/v1/platform/notifications/templates/{id}/activate", a.auth(a.handlePlatformActivateNotificationTemplate))
	mux.HandleFunc("POST /api/v1/platform/notifications/templates/{id}/preview", a.auth(a.handlePlatformPreviewNotificationTemplate))
	mux.HandleFunc("POST /api/v1/platform/notifications/templates/{id}/test", a.auth(a.handlePlatformTestNotificationTemplate))
	mux.HandleFunc("GET /api/v1/platform/notifications/templates/{id}/versions", a.auth(a.handlePlatformNotificationTemplateVersions))
	mux.HandleFunc("GET /api/v1/platform/notifications/template-changes", a.auth(a.handlePlatformNotificationTemplateChanges))
	mux.HandleFunc("POST /api/v1/platform/notifications/template-changes/{id}/approve", a.auth(a.handlePlatformApproveNotificationTemplateChange))
	mux.HandleFunc("POST /api/v1/platform/notifications/template-changes/{id}/reject", a.auth(a.handlePlatformRejectNotificationTemplateChange))
	mux.HandleFunc("GET /api/v1/platform/notifications/settings", a.auth(a.handlePlatformNotificationSettings))
	mux.HandleFunc("PUT /api/v1/platform/notifications/settings", a.auth(a.handlePlatformUpdateNotificationSettings))
	mux.HandleFunc("POST /api/v1/platform/notifications/provider/test", a.auth(a.handlePlatformTestNotificationProvider))
	mux.HandleFunc("GET /api/v1/platform/notifications/deliveries", a.auth(a.handlePlatformNotificationDeliveries))
	mux.HandleFunc("POST /api/v1/platform/notifications/deliveries/{id}/retry", a.auth(a.handlePlatformRetryNotificationDelivery))
	mux.HandleFunc("GET /api/v1/platform/notifications/organizations", a.auth(a.handlePlatformNotificationOrganizations))
	mux.HandleFunc("GET /api/v1/platform/notifications/organizations/{tenantID}", a.auth(a.handlePlatformNotificationOrganizationDetail))
	mux.HandleFunc("GET /api/v1/platform/notifications/analytics", a.auth(a.handlePlatformNotificationAnalytics))
	mux.HandleFunc("GET /api/v1/platform/notifications/audit", a.auth(a.handlePlatformNotificationAudit))
	mux.HandleFunc("GET /api/v1/platform/notifications/suppressions", a.auth(a.handlePlatformNotificationSuppressions))
	mux.HandleFunc("POST /api/v1/platform/notifications/suppressions", a.auth(a.handlePlatformCreateNotificationSuppression))
	mux.HandleFunc("DELETE /api/v1/platform/notifications/suppressions/{id}", a.auth(a.handlePlatformDeleteNotificationSuppression))
	mux.HandleFunc("GET /api/v1/public/crm/unsubscribe/{token}", a.handlePublicCRMUnsubscribe)
	mux.HandleFunc("POST /api/v1/public/crm/unsubscribe/{token}", a.handlePublicCRMUnsubscribe)
	// Email engagement tracking, signup attribution, coupon validation and provider webhooks
	mux.HandleFunc("GET /api/v1/public/crm/track/open/{token}", a.trackingRateLimited(a.handleCRMTrackOpen))
	mux.HandleFunc("GET /api/v1/public/crm/track/click/{token}", a.trackingRateLimited(a.handleCRMTrackClick))
	mux.HandleFunc("POST /api/v1/public/crm/webhooks/email", a.handleCRMEmailWebhook)
	mux.HandleFunc("POST /api/v1/public/crm/coupons/validate", a.rateLimited(a.handlePublicCRMValidateCoupon))
	// Coupon campaigns, coupons, redemptions, attribution reconciliation and analytics
	mux.HandleFunc("GET /api/v1/platform/crm/coupon-campaigns", a.auth(a.handleCRMListCouponCampaigns))
	mux.HandleFunc("POST /api/v1/platform/crm/coupon-campaigns", a.auth(a.handleCRMCreateCouponCampaign))
	mux.HandleFunc("GET /api/v1/platform/crm/coupon-campaigns/{id}", a.auth(a.handleCRMGetCouponCampaign))
	mux.HandleFunc("PATCH /api/v1/platform/crm/coupon-campaigns/{id}", a.auth(a.handleCRMUpdateCouponCampaign))
	mux.HandleFunc("POST /api/v1/platform/crm/coupon-campaigns/{id}/generate", a.auth(a.handleCRMGenerateCoupons))
	mux.HandleFunc("GET /api/v1/platform/crm/coupons", a.auth(a.handleCRMListCoupons))
	mux.HandleFunc("PATCH /api/v1/platform/crm/coupons/{id}", a.auth(a.handleCRMUpdateCoupon))
	mux.HandleFunc("GET /api/v1/platform/crm/coupon-redemptions", a.auth(a.handleCRMListCouponRedemptions))
	mux.HandleFunc("GET /api/v1/platform/crm/attributions", a.auth(a.handleCRMListAttributions))
	mux.HandleFunc("POST /api/v1/platform/crm/attributions/{id}/reconcile", a.auth(a.handleCRMReconcileAttribution))
	mux.HandleFunc("GET /api/v1/platform/crm/analytics/campaigns", a.auth(a.handleCRMCampaignAnalytics))
	mux.HandleFunc("GET /api/v1/platform/crm/engagement-weights", a.auth(a.handleCRMListEngagementWeights))
	mux.HandleFunc("PUT /api/v1/platform/crm/engagement-weights", a.auth(a.handleCRMUpdateEngagementWeights))
	mux.HandleFunc("GET /api/v1/platform/crm/notifications", a.auth(a.handleCRMListInternalNotifications))

	mux.HandleFunc("GET /api/v1/public/resolve-domain", a.handleResolveDomain)

	// Imports and exports
	mux.HandleFunc("POST /api/v1/imports/customers", a.auth(a.handleImportCustomers))
	mux.HandleFunc("POST /api/v1/imports/suppliers", a.auth(a.importGenericHandler("suppliers")))
	mux.HandleFunc("POST /api/v1/imports/products", a.auth(a.importGenericHandler("products")))
	mux.HandleFunc("POST /api/v1/imports/materials", a.auth(a.importGenericHandler("materials")))
	mux.HandleFunc("POST /api/v1/imports/opening-stock", a.auth(a.importGenericHandler("opening_stock")))
	mux.HandleFunc("POST /api/v1/imports/orders", a.auth(a.importGenericHandler("orders")))
	mux.HandleFunc("POST /api/v1/imports/invoices", a.auth(a.importGenericHandler("invoices")))
	mux.HandleFunc("POST /api/v1/imports/goods-receipts", a.auth(a.importGenericHandler("goods_receipts")))
	mux.HandleFunc("POST /api/v1/imports/preview", a.auth(a.handlePreviewImport))
	mux.HandleFunc("GET /api/v1/imports", a.auth(a.handleListImportJobs))
	mux.HandleFunc("GET /api/v1/imports/{id}", a.auth(a.handleGetImportJob))
	mux.HandleFunc("POST /api/v1/imports/{id}/confirm", a.auth(a.handleConfirmImport))
	mux.HandleFunc("POST /api/v1/imports/{id}/rollback", a.auth(a.handleRollbackImport))
	mux.HandleFunc("POST /api/v1/exports", a.auth(a.handleCreateExport))
	mux.HandleFunc("GET /api/v1/exports/{id}/download", a.auth(a.handleDownloadExport))
	mux.HandleFunc("GET /api/v1/warehouse-export/{dataset}", a.auth(a.handleWarehouseExport))
	mux.HandleFunc("GET /api/v1/scheduled-exports", a.auth(a.handleListScheduledExports))
	mux.HandleFunc("POST /api/v1/scheduled-exports", a.auth(a.handleCreateScheduledExport))
	mux.HandleFunc("DELETE /api/v1/scheduled-exports/{id}", a.auth(a.handleDeleteScheduledExport))

	// Attachments
	mux.HandleFunc("GET /api/v1/attachments", a.auth(a.handleListAttachments))
	mux.HandleFunc("POST /api/v1/attachments", a.auth(a.handleUploadAttachment))
	mux.HandleFunc("GET /api/v1/attachments/{id}/download", a.auth(a.handleDownloadAttachment))
	mux.HandleFunc("DELETE /api/v1/attachments/{id}", a.auth(a.handleDeleteAttachment))

	// Reports and audit
	mux.HandleFunc("GET /api/v1/reports/sales-summary", a.auth(a.handleSalesReport))
	mux.HandleFunc("GET /api/v1/reports/production", a.auth(a.handleProductionReport))
	mux.HandleFunc("GET /api/v1/reports/plan-actual", a.auth(a.handleProductionPlanActual))
	mux.HandleFunc("GET /api/v1/reports/production-at-risk", a.auth(a.handleProductionRisk))
	mux.HandleFunc("GET /api/v1/reports/landed-cost", a.auth(a.handleLandedCostReport))
	mux.HandleFunc("GET /api/v1/reports/material-consumption", a.auth(a.handleMaterialConsumptionReport))
	mux.HandleFunc("GET /api/v1/reports/procurement", a.auth(a.handleProcurementReport))
	mux.HandleFunc("GET /api/v1/reports/quality", a.auth(a.handleQualityReport))
	mux.HandleFunc("GET /api/v1/reports/dispatch", a.auth(a.handleDispatchReport))
	mux.HandleFunc("GET /api/v1/reports/profitability", a.auth(a.handleProfitabilityReport))
	mux.HandleFunc("GET /api/v1/reports/labour", a.auth(a.handleLabourReport))
	mux.HandleFunc("GET /api/v1/reports/stock-valuation", a.auth(a.handleStockValuationReport))
	mux.HandleFunc("GET /api/v1/reports/order-register", a.auth(a.handleOrderRegisterReport))
	mux.HandleFunc("GET /api/v1/reports/stock-ledger", a.auth(a.handleStockLedgerReport))
	mux.HandleFunc("GET /api/v1/reports/shortage", a.auth(a.handleShortageReport))
	mux.HandleFunc("GET /api/v1/reports/machine-utilisation", a.auth(a.handleMachineUtilisationReport))
	mux.HandleFunc("GET /api/v1/reports/expenses", a.auth(a.handleExpenseReport))
	mux.HandleFunc("GET /api/v1/reports/tax-summary", a.auth(a.handleTaxSummaryReport))
	mux.HandleFunc("GET /api/v1/reports/supplier-scorecards", a.auth(a.handleSupplierScorecards))
	mux.HandleFunc("GET /api/v1/reports/gstr1", a.auth(a.handleGSTR1Export))
	mux.HandleFunc("GET /api/v1/reports/gstr3b", a.auth(a.handleGSTR3BExport))
	mux.HandleFunc("GET /api/v1/reports/data-quality", a.auth(a.handleDataQualityReport))
	mux.HandleFunc("GET /api/v1/reports/accounting-export", a.auth(a.handleAccountingExport))
	mux.HandleFunc("POST /api/v1/reports/accounting-export/push", a.auth(a.handlePushAccountingExport))
	mux.HandleFunc("GET /api/v1/reports/cash-flow", a.auth(a.handleCashFlowReport))
	mux.HandleFunc("GET /api/v1/reports/fx-gain-loss", a.auth(a.handleFXGainLossReport))
	mux.HandleFunc("GET /api/v1/reports/anomalies", a.auth(a.handleAnomalyReport))
	mux.HandleFunc("GET /api/v1/reports/buyer-cohorts", a.auth(a.handleBuyerCohorts))
	mux.HandleFunc("GET /api/v1/tax-periods", a.auth(a.handleListTaxPeriods))
	mux.HandleFunc("POST /api/v1/tax-periods/close", a.auth(a.handleCloseTaxPeriod))
	mux.HandleFunc("GET /api/v1/gst/compliance-status", a.auth(a.handleGSTComplianceStatus))
	mux.HandleFunc("GET /api/v1/gst/submissions/{id}", a.auth(a.handleGetGSTSubmission))
	mux.HandleFunc("POST /api/v1/gst/submissions/{id}/retry", a.auth(a.handleRetryGSTSubmission))
	mux.HandleFunc("POST /api/v1/gst/submissions/{id}/cancel", a.auth(a.handleCancelGSTSubmission))
	mux.HandleFunc("GET /api/v1/audit-logs", a.auth(a.handleAuditLogs))

	// Notifications
	mux.HandleFunc("GET /api/v1/notifications", a.auth(a.handleListNotifications))
	mux.HandleFunc("POST /api/v1/notifications/{id}/read", a.auth(a.handleMarkNotificationRead))
	mux.HandleFunc("POST /api/v1/notifications/read-all", a.auth(a.handleMarkAllNotificationsRead))
	mux.HandleFunc("GET /api/v1/notification-preferences", a.auth(a.handleListNotificationPreferences))
	mux.HandleFunc("PATCH /api/v1/notification-preferences", a.auth(a.handleSetNotificationPreference))
	mux.HandleFunc("GET /api/v1/notification-rules", a.auth(a.handleListNotificationRules))
	mux.HandleFunc("GET /api/v1/notification-deliveries", a.auth(a.handleListNotificationDeliveries))
	mux.HandleFunc("POST /api/v1/notification-deliveries/{id}/retry", a.auth(a.handleRetryNotificationDelivery))
	mux.HandleFunc("PATCH /api/v1/notification-rules", a.auth(a.handleSetNotificationRule))

	// Organization notification settings
	mux.HandleFunc("GET /api/v1/settings/notifications", a.auth(a.handleGetOrganizationNotificationSettings))
	mux.HandleFunc("PUT /api/v1/settings/notifications/events/{key}", a.auth(a.handleUpdateOrganizationNotificationEvent))
	mux.HandleFunc("PUT /api/v1/settings/notifications/customer/{key}", a.auth(a.handleUpdateOrganizationCustomerNotification))
	mux.HandleFunc("PUT /api/v1/settings/notifications/events/{key}/template", a.auth(a.handleUpdateOrganizationNotificationTemplate))
	mux.HandleFunc("DELETE /api/v1/settings/notifications/events/{key}/template", a.auth(a.handleDeleteOrganizationNotificationTemplate))
	mux.HandleFunc("POST /api/v1/settings/notifications/preview/{key}", a.auth(a.handlePreviewOrganizationNotification))
	mux.HandleFunc("GET /api/v1/settings/notifications/history", a.auth(a.handleOrganizationNotificationHistory))
	mux.HandleFunc("POST /api/v1/settings/notifications/history/{id}/retry", a.auth(a.handleOrganizationRetryNotificationDelivery))

	// Production
	mux.HandleFunc("GET /api/v1/production/routes", a.auth(a.handleListRoutes))
	mux.HandleFunc("POST /api/v1/production/routes", a.auth(a.handleCreateRoute))
	mux.HandleFunc("PATCH /api/v1/production/routes/{id}", a.auth(a.handleUpdateRoute))
	mux.HandleFunc("DELETE /api/v1/production/routes/{id}", a.auth(a.handleDeleteRoute))
	mux.HandleFunc("GET /api/v1/work-orders", a.auth(a.handleListWorkOrders))
	mux.HandleFunc("POST /api/v1/work-orders", a.auth(a.handleCreateWorkOrder))
	mux.HandleFunc("GET /api/v1/work-orders/{id}", a.auth(a.handleGetWorkOrder))
	mux.HandleFunc("POST /api/v1/work-orders/{id}/{action}", a.auth(a.handleWorkOrderAction))
	mux.HandleFunc("GET /api/v1/work-orders/{id}/stage-handoffs", a.auth(a.handleListStageHandoffs))
	mux.HandleFunc("POST /api/v1/work-orders/{id}/stage-handoffs", a.auth(a.handleCreateStageHandoff))
	mux.HandleFunc("GET /api/v1/production/wip-ageing", a.auth(a.handleWIPAgeing))
	mux.HandleFunc("GET /api/v1/production-entries", a.auth(a.handleListProductionEntries))
	mux.HandleFunc("POST /api/v1/production-entries", a.auth(a.handleCreateProductionEntry))
	mux.HandleFunc("POST /api/v1/production-entries/copy-previous-day", a.auth(a.handleCopyProductionDay))
	mux.HandleFunc("POST /api/v1/production-entries/bulk", a.auth(a.handleBulkProductionEntries))
	mux.HandleFunc("PATCH /api/v1/work-order-stages/{id}/assign", a.auth(a.handleAssignStageWorker))
	mux.HandleFunc("GET /api/v1/production/daily-summary", a.auth(a.handleProductionDailySummary))
	mux.HandleFunc("GET /api/v1/production/capacity", a.auth(a.handleProductionCapacity))
	mux.HandleFunc("GET /api/v1/work-centers", a.auth(a.handleListWorkCenters))
	mux.HandleFunc("POST /api/v1/work-centers", a.auth(a.handleCreateWorkCenter))
	mux.HandleFunc("PATCH /api/v1/work-centers/{id}", a.auth(a.handleUpdateWorkCenter))
	mux.HandleFunc("DELETE /api/v1/work-centers/{id}", a.auth(a.handleDeleteWorkCenter))
	mux.HandleFunc("GET /api/v1/work-orders/{id}/outsourced-operations", a.auth(a.handleListOutsourced))
	mux.HandleFunc("POST /api/v1/work-orders/{id}/outsourced-operations", a.auth(a.handleCreateOutsourced))
	mux.HandleFunc("POST /api/v1/outsourced-operations/{id}/returns", a.auth(a.handleOutsourcedReturn))

	// Quotations
	mux.HandleFunc("GET /api/v1/quotations", a.auth(a.handleListQuotations))
	mux.HandleFunc("POST /api/v1/quotations", a.auth(a.handleCreateQuotation))
	mux.HandleFunc("GET /api/v1/quotations/{id}", a.auth(a.handleGetQuotation))
	mux.HandleFunc("GET /api/v1/quotations/{id}/pdf", a.auth(a.handleQuotationPDF))
	mux.HandleFunc("POST /api/v1/quotations/{id}/convert", a.auth(a.handleConvertQuotation))
	mux.HandleFunc("POST /api/v1/quotations/{id}/{action}", a.auth(a.handleQuotationAction))

	// Billing and payments
	mux.HandleFunc("GET /api/v1/invoices", a.auth(a.handleListInvoices))
	mux.HandleFunc("POST /api/v1/invoices", a.auth(a.handleCreateInvoice))
	mux.HandleFunc("GET /api/v1/invoices/{id}", a.auth(a.handleGetInvoice))
	mux.HandleFunc("GET /api/v1/invoices/{id}/pdf", a.auth(a.handleInvoicePDF))
	mux.HandleFunc("GET /api/v1/credit-notes", a.auth(a.handleListCreditNotes))
	mux.HandleFunc("POST /api/v1/credit-notes", a.auth(a.handleCreateCreditNote))
	mux.HandleFunc("GET /api/v1/credit-notes/{id}", a.auth(a.handleGetCreditNote))
	mux.HandleFunc("POST /api/v1/credit-notes/{id}/issue", a.auth(a.handleIssueCreditNote))
	mux.HandleFunc("POST /api/v1/credit-notes/{id}/void", a.auth(a.handleVoidCreditNote))
	mux.HandleFunc("GET /api/v1/credit-notes/{id}/pdf", a.auth(a.handleCreditNotePDF))
	mux.HandleFunc("POST /api/v1/invoices/{id}/issue", a.auth(a.handleIssueInvoice))
	mux.HandleFunc("POST /api/v1/invoices/{id}/void", a.auth(a.handleVoidInvoice))
	mux.HandleFunc("GET /api/v1/invoices/{id}/gst/{docType}", a.auth(a.handleGSTDocumentPreview))
	mux.HandleFunc("POST /api/v1/invoices/{id}/gst/{docType}/submit", a.auth(a.handleSubmitGSTDocument))
	mux.HandleFunc("GET /api/v1/invoices/{id}/gst-submissions", a.auth(a.handleListGSTSubmissions))
	mux.HandleFunc("GET /api/v1/customer-receipts/advances", a.auth(a.handleListAdvances))
	mux.HandleFunc("POST /api/v1/customer-receipts/{id}/apply-advance", a.auth(a.handleApplyAdvance))
	mux.HandleFunc("GET /api/v1/customer-receipts", a.auth(a.handleListReceipts))
	mux.HandleFunc("POST /api/v1/customer-receipts", a.auth(a.handleCreateReceipt))
	mux.HandleFunc("GET /api/v1/customer-receipts/{id}", a.auth(a.handleGetReceipt))
	mux.HandleFunc("GET /api/v1/finance/receivables-aging", a.auth(a.handleReceivablesAging))

	// Expenses
	mux.HandleFunc("GET /api/v1/expenses", a.auth(a.handleListExpenses))
	mux.HandleFunc("POST /api/v1/expenses", a.auth(a.handleCreateExpense))
	mux.HandleFunc("POST /api/v1/expenses/{id}/{action}", a.auth(a.handleExpenseAction))

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, r, http.StatusNotFound, "NOT_FOUND", "Endpoint not found.")
	})

	var handler http.Handler = mux
	handler = a.cors(handler)
	handler = a.securityHeaders(handler)
	handler = a.logger(handler)
	handler = a.trace(handler)
	handler = a.correlation(handler)
	handler = a.recoverer(handler)
	return handler
}

func (a *API) healthLive(w http.ResponseWriter, r *http.Request) {
	writeData(w, http.StatusOK, map[string]string{"status": "ok"}, nil)
}

func (a *API) healthReady(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := a.pool.Ping(ctx); err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "NOT_READY", "Database is unavailable.")
		return
	}
	writeData(w, http.StatusOK, map[string]string{"status": "ready"}, nil)
}
