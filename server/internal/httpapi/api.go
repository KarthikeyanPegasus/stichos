package httpapi

import (
	"context"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/sewio/sewio/internal/auth"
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
}

func New(cfg config.Config, limiter ratelimit.Limiter, pool *pgxpool.Pool, id *identity.Service, oauth *auth.GoogleOAuth, verifier auth.GoogleVerifier, caches ...cache.Cache) http.Handler {
	var responseCache cache.Cache
	if len(caches) > 0 {
		responseCache = caches[0]
	}
	sealer, _ := secrets.New(cfg.IntegrationEncryptionKey)
	a := &API{
		cfg:      cfg,
		pool:     pool,
		identity: id,
		google:   oauth,
		verifier: verifier,
		limiter:  limiter,
		cache:    responseCache,
		sealer:   sealer,
		metrics:  observability.NewMetrics(),
	}
	mux := http.NewServeMux()

	// Infrastructure
	mux.HandleFunc("GET /health/live", a.healthLive)
	mux.HandleFunc("GET /health/ready", a.healthReady)
	mux.Handle("GET /metrics", a.metrics)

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
	mux.HandleFunc("GET /api/v1/public/coupons/{code}", a.handlePublicCoupon)

	// Central buyer portal served on order.<domain>/
	mux.HandleFunc("POST /api/v1/public/portal/login", a.rateLimited(a.handlePortalLogin))
	mux.HandleFunc("POST /api/v1/public/portal/logout", a.handlePortalLogout)
	mux.HandleFunc("GET /api/v1/public/portal", a.handlePortalSummary)
	mux.HandleFunc("GET /api/v1/public/portal/orders", a.handlePortalOrders)

	// Public storefronts served on order.<domain>/<slug>
	mux.HandleFunc("GET /api/v1/public/storefront/{slug}", a.handlePublicStorefront)
	mux.HandleFunc("GET /api/v1/public/storefront/{slug}/logo", a.handlePublicStorefrontLogo)
	mux.HandleFunc("GET /api/v1/public/storefront/{slug}/media/{id}", a.handlePublicStorefrontMedia)
	mux.HandleFunc("POST /api/v1/public/storefront/{slug}/orders", a.rateLimited(a.handlePublicStorefrontOrder))
	mux.HandleFunc("POST /api/v1/public/storefront/{slug}/account/register", a.rateLimited(a.handleStorefrontRegister))
	mux.HandleFunc("POST /api/v1/public/storefront/{slug}/account/login", a.rateLimited(a.handleStorefrontLogin))
	mux.HandleFunc("POST /api/v1/public/storefront/{slug}/account/logout", a.handleStorefrontLogout)
	mux.HandleFunc("GET /api/v1/public/storefront/{slug}/account", a.handleStorefrontAccount)
	mux.HandleFunc("PATCH /api/v1/public/storefront/{slug}/account", a.handleStorefrontAccountUpdate)
	mux.HandleFunc("DELETE /api/v1/public/storefront/{slug}/account", a.handleStorefrontAccountDelete)
	mux.HandleFunc("GET /api/v1/public/storefront/{slug}/account/orders", a.handleStorefrontAccountOrders)
	mux.HandleFunc("GET /api/v1/public/storefront/{slug}/account/orders/{orderID}", a.handleStorefrontAccountOrder)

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
	mux.HandleFunc("POST /api/v1/orders/{id}/reschedule", a.auth(a.handleRescheduleOrder))
	mux.HandleFunc("POST /api/v1/orders/{id}/cancel", a.auth(a.handleCancelOrder))
	mux.HandleFunc("POST /api/v1/orders/{id}/revise", a.auth(a.handleReviseOrder))
	mux.HandleFunc("GET /api/v1/orders/{id}/revisions", a.auth(a.handleOrderRevisions))
	mux.HandleFunc("GET /api/v1/orders/{id}/timeline", a.auth(a.handleOrderTimeline))
	mux.HandleFunc("GET /api/v1/calendar/events", a.auth(a.handleCalendarEvents))
	mux.HandleFunc("GET /api/v1/dashboard/summary", a.auth(a.handleDashboardSummary))

	// Deliveries
	mux.HandleFunc("GET /api/v1/deliveries", a.auth(a.handleListDeliveries))
	mux.HandleFunc("POST /api/v1/deliveries", a.auth(a.handleCreateDelivery))
	mux.HandleFunc("GET /api/v1/deliveries/{id}", a.auth(a.handleGetDelivery))
	mux.HandleFunc("GET /api/v1/deliveries/{id}/challan", a.auth(a.handleDeliveryChallanPDF))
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
	mux.HandleFunc("GET /api/v1/inventory/balances", a.auth(a.handleInventoryBalances))
	mux.HandleFunc("GET /api/v1/inventory/ledger", a.auth(a.handleInventoryLedger))
	mux.HandleFunc("POST /api/v1/inventory/receipts", a.auth(a.handleInventoryReceipt))
	mux.HandleFunc("POST /api/v1/inventory/issues", a.auth(a.handleInventoryIssue))
	mux.HandleFunc("POST /api/v1/inventory/transfers", a.auth(a.handleInventoryTransfer))
	mux.HandleFunc("POST /api/v1/inventory/adjustments", a.auth(a.handleInventoryAdjustment))
	mux.HandleFunc("POST /api/v1/inventory/reservations", a.auth(a.handleCreateReservation))
	mux.HandleFunc("POST /api/v1/inventory/reservations/{id}/release", a.auth(a.handleReleaseReservation))
	mux.HandleFunc("GET /api/v1/inventory/low-stock", a.auth(a.handleLowStock))
	mux.HandleFunc("GET /api/v1/inventory/stock-counts", a.auth(a.handleListStockCounts))
	mux.HandleFunc("POST /api/v1/inventory/stock-counts", a.auth(a.handleCreateStockCount))
	mux.HandleFunc("POST /api/v1/inventory/stock-counts/{id}/{action}", a.auth(a.handleStockCountAction))

	// Procurement
	mux.HandleFunc("GET /api/v1/suppliers", a.auth(a.handleListSuppliers))
	mux.HandleFunc("POST /api/v1/suppliers", a.auth(a.handleCreateSupplier))
	mux.HandleFunc("GET /api/v1/suppliers/{id}", a.auth(a.handleGetSupplier))
	mux.HandleFunc("PATCH /api/v1/suppliers/{id}", a.auth(a.handleUpdateSupplier))
	mux.HandleFunc("GET /api/v1/suppliers/{id}/history", a.auth(a.handleSupplierHistory))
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
	mux.HandleFunc("GET /api/v1/defects", a.auth(a.handleListDefects))
	mux.HandleFunc("POST /api/v1/defects", a.auth(a.handleCreateDefect))
	mux.HandleFunc("GET /api/v1/rework-orders", a.auth(a.handleListRework))
	mux.HandleFunc("POST /api/v1/rework-orders", a.auth(a.handleCreateRework))
	mux.HandleFunc("POST /api/v1/rework-orders/{id}/{action}", a.auth(a.handleReworkAction))

	// Customer returns
	mux.HandleFunc("GET /api/v1/customer-returns", a.auth(a.handleListReturns))
	mux.HandleFunc("POST /api/v1/customer-returns", a.auth(a.handleCreateReturn))
	mux.HandleFunc("POST /api/v1/customer-returns/{id}/{action}", a.auth(a.handleReturnAction))

	// Payroll
	mux.HandleFunc("GET /api/v1/payroll/runs", a.auth(a.handleListPayrollRuns))
	mux.HandleFunc("POST /api/v1/payroll/runs", a.auth(a.handleCreatePayrollRun))
	mux.HandleFunc("GET /api/v1/payroll/runs/{id}", a.auth(a.handleGetPayrollRun))
	mux.HandleFunc("GET /api/v1/payroll/runs/{id}/export", a.auth(a.handlePayrollExport))
	mux.HandleFunc("POST /api/v1/payroll/runs/{id}/{action}", a.auth(a.handlePayrollAction))

	// Workforce
	mux.HandleFunc("GET /api/v1/workers", a.auth(a.handleListWorkers))
	mux.HandleFunc("POST /api/v1/workers", a.auth(a.handleCreateWorker))
	mux.HandleFunc("GET /api/v1/workers/{id}", a.auth(a.handleGetWorker))
	mux.HandleFunc("PATCH /api/v1/workers/{id}", a.auth(a.handleUpdateWorker))
	mux.HandleFunc("GET /api/v1/attendance", a.auth(a.handleListAttendance))
	mux.HandleFunc("POST /api/v1/attendance", a.auth(a.handleCreateAttendance))

	// Machines and maintenance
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
	mux.HandleFunc("GET /api/v1/calendar/feed/{file}", a.handleCalendarFeed)
	mux.HandleFunc("POST /api/v1/invoices/{id}/payment-link", a.auth(a.handleCreatePaymentLink))
	mux.HandleFunc("POST /api/v1/webhooks/payments/{provider}", a.handlePaymentWebhook)
	mux.HandleFunc("GET /api/v1/settings/api-keys", a.auth(a.handleListAPIKeys))
	mux.HandleFunc("POST /api/v1/settings/api-keys", a.auth(a.handleCreateAPIKey))
	mux.HandleFunc("DELETE /api/v1/settings/api-keys/{id}", a.auth(a.handleRevokeAPIKey))
	mux.HandleFunc("POST /api/v1/mcp", a.handleMCP)
	mux.HandleFunc("POST /api/v1/settings/subscription/change", a.auth(a.handleChangeSubscription))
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
	mux.HandleFunc("GET /api/v1/platform/metrics", a.auth(a.handlePlatformMetrics))
	mux.HandleFunc("GET /api/v1/platform/coupons", a.auth(a.handlePlatformListCoupons))
	mux.HandleFunc("POST /api/v1/platform/coupons", a.auth(a.handlePlatformCreateCoupon))
	mux.HandleFunc("PATCH /api/v1/platform/coupons/{id}", a.auth(a.handlePlatformUpdateCoupon))
	mux.HandleFunc("DELETE /api/v1/platform/coupons/{id}", a.auth(a.handlePlatformDeleteCoupon))
	mux.HandleFunc("GET /api/v1/platform/plans", a.auth(a.handlePlatformListPlans))
	mux.HandleFunc("POST /api/v1/platform/plans", a.auth(a.handlePlatformCreatePlan))
	mux.HandleFunc("PATCH /api/v1/platform/plans/{code}", a.auth(a.handlePlatformUpdatePlan))
	mux.HandleFunc("PUT /api/v1/platform/plans/{code}/entitlements/{feature}", a.auth(a.handlePlatformSetEntitlement))
	mux.HandleFunc("PATCH /api/v1/platform/tenants/{id}", a.auth(a.handlePlatformUpdateTenant))
	mux.HandleFunc("GET /api/v1/platform/tenants/{id}", a.auth(a.handlePlatformTenantDetail))

	// Imports and exports
	mux.HandleFunc("POST /api/v1/imports/customers", a.auth(a.handleImportCustomers))
	mux.HandleFunc("POST /api/v1/imports/suppliers", a.auth(a.importGenericHandler("suppliers")))
	mux.HandleFunc("POST /api/v1/imports/products", a.auth(a.importGenericHandler("products")))
	mux.HandleFunc("POST /api/v1/imports/materials", a.auth(a.importGenericHandler("materials")))
	mux.HandleFunc("POST /api/v1/imports/opening-stock", a.auth(a.importGenericHandler("opening_stock")))
	mux.HandleFunc("POST /api/v1/imports/orders", a.auth(a.importGenericHandler("orders")))
	mux.HandleFunc("POST /api/v1/imports/invoices", a.auth(a.importGenericHandler("invoices")))
	mux.HandleFunc("POST /api/v1/imports/goods-receipts", a.auth(a.importGenericHandler("goods_receipts")))
	mux.HandleFunc("GET /api/v1/imports", a.auth(a.handleListImportJobs))
	mux.HandleFunc("GET /api/v1/imports/{id}", a.auth(a.handleGetImportJob))
	mux.HandleFunc("POST /api/v1/imports/{id}/confirm", a.auth(a.handleConfirmImport))
	mux.HandleFunc("POST /api/v1/exports", a.auth(a.handleCreateExport))
	mux.HandleFunc("GET /api/v1/exports/{id}/download", a.auth(a.handleDownloadExport))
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
