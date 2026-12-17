export type User = {
  id: string;
  email: string;
  display_name: string;
  phone?: string;
  avatar_url?: string;
  email_verified: boolean;
  mfa_enabled?: boolean;
};

export type Tenant = {
  id: string;
  slug: string;
  display_name: string;
  status: string;
  currency: string;
  timezone: string;
  onboarded: boolean;
  plan_code?: string;
  plan_name?: string;
  subscription_status?: string;
};

export type Membership = {
  tenant_id: string;
  tenant_slug: string;
  tenant_name: string;
  status: string;
  roles: string[];
};

export type Me = {
  user: User;
  active_tenant?: Tenant;
  membership?: Membership;
  memberships: Membership[];
  permissions: string[];
  features?: Record<string, boolean>;
  platform_admin?: boolean;
  expires_at: string;
  impersonating?: boolean;
  impersonated_by?: string;
  impersonation_reason?: string;
  impersonation_expires_at?: string;
};

export type SearchHit = {
  type: "customer" | "order" | "invoice" | "product" | "material" | "supplier";
  id: string;
  label: string;
  sublabel: string;
  meta?: string;
};

export type AuthResponse = {
  session_token: string;
  expires_at: string;
  user: User;
  active_tenant?: Tenant;
  membership?: Membership;
  memberships: Membership[];
  permissions: string[];
  features?: Record<string, boolean>;
};

export type PublicConfig = {
  google_sso_enabled: boolean;
  allow_signup: boolean;
};
export type PublicPlanEntitlement = {
  feature_key: string;
  limit_value: number | null;
};
export type PublicPlan = {
  id: string;
  code: string;
  name: string;
  description: string;
  price: string;
  currency: string;
  billing_interval: string;
  entitlements: PublicPlanEntitlement[];
};

export type PublicTenant = {
  slug: string;
  name: string;
  status: string;
};

export type CustomerPrice = {
  id: string; customer_id: string; product_id: string; product_sku: string; product_name: string;
  price: string; currency: string; min_quantity: string; effective_from?: string; effective_to?: string;
};

export type Customer = {
  id: string;
  code: string;
  name: string;
  customer_type: string;
  phone?: string;
  email?: string;
  gstin?: string;
  gst_applicable: boolean;
  status: string;
  credit_limit?: string;
  payment_terms_days: number;
  default_currency: string;
  notes?: string;
  version: number;
  created_at: string;
  updated_at: string;
};

export type OnboardingChecklistItem = {
  key: string;
  label: string;
  required: boolean;
  complete: boolean;
};

export type OnboardingStatus = {
  status: "not_started" | "in_progress" | "completed";
  steps: Record<string, boolean>;
  checklist: OnboardingChecklistItem[];
  completion_percent: number;
  business_profile: string | null;
  locations_count: number;
  completed_at: string | null;
};

export type BusinessProfile = {
  business_name: string;
  legal_name?: string;
  business_type: string;
  phone?: string;
  email?: string;
  website?: string;
  gstin?: string;
  pan?: string;
  invoice_footer?: string;
  address?: {
    line1?: string;
    line2?: string;
    city?: string;
    state?: string;
    postal_code?: string;
    country?: string;
  };
  bank_details?: Record<string, string>;
  logo_attachment_id?: string | null;
  logo_url?: string | null;
  updated_at?: string;
};

export type Location = {
  id: string;
  code: string;
  name: string;
  location_type: string;
  is_default: boolean;
  status: string;
};

export class ApiError extends Error {
  code: string;
  details?: { field: string; message: string }[];
  status: number;

  constructor(status: number, code: string, message: string, details?: { field: string; message: string }[]) {
    super(message);
    this.status = status;
    this.code = code;
    this.details = details;
  }
}

function csrfToken() {
  const match = document.cookie.match(/(?:^|; )stitchos_csrf=([^;]+)/);
  return match ? decodeURIComponent(match[1]) : "";
}

const IMPERSONATION_KEY = "sewio_impersonation_token";

export function getImpersonationToken(): string | null {
  try { return sessionStorage.getItem(IMPERSONATION_KEY); } catch { return null; }
}

export function setImpersonationToken(token: string | null) {
  try {
    if (token) sessionStorage.setItem(IMPERSONATION_KEY, token);
    else sessionStorage.removeItem(IMPERSONATION_KEY);
  } catch { /* storage unavailable */ }
}

async function request<T>(path: string, init: RequestInit = {}): Promise<{ data: T; meta?: Record<string, unknown> }> {
  const headers = new Headers(init.headers);
  const impersonation = getImpersonationToken();
  if (impersonation) headers.set("Authorization", `Bearer ${impersonation}`);
  if (init.body && !(init.body instanceof FormData) && !headers.has("Content-Type")) headers.set("Content-Type", "application/json");
  const method = (init.method ?? "GET").toUpperCase();
  if (!["GET", "HEAD", "OPTIONS"].includes(method)) headers.set("X-CSRF-Token", csrfToken());
  const response = await fetch(path, { ...init, headers, credentials: "include" });
  if (response.status === 204) return { data: undefined as T };
  let payload: any = null;
  try {
    payload = await response.json();
  } catch {
    payload = null;
  }
  if (!response.ok) {
    const err = payload?.error;
    const details: { field: string; code: string; message: string }[] | undefined = err?.details;
    const detailMessage = details?.map((d) => d.message).filter(Boolean).join(" ");
    throw new ApiError(
      response.status,
      err?.code ?? "REQUEST_FAILED",
      detailMessage || err?.message || "Something went wrong. Please try again.",
      details,
    );
  }
  return { data: payload?.data as T, meta: payload?.meta };
}

async function downloadFile(path: string, filename: string) {
  const response = await fetch(path, { credentials: "include" });
  if (!response.ok) throw new ApiError(response.status, "DOWNLOAD_FAILED", "Could not download the file.");
  const blob = await response.blob();
  const url = URL.createObjectURL(blob);
  const link = document.createElement("a");
  link.href = url; link.download = filename;
  document.body.appendChild(link); link.click(); link.remove();
  URL.revokeObjectURL(url);
}

/** Collection endpoints serialize an empty Go slice as null; normalize to an array. */
async function listRequest<T>(path: string, init: RequestInit = {}): Promise<{ data: T[]; meta?: Record<string, unknown> }> {
  const response = await request<T[]>(path, init);
  return { ...response, data: response.data ?? [] };
}

export const api = {
  config: () => request<PublicConfig>("/api/v1/auth/config"),
  publicPlans: () => request<PublicPlan[]>("/api/v1/public/plans"),
  statusPage: () => request<StatusPage>("/api/v1/public/status"),
  publicTenant: (slug: string) => request<PublicTenant>(`/api/v1/public/tenants/${encodeURIComponent(slug)}`),
  selectTenant: (tenantID: string) =>
    request<{ active_tenant: Tenant; membership: Membership; permissions: string[] }>("/api/v1/auth/select-tenant", {
      method: "POST",
      body: JSON.stringify({ tenant_id: tenantID }),
    }),
  me: () => request<Me>("/api/v1/auth/me"),
  login: (email: string, password: string) =>
    request<AuthResponse>("/api/v1/auth/login", {
      method: "POST",
      body: JSON.stringify({ email, password }),
    }),
  register: (input: { email: string; password: string; display_name: string; business_name: string; referral_code?: string; attribution_token?: string; coupon_code?: string }) =>
    request<AuthResponse>("/api/v1/auth/register", { method: "POST", body: JSON.stringify(input) }),
  logout: () => request<void>("/api/v1/auth/logout", { method: "POST" }),

  onboarding: () => request<OnboardingStatus>("/api/v1/onboarding/status"),
  businessProfile: () => request<BusinessProfile>("/api/v1/settings/business"),
  saveBusinessProfile: (input: BusinessProfile) =>
    request<BusinessProfile>("/api/v1/onboarding/business-profile", { method: "PUT", body: JSON.stringify(input) }),
  completeOnboarding: () => request<{ status: string }>("/api/v1/onboarding/complete", { method: "POST" }),

  locations: () => listRequest<Location>("/api/v1/locations"),
  createLocation: (input: { name: string; code?: string; location_type?: string; is_default?: boolean }) =>
    request<{ id: string }>("/api/v1/locations", { method: "POST", body: JSON.stringify(input) }),

  customers: (query = "") => listRequest<Customer>(`/api/v1/customers${query}`),
  customer: (id: string) => request<Customer>(`/api/v1/customers/${id}`),
  createCustomer: (input: Record<string, unknown>) =>
    request<Customer>("/api/v1/customers", { method: "POST", body: JSON.stringify(input) }),
  updateCustomer: (id: string, input: Record<string, unknown>) =>
    request<Customer>(`/api/v1/customers/${id}`, { method: "PATCH", body: JSON.stringify(input) }),
  archiveCustomer: (id: string, reason: string) =>
    request<{ status: string }>(`/api/v1/customers/${id}/archive`, { method: "POST", body: JSON.stringify({ reason }) }),
  unarchiveCustomer: (id: string) =>
    request<{ status: string }>(`/api/v1/customers/${id}/unarchive`, { method: "POST", body: "{}" }),
  mergeCustomers: (targetID: string, sourceCustomerID: string, reason: string) =>
    request<{ status: string; moved: Record<string, number> }>(`/api/v1/customers/${targetID}/merge`, {
      method: "POST", body: JSON.stringify({ source_customer_id: sourceCustomerID, reason }),
    }),
  customerPrices: (id: string) => listRequest<CustomerPrice>(`/api/v1/customers/${id}/prices`),
  createCustomerPrice: (id: string, input: Record<string, unknown>) =>
    request<{ id: string }>(`/api/v1/customers/${id}/prices`, { method: "POST", body: JSON.stringify(input) }),
  deleteCustomerPrice: (id: string, priceID: string) =>
    request<void>(`/api/v1/customers/${id}/prices/${priceID}`, { method: "DELETE" }),
  customerAddresses: (id: string) => listRequest<CustomerAddress>(`/api/v1/customers/${id}/addresses`),
  createCustomerAddress: (id: string, input: Record<string, unknown>) =>
    request<{ id: string }>(`/api/v1/customers/${id}/addresses`, { method: "POST", body: JSON.stringify(input) }),
  deleteCustomerAddress: (id: string, addressID: string) =>
    request<void>(`/api/v1/customers/${id}/addresses/${addressID}`, { method: "DELETE" }),
  customerContacts: (id: string) => listRequest<CustomerContact>(`/api/v1/customers/${id}/contacts`),
  createCustomerContact: (id: string, input: Record<string, unknown>) =>
    request<{ id: string }>(`/api/v1/customers/${id}/contacts`, { method: "POST", body: JSON.stringify(input) }),
  deleteCustomerContact: (id: string, contactID: string) =>
    request<void>(`/api/v1/customers/${id}/contacts/${contactID}`, { method: "DELETE" }),
  salesTargets: (from = "", to = "") =>
    listRequest<SalesTarget>(`/api/v1/sales-targets?from=${from}&to=${to}`),
  createSalesTarget: (input: Record<string, unknown>) =>
    request<{ id: string }>("/api/v1/sales-targets", { method: "POST", body: JSON.stringify(input) }),
  deleteSalesTarget: (id: string) => request<void>(`/api/v1/sales-targets/${id}`, { method: "DELETE" }),
  tablePreference: (key: string) => request<{ columns: string[] | null }>(`/api/v1/table-preferences/${key}`),
  saveTablePreference: (key: string, columns: string[]) =>
    request<{ status: string }>(`/api/v1/table-preferences/${key}`, { method: "PUT", body: JSON.stringify({ columns }) }),
  savedViews: (entityType = "") =>
    listRequest<SavedView>(`/api/v1/saved-views${entityType ? `?entity_type=${entityType}` : ""}`),
  createSavedView: (input: { entity_type: string; name: string; filters: Record<string, unknown>; is_shared: boolean }) =>
    request<{ id: string }>("/api/v1/saved-views", { method: "POST", body: JSON.stringify(input) }),
  deleteSavedView: (id: string) => request<void>(`/api/v1/saved-views/${id}`, { method: "DELETE" }),
  customerCommunications: (id: string) => listRequest<CustomerCommunication>(`/api/v1/customers/${id}/communications`),
  createCustomerCommunication: (id: string, input: Record<string, unknown>) =>
    request<{ id: string }>(`/api/v1/customers/${id}/communications`, { method: "POST", body: JSON.stringify(input) }),
  updateCustomerCommunication: (id: string, communicationID: string, input: Record<string, unknown>) =>
    request<{ status: string }>(`/api/v1/customers/${id}/communications/${communicationID}`, {
      method: "PATCH", body: JSON.stringify(input),
    }),
};

export type DashboardSalesDay = {
  date: string;
  net_sales: string;
  invoices: number;
  customers: number;
};

export type DashboardSalesStage = {
  status: string;
  value: string;
  orders: number;
};

export type DashboardTopCustomer = {
  customer_id: string;
  name: string;
  revenue: string;
  invoices: number;
};

export type DashboardAgingBucket = {
  bucket: string;
  amount: string;
  invoices: number;
};

export type DashboardInsights = {
  last_month_invoiced: string;
  revenue_growth_percent: number;
  average_order_value: string;
  orders_last_90_days: number;
  deliveries_last_90_days: number;
  on_time_delivery_percent: number;
  collection_rate_percent: number;
  invoiced_last_90_days: string;
  received_last_90_days: string;
  days_sales_outstanding: number;
  repeat_customer_percent: number;
  invoiced_customers_last_90_days: number;
  reject_rate_percent: number;
  production_input_last_30_days: string;
  overdue_amount: string;
  top_customers: DashboardTopCustomer[];
  receivables_aging: DashboardAgingBucket[];
};

export type DashboardSummary = {
  customers: number;
  open_orders: number;
  overdue_orders: number;
  due_soon_orders: number;
  open_invoices: number;
  overdue_invoices: number;
  outstanding: string;
  received_this_month: string;
  invoiced_this_month: string;
  pipeline_value: string;
  sales_by_day: DashboardSalesDay[];
  sales_by_status: DashboardSalesStage[];
  insights: DashboardInsights;
};

export type OrderLine = {
  id: string;
  product_id?: string;
  variant_id?: string;
  variant_code?: string;
  size?: string;
  color?: string;
  description: string;
  quantity: string;
  unit: string;
  unit_rate: string;
  tax_rate: string;
  discount_percent: string;
  discount_amount: string;
  line_subtotal: string;
  tax_amount: string;
  line_total: string;
  delivered_quantity: string;
};

export type SalesOrder = {
  id: string;
  order_number: string;
  sales_rep_user_id?: string;
  sales_rep_name?: string;
  territory?: string;
  customer_id: string;
  customer_name: string;
  received_date: string;
  promised_delivery_date: string;
  status: string;
  priority: string;
  currency: string;
  subtotal: string;
  tax_total: string;
  grand_total: string;
  discount_total: string;
  order_discount_percent: string;
  scheme_code?: string;
  scheme_discount: string;
  freight_total: string;
  rounding_mode: string;
  round_off: string;
  approval_status: "pending" | "approved" | "rejected";
  credit_hold: boolean;
  approval_notes?: string;
  gsm?: string;
  loop_length?: string;
  texture?: string;
  mill_name?: string;
  yarn_thickness_counts?: string;
  yarn_bag_count?: number;
  error_rate?: string;
  roll_weight?: string;
  customer_po_number?: string;
  delivery_address?: string;
  shipping_terms?: string;
  notes?: string;
  revision: number;
  version: number;
  created_at: string;
  updated_at: string;
  lines?: OrderLine[];
};

export type OrderTimelineEvent = {
  occurred_at: string; event_type: string; summary: string; actor?: string; reference?: string;
};

export type CalendarEvent = {
  id: string;
  type: "order_received" | "delivery_due" | "delivery" | "calendar";
  date: string;
  title: string;
  order_id: string;
  order_number: string;
  customer_name: string;
  status: string;
  priority: string;
  amount: string;
  delivery_id?: string;
  overdue: boolean;
  source?: string;
  description?: string;
};

export type DeliveryLine = {
  id: string;
  order_line_id: string;
  description: string;
  quantity: string;
};

export type Delivery = {
  id: string;
  delivery_number: string;
  order_id: string;
  order_number: string;
  customer_name: string;
  delivery_date: string;
  status: string;
  carrier?: string;
  tracking_number?: string;
  transporter_name?: string;
  transporter_gstin?: string;
  transporter_id?: string;
  transporter_phone?: string;
  vehicle_number?: string;
  transport_mode: string;
  transport_distance_km?: number;
  eway_bill_number?: string;
  eway_bill_date?: string;
  eway_valid_until?: string;
  eway_status: string;
  notes?: string;
  created_at: string;
  lines?: DeliveryLine[];
};

export type CreditNoteLine = {
  id: string; description: string; hsn_code?: string; quantity: string; unit: string;
  unit_rate: string; tax_rate: string; taxable_amount: string; tax_amount: string; line_total: string;
};
export type CreditNote = {
  id: string; note_number: string; note_type: string; customer_id: string; customer_name: string;
  customer_gstin?: string; invoice_id?: string; invoice_number?: string; note_date: string;
  status: string; reason?: string; currency: string; subtotal: string; tax_total: string;
  round_off: string; grand_total: string; amount_in_words: string; issued_at?: string;
  voided_at?: string; version: number; created_at: string; lines?: CreditNoteLine[];
};

export type InvoiceLine = {
  id: string;
  description: string;
  hsn_code?: string;
  quantity: string;
  unit: string;
  unit_rate: string;
  tax_rate: string;
  discount_percent: string;
  discount_amount: string;
  taxable_amount: string;
  tax_amount: string;
  line_total: string;
};

export type Invoice = {
  id: string;
  invoice_number: string;
  customer_id: string;
  customer_name: string;
  customer_gstin?: string;
  order_id?: string;
  invoice_date: string;
  due_date: string;
  status: string;
  display_status: string;
  currency: string;
  fx_rate?: string;
  base_amount?: string;
  subtotal: string;
  tax_total: string;
  discount_total: string;
  order_discount_percent: string;
  scheme_code?: string;
  scheme_discount: string;
  freight_total: string;
  rounding_mode: string;
  tax_regime?: string;
  tax_label?: string;
  tcs_section?: string;
  tcs_rate?: string;
  tcs_amount?: string;
  round_off: string;
  grand_total: string;
  credit_total?: string;
  debit_total?: string;
  amount_paid: string;
  outstanding: string;
  amount_in_words: string;
  notes?: string;
  terms?: string;
  issued_at?: string;
  version: number;
  created_at: string;
  lines?: InvoiceLine[];
};

export type ReceiptAllocation = {
  id: string;
  invoice_id: string;
  invoice_number: string;
  amount: string;
};

export type Receipt = {
  id: string;
  receipt_number: string;
  customer_id: string;
  customer_name: string;
  receipt_date: string;
  amount: string;
  allocated: string;
  unallocated: string;
  method: string;
  reference?: string;
  notes?: string;
  status: string;
  is_advance?: boolean;
  created_at: string;
  allocations?: ReceiptAllocation[];
};

export const salesApi = {
  dashboard: () => request<DashboardSummary>("/api/v1/dashboard/summary"),
  orders: (query = "") => listRequest<SalesOrder>(`/api/v1/orders${query}`),
  order: (id: string) => request<SalesOrder>(`/api/v1/orders/${id}`),
  orderConfirmationURL: (id: string) => `/api/v1/orders/${id}/confirmation`,
  sendOrderConfirmation: (id: string) =>
    request<{ status: string; to: string; note: string }>(`/api/v1/orders/${id}/send-confirmation`, {
      method: "POST", body: "{}",
    }),
  orderMessages: (id: string) => listRequest<OrderMessage>(`/api/v1/orders/${id}/messages`),
  orderChangeRequests: (id: string) => listRequest<BuyerChangeRequest>(`/api/v1/orders/${id}/change-requests`),
  decideChangeRequest: (id: string, requestID: string, status: string, response: string) =>
    listRequest<BuyerChangeRequest>(`/api/v1/orders/${id}/change-requests/${requestID}`, {
      method: "PATCH", body: JSON.stringify({ status, response }),
    }),
  sendOrderMessage: (id: string, body: string) =>
    listRequest<OrderMessage>(`/api/v1/orders/${id}/messages`, {
      method: "POST", body: JSON.stringify({ body }),
    }),
  createOrder: (input: Record<string, unknown>) =>
    request<SalesOrder>("/api/v1/orders", { method: "POST", body: JSON.stringify(input) }),
  orderTimeline: (id: string) => listRequest<OrderTimelineEvent>(`/api/v1/orders/${id}/timeline`),
  rescheduleOrder: (id: string, promised_delivery_date: string, reason: string) =>
    request<SalesOrder>(`/api/v1/orders/${id}/reschedule`, {
      method: "POST",
      body: JSON.stringify({ promised_delivery_date, reason }),
    }),
  cancelOrder: (id: string, reason: string) =>
    request<SalesOrder>(`/api/v1/orders/${id}/cancel`, {
      method: "POST",
      body: JSON.stringify({ reason }),
    }),
  calendar: (from: string, to: string) =>
    listRequest<CalendarEvent>(`/api/v1/calendar/events?from=${from}&to=${to}`),
  deliveries: (orderId = "") =>
    listRequest<Delivery>(`/api/v1/deliveries${orderId ? `?order_id=${orderId}` : ""}`),
  updateDeliveryTransport: (id: string, input: Record<string, unknown>) =>
    request<Delivery>(`/api/v1/deliveries/${id}/transport`, { method: "PUT", body: JSON.stringify(input) }),
  createDelivery: (input: Record<string, unknown>) =>
    request<Delivery>("/api/v1/deliveries", { method: "POST", body: JSON.stringify(input) }),
  dispatchDelivery: (id: string) =>
    request<Delivery>(`/api/v1/deliveries/${id}/dispatch`, { method: "POST", body: "{}" }),
  deliverDelivery: (id: string) =>
    request<Delivery>(`/api/v1/deliveries/${id}/deliver`, { method: "POST" }),
  deliveryTracking: (id: string) =>
    request<{ delivery: Delivery; events: DeliveryEvent[] }>(`/api/v1/deliveries/${id}/tracking`),
  bookCourierShipment: (id: string, provider = "") =>
    request<{ provider: string; booking: { tracking_number: string; carrier: string; status: string } }>(
      `/api/v1/deliveries/${id}/courier/book`, { method: "POST", body: JSON.stringify({ provider }) }),
  trackCourierShipment: (id: string) =>
    request<{ provider: string; tracking_number: string; added: number; events: DeliveryEvent[] }>(
      `/api/v1/deliveries/${id}/courier/track`, { method: "POST", body: "{}" }),
  addDeliveryEvent: (id: string, input: Record<string, unknown>) =>
    listRequest<DeliveryEvent>(`/api/v1/deliveries/${id}/tracking`, {
      method: "POST", body: JSON.stringify(input),
    }),
  recordPOD: (id: string, input: Record<string, unknown>) =>
    request<Delivery>(`/api/v1/deliveries/${id}/pod`, { method: "POST", body: JSON.stringify(input) }),
  packingListURL: (id: string) => `/api/v1/deliveries/${id}/packing-list`,
  invoices: (query = "") => listRequest<Invoice>(`/api/v1/invoices${query}`),
  invoice: (id: string) => request<Invoice>(`/api/v1/invoices/${id}`),
  createInvoice: (input: Record<string, unknown>) =>
    request<Invoice>("/api/v1/invoices", { method: "POST", body: JSON.stringify(input) }),
  issueInvoice: (id: string) =>
    request<Invoice>(`/api/v1/invoices/${id}/issue`, { method: "POST", body: "{}" }),
  voidInvoice: (id: string, reason: string) =>
    request<Invoice>(`/api/v1/invoices/${id}/void`, { method: "POST", body: JSON.stringify({ reason }) }),
  creditNotes: (query = "") => listRequest<CreditNote>(`/api/v1/credit-notes${query}`),
  createCreditNote: (input: Record<string, unknown>) =>
    request<CreditNote>("/api/v1/credit-notes", { method: "POST", body: JSON.stringify(input) }),
  issueCreditNote: (id: string) =>
    request<CreditNote>(`/api/v1/credit-notes/${id}/issue`, { method: "POST", body: "{}" }),
  voidCreditNote: (id: string) =>
    request<CreditNote>(`/api/v1/credit-notes/${id}/void`, { method: "POST", body: "{}" }),
  receipts: (query = "") => listRequest<Receipt>(`/api/v1/customer-receipts${query}`),
  createReceipt: (input: Record<string, unknown>) =>
    request<Receipt>("/api/v1/customer-receipts", { method: "POST", body: JSON.stringify(input) }),
};

export type QuotationLine = {
  id: string;
  description: string;
  quantity: string;
  unit: string;
  unit_rate: string;
  tax_rate: string;
  line_subtotal: string;
  tax_amount: string;
  line_total: string;
};

export type Quotation = {
  id: string;
  quote_number: string;
  customer_id: string;
  customer_name: string;
  quote_date: string;
  valid_until: string;
  status: string;
  display_status: string;
  currency: string;
  subtotal: string;
  tax_total: string;
  grand_total: string;
  notes?: string;
  converted_order_id?: string;
  converted_order_number?: string;
  version: number;
  created_at: string;
  lines?: QuotationLine[];
};

export type Expense = {
  id: string;
  expense_number: string;
  expense_date: string;
  category: string;
  vendor?: string;
  description: string;
  amount: string;
  tax_amount: string;
  total: string;
  payment_method: string;
  reference?: string;
  status: string;
  notes?: string;
  approved_at?: string;
  posted_at?: string;
  created_at: string;
};

export type AgingCustomer = {
  customer_id: string;
  customer_name: string;
  invoices: number;
  current: string;
  days_1_30: string;
  days_31_60: string;
  days_61_90: string;
  over_90: string;
  total: string;
};

export type AgingReport = {
  as_of: string;
  buckets: {
    current: string;
    days_1_30: string;
    days_31_60: string;
    days_61_90: string;
    over_90: string;
    total: string;
  };
  customers: AgingCustomer[];
};

export const billingExtrasApi = {
  quotations: (query = "") => listRequest<Quotation>(`/api/v1/quotations${query}`),
  quotation: (id: string) => request<Quotation>(`/api/v1/quotations/${id}`),
  createQuotation: (input: Record<string, unknown>) =>
    request<Quotation>("/api/v1/quotations", { method: "POST", body: JSON.stringify(input) }),
  quotationAction: (id: string, action: "send" | "accept" | "reject") =>
    request<Quotation>(`/api/v1/quotations/${id}/${action}`, { method: "POST", body: "{}" }),
  convertQuotation: (id: string, received_date: string, promised_delivery_date: string) =>
    request<SalesOrder>(`/api/v1/quotations/${id}/convert`, {
      method: "POST",
      body: JSON.stringify({ received_date, promised_delivery_date }),
    }),
  expenses: (query = "") => listRequest<Expense>(`/api/v1/expenses${query}`),
  createExpense: (input: Record<string, unknown>) =>
    request<Expense>("/api/v1/expenses", { method: "POST", body: JSON.stringify(input) }),
  expenseAction: (id: string, action: "approve" | "post" | "reject") =>
    request<Expense>(`/api/v1/expenses/${id}/${action}`, { method: "POST", body: "{}" }),
  receivablesAging: () => request<AgingReport>("/api/v1/finance/receivables-aging"),
};

export type Unit = { id: string; code: string; name: string; dimension: string; is_base: boolean; precision: number };

export type Product = {
  id: string; sku: string; name: string; category_id?: string; product_type: string;
  description?: string; base_unit_id?: string; status: string; default_sale_rate?: string;
  default_tax_rate: string; image_attachment_id?: string; stock_status: string;
  lead_time_days?: number; version: number;
};

export type ProductVariant = {
  id: string; product_id: string; variant_code: string; size?: string; color?: string;
  attributes: Record<string, unknown>; barcode?: string; status: string;
};

export type SupplierHistory = {
  supplier: Supplier;
  summary: {
    purchase_orders: number; goods_receipts: number; bills: number; payments: number;
    purchase_value: string; received_quantity: string; billed: string; paid: string;
    outstanding: string; average_lead_days?: string | null; last_purchase_date?: string | null;
  };
  price_history: Array<{ material_code: string; material_name: string; unit_rate: string; order_date: string }>;
  recent_orders: Array<{ id: string; po_number: string; order_date: string; status: string; grand_total: string }>;
};

export type Material = {
  id: string; code: string; name: string; category_id?: string; base_unit_id?: string;
  tracking_mode: string; reorder_level: string; reorder_quantity: string;
  standard_cost: string; status: string; version: number;
};

export type Warehouse = { id: string; code: string; name: string; location_id?: string; status: string };

export type StockBalance = {
  material_id: string; material_code: string; material_name: string; unit: string;
  location_id: string; warehouse: string; lot_id: string; on_hand: string;
  reserved: string; available: string; reorder_level: string;
};

export type LedgerLine = {
  transaction_id: string; transaction_number: string; transaction_type: string;
  transaction_date: string; material_id: string; material_code: string; material_name: string;
  quantity: string; unit: string; from_location: string; to_location: string;
  unit_cost: string; value: string; line_type: string; notes?: string;
};

export type StockCount = {
  id: string; count_number: string; location_id: string; status: string;
  notes?: string; created_at: string;
};

export type Supplier = {
  id: string; code: string; name: string; phone?: string; email?: string; gstin?: string;
  payment_terms_days: number; default_currency: string; notes?: string; status: string; version: number;
};

export type PurchaseOrderLine = {
  id: string; material_id: string; material_name: string; description: string;
  quantity: string; received_quantity: string; unit: string; unit_rate: string;
  tax_rate: string; line_subtotal: string; tax_amount: string; line_total: string;
};

export type PurchaseOrder = {
  id: string; po_number: string; supplier_id: string; supplier_name: string;
  order_date: string; expected_date: string; status: string; currency: string;
  subtotal: string; tax_total: string; grand_total: string; notes?: string;
  version: number; created_at: string; lines?: PurchaseOrderLine[];
};

export type GRNLine = {
  id: string; purchase_order_line_id: string; material_id: string; material_name: string;
  received_quantity: string; accepted_quantity: string; rejected_quantity: string; unit_cost: string;
};

export type GoodsReceipt = {
  id: string; grn_number: string; purchase_order_id: string; po_number: string;
  supplier_name: string; received_date: string; status: string;
  supplier_invoice_ref?: string; challan_ref?: string; notes?: string;
  created_at: string; lines?: GRNLine[];
};

export const opsApi = {
  productVariants: (productID: string) => listRequest<ProductVariant>(`/api/v1/products/${productID}/variants`),
  createProductVariant: (productID: string, input: Record<string, unknown>) =>
    request<{ id: string }>(`/api/v1/products/${productID}/variants`, { method: "POST", body: JSON.stringify(input) }),
  deleteProductVariant: (id: string) => request<void>(`/api/v1/variants/${id}`, { method: "DELETE" }),
  units: () => listRequest<Unit>("/api/v1/units"),
  products: (query = "") => listRequest<Product>(`/api/v1/products${query}`),
  product: (id: string) => request<Product>(`/api/v1/products/${id}`),
  createProduct: (input: Record<string, unknown>) =>
    request<Product>("/api/v1/products", { method: "POST", body: JSON.stringify(input) }),
  updateProduct: (id: string, input: Record<string, unknown>) =>
    request<Product>(`/api/v1/products/${id}`, { method: "PATCH", body: JSON.stringify(input) }),
  materials: (query = "") => listRequest<Material>(`/api/v1/materials${query}`),
  createMaterial: (input: Record<string, unknown>) =>
    request<Material>("/api/v1/materials", { method: "POST", body: JSON.stringify(input) }),
  warehouses: () => listRequest<Warehouse>("/api/v1/warehouses"),
  barcodeLookup: (code: string) => listRequest<{ type: string; id: string; label: string; code: string }>(`/api/v1/barcode/${encodeURIComponent(code)}`),
  scanIssue: (input: Record<string, unknown>) =>
    request<{ transaction_id: string; transaction_number: string; material_name: string; quantity: string }>(
      "/api/v1/inventory/scan-issue", { method: "POST", body: JSON.stringify(input) }),
  labelURL: (type: "material" | "product", ids: string[]) =>
    `/api/v1/barcodes/labels?type=${type}&ids=${ids.join(",")}`,
  createWarehouse: (input: { name: string; code?: string; location_id?: string }) =>
    request<{ id: string }>("/api/v1/warehouses", { method: "POST", body: JSON.stringify(input) }),
  balances: (query = "") => listRequest<StockBalance>(`/api/v1/inventory/balances${query}`),
  ledger: (query = "") => listRequest<LedgerLine>(`/api/v1/inventory/ledger${query}`),
  receipt: (input: Record<string, unknown>) =>
    request<{ id: string; transaction_number: string }>("/api/v1/inventory/receipts", { method: "POST", body: JSON.stringify(input) }),
  issue: (input: Record<string, unknown>) =>
    request<{ id: string; transaction_number: string }>("/api/v1/inventory/issues", { method: "POST", body: JSON.stringify(input) }),
  transfer: (input: Record<string, unknown>) =>
    request<{ id: string; transaction_number: string }>("/api/v1/inventory/transfers", { method: "POST", body: JSON.stringify(input) }),
  adjust: (input: Record<string, unknown>) =>
    request<{ id: string; transaction_number: string }>("/api/v1/inventory/adjustments", { method: "POST", body: JSON.stringify(input) }),
  lowStock: () => request<{ material_id: string; code: string; name: string; available: string; reorder_level: string; suggested_quantity: string }[]>("/api/v1/inventory/low-stock"),
  stockCounts: () => listRequest<StockCount>("/api/v1/inventory/stock-counts"),
  createStockCount: (input: Record<string, unknown>) =>
    request<{ id: string }>("/api/v1/inventory/stock-counts", { method: "POST", body: JSON.stringify(input) }),
  stockCountAction: (id: string, action: "submit" | "approve" | "post") =>
    request<{ status: string }>(`/api/v1/inventory/stock-counts/${id}/${action}`, { method: "POST", body: "{}" }),
  suppliers: (query = "") => listRequest<Supplier>(`/api/v1/suppliers${query}`),
  supplierHistory: (id: string) => request<SupplierHistory>(`/api/v1/suppliers/${id}/history`),
  createSupplier: (input: Record<string, unknown>) =>
    request<Supplier>("/api/v1/suppliers", { method: "POST", body: JSON.stringify(input) }),
  purchaseOrders: (query = "") => listRequest<PurchaseOrder>(`/api/v1/purchase-orders${query}`),
  reorderSuggestions: () => listRequest<ReorderSuggestion>("/api/v1/procurement/reorder-suggestions"),
  purchaseReturns: () => listRequest<PurchaseReturn>("/api/v1/purchase-returns"),
  createPurchaseReturn: (input: Record<string, unknown>) =>
    request<{ id: string; return_number: string; grand_total: string }>("/api/v1/purchase-returns", { method: "POST", body: JSON.stringify(input) }),
  purchaseReturnAction: (id: string, action: "post" | "cancel") =>
    request<Record<string, unknown>>(`/api/v1/purchase-returns/${id}/${action}`, { method: "POST", body: "{}" }),
  debitNotes: () => listRequest<SupplierDebitNote>("/api/v1/supplier-debit-notes"),
  applyDebitNote: (id: string, billID: string) =>
    request<{ status: string }>(`/api/v1/supplier-debit-notes/${id}/apply`, { method: "POST", body: JSON.stringify({ bill_id: billID }) }),
  saveMaterialSupplier: (input: { material_id: string; supplier_id: string; lead_time_days: number; last_unit_cost: string; auto_reorder: boolean }) =>
    request<{ status: string }>("/api/v1/procurement/material-suppliers", { method: "PUT", body: JSON.stringify(input) }),
  generateReorderOrders: () =>
    request<{ orders: { id: string; po_number: string; items: number }[]; orders_created: number; materials_ordered: number; unmapped: number }>(
      "/api/v1/procurement/reorder-suggestions/generate", { method: "POST", body: "{}" }),
  purchaseOrder: (id: string) => request<PurchaseOrder>(`/api/v1/purchase-orders/${id}`),
  createPurchaseOrder: (input: Record<string, unknown>) =>
    request<PurchaseOrder>("/api/v1/purchase-orders", { method: "POST", body: JSON.stringify(input) }),
  purchaseOrderAction: (id: string, action: "submit" | "approve" | "send" | "cancel") =>
    request<PurchaseOrder>(`/api/v1/purchase-orders/${id}/${action}`, { method: "POST", body: "{}" }),
  goodsReceipts: (query = "") => listRequest<GoodsReceipt>(`/api/v1/goods-receipts${query}`),
  createGoodsReceipt: (input: Record<string, unknown>) =>
    request<GoodsReceipt>("/api/v1/goods-receipts", { method: "POST", body: JSON.stringify(input) }),
  goodsReceiptAction: (id: string, action: "inspect" | "post" | "cancel") =>
    request<GoodsReceipt>(`/api/v1/goods-receipts/${id}/${action}`, { method: "POST", body: "{}" }),
};

export type RouteStage = { id: string; stage_code: string; name: string; sequence: number; qc_required: boolean; expected_duration_minutes: number };
export type ProductionRoute = { id: string; code: string; name: string; status: string; stages: RouteStage[] };
export type WorkOrderStage = {
  id: string; stage_code: string; name: string; sequence: number; planned_quantity: string;
  input_quantity: string; good_quantity: string; rework_quantity: string; reject_quantity: string; status: string;
  assigned_worker_id?: string; assigned_worker_name?: string;
};
export type WorkOrder = {
  id: string; work_order_number: string; sales_order_id?: string; description: string; product_id?: string;
  target_quantity: string; completed_quantity: string; rejected_quantity: string; route_id?: string;
  planned_start?: string; planned_end?: string; status: string; priority: string; notes?: string;
  version: number; created_at: string; stages?: WorkOrderStage[];
};
export type ProductionEntry = {
  id: string; entry_number: string; work_order_id: string; work_order_number: string;
  work_order_stage_id?: string; stage_name?: string; production_date: string;
  input_quantity: string; good_quantity: string; reject_quantity: string; rework_quantity: string;
  hours_worked: string; unit: string; machine_id?: string; machine_name?: string;
  shift_id?: string; shift_name?: string; notes?: string; created_at: string;
};
export type ProductionDaily = { date: string; good: string; reject: string; rework: string; hours: string; entries: number };

export const productionApi = {
  routes: () => listRequest<ProductionRoute>("/api/v1/production/routes"),
  createRoute: (input: Record<string, unknown>) =>
    request<{ id: string }>("/api/v1/production/routes", { method: "POST", body: JSON.stringify(input) }),
  workOrders: (query = "") => listRequest<WorkOrder>(`/api/v1/work-orders${query}`),
  workOrder: (id: string) => request<WorkOrder>(`/api/v1/work-orders/${id}`),
  createWorkOrder: (input: Record<string, unknown>) =>
    request<WorkOrder>("/api/v1/work-orders", { method: "POST", body: JSON.stringify(input) }),
  workOrderAction: (id: string, action: "release" | "start" | "complete" | "cancel") =>
    request<WorkOrder>(`/api/v1/work-orders/${id}/${action}`, { method: "POST", body: "{}" }),
  entries: (query = "") => listRequest<ProductionEntry>(`/api/v1/production-entries${query}`),
  createEntry: (input: Record<string, unknown>) =>
    request<ProductionEntry>("/api/v1/production-entries", { method: "POST", body: JSON.stringify(input) }),
  bulkCreateEntries: (entries: Record<string, unknown>[]) =>
    request<ProductionEntry[]>("/api/v1/production-entries/bulk", {
      method: "POST", body: JSON.stringify({ entries }),
    }),
  copyPreviousDay: (production_date: string) =>
    request<{ copied: number; from_date: string; to_date: string }>("/api/v1/production-entries/copy-previous-day", {
      method: "POST", body: JSON.stringify({ production_date }),
    }),
  assignStage: (stageID: string, worker_id: string) =>
    request<{ status: string }>(`/api/v1/work-order-stages/${stageID}/assign`, {
      method: "PATCH", body: JSON.stringify({ worker_id }),
    }),
  daily: () => listRequest<ProductionDaily>("/api/v1/production/daily-summary"),
};

export type Worker = {
  id: string; worker_code: string; name: string; phone?: string; employment_type: string;
  wage_type: string; rate: string; joining_date?: string; status: string; notes?: string; version: number;
};
export type Attendance = {
  id: string; worker_id: string; worker_name: string; attendance_date: string;
  shift?: string; status: string; hours: string; overtime_hours: string; notes?: string;
};
export type Machine = {
  id: string; machine_code: string; name: string; machine_type?: string; manufacturer?: string;
  model?: string; serial_number?: string; location_id?: string; status: string; notes?: string; version: number;
};
export type MaintenanceSchedule = {
  id: string; machine_id: string; machine_name: string; frequency_days: number;
  next_due: string; checklist?: string; active: boolean;
};
export type MaintenanceDue = MaintenanceSchedule & { overdue: boolean };

export const peopleApi = {
  workers: () => listRequest<Worker>("/api/v1/workers"),
  createWorker: (input: Record<string, unknown>) =>
    request<Worker>("/api/v1/workers", { method: "POST", body: JSON.stringify(input) }),
  updateWorker: (id: string, input: Record<string, unknown>) =>
    request<Worker>(`/api/v1/workers/${id}`, { method: "PATCH", body: JSON.stringify(input) }),
  attendance: (query = "") => listRequest<Attendance>(`/api/v1/attendance${query}`),
  recordAttendance: (input: Record<string, unknown>) =>
    request<{ id: string }>("/api/v1/attendance", { method: "POST", body: JSON.stringify(input) }),
  machines: () => listRequest<Machine>("/api/v1/machines"),
  createMachine: (input: Record<string, unknown>) =>
    request<Machine>("/api/v1/machines", { method: "POST", body: JSON.stringify(input) }),
  updateMachine: (id: string, input: Record<string, unknown>) =>
    request<Machine>(`/api/v1/machines/${id}`, { method: "PATCH", body: JSON.stringify(input) }),
  downtime: (id: string, input: Record<string, unknown>) =>
    request<{ id: string }>(`/api/v1/machines/${id}/downtime`, { method: "POST", body: JSON.stringify(input) }),
  maintenanceSchedules: () => listRequest<MaintenanceSchedule>("/api/v1/maintenance-schedules"),
  createMaintenanceSchedule: (input: Record<string, unknown>) =>
    request<{ id: string }>("/api/v1/maintenance-schedules", { method: "POST", body: JSON.stringify(input) }),
  createMaintenanceRecord: (input: Record<string, unknown>) =>
    request<{ id: string }>("/api/v1/maintenance-records", { method: "POST", body: JSON.stringify(input) }),
  maintenanceDue: () => listRequest<MaintenanceDue>("/api/v1/maintenance/due"),
};

export type QCTemplate = { id: string; code: string; name: string; stage_name?: string; status: string; items: { label: string; item_type: string; required: boolean; sequence: number }[] };
export type Inspection = {
  id: string; inspection_number: string; work_order_id?: string; sales_order_id?: string;
  inspection_date: string; inspected_quantity: string; passed_quantity: string; failed_quantity: string;
  result: string; inspector?: string; notes?: string; created_at: string;
  aql_plan_id?: string; lot_size?: string; sample_size?: number;
  accept_number?: number; reject_number?: number;
};
export type Defect = {
  id: string; inspection_id?: string; work_order_id?: string; code: string; description: string;
  severity: string; quantity: string; disposition: string; notes?: string; created_at: string;
};
export type ReworkOrder = {
  id: string; rework_number: string; defect_id?: string; work_order_id?: string; quantity: string;
  assigned_to?: string; status: string; due_date?: string; accepted_quantity: string;
  scrap_quantity: string; reason_code?: string; reason_name?: string;
  cost_per_unit: string; total_cost: string; notes?: string; created_at: string;
};
export type CustomerReturn = {
  id: string; return_number: string; customer_id: string; customer_name: string;
  sales_order_id?: string; return_date: string; reason: string; status: string;
  notes?: string; created_at: string;
};

export type ReworkReasonCode = { code: string; name: string; category: string; active: boolean };
export type ReworkAnalytics = {
  orders: number; quantity: string; accepted_quantity: string; scrap_quantity: string;
  total_cost: string; cost_per_unit: string;
  by_reason: { reason_code: string; name: string; category: string; orders: number; quantity: string; cost: string }[];
  by_defect: { defect_code: string; description: string; orders: number; quantity: string; cost: string }[];
  monthly: { month: string; orders: number; quantity: string; cost: string }[];
};
export const qualityApi = {
  templates: () => listRequest<QCTemplate>("/api/v1/qc/templates"),
  createTemplate: (input: Record<string, unknown>) =>
    request<{ id: string }>("/api/v1/qc/templates", { method: "POST", body: JSON.stringify(input) }),
  inspections: () => listRequest<Inspection>("/api/v1/qc/inspections"),
  createInspection: (input: Record<string, unknown>) =>
    request<Inspection>("/api/v1/qc/inspections", { method: "POST", body: JSON.stringify(input) }),
  measurements: (inspectionID: string) =>
    listRequest<InspectionMeasurement>(`/api/v1/qc/inspections/${inspectionID}/measurements`),
  createMeasurements: (inspectionID: string, input: Record<string, unknown>) =>
    request<{ passed: number; failed: number; samples: number }>(`/api/v1/qc/inspections/${inspectionID}/measurements`, {
      method: "POST", body: JSON.stringify(input),
    }),
  defects: () => listRequest<Defect>("/api/v1/defects"),
  createDefect: (input: Record<string, unknown>) =>
    request<{ id: string }>("/api/v1/defects", { method: "POST", body: JSON.stringify(input) }),
  rework: () => listRequest<ReworkOrder>("/api/v1/rework-orders"),
  reworkReasonCodes: () => listRequest<ReworkReasonCode>("/api/v1/quality/rework-reason-codes"),
  reworkAnalytics: (from: string, to: string) => request<ReworkAnalytics>(`/api/v1/reports/rework-analytics?from=${from}&to=${to}`),
  createRework: (input: Record<string, unknown>) =>
    request<{ id: string }>("/api/v1/rework-orders", { method: "POST", body: JSON.stringify(input) }),
  reworkAction: (id: string, action: "start" | "submit" | "accept" | "close" | "cancel") =>
    request<{ status: string }>(`/api/v1/rework-orders/${id}/${action}`, { method: "POST", body: "{}" }),
  returns: () => listRequest<CustomerReturn>("/api/v1/customer-returns"),
  createReturn: (input: Record<string, unknown>) =>
    request<{ id: string }>("/api/v1/customer-returns", { method: "POST", body: JSON.stringify(input) }),
  returnAction: (id: string, action: "receive" | "inspect" | "approve" | "post" | "reject") =>
    request<{ status: string }>(`/api/v1/customer-returns/${id}/${action}`, { method: "POST", body: "{}" }),
};

export type Notification = {
  id: string; event_key: string; entity_type?: string; entity_id?: string;
  title: string; body: string; priority: string; category?: string; link?: string;
  read_at?: string; created_at: string;
};
export type NotificationPreference = { event_group: string; in_app: boolean; email: boolean; digest: boolean };
export type NotificationRule = { id?: string; event_key: string; enabled: boolean; channels: string[]; priority: string };

export const notificationsApi = {
  list: (query = "") => listRequest<Notification>(`/api/v1/notifications${query}`),
  read: (id: string) => request<{ status: string }>(`/api/v1/notifications/${id}/read`, { method: "POST", body: "{}" }),
  readAll: () => request<{ status: string }>("/api/v1/notifications/read-all", { method: "POST", body: "{}" }),
  preferences: () => listRequest<NotificationPreference>("/api/v1/notification-preferences"),
  setPreference: (input: NotificationPreference) =>
    request<NotificationPreference>("/api/v1/notification-preferences", { method: "PATCH", body: JSON.stringify(input) }),
  rules: () => listRequest<NotificationRule>("/api/v1/notification-rules"),
  setRule: (input: NotificationRule) =>
    request<NotificationRule>("/api/v1/notification-rules", { method: "PATCH", body: JSON.stringify(input) }),
};

export type SalesReport = {
  from: string; to: string;
  orders: { count: number; value: string };
  invoices: { count: number; value: string };
  receipts: { count: number; value: string };
  expenses: { count: number; value: string };
};
export type StockValuation = {
  total_value: string;
  materials: { material_id: string; code: string; name: string; unit: string; on_hand: string; reserved: string; standard_cost: string; value: string }[];
};
export type AuditLog = {
  id: string; actor_user_id?: string; action: string; entity_type: string; entity_id?: string;
  reason?: string; correlation_id?: string; created_at: string;
};
export type Subscription = {
  id: string; status: string;
  plan: { id: string; code: string; name: string; price: string; currency: string };
  trial_start?: string; trial_end?: string; period_start?: string; period_end?: string;
  cancel_at_period_end: boolean;
  usage: { users: number; locations: number };
  entitlements: { feature_key: string; limit_value?: number; enabled: boolean }[];
};
export type Plan = { id: string; code: string; name: string; description?: string; price: string; currency: string; billing_interval: string; trial_days: number };
export type RazorpayPlanOrder = {
  checkout_id: string;
  activated?: boolean;
  amount: string | number;
  currency: string;
  order_id?: string;
  key_id?: string;
  name?: string;
  description?: string;
  plan_name?: string;
};
export type RazorpayVerifyInput = {
  checkout_id: string;
  razorpay_order_id: string;
  razorpay_payment_id: string;
  razorpay_signature: string;
};
export type RazorpayVerifyResult = {
  status: string;
  activated: boolean;
  checkout_id: string;
  order_id: string;
  payment_id: string;
};
export type SubscriptionInvoice = {
  id: string; invoice_number: string; invoice_date: string; description: string;
  period_start?: string; period_end?: string;
  subtotal: string; tax_total: string; total: string; currency: string;
  status: string; paid_at?: string; retry_count: number;
  last_attempt_at?: string; next_retry_at?: string;
  tax_rate: string; cgst_total: string; sgst_total: string; igst_total: string;
  place_of_supply?: string; supply_type: string;
  emailed_to?: string; emailed_at?: string; email_status?: string;
};
export type SubscriptionChargeAttempt = {
  id: string; invoice_id: string; attempt_number: number; provider?: string;
  status: string; failure_reason?: string; checkout_url?: string;
  amount: string; currency: string; created_at: string;
};
export type Invitation = { id: string; email: string; status: string; expires_at: string; accepted_at?: string; created_at: string };

export const configApi = {
  preferences: () => request<Record<string, unknown>>("/api/v1/settings/preferences"),
  savePreferences: (input: Record<string, unknown>) =>
    request<{ status: string }>("/api/v1/settings/preferences", { method: "PUT", body: JSON.stringify(input) }),
  numbering: () => listRequest<NumberingConfig>("/api/v1/settings/numbering"),
  saveNumbering: (documentType: string, input: { prefix: string; suffix: string; padding: number; reset_policy: string }) =>
    request<{ status: string }>(`/api/v1/settings/numbering/${documentType}`, { method: "PUT", body: JSON.stringify(input) }),
  shifts: () => listRequest<TenantShift>("/api/v1/settings/shifts"),
  createShift: (input: Record<string, unknown>) =>
    request<TenantShift>("/api/v1/settings/shifts", { method: "POST", body: JSON.stringify(input) }),
  updateShift: (id: string, input: Record<string, unknown>) =>
    request<TenantShift>(`/api/v1/settings/shifts/${id}`, { method: "PATCH", body: JSON.stringify(input) }),
  deleteShift: (id: string) => request<void>(`/api/v1/settings/shifts/${id}`, { method: "DELETE" }),
  workingHours: () => listRequest<WorkingDay>("/api/v1/settings/working-hours"),
  saveWorkingHours: (days: WorkingDay[]) =>
    request<{ status: string }>("/api/v1/settings/working-hours", { method: "PUT", body: JSON.stringify({ days }) }),
  holidays: () => listRequest<Holiday>("/api/v1/settings/holidays"),
  createHoliday: (input: Record<string, unknown>) =>
    request<Holiday>("/api/v1/settings/holidays", { method: "POST", body: JSON.stringify(input) }),
  deleteHoliday: (id: string) => request<void>(`/api/v1/settings/holidays/${id}`, { method: "DELETE" }),
  leaveTypes: () => listRequest<LeaveType>("/api/v1/settings/leave-types"),
  createLeaveType: (input: Record<string, unknown>) =>
    request<LeaveType>("/api/v1/settings/leave-types", { method: "POST", body: JSON.stringify(input) }),
  deleteLeaveType: (id: string) => request<void>(`/api/v1/settings/leave-types/${id}`, { method: "DELETE" }),
  workerLeaves: (workerID = "") =>
    listRequest<WorkerLeave>(`/api/v1/settings/worker-leaves${workerID ? `?worker_id=${workerID}` : ""}`),
  createWorkerLeave: (input: Record<string, unknown>) =>
    request<WorkerLeave>("/api/v1/settings/worker-leaves", { method: "POST", body: JSON.stringify(input) }),
  updateWorkerLeave: (id: string, input: Record<string, unknown>) =>
    request<{ status: string }>(`/api/v1/settings/worker-leaves/${id}`, { method: "PATCH", body: JSON.stringify(input) }),
  deleteWorkerLeave: (id: string) => request<void>(`/api/v1/settings/worker-leaves/${id}`, { method: "DELETE" }),
  integrations: () => listRequest<TenantIntegration>("/api/v1/settings/integrations"),
  saveIntegration: (category: string, provider: string, input: Record<string, unknown>) =>
    request<TenantIntegration>(`/api/v1/settings/integrations/${category}/${provider}`, { method: "PUT", body: JSON.stringify(input) }),
  deleteIntegration: (category: string, provider: string) =>
    request<void>(`/api/v1/settings/integrations/${category}/${provider}`, { method: "DELETE" }),
  testIntegration: (category: string, provider: string) =>
    request<{ status: string }>(`/api/v1/settings/integrations/${category}/${provider}/test`, { method: "POST" }),
  syncGoogleCalendar: () =>
    request<{ synced: number }>("/api/v1/settings/integrations/calendar/google_calendar/sync", { method: "POST" }),
  createPaymentLink: (invoiceID: string, provider: string) =>
    request<{ id: string; provider: string; provider_order_id: string; checkout_url: string; status: string }>(
      `/api/v1/invoices/${invoiceID}/payment-link`, { method: "POST", body: JSON.stringify({ provider }) },
    ),
  apiKeys: () => listRequest<APIKey>("/api/v1/settings/api-keys"),
  createAPIKey: (input: Record<string, unknown>) =>
    request<{ id: string; name: string; key: string; prefix: string; scopes: string[]; expires_at?: string; mcp_url: string }>(
      "/api/v1/settings/api-keys", { method: "POST", body: JSON.stringify(input) },
    ),
  revokeAPIKey: (id: string) => request<void>(`/api/v1/settings/api-keys/${id}`, { method: "DELETE" }),
};
export const adminApi = {
  roles: () => listRequest<TenantRole>("/api/v1/roles"),
  permissions: () => listRequest<PermissionInfo>("/api/v1/permissions"),
  members: () => listRequest<TenantMember>("/api/v1/members"),
  setMemberRoles: (membershipID: string, roleIDs: string[]) =>
    request<{ status: string }>(`/api/v1/members/${membershipID}/roles`, {
      method: "POST", body: JSON.stringify({ role_ids: roleIDs }),
    }),
  suspendMember: (membershipID: string) =>
    request<{ status: string }>(`/api/v1/members/${membershipID}/suspend`, { method: "POST", body: "{}" }),
  activateMember: (membershipID: string) =>
    request<{ status: string }>(`/api/v1/members/${membershipID}/activate`, { method: "POST", body: "{}" }),
  removeMember: (membershipID: string) =>
    request<void>(`/api/v1/members/${membershipID}`, { method: "DELETE" }),
  createRole: (input: { code: string; name: string; description?: string; permissions: string[] }) =>
    request<{ id: string }>("/api/v1/roles", { method: "POST", body: JSON.stringify(input) }),
  deleteRole: (id: string) => request<void>(`/api/v1/roles/${id}`, { method: "DELETE" }),
  salesReport: (from: string, to: string) => request<SalesReport>(`/api/v1/reports/sales-summary?from=${from}&to=${to}`),
  stockValuation: () => request<StockValuation>("/api/v1/reports/stock-valuation"),
  auditLogs: (query = "") => listRequest<AuditLog>(`/api/v1/audit-logs${query}`),
  report: (key: string, query = "") => request<unknown>(`/api/v1/reports/${key}${query}`),
  gstr1: (from: string, to: string) => request<GSTR1Report>(`/api/v1/reports/gstr1?from=${from}&to=${to}`),
  gstr1CSV: (from: string, to: string) =>
    downloadFile(`/api/v1/reports/gstr1?from=${from}&to=${to}&format=csv`, `gstr1-${from}-${to}.csv`),
  gstr3b: (from: string, to: string) => request<GSTR3BReport>(`/api/v1/reports/gstr3b?from=${from}&to=${to}`),
  dataQuality: () => request<{ total_issues: number; checks: DataQualityCheck[] }>("/api/v1/reports/data-quality"),
  warehouseExportURL: (dataset: string, since = "") =>
    `/api/v1/warehouse-export/${dataset}${since ? `?since=${encodeURIComponent(since)}` : ""}`,
  cashFlow: (from: string, to: string) => request<CashFlowReport>(`/api/v1/reports/cash-flow?from=${from}&to=${to}`),
  buyerCohorts: () => request<BuyerCohortReport>("/api/v1/reports/buyer-cohorts"),
  fxReport: (from: string, to: string) => request<FXReport>(`/api/v1/reports/fx-gain-loss?from=${from}&to=${to}`),
  anomalies: (from: string, to: string) => request<AnomalyReport>(`/api/v1/reports/anomalies?from=${from}&to=${to}`),
  salesBudgets: () => listRequest<SalesBudget>("/api/v1/sales-budgets"),
  saveSalesBudget: (input: { month: string; amount: string; notes: string }) =>
    request<{ id: string }>("/api/v1/sales-budgets", { method: "POST", body: JSON.stringify(input) }),
  deleteSalesBudget: (id: string) => request<void>(`/api/v1/sales-budgets/${id}`, { method: "DELETE" }),
  salesPerformance: (from: string, to: string) =>
    request<{ rows: SalesPerformanceRow[] }>(`/api/v1/reports/sales-performance?from=${from}&to=${to}`),
  supplierScorecards: (from: string, to: string) =>
    request<{ from: string; to: string; suppliers: SupplierScorecard[] }>(
      `/api/v1/reports/supplier-scorecards?from=${from}&to=${to}`),
  customReports: () => listRequest<CustomReport>("/api/v1/custom-reports"),
  createCustomReport: (input: Record<string, unknown>) =>
    request<{ id: string }>("/api/v1/custom-reports", { method: "POST", body: JSON.stringify(input) }),
  previewCustomReport: (from: string, to: string, input: Record<string, unknown>) =>
    request<CustomReportResult>(`/api/v1/custom-reports/preview?from=${from}&to=${to}`, { method: "POST", body: JSON.stringify(input) }),
  runCustomReport: (id: string, from: string, to: string) =>
    request<CustomReportResult>(`/api/v1/custom-reports/${id}/run?from=${from}&to=${to}`, { method: "POST", body: "{}" }),
  deleteCustomReport: (id: string) => request<void>(`/api/v1/custom-reports/${id}`, { method: "DELETE" }),
  accountingExportURL: (from: string, to: string, format: "csv" | "tally") =>
    `/api/v1/reports/accounting-export?from=${from}&to=${to}&format=${format}`,
  gstr3bCSV: (from: string, to: string) =>
    downloadFile(`/api/v1/reports/gstr3b?from=${from}&to=${to}&format=csv`, `gstr3b-${from}-${to}.csv`),
  gstCompliance: () => request<GSTCompliance>(`/api/v1/gst/compliance-status`),
  taxPeriods: () => listRequest<unknown>(`/api/v1/tax-periods`),
  closeTaxPeriod: (period_start: string, period_end: string) =>
    request<unknown>(`/api/v1/tax-periods/close`, { method: "POST", body: JSON.stringify({ period_start, period_end }) }),
  subscription: () => request<Subscription>("/api/v1/settings/subscription"),
  plans: () => listRequest<Plan>("/api/v1/plans"),
  subscriptionInvoices: () => listRequest<SubscriptionInvoice>("/api/v1/settings/subscription/invoices"),
  usage: () => request<UsageResponse>("/api/v1/settings/usage"),
  cancelSubscription: () => request<{ status: string }>("/api/v1/settings/subscription/cancel", { method: "POST", body: "{}" }),
  resumeSubscription: () => request<{ status: string }>("/api/v1/settings/subscription/resume", { method: "POST", body: "{}" }),
  retrySubscriptionInvoice: (id: string) =>
    request<{ invoice_id: string; attempt_number: number; status: string; provider?: string; checkout_url?: string; failure_reason?: string }>(
      `/api/v1/settings/subscription/invoices/${id}/retry`, { method: "POST", body: "{}" }),
  subscriptionInvoicePDFURL: (id: string) => `/api/v1/settings/subscription/invoices/${id}/pdf`,
  emailSubscriptionInvoice: (id: string, email = "") =>
    request<{ status: string; to: string; outbox_id: string }>(
      `/api/v1/settings/subscription/invoices/${id}/email`, { method: "POST", body: JSON.stringify({ email }) }),
  subscriptionChargeAttempts: (invoiceId = "") =>
    listRequest<SubscriptionChargeAttempt>(`/api/v1/settings/subscription/charge-attempts${invoiceId ? `?invoice_id=${invoiceId}` : ""}`),
  salesTargets: (from = "", to = "") =>
    listRequest<SalesTarget>(`/api/v1/sales-targets?from=${from}&to=${to}`),
  createSalesTarget: (input: Record<string, unknown>) =>
    request<{ id: string }>("/api/v1/sales-targets", { method: "POST", body: JSON.stringify(input) }),
  deleteSalesTarget: (id: string) => request<void>(`/api/v1/sales-targets/${id}`, { method: "DELETE" }),
  checkoutSubscription: (plan_id: string, coupon_code: string) =>
    request<{ id: string; activated: boolean; checkout_url?: string; amount: string; tax_amount: string; total_amount: string; currency: string; discount: string }>(
      "/api/v1/settings/subscription/checkout",
      { method: "POST", body: JSON.stringify({ plan_id, coupon_code }) },
    ),
  createRazorpayPlanOrder: (plan_id: string, coupon_code: string) =>
    request<RazorpayPlanOrder>(
      "/api/v1/settings/subscription/razorpay/order",
      { method: "POST", body: JSON.stringify({ plan_id, coupon_code }) },
    ),
  verifyRazorpayPlanPayment: (input: RazorpayVerifyInput) =>
    request<RazorpayVerifyResult>(
      "/api/v1/settings/subscription/razorpay/verify",
      { method: "POST", body: JSON.stringify(input) },
    ),
  invitations: () => listRequest<Invitation>("/api/v1/invitations"),
  invite: (email: string, role_code: string) => request<{ id: string; email: string; role_code: string; invite_url: string }>("/api/v1/invitations", { method: "POST", body: JSON.stringify({ email, role_code }) }),
  revokeInvitation: (id: string) => request<void>(`/api/v1/invitations/${id}`, { method: "DELETE" }),
};

export type SupplierBill = {
  id: string; bill_number: string; supplier_id: string; supplier_name: string; po_number?: string;
  bill_date: string; due_date: string; status: string; currency: string; subtotal: string;
  tax_total: string; grand_total: string; amount_paid: string; outstanding: string; created_at: string;
};
export type SupplierPayment = {
  id: string; payment_number: string; supplier_id: string; supplier_name: string;
  payment_date: string; amount: string; allocated: string; method: string; status: string; created_at: string;
};

export const procurementApi = {
  bills: () => listRequest<SupplierBill>("/api/v1/supplier-bills"),
  createBill: (input: Record<string, unknown>) =>
    request<SupplierBill>("/api/v1/supplier-bills", { method: "POST", body: JSON.stringify(input) }),
  approveBill: (id: string) =>
    request<SupplierBill>(`/api/v1/supplier-bills/${id}/approve`, { method: "POST", body: "{}" }),
  payments: () => listRequest<SupplierPayment>("/api/v1/supplier-payments"),
  requisitions: () => listRequest<PurchaseRequisition>("/api/v1/purchase-requisitions"),
  requisition: (id: string) => request<PurchaseRequisition>(`/api/v1/purchase-requisitions/${id}`),
  createRequisition: (payload: { requested_by?: string; department?: string; required_date: string; notes?: string; lines: Array<{ material_id: string; quantity: string; unit_id?: string; estimated_unit_rate?: string }> }) =>
    request<PurchaseRequisition>("/api/v1/purchase-requisitions", { method: "POST", body: JSON.stringify(payload) }),
  requisitionAction: (id: string, action: "submit" | "approve" | "reject" | "cancel") =>
    request<PurchaseRequisition>(`/api/v1/purchase-requisitions/${id}/${action}`, { method: "POST", body: "{}" }),
  convertRequisition: (id: string, supplier_id: string) =>
    request<{ purchase_order_id: string; po_number: string }>(`/api/v1/purchase-requisitions/${id}/convert`, { method: "POST", body: JSON.stringify({ supplier_id }) }),
  createPayment: (input: Record<string, unknown>) =>
    request<{ id: string }>("/api/v1/supplier-payments", { method: "POST", body: JSON.stringify(input) }),
};

export type BOMLine = {
  id: string; material_id: string; material_code: string; material_name: string;
  quantity_per_yield: string; unit: string; waste_percent: string; notes?: string;
};
export type BOM = {
  id: string; product_id: string; product_name: string; revision: number; status: string;
  yield_quantity: string; notes?: string; created_at: string; lines?: BOMLine[];
};
export type BOMRequirement = {
  material_id: string; material_code: string; material_name: string; unit: string;
  gross_requirement: string; available: string; shortage: string; suggested_purchase: string;
};

export const planningApi = {
  boms: (productId: string) => listRequest<BOM>(`/api/v1/products/${productId}/boms`),
  createBOM: (productId: string, input: Record<string, unknown>) =>
    request<BOM>(`/api/v1/products/${productId}/boms`, { method: "POST", body: JSON.stringify(input) }),
  bom: (id: string) => request<BOM>(`/api/v1/boms/${id}`),
  releaseBOM: (id: string) => request<BOM>(`/api/v1/boms/${id}/release`, { method: "POST", body: "{}" }),
  requirements: (id: string, quantity: string) =>
    request<{ bom_id: string; quantity: string; materials: BOMRequirement[] }>(`/api/v1/boms/${id}/requirements?quantity=${quantity}`),
};

export type Attachment = {
  id: string; original_filename: string; mime_type: string; size_bytes: number;
  entity_type?: string; entity_id?: string; created_at: string; download_url: string;
};
export type ImportJob = {
  id: string; import_type: string; file_name: string; status: string;
  total_rows: number; valid_rows: number; error_rows: number; imported_rows: number;
  column_mapping?: Record<string, string>;
  rollback_status?: "partial" | "rolled_back" | "failed";
  rolled_back_at?: string; rollback_message?: string;
  created_at: string; completed_at?: string;
};
export type ImportPreview = {
  file_name: string; import_type: string; total_rows: number;
  headers: string[];
  fields: { key: string; required: boolean; suggested_column: string }[];
  suggested_mapping: Record<string, string>;
  sample_rows: Record<string, string>[];
};
export type ImportJobDetail = {
  job: ImportJob;
  rows: { row_number: number; status: string; error?: string; data: Record<string, unknown> }[];
};

async function uploadRequest<T>(path: string, form: FormData): Promise<{ data: T }> {
  const response = await fetch(path, { method: "POST", body: form, credentials: "include", headers: { "X-CSRF-Token": csrfToken() } });
  const payload = await response.json().catch(() => null);
  if (!response.ok) throw new ApiError(response.status, payload?.error?.code ?? "UPLOAD_FAILED", payload?.error?.message ?? "Upload failed.");
  return { data: payload?.data as T };
}

export const filesApi = {
  attachments: (entityType: string, entityId: string) =>
    listRequest<Attachment>(`/api/v1/attachments?entity_type=${entityType}&entity_id=${entityId}`),
  upload: (entityType: string, entityId: string, file: File) => {
    const form = new FormData();
    form.set("entity_type", entityType);
    form.set("entity_id", entityId);
    form.set("file", file);
    return uploadRequest<{ id: string }>("/api/v1/attachments", form);
  },
  remove: (id: string) => request<void>(`/api/v1/attachments/${id}`, { method: "DELETE" }),
  uploadCustomers: (file: File, mapping?: Record<string, string>) => {
    const form = new FormData();
    form.set("file", file);
    if (mapping) form.set("mapping", JSON.stringify(mapping));
    return uploadRequest<ImportJobDetail>("/api/v1/imports/customers", form);
  },
  previewImport: (type: string, file: File) => {
    const form = new FormData();
    form.set("type", type);
    form.set("file", file);
    return uploadRequest<ImportPreview>("/api/v1/imports/preview", form);
  },
  uploadImport: (type: string, file: File, mapping?: Record<string, string>) => {
    const form = new FormData();
    form.set("file", file);
    if (mapping) form.set("mapping", JSON.stringify(mapping));
    const path = type === "opening_stock" ? "opening-stock" : type === "goods_receipts" ? "goods-receipts" : type;
    return uploadRequest<ImportJobDetail>(`/api/v1/imports/${path}`, form);
  },
  importJob: (id: string) => request<ImportJobDetail>(`/api/v1/imports/${id}`),
  confirmImport: (id: string) => request<ImportJobDetail>(`/api/v1/imports/${id}/confirm`, { method: "POST", body: "{}" }),
  rollbackImport: (id: string) => request<ImportJobDetail>(`/api/v1/imports/${id}/rollback`, { method: "POST", body: "{}" }),
  createExport: (dataset: string, format = "csv") => request<{ id: string; file_name: string; format: string; row_count: number; download_url: string }>("/api/v1/exports", { method: "POST", body: JSON.stringify({ dataset, format }) }),
};

export const authApi = {
  forgotPassword: (email: string) =>
    request<{ status: string; reset_token?: string; reset_url?: string }>("/api/v1/auth/forgot-password", { method: "POST", body: JSON.stringify({ email }) }),
  resetPassword: (token: string, password: string) =>
    request<{ status: string }>("/api/v1/auth/reset-password", { method: "POST", body: JSON.stringify({ token, password }) }),
  verifyEmail: (token: string) =>
    request<{ status: string }>("/api/v1/auth/verify-email", { method: "POST", body: JSON.stringify({ token }) }),
  requestVerification: () =>
    request<{ status: string; verification_token?: string }>("/api/v1/auth/verify-email/request", { method: "POST", body: "{}" }),
  acceptInvitation: (token: string, password: string, display_name: string) =>
    request<AuthResponse>("/api/v1/invitations/accept", { method: "POST", body: JSON.stringify({ token, password, display_name }) }),
  mfaSetup: () => request<{ secret: string; otpauth_url: string }>("/api/v1/auth/mfa/setup", { method: "POST", body: "{}" }),
  mfaEnable: (code: string) => request<{ status: string }>("/api/v1/auth/mfa/enable", { method: "POST", body: JSON.stringify({ code }) }),
  mfaDisable: (password: string) => request<{ status: string }>("/api/v1/auth/mfa/disable", { method: "POST", body: JSON.stringify({ password }) }),
};

export type PlatformTenant = {
  id: string; slug: string; name: string; status: string; currency: string;
  created_at: string; owner_email: string; plan: string; subscription_status: string;
  users: number; orders: number;
};

export type PlatformPlan = {
  id: string; code: string; name: string; description: string; status: string;
  billing_interval: string; price: string; currency: string; trial_days: number;
  tax_rate: string; hsn_sac: string;
  created_at: string; entitlements: Array<{ feature_key: string; limit_value: number | null; enabled: boolean; enforcement: string }>;
};
export type PlatformSignupDefaults = {
  default_plan_code: string;
  trial_days: number;
  updated_at?: string;
};
export type PlatformPaymentProvider = {
  provider: string;
  enabled: boolean;
  key_id: string;
  key_secret_set: boolean;
  webhook_secret_set: boolean;
  webhook_url: string;
  updated_at?: string;
  status_message?: string;
};

export type PlatformMetrics = {
  totals: {
    tenants: number; pending_setup: number; trial: number; active: number; at_risk: number;
    users: number; locations: number; customers: number; orders: number; gmv: string;
    orders_30d: number; gmv_30d: string; new_tenants_30d: number; prev_new_tenants_30d: number;
    churned_30d: number; growth_rate: number; churn_rate: number; mrr: string; arr: string;
  };
  series: Array<{ month: string; new_tenants: number; churned_tenants: number; orders: number; gmv: string }>;
  plans: Array<{ code: string; name: string; price: string; currency: string; billing_interval: string; status: string; tenants: number; users: number; locations: number }>;
  top_tenants: PlatformTenantStat[];
  recent_tenants: PlatformTenantStat[];
};

export type PlatformTenantStat = {
  id: string; name: string; slug: string; plan: string; status: string; orders: number;
  gmv: string; users: number; locations: number; created_at: string;
};

export type PlatformCoupon = {
  id: string; plan_id?: string; plan_code?: string; plan_name?: string;
  code: string; description?: string; discount_type: "percent" | "fixed";
  discount_value: string; max_redemptions?: number; redeemed_count: number;
  starts_at?: string; ends_at?: string; status: string; created_at: string;
};

export const platformApi = {
  tenants: () => listRequest<PlatformTenant>("/api/v1/platform/tenants"),
  metrics: () => request<PlatformMetrics>("/api/v1/platform/metrics"),
  tenant: (id: string) => request<Record<string, unknown>>(`/api/v1/platform/tenants/${id}`),
  tenantHealth: (band = "", status = "") =>
    request<TenantHealthResponse>(`/api/v1/platform/tenant-health?band=${encodeURIComponent(band)}&status=${encodeURIComponent(status)}`),
  tenantHealthDetail: (id: string) => request<TenantHealthRow>(`/api/v1/platform/tenant-health/${id}`),
  tenantFunnel: () => request<TenantFunnel>("/api/v1/platform/tenant-funnel"),
  updateTenant: (id: string, status: string, reason: string) =>
    request<{ id: string; status: string }>(`/api/v1/platform/tenants/${id}`, {
      method: "PATCH",
      body: JSON.stringify({ status, reason }),
    }),
  plans: () => listRequest<PlatformPlan>("/api/v1/platform/plans"),
  signupDefaults: () => request<PlatformSignupDefaults>("/api/v1/platform/signup-defaults"),
  saveSignupDefaults: (input: { default_plan_code: string; trial_days: number }) =>
    request<PlatformSignupDefaults>("/api/v1/platform/signup-defaults", {
      method: "PUT", body: JSON.stringify(input),
    }),
  paymentProvider: (provider: string) =>
    request<PlatformPaymentProvider>(`/api/v1/platform/payments/${encodeURIComponent(provider)}`),
  savePaymentProvider: (provider: string, input: { enabled: boolean; key_id: string; key_secret: string; webhook_secret: string }) =>
    request<PlatformPaymentProvider>(`/api/v1/platform/payments/${encodeURIComponent(provider)}`, {
      method: "PUT", body: JSON.stringify(input),
    }),
  testPaymentProvider: (provider: string) =>
    request<{ status: string }>(`/api/v1/platform/payments/${encodeURIComponent(provider)}/test`, {
      method: "POST", body: "{}",
    }),
  createPlan: (input: Record<string, unknown>) =>
    request<{ id: string; code: string }>("/api/v1/platform/plans", { method: "POST", body: JSON.stringify(input) }),
  updatePlan: (code: string, input: Record<string, unknown>) =>
    request<{ status: string }>(`/api/v1/platform/plans/${code}`, { method: "PATCH", body: JSON.stringify(input) }),
  setEntitlement: (code: string, feature: string, input: Record<string, unknown>) =>
    request<{ status: string }>(`/api/v1/platform/plans/${code}/entitlements/${feature}`, {
      method: "PUT", body: JSON.stringify(input),
    }),
  coupons: () => listRequest<PlatformCoupon>("/api/v1/platform/coupons"),
  createCoupon: (input: Record<string, unknown>) =>
    request<PlatformCoupon>("/api/v1/platform/coupons", { method: "POST", body: JSON.stringify(input) }),
  updateCoupon: (id: string, input: Record<string, unknown>) =>
    request<PlatformCoupon>(`/api/v1/platform/coupons/${id}`, { method: "PATCH", body: JSON.stringify(input) }),
  deleteCoupon: (id: string) => request<void>(`/api/v1/platform/coupons/${id}`, { method: "DELETE" }),
  supportTickets: (status = "") =>
    listRequest<SupportTicket>(`/api/v1/platform/support/tickets${status ? `?status=${status}` : ""}`),
  supportTicket: (id: string) => request<SupportTicket>(`/api/v1/platform/support/tickets/${id}`),
  replySupportTicket: (id: string, body: string) =>
    request<SupportTicket>(`/api/v1/platform/support/tickets/${id}/messages`, {
      method: "POST", body: JSON.stringify({ body }),
    }),
  updateSupportTicket: (id: string, input: Record<string, unknown>) =>
    request<SupportTicket>(`/api/v1/platform/support/tickets/${id}`, {
      method: "PATCH", body: JSON.stringify(input),
    }),
  impersonate: (tenant_id: string, reason: string, minutes: number) =>
    request<{ session_token: string; expires_at: string; tenant: Tenant }>("/api/v1/platform/impersonate", {
      method: "POST", body: JSON.stringify({ tenant_id, reason, minutes }),
    }),
  endImpersonation: () => request<{ status: string }>("/api/v1/platform/impersonate/end", {
    method: "POST", body: "{}",
  }),
  impersonationEvents: () => listRequest<ImpersonationEvent>("/api/v1/platform/impersonation-events"),
  dpaAcceptances: () => listRequest<DPAAcceptance>("/api/v1/platform/dpa-acceptances"),
  featureFlags: () => listRequest<FeatureFlag>("/api/v1/platform/feature-flags"),
  saveFeatureFlag: (input: Record<string, unknown>) =>
    request<{ key: string }>("/api/v1/platform/feature-flags", { method: "POST", body: JSON.stringify(input) }),
  deleteFeatureFlag: (key: string) => request<void>(`/api/v1/platform/feature-flags/${key}`, { method: "DELETE" }),
  setTenantFeature: (tenantID: string, key: string, enabled: boolean) =>
    request<{ enabled: boolean }>(`/api/v1/platform/tenants/${tenantID}/features/${key}`, {
      method: "PUT", body: JSON.stringify({ enabled }),
    }),
  alerts: (status = "") => listRequest<PlatformAlert>(`/api/v1/platform/alerts${status ? `?status=${status}` : ""}`),
  alertRules: () => listRequest<AlertRule>("/api/v1/platform/alert-rules"),
  updateAlert: (id: string, status: string) =>
    request<{ status: string }>(`/api/v1/platform/alerts/${id}`, { method: "PATCH", body: JSON.stringify({ status }) }),
  salesTargets: (from = "", to = "") =>
    listRequest<SalesTarget>(`/api/v1/sales-targets?from=${from}&to=${to}`),
  createSalesTarget: (input: Record<string, unknown>) =>
    request<{ id: string }>("/api/v1/sales-targets", { method: "POST", body: JSON.stringify(input) }),
  deleteSalesTarget: (id: string) => request<void>(`/api/v1/sales-targets/${id}`, { method: "DELETE" }),
  incidents: () => listRequest<ServiceIncident>("/api/v1/platform/incidents"),
  createIncident: (input: { title: string; severity: string; status: string; impact_summary: string; components: string[] }) =>
    request<ServiceIncident>("/api/v1/platform/incidents", { method: "POST", body: JSON.stringify(input) }),
  addIncidentUpdate: (id: string, status: string, body: string) =>
    request<ServiceIncident>(`/api/v1/platform/incidents/${id}/updates`, {
      method: "POST", body: JSON.stringify({ status, body }),
    }),
};

export type SupportMessage = {
  id: string; author_user_id?: string; author_name: string; author_role: "requester" | "support";
  body: string; created_at: string;
};
export type SupportTicket = {
  id: string; ticket_number: string; subject: string; description: string;
  category: string; priority: string; status: string;
  created_by?: string; created_by_name?: string; assigned_to?: string; assigned_to_name?: string;
  last_reply_at?: string; closed_at?: string; first_response_due_at?: string;
  resolution_due_at?: string; first_response_at?: string; resolved_at?: string;
  sla_state: "on_track" | "at_risk" | "breached" | "met" | string;
  response_breached: boolean; resolution_breached: boolean;
  created_at: string; updated_at: string;
  message_count: number; messages?: SupportMessage[];
};
export type SupportSLA = {
  total: number; open: number; on_track: number; at_risk: number; breached: number;
  met: number; avg_first_response_hours: number; first_response_rate: number; resolution_rate: number;
};
export type ImpersonationEvent = {
  id: string; tenant_id?: string; tenant_name?: string; actor_user_id?: string;
  actor_email?: string; action: string; reason: string; created_at: string;
};

export const supportApi = {
  sla: () => request<SupportSLA>("/api/v1/support/sla"),
  tickets: (status = "") => listRequest<SupportTicket>(`/api/v1/support/tickets${status ? `?status=${status}` : ""}`),
  ticket: (id: string) => request<SupportTicket>(`/api/v1/support/tickets/${id}`),
  create: (input: { subject: string; description: string; category: string; priority: string }) =>
    request<SupportTicket>("/api/v1/support/tickets", { method: "POST", body: JSON.stringify(input) }),
  reply: (id: string, body: string) =>
    request<SupportTicket>(`/api/v1/support/tickets/${id}/messages`, { method: "POST", body: JSON.stringify({ body }) }),
  update: (id: string, input: Record<string, unknown>) =>
    request<SupportTicket>(`/api/v1/support/tickets/${id}`, { method: "PATCH", body: JSON.stringify(input) }),
};

export type WorkCenter = {
  id: string; code: string; name: string; location_id?: string; capacity_per_day: string;
  capacity_unit: string; status: string;
};
export type CapacityRow = {
  work_center_id: string; code: string; name: string; capacity_per_day: string;
  capacity_unit: string; capacity: string; planned_load: string; utilization_percent: string; days: number;
};
export type WIPRow = {
  work_order_id: string; work_order_number: string; description: string; stage_id: string;
  stage_name: string; sequence: number; input_quantity: string; good_quantity: string;
  reject_quantity: string; rework_quantity: string; wip_quantity: string; unit_rate: string;
  wip_value: string; age_days: number; status: string;
};
export type StageHandoff = {
  id: string; work_order_id: string; from_stage_id: string; from_stage_name: string;
  to_stage_id: string; to_stage_name: string; quantity: string; handoff_at: string; notes?: string;
};
export type OutsourcedOperation = {
  id: string; work_order_id: string; work_order_number: string; work_order_stage_id?: string;
  stage_name?: string; supplier_id: string; supplier_name: string; operation: string;
  sent_quantity: string; sent_date: string; challan_ref?: string; expected_return_date?: string;
  returned_quantity: string; accepted_quantity: string; rejected_quantity: string;
  charges: string; status: string; notes?: string;
};

export const productionExtrasApi = {
  workCenters: () => listRequest<WorkCenter>("/api/v1/work-centers"),
  updateWorkCenter: (id: string, input: Record<string, unknown>) =>
    request<{ status: string }>(`/api/v1/work-centers/${id}`, { method: "PATCH", body: JSON.stringify(input) }),
  deleteWorkCenter: (id: string) => request<void>(`/api/v1/work-centers/${id}`, { method: "DELETE" }),
  createWorkCenter: (input: Record<string, unknown>) =>
    request<{ id: string }>("/api/v1/work-centers", { method: "POST", body: JSON.stringify(input) }),
  capacity: (from: string, to: string) =>
    listRequest<CapacityRow>(`/api/v1/production/capacity?from=${from}&to=${to}`),
  wip: () => listRequest<WIPRow>("/api/v1/production/wip-ageing"),
  handoffs: (workOrderId: string) => listRequest<StageHandoff>(`/api/v1/work-orders/${workOrderId}/stage-handoffs`),
  createHandoff: (workOrderId: string, input: Record<string, unknown>) =>
    request<{ id: string }>(`/api/v1/work-orders/${workOrderId}/stage-handoffs`, { method: "POST", body: JSON.stringify(input) }),
  outsourced: (workOrderId: string) =>
    listRequest<OutsourcedOperation>(`/api/v1/work-orders/${workOrderId}/outsourced-operations`),
  createOutsourced: (workOrderId: string, input: Record<string, unknown>) =>
    request<{ id: string }>(`/api/v1/work-orders/${workOrderId}/outsourced-operations`, { method: "POST", body: JSON.stringify(input) }),
  outsourcedReturn: (id: string, input: Record<string, unknown>) =>
    request<{ status: string }>(`/api/v1/outsourced-operations/${id}/returns`, { method: "POST", body: JSON.stringify(input) }),
};

export type PayrollLine = {
  id: string; worker_id: string; worker_name: string; wage_type: string; rate: string;
  paid_days: string; hours: string; overtime_hours: string; piece_quantity: string;
  base_amount: string; bonus: string; deductions: string; arrears: string;
  advance_recovery: string; loan_repayment: string; amount: string; notes?: string;
};
export type PayrollRun = {
  id: string; period_start: string; period_end: string; status: string; total_amount: string;
  created_at: string; approved_at?: string; posted_at?: string; lines?: PayrollLine[];
};

export const payrollApi = {
  runs: () => listRequest<PayrollRun>("/api/v1/payroll/runs"),
  run: (id: string) => request<PayrollRun>(`/api/v1/payroll/runs/${id}`),
  create: (period_start: string, period_end: string) =>
    request<PayrollRun>("/api/v1/payroll/runs", { method: "POST", body: JSON.stringify({ period_start, period_end }) }),
  action: (id: string, action: "approve" | "post" | "cancel") =>
    request<PayrollRun>(`/api/v1/payroll/runs/${id}/${action}`, { method: "POST", body: "{}" }),
  exportURL: (id: string) => `/api/v1/payroll/runs/${id}/export`,
  adjustments: (runID: string) => listRequest<PayrollAdjustment>(`/api/v1/payroll/runs/${runID}/adjustments`),
  addAdjustment: (runID: string, input: Record<string, unknown>) =>
    request<{ id: string }>(`/api/v1/payroll/runs/${runID}/adjustments`, { method: "POST", body: JSON.stringify(input) }),
  deleteAdjustment: (runID: string, adjustmentID: string) =>
    request<void>(`/api/v1/payroll/runs/${runID}/adjustments/${adjustmentID}`, { method: "DELETE" }),
  workerAdvances: (workerID: string) => listRequest<WorkerAdvance>(`/api/v1/workers/${workerID}/advances`),
  createAdvance: (workerID: string, input: Record<string, unknown>) =>
    request<{ id: string }>(`/api/v1/workers/${workerID}/advances`, { method: "POST", body: JSON.stringify(input) }),
};

export type NumberingConfig = {
  document_type: string; prefix: string; suffix: string; next_number: number;
  padding: number; reset_policy: string; fiscal_period: string; updated_at: string;
};

export type TenantShift = {
  id: string; name: string; start_time: string; end_time: string; sequence: number; status: string;
};

export type WorkingDay = {
  day_of_week: number; is_working_day: boolean; start_time: string; end_time: string;
};

export type Holiday = {
  id: string; name: string; date: string; end_date?: string; is_paid: boolean; notes?: string;
};

export type LeaveType = {
  id: string; code: string; name: string; is_paid: boolean; annual_quota: string; status: string;
};

export type WorkerLeave = {
  id: string; worker_id: string; worker_name: string; leave_type_id: string; leave_type_name: string;
  is_paid: boolean; start_date: string; end_date: string; days: string; status: string;
  reason?: string; created_at: string;
};

export type TenantIntegration = {
  id: string; category: string; provider: string; enabled: boolean;
  config: Record<string, unknown>; updated_at: string;
  last_checked_at?: string; status_message?: string;
};

export type APIKey = {
  id: string; name: string; prefix: string; scopes: string[];
  last_used_at?: string; expires_at?: string; revoked_at?: string; created_at: string;
};

export type TenantRole = {
  id: string; code: string; name: string; description: string; is_system: boolean;
  permissions: string[]; member_count: number;
};
export type TenantMember = {
  membership_id: string; user_id: string; email: string; display_name: string;
  phone?: string; status: string; user_status: string; joined_at: string;
  last_login_at?: string; roles: Array<{ id: string; code: string; name: string }>;
};
export type PermissionInfo = { code: string; module: string; action: string; description: string };

export type ScheduledExport = {
  id: string; dataset: string; format: string; frequency: string; email?: string;
  next_run_at: string; last_run_at?: string; active: boolean; created_at: string;
};
export const scheduledExportApi = {
  list: () => listRequest<ScheduledExport>("/api/v1/scheduled-exports"),
  create: (dataset: string, format: string, frequency: string, email = "") =>
    request<{ id: string }>("/api/v1/scheduled-exports", { method: "POST", body: JSON.stringify({ dataset, format, frequency, email }) }),
  remove: (id: string) => request<void>(`/api/v1/scheduled-exports/${id}`, { method: "DELETE" }),
};

export type RequisitionLine = {
  id: string; material_id: string; material_code: string; material_name: string; description: string;
  quantity: string; unit_id?: string; estimated_unit_rate: string; sort_order: number;
};
export type PurchaseRequisition = {
  id: string; requisition_number: string; requested_by?: string; department?: string;
  required_date: string; status: string; notes?: string; purchase_order_id?: string;
  created_at: string; lines?: RequisitionLine[];
};

export type StorefrontSection = { id: string; title: string; body: string };
export type StorefrontSettings = {
  enabled: boolean;
  ordering_enabled: boolean;
  headline: string;
  subheadline: string;
  about: string;
  contact_email: string;
  contact_phone: string;
  footer_note: string;
  accent_color: string;
  background_color: string;
  surface_color: string;
  text_color: string;
  font_family: "system" | "serif" | "rounded" | "mono";
  corner_radius: number;
  min_order_value: string;
  lead_time_days: number;
  deposit_percent: number;
  sections: StorefrontSection[];
  logo_attachment_id: string;
  hero_attachment_id: string;
  gallery: string[];
  default_language: string;
  languages: string[];
  currencies: { code: string; rate: string; symbol: string }[];
};
export type StorefrontAdmin = {
  slug: string;
  storefront_path: string;
  business_name: string;
  settings: StorefrontSettings;
};
export type PublicStorefrontProduct = {
  id: string;
  sku: string;
  name: string;
  description: string;
  unit: string;
  price: string;
  tax_rate: string;
  category?: string;
  image_url?: string;
  stock_status: "in_stock" | "made_to_order" | "out_of_stock";
  lead_time_days?: number;
};
export type StorefrontGalleryImage = { id: string; url: string };
export type PublicStorefront = {
  slug: string;
  business_name: string;
  currency: string;
  base_currency: string;
  exchange_rate: string;
  language: string;
  default_language: string;
  languages: string[];
  currencies: { code: string; rate: string; symbol: string }[];
  translations: Record<string, string>;
  logo_url: string;
  hero_url: string;
  gallery: StorefrontGalleryImage[];
  settings: StorefrontSettings;
  products: PublicStorefrontProduct[];
};
export type PortalSupplier = {
  account_id: string;
  tenant_slug: string;
  business_name: string;
  display_name: string;
  customer_code: string;
  currency: string;
  order_count: number;
  open_orders: number;
  total_value: string;
};
export type PortalSummary = { email: string; suppliers: PortalSupplier[] };
export type PortalOrder = {
  supplier_slug: string;
  supplier_name: string;
  id: string;
  order_number: string;
  received_date: string;
  promised_delivery_date: string;
  status: string;
  currency: string;
  grand_total: string;
  line_count: number;
  created_at: string;
};
export type PortalInvoice = {
  id: string;
  invoice_number: string;
  invoice_date: string;
  due_date: string;
  status: string;
  grand_total: string;
  amount_paid: string;
  outstanding: string;
};
export type PortalOrderDetail = {
  id: string;
  order_number: string;
  supplier_slug: string;
  supplier_name: string;
  received_date: string;
  promised_delivery_date: string;
  status: string;
  currency: string;
  subtotal: string;
  tax_total: string;
  grand_total: string;
  created_at: string;
  lines: OrderLine[];
  invoices: PortalInvoice[];
  gsm?: string;
  mill_name?: string;
  yarn_thickness_counts?: string;
};
export type CustomerAccount = {
  id: string;
  email: string;
  display_name: string;
  customer_id: string;
  customer_code: string;
  customer_name: string;
  phone: string;
  role: "owner" | "buyer" | "viewer";
  order_count: number;
  open_orders: number;
  total_value: string;
  last_order_at?: string;
};
export type BuyerNotification = {
  id: string;
  event_key: string;
  title: string;
  body: string;
  order_id?: string;
  created_at: string;
  read_at?: string;
};
export type TeamMember = {
  id: string;
  email: string;
  display_name: string;
  role: "owner" | "buyer" | "viewer";
  created_at: string;
  last_login_at?: string;
};
export type TeamInvite = {
  id: string;
  email: string;
  display_name: string;
  role: "owner" | "buyer" | "viewer";
  expires_at: string;
  created_at: string;
  email_status: string;
  last_sent_at?: string;
};
export type TeamData = { members: TeamMember[]; invites: TeamInvite[]; role: string };
export type CustomerOrderSummary = {
  id: string;
  order_number: string;
  received_date: string;
  promised_delivery_date: string;
  status: string;
  currency: string;
  grand_total: string;
  line_count: number;
  created_at: string;
};
export type CustomerOrderDetail = {
  id: string;
  order_number: string;
  received_date: string;
  promised_delivery_date: string;
  status: string;
  currency: string;
  subtotal: string;
  tax_total: string;
  grand_total: string;
  created_at: string;
  lines: OrderLine[];
  gsm?: string;
  mill_name?: string;
  yarn_thickness_counts?: string;
};
export type StorefrontOrderResult = {
  id: string;
  order_number: string;
  customer_code: string;
  status: string;
  currency: string;
  grand_total: string;
  promised_delivery_date: string;
};

export const storefrontApi = {
  settings: () => request<StorefrontAdmin>("/api/v1/settings/storefront"),
  update: (input: StorefrontSettings) =>
    request<StorefrontAdmin>("/api/v1/settings/storefront", { method: "PUT", body: JSON.stringify(input) }),
  public: (slug: string, language = "", currency = "") =>
    request<PublicStorefront>(`/api/v1/public/storefront/${encodeURIComponent(slug)}${language || currency ? `?lang=${encodeURIComponent(language)}&currency=${encodeURIComponent(currency)}` : ""}`),
  placeOrder: (slug: string, input: {
    customer: { name: string; email: string; phone: string; company: string };
    lines: {
      product_id: string;
      description: string;
      quantity: string;
      unit: string;
      unit_rate: string;
      tax_rate: string;
      discount_percent: string;
    }[];
    notes: string;
    requested_date: string;
    customer_po_number: string;
    delivery_address: string;
    shipping_terms: string;
    priority: string;
    gsm: string;
    mill_name: string;
    yarn_thickness_counts: string;
    yarn_bag_count: string;
    error_rate: string;
    roll_weight: string;
    loop_length: string;
    texture: string;
    currency?: string;
  }) => request<StorefrontOrderResult>(`/api/v1/public/storefront/${encodeURIComponent(slug)}/orders`, {
    method: "POST",
    body: JSON.stringify(input),
  }),
  account: (slug: string) => request<CustomerAccount>(`/api/v1/public/storefront/${encodeURIComponent(slug)}/account`),
  register: (slug: string, input: { name: string; email: string; password: string; phone: string; company: string }) =>
    request<CustomerAccount>(`/api/v1/public/storefront/${encodeURIComponent(slug)}/account/register`, {
      method: "POST", body: JSON.stringify(input),
    }),
  login: (slug: string, email: string, password: string) =>
    request<CustomerAccount>(`/api/v1/public/storefront/${encodeURIComponent(slug)}/account/login`, {
      method: "POST", body: JSON.stringify({ email, password }),
    }),
  logout: (slug: string) => request<void>(`/api/v1/public/storefront/${encodeURIComponent(slug)}/account/logout`, {
    method: "POST", body: "{}",
  }),
  forgotPassword: (slug: string, email: string) =>
    request<{ status: string; reset_token?: string }>(`/api/v1/public/storefront/${encodeURIComponent(slug)}/account/forgot-password`, {
      method: "POST", body: JSON.stringify({ email }),
    }),
  resetPassword: (slug: string, token: string, password: string) =>
    request<{ status: string }>(`/api/v1/public/storefront/${encodeURIComponent(slug)}/account/reset-password`, {
      method: "POST", body: JSON.stringify({ token, password }),
    }),
  updateAccount: (slug: string, input: { display_name: string; phone: string }) =>
    request<CustomerAccount>(`/api/v1/public/storefront/${encodeURIComponent(slug)}/account`, {
      method: "PATCH", body: JSON.stringify(input),
    }),
  deleteAccount: (slug: string) =>
    request<{ status: string }>(`/api/v1/public/storefront/${encodeURIComponent(slug)}/account`, {
      method: "DELETE",
    }),
  accountOrders: (slug: string) => listRequest<CustomerOrderSummary>(`/api/v1/public/storefront/${encodeURIComponent(slug)}/account/orders`),
  accountOrder: (slug: string, orderID: string) =>
    request<CustomerOrderDetail>(`/api/v1/public/storefront/${encodeURIComponent(slug)}/account/orders/${encodeURIComponent(orderID)}`),
  notifications: (slug: string) =>
    listRequest<BuyerNotification>(`/api/v1/public/storefront/${encodeURIComponent(slug)}/account/notifications`),
  markNotificationsRead: (slug: string, id?: string) =>
    request<{ status: string }>(`/api/v1/public/storefront/${encodeURIComponent(slug)}/account/notifications/read`, {
      method: "POST", body: JSON.stringify(id ? { id } : {}),
    }),
  team: (slug: string) =>
    request<TeamData>(`/api/v1/public/storefront/${encodeURIComponent(slug)}/account/team`),
  inviteMember: (slug: string, input: { email: string; display_name: string; role: string }) =>
    request<{ id: string; invite_token?: string }>(`/api/v1/public/storefront/${encodeURIComponent(slug)}/account/team/invite`, {
      method: "POST", body: JSON.stringify(input),
    }),
  resendInvite: (slug: string, inviteID: string) =>
    request<{ id: string; status: string; invite_token?: string }>(
      `/api/v1/public/storefront/${encodeURIComponent(slug)}/account/team/invites/${inviteID}/resend`, {
        method: "POST", body: "{}",
      }),
  revokeInvite: (slug: string, inviteID: string) =>
    request<void>(`/api/v1/public/storefront/${encodeURIComponent(slug)}/account/team/invites/${inviteID}`, {
      method: "DELETE",
    }),
  acceptInvite: (slug: string, input: { token: string; name: string; password: string }) =>
    request<CustomerAccount>(`/api/v1/public/storefront/${encodeURIComponent(slug)}/account/accept-invite`, {
      method: "POST", body: JSON.stringify(input),
    }),
  updateMember: (slug: string, accountID: string, role: string) =>
    request<{ status: string }>(`/api/v1/public/storefront/${encodeURIComponent(slug)}/account/team/${accountID}`, {
      method: "PATCH", body: JSON.stringify({ role }),
    }),
  removeMember: (slug: string, accountID: string) =>
    request<{ status: string }>(`/api/v1/public/storefront/${encodeURIComponent(slug)}/account/team/${accountID}`, { method: "DELETE" }),
  depositLink: (slug: string, orderID: string) =>
    request<{ checkout_url: string; amount: string; percent: number }>(`/api/v1/public/storefront/${encodeURIComponent(slug)}/account/orders/${encodeURIComponent(orderID)}/deposit-link`, {
      method: "POST", body: "{}",
    }),
};

export const searchApi = {
  query: (term: string) => listRequest<SearchHit>(`/api/v1/search?q=${encodeURIComponent(term)}`),
};

export const portalApi = {
  login: (email: string, password: string) =>
    request<{ email: string; suppliers: number }>("/api/v1/public/portal/login", {
      method: "POST", body: JSON.stringify({ email, password }),
    }),
  logout: () => request<void>("/api/v1/public/portal/logout", { method: "POST", body: "{}" }),
  summary: () => request<PortalSummary>("/api/v1/public/portal"),
  orders: () => listRequest<PortalOrder>("/api/v1/public/portal/orders"),
  order: (orderID: string) => request<PortalOrderDetail>(`/api/v1/public/portal/orders/${encodeURIComponent(orderID)}`),
  shipments: (orderID: string) =>
    listRequest<PortalShipment>(`/api/v1/public/portal/orders/${encodeURIComponent(orderID)}/shipments`),
  changeRequests: (orderID: string) =>
    listRequest<BuyerChangeRequest>(`/api/v1/public/portal/orders/${encodeURIComponent(orderID)}/change-requests`),
  createChangeRequest: (orderID: string, request_type: string, details: string) =>
    request<{ id: string; status: string }>(`/api/v1/public/portal/orders/${encodeURIComponent(orderID)}/change-requests`, {
      method: "POST", body: JSON.stringify({ request_type, details }),
    }),
  reorder: (orderID: string) =>
    request<{ id: string; order_number: string; source_order_number: string }>(
      `/api/v1/public/portal/orders/${encodeURIComponent(orderID)}/reorder`, { method: "POST", body: "{}" }),
  carts: () => listRequest<PortalCart>("/api/v1/public/portal/carts"),
  cart: (cartID: string) => request<PortalCart>(`/api/v1/public/portal/carts/${encodeURIComponent(cartID)}`),
  createCart: (input: PortalCartInput) =>
    request<PortalCart>("/api/v1/public/portal/carts", { method: "POST", body: JSON.stringify(input) }),
  updateCart: (cartID: string, input: PortalCartInput) =>
    request<PortalCart>(`/api/v1/public/portal/carts/${encodeURIComponent(cartID)}`, {
      method: "PATCH", body: JSON.stringify(input),
    }),
  deleteCart: (cartID: string) =>
    request<void>(`/api/v1/public/portal/carts/${encodeURIComponent(cartID)}`, { method: "DELETE" }),
  convertCart: (cartID: string) =>
    request<{ id: string; order_number: string; status: string }>(
      `/api/v1/public/portal/carts/${encodeURIComponent(cartID)}/order`, { method: "POST", body: "{}" }),
  saveOrderAsCart: (orderID: string) =>
    request<PortalCart>(`/api/v1/public/portal/orders/${encodeURIComponent(orderID)}/carts`, {
      method: "POST", body: "{}",
    }),
  messages: (orderID: string) => listRequest<OrderMessage>(`/api/v1/public/portal/orders/${encodeURIComponent(orderID)}/messages`),
  sendMessage: (orderID: string, body: string) =>
    listRequest<OrderMessage>(`/api/v1/public/portal/orders/${encodeURIComponent(orderID)}/messages`, {
      method: "POST", body: JSON.stringify({ body }),
    }),
};

export type WorkerSession = { worker_id: string; name: string; tenant: string; tenant_slug: string };
export type WorkerJob = {
  work_order_id: string; order_number: string; description: string; order_status: string;
  priority: string; stage_id: string; stage_name: string; sequence: number;
  stage_status: string; assigned: boolean;
};
export type WorkerRecent = {
  id: string; entry_number: string; production_date: string; order_number: string;
  stage_name: string; good_quantity: string; reject_quantity: string;
};
export type WorkerWork = { worker: string; jobs: WorkerJob[]; recent: WorkerRecent[] };
export const workerApi = {
  login: (tenant_slug: string, worker_code: string, pin: string) =>
    request<{ worker_id: string; name: string; tenant_slug: string }>("/api/v1/worker/login", {
      method: "POST", body: JSON.stringify({ tenant_slug, worker_code, pin }),
    }),
  logout: () => request<void>("/api/v1/worker/logout", { method: "POST", body: "{}" }),
  me: () => request<WorkerSession>("/api/v1/worker/me"),
  work: () => request<WorkerWork>("/api/v1/worker/work"),
  attendance: (from: string, to: string) => listRequest<WorkerAttendanceRow>(`/api/v1/worker/attendance?from=${from}&to=${to}`),
  payslips: () => listRequest<WorkerPayslip>("/api/v1/worker/payslips"),
  createEntry: (input: Record<string, unknown>) =>
    request<ProductionEntry>("/api/v1/worker/production", { method: "POST", body: JSON.stringify(input) }),
};


export type GSTLine = {
  gstin?: string; receiver_name?: string; invoice_number: string; invoice_date: string;
  invoice_value: string; place_of_supply: string; supply_type: string; rate: string;
  taxable_value: string; cgst: string; sgst: string; igst: string; cess: string;
  hsn?: string; quantity?: string; unit?: string;
};
export type GSTR1Report = {
  gstin: string; legal_name?: string; period_from: string; period_to: string;
  b2b: GSTLine[]; b2cs: GSTLine[];
  hsn: { hsn: string; uqc: string; quantity: string; taxable_value: string; cgst: string; sgst: string; igst: string; cess: string }[];
  totals: { invoices: number; taxable_value: string; cgst: string; sgst: string; igst: string; cess: string; invoice_value: string };
  notes: string[];
};
export type GSTCompliance = {
  supplier_gstin: string; supplier_state: string; e_invoice_ready: boolean;
  e_way_bill_ready: boolean; e_invoice_provider?: string; e_way_bill_provider?: string; note?: string;
};

export type ComplianceStatus = {
  soc2: { status: string; note: string; documentation: string };
  dpa: {
    current_version: string; accepted: boolean; accepted_version?: string;
    signatory?: string; accepted_at?: string; documentation: string;
  };
  subprocessors: { active: number; documentation: string; endpoint: string };
  dsar: { pending: number; completed: number };
  controls: { key: string; label: string; status: string }[];
};
export type Subprocessor = {
  id: string; code: string; name: string; category: string; purpose: string;
  location: string; website?: string; dpa_url?: string; status: string; updated_at: string;
};
export type DSAR = {
  id: string; request_number: string; subject_type: string; subject_id: string;
  request_type: string; status: string; reason: string; result?: unknown;
  error_message?: string; created_at: string; completed_at?: string;
};
export type DPAAcceptance = {
  id: string; tenant_id: string; tenant_name: string; version: string;
  signatory_name: string; signatory_email: string; accepted_at: string;
};

export const complianceApi = {
  status: () => request<ComplianceStatus>("/api/v1/compliance/status"),
  subprocessors: () => listRequest<Subprocessor>("/api/v1/compliance/subprocessors"),
  acceptDPA: (input: { version: string; signatory_name: string; signatory_email: string; accepted: boolean }) =>
    request<{ version: string; accepted_at: string; signatory_name: string }>(
      "/api/v1/compliance/dpa/accept", { method: "POST", body: JSON.stringify(input) }),
  dsars: () => listRequest<DSAR>("/api/v1/compliance/dsar"),
  createDSAR: (input: { subject_type: string; subject_id: string; request_type: string; reason: string }) =>
    request<DSAR>("/api/v1/compliance/dsar", { method: "POST", body: JSON.stringify(input) }),
  executeDSAR: (id: string) =>
    request<DSAR>(`/api/v1/compliance/dsar/${id}/execute`, { method: "POST", body: "{}" }),
};


export type StatusComponent = { key: string; name: string; status: string };
export type IncidentUpdateEntry = { id: string; status: string; body: string; created_at: string };
export type ServiceIncident = {
  id: string; title: string; severity: string; status: string; impact_summary: string;
  components: string[]; started_at: string; resolved_at?: string; created_at: string;
  updated_at: string; updates?: IncidentUpdateEntry[];
};
export type StatusPage = {
  status: string; updated_at: string; components: StatusComponent[];
  active_incidents: ServiceIncident[]; recent_incidents: ServiceIncident[];
};


export type CustomerAddress = {
  id: string; address_type: string; label?: string; line1: string; line2?: string;
  city?: string; state_code?: string; postal_code?: string; country_code: string;
  is_default: boolean; created_at: string;
};
export type CustomerContact = {
  id: string; name: string; designation?: string; phone?: string; email?: string;
  is_primary: boolean; notes?: string; created_at: string;
};
export type CustomerCommunication = {
  id: string; channel: string; direction: string; subject: string; body: string;
  occurred_at: string; follow_up_at?: string; follow_up_done: boolean;
  created_by_name?: string; created_at: string;
};


export type OrderMessage = {
  id: string; author_role: "buyer" | "supplier"; author_name: string;
  body: string; created_at: string;
};


export type DeliveryEvent = {
  id: string; status: string; location?: string; note?: string; occurred_at: string;
};
export type PortalShipment = {
  id: string; delivery_number: string; delivery_date: string; status: string;
  carrier?: string; tracking_number?: string; transporter_name?: string;
  transporter_gstin?: string; vehicle_number?: string; transport_mode: string;
  transport_distance_km?: number; eway_bill_number?: string; eway_bill_date?: string;
  eway_status: string; dispatched_at?: string; delivered_at?: string;
  pod_received_by_name?: string; events: DeliveryEvent[];
};


export type SavedView = {
  id: string; entity_type: string; name: string; filters: Record<string, unknown>;
  is_shared: boolean; owner_id: string; created_at: string;
};


export type SalesTarget = {
  id: string; user_id: string; rep_name: string; territory?: string;
  period_start: string; period_end: string; target_amount: string;
  commission_percent: string; achieved: string; commission: string;
  progress_percent: string; order_count: number; created_at: string;
};


export type BuyerChangeRequest = {
  id: string; order_id: string; request_type: string; details: string; status: string;
  response?: string; decided_at?: string; created_at: string;
};


export type GSTR3BSection = {
  taxable_value: string; cgst: string; sgst: string; igst: string; cess: string;
};
export type GSTR3BReport = {
  gstin: string; legal_name?: string; period_from: string; period_to: string;
  outward_taxable_supplies: GSTR3BSection; exempt_nil_rated: GSTR3BSection;
  input_tax_credit: GSTR3BSection; net_tax_payable: GSTR3BSection; notes: string[];
};


export type HelpTopic = {
  key: string; module: string; role_scope: string; title: string; summary: string;
  body: string; steps: string[]; completed: boolean;
};
export type OnboardingGuide = {
  role: string; title: string; description: string;
  steps: { title: string; body: string; page: string }[];
  completed_topics: number; total_topics: number; sample_seeded: boolean;
};
export const helpApi = {
  topics: (module = "") => listRequest<HelpTopic>(`/api/v1/help/topics${module ? `?module=${module}` : ""}`),
  complete: (key: string) => request<{ status: string }>(`/api/v1/help/topics/${key}/complete`, { method: "POST", body: "{}" }),
  guide: () => request<OnboardingGuide>("/api/v1/onboarding/guide"),
  seedSampleData: () => request<{ status: string; order_number?: string }>("/api/v1/onboarding/sample-data", { method: "POST", body: "{}" }),
};


export type DataQualityIssue = { id: string; label: string; detail: string };
export type DataQualityCheck = {
  key: string; label: string; description: string; severity: string;
  count: number; sample: DataQualityIssue[];
};

export type OpeningBalanceLine = {
  id: string; category: "stock" | "receivable" | "payable";
  material_id?: string; material_name?: string; customer_id?: string; customer_name?: string;
  supplier_id?: string; supplier_name?: string; quantity: string; unit_cost: string;
  amount: string; reference?: string; notes?: string;
};
export type OpeningBalance = {
  id: string; as_of_date: string; status: "draft" | "posted"; notes?: string;
  created_at: string; posted_at?: string; lines: OpeningBalanceLine[];
  stock_total: string; receivable_total: string; payable_total: string;
};
export const openingBalanceApi = {
  current: () => request<OpeningBalance | null>("/api/v1/opening-balances/current"),
  create: (as_of_date: string, notes: string) =>
    request<OpeningBalance>("/api/v1/opening-balances", { method: "POST", body: JSON.stringify({ as_of_date, notes }) }),
  addLine: (id: string, input: Record<string, unknown>) =>
    request<OpeningBalance>(`/api/v1/opening-balances/${id}/lines`, { method: "POST", body: JSON.stringify(input) }),
  deleteLine: (id: string, lineID: string) =>
    request<OpeningBalance>(`/api/v1/opening-balances/${id}/lines/${lineID}`, { method: "DELETE" }),
  post: (id: string) =>
    request<OpeningBalance>(`/api/v1/opening-balances/${id}/post`, { method: "POST", body: "{}" }),
};

export type GSTSubmission = {
  id: string; document_type: string; status: string; provider: string;
  reference?: string; irn?: string; ewb_number?: string; ack_no?: string;
  signed_qr?: string; ewb_valid_until?: string; transport_mode?: string;
  vehicle_number?: string; distance_km?: number; attempts: number;
  error_message?: string; created_at: string; updated_at: string;
};
export const gstApi = {
  compliance: () => request<GSTCompliance>("/api/v1/gst/compliance-status"),
  submissions: (invoiceID: string) => listRequest<GSTSubmission>(`/api/v1/invoices/${invoiceID}/gst-submissions`),
  submit: (invoiceID: string, docType: "e-invoice" | "e-way-bill", input: Record<string, unknown> = {}) =>
    request<{ id: string; status: string; reference: string }>(`/api/v1/invoices/${invoiceID}/gst/${docType}/submit`, {
      method: "POST", body: JSON.stringify(input),
    }),
  retry: (id: string) => request<GSTSubmission>(`/api/v1/gst/submissions/${id}/retry`, { method: "POST", body: "{}" }),
  cancel: (id: string) => request<GSTSubmission>(`/api/v1/gst/submissions/${id}/cancel`, { method: "POST", body: "{}" }),
};


export type PlatformAlert = {
  id: string; rule_key: string; rule_name: string; severity: string; title: string;
  body: string; status: string; payload: unknown; acknowledged_at?: string;
  resolved_at?: string; created_at: string;
};
export type AlertRule = {
  key: string; name: string; description: string; event_action: string;
  threshold: number; window_minutes: number; severity: string; enabled: boolean;
};


export type PayrollAdjustment = {
  id: string; worker_id: string; worker_name: string; type: string; amount: string;
  notes?: string; created_at: string;
};
export type WorkerAdvance = {
  id: string; worker_id: string; kind: string; principal: string; balance: string;
  issued_on: string; notes?: string; status: string; created_at: string;
};

export type BankStatementLine = {
  id: string; txn_date: string; description: string; reference?: string; debit: string;
  credit: string; balance?: string; status: string; matched_type?: string; matched_id?: string;
};
export type BankStatement = {
  id: string; account_name: string; statement_from?: string; statement_to?: string;
  file_name?: string; line_count: number; matched_count: number; unmatched_count: number;
  created_at: string;
};
export const bankApi = {
  statements: () => listRequest<BankStatement>("/api/v1/bank-statements"),
  lines: (id: string) => listRequest<BankStatementLine>(`/api/v1/bank-statements/${id}`),
  import: (input: { account_name: string; statement_from: string; statement_to: string; file_name: string; csv: string }) =>
    request<{ id: string; line_count: number }>("/api/v1/bank-statements", { method: "POST", body: JSON.stringify(input) }),
  autoMatch: (id: string) => request<{ matched: number }>(`/api/v1/bank-statements/${id}/auto-match`, { method: "POST", body: "{}" }),
  ignore: (lineID: string) => request<{ status: string }>(`/api/v1/bank-lines/${lineID}/ignore`, { method: "POST", body: "{}" }),
};

export type WithholdingRule = {
  id: string; kind: string; section: string; name: string; rate: string;
  threshold: string; enabled: boolean; updated_at: string;
};
export const withholdingApi = {
  rules: () => listRequest<WithholdingRule>("/api/v1/withholding/rules"),
  updateRule: (id: string, input: Record<string, unknown>) =>
    request<{ status: string }>(`/api/v1/withholding/rules/${id}`, { method: "PATCH", body: JSON.stringify(input) }),
  applyInvoiceTCS: (invoiceID: string, input: Record<string, unknown>) =>
    request<Invoice>(`/api/v1/invoices/${invoiceID}/withholding`, { method: "POST", body: JSON.stringify(input) }),
  applyBillTDS: (billID: string, input: Record<string, unknown>) =>
    request<Record<string, unknown>>(`/api/v1/supplier-bills/${billID}/withholding`, { method: "POST", body: JSON.stringify(input) }),
  report: (from: string, to: string) => request<unknown>(`/api/v1/reports/withholding?from=${from}&to=${to}`),
};

export type WebhookSubscription = {
  id: string; url: string; description: string; event_keys: string[]; enabled: boolean;
  failure_count: number; last_status?: string; last_attempt_at?: string; created_at: string;
};
export type WebhookDelivery = {
  id: string; event_key: string; status: string; attempts: number;
  response_status?: number; last_error?: string; created_at: string; delivered_at?: string;
};
export const webhookApi = {
  list: () => listRequest<WebhookSubscription>("/api/v1/webhook-subscriptions"),
  create: (input: Record<string, unknown>) =>
    request<{ id: string }>("/api/v1/webhook-subscriptions", { method: "POST", body: JSON.stringify(input) }),
  update: (id: string, input: Record<string, unknown>) =>
    request<{ status: string }>(`/api/v1/webhook-subscriptions/${id}`, { method: "PATCH", body: JSON.stringify(input) }),
  remove: (id: string) => request<void>(`/api/v1/webhook-subscriptions/${id}`, { method: "DELETE" }),
  deliveries: (id: string) => listRequest<WebhookDelivery>(`/api/v1/webhook-subscriptions/${id}/deliveries`),
  test: (id: string) => request<{ delivery_id: string }>(`/api/v1/webhook-subscriptions/${id}/test`, { method: "POST", body: "{}" }),
};


export type CashFlowRow = {
  date: string; inflow: string; outflow: string; net: string; cumulative: string; has_entries: boolean;
};
export type CashFlowReport = {
  from: string; to: string; opening_balance: string; rows: CashFlowRow[];
  totals: { inflow: string; outflow: string; net: string; closing_balance: string };
};


export type BuyerCohortRow = {
  month: string; size: number;
  retention: { offset: number; buyers: number; rate: number }[];
};
export type BuyerCohortReport = {
  cohorts: BuyerCohortRow[]; total_buyers: number; repeat_buyers: number; repeat_rate: number;
};


export type FXReport = {
  from: string; to: string;
  rows: { currency: string; receipts: number; allocated: string; realized_gain: string; base_value: string }[];
  totals: { realized_gain: string; base_value: string };
};


export type AnomalyMetric = {
  key: string; label: string; unit: string; current: string; baseline: string;
  change_percent: number; direction: string; severity: string;
};
export type AnomalyReport = {
  from: string; to: string; baseline_from: string; baseline_to: string;
  metrics: AnomalyMetric[]; alerts: number;
};


export type InvoiceTemplate = {
  id: string; name: string; title: string; show_logo: boolean; show_gstin: boolean;
  show_bank: boolean; terms?: string; footer?: string; accent_color: string;
  is_default: boolean; created_at: string;
};
export const invoiceTemplateApi = {
  list: () => listRequest<InvoiceTemplate>("/api/v1/invoice-templates"),
  create: (input: Record<string, unknown>) =>
    request<{ id: string }>("/api/v1/invoice-templates", { method: "POST", body: JSON.stringify(input) }),
  setDefault: (id: string) => request<{ status: string }>(`/api/v1/invoice-templates/${id}/default`, { method: "POST", body: "{}" }),
  remove: (id: string) => request<void>(`/api/v1/invoice-templates/${id}`, { method: "DELETE" }),
};


export type CustomReport = {
  id: string; name: string; description: string; source: string; columns: string[];
  aggregate: string; metric?: string; group_by?: string; is_shared: boolean; created_at: string;
};
export type CustomReportResult = {
  source: string; columns: string[]; keys: string[]; rows: Record<string, unknown>[];
  from: string; to: string; aggregate: string;
};


export type SalesBudget = {
  id: string; month_start: string; amount: string; notes: string; created_at: string;
};
export type SalesPerformanceRow = {
  Month: string; Actual: string; Budget: string; Target: string;
  Variance: string; TargetVariance: string; Forecast: string;
};


export type FeatureFlag = {
  key: string; name: string; description: string; default_enabled: boolean;
  rollout_percent: number; plan_codes: string[]; updated_at: string;
};

export type PaymentAttempt = {
  id: string; provider: string; amount: string; refunded_amount: string; currency: string;
  status: string; created_at: string;
};
export type PaymentRefund = {
  id: string; payment_attempt_id: string; invoice_id?: string; amount: string; currency: string;
  reason: string; status: string; provider?: string; provider_refund_id?: string;
  error_message?: string; created_at: string;
};
export const paymentRefundApi = {
  attempts: (invoiceID: string) => listRequest<PaymentAttempt>(`/api/v1/invoices/${invoiceID}/payment-attempts`),
  refunds: (invoiceID: string) => listRequest<PaymentRefund>(`/api/v1/payment-refunds?invoice_id=${invoiceID}`),
  create: (input: { payment_attempt_id: string; amount: string; reason: string }) =>
    request<{ id: string }>("/api/v1/payment-refunds", { method: "POST", body: JSON.stringify(input) }),
  submit: (id: string) => request<{ status: string; provider: string }>(`/api/v1/payment-refunds/${id}/submit`, { method: "POST", body: "{}" }),
  complete: (id: string, status: "processed" | "failed", providerRefundID = "", error = "") =>
    request<{ status: string }>(`/api/v1/payment-refunds/${id}/complete`, {
      method: "POST", body: JSON.stringify({ status, provider_refund_id: providerRefundID, error }),
    }),
};


export type VerticalTemplate = {
  key: string; name: string; description: string; route_name: string;
  stages: { name: string; stage_code: string; qc_required: boolean }[];
};
export const verticalTemplateApi = {
  list: () => listRequest<VerticalTemplate>("/api/v1/vertical-templates"),
  apply: (key: string) => request<{ route_id: string; route_code: string; route_name: string; stages: number }>(
    `/api/v1/vertical-templates/${key}/apply`, { method: "POST", body: "{}" }),
};

export type InboundChannel = {
  id: string; name: string; channel: "webhook" | "whatsapp" | "email";
  token_prefix: string; enabled: boolean; last_received_at: string | null;
  created_at: string; endpoint: string;
};
export const inboundChannelApi = {
  list: () => listRequest<InboundChannel>("/api/v1/inbound-channels"),
  create: (input: { name: string; channel: string; default_customer_id?: string }) =>
    request<{ id: string; token: string; endpoint: string }>("/api/v1/inbound-channels", {
      method: "POST", body: JSON.stringify(input),
    }),
  update: (id: string, input: { name?: string; enabled?: boolean }) =>
    request<{ status: string }>(`/api/v1/inbound-channels/${id}`, {
      method: "PATCH", body: JSON.stringify(input),
    }),
  remove: (id: string) => request<void>(`/api/v1/inbound-channels/${id}`, { method: "DELETE" }),
};

export type LocalCalendarEvent = {
  id: string; title: string; description: string; date: string; source: string;
  sync_provider: string; external_id: string; last_synced_at: string | null; created_at: string;
};
export const calendarLocalApi = {
  list: (from: string, to: string) =>
    listRequest<LocalCalendarEvent>(`/api/v1/calendar/local-events?from=${from}&to=${to}`),
  create: (input: { title: string; description: string; date: string }) =>
    request<{ id: string }>("/api/v1/calendar/local-events", { method: "POST", body: JSON.stringify(input) }),
  update: (id: string, input: { title?: string; description?: string; date?: string }) =>
    request<{ status: string }>(`/api/v1/calendar/local-events/${id}`, { method: "PATCH", body: JSON.stringify(input) }),
  remove: (id: string) => request<void>(`/api/v1/calendar/local-events/${id}`, { method: "DELETE" }),
  syncTwoWay: (provider: "google_calendar" | "outlook_calendar") =>
    request<{ provider: string; pulled: number; pushed: number; from: string; to: string }>(
      `/api/v1/settings/integrations/calendar/${provider}/sync-two-way`, { method: "POST" }),
};

export type AccountingMapping = {
  local_account: string; external_account_id: string; external_name: string; updated_at?: string;
};
export type AccountingRun = {
  id: string; period_from: string; period_to: string; status: string;
  pushed: number; failed: number; error_message: string; created_at: string; finished_at: string | null;
};
export const accountingConnectorApi = {
  mappings: (provider: string) => listRequest<AccountingMapping>(`/api/v1/settings/integrations/accounting/${provider}/mappings`),
  saveMappings: (provider: string, mappings: { local_account: string; external_account_id: string; external_name: string }[]) =>
    request<{ provider: string; saved: number }>(`/api/v1/settings/integrations/accounting/${provider}/mappings`, {
      method: "PUT", body: JSON.stringify({ mappings }),
    }),
  runs: (provider: string) => listRequest<AccountingRun>(`/api/v1/settings/integrations/accounting/${provider}/runs`),
  push: (input: { provider: string; from: string; to: string; dry_run?: boolean }) =>
    request<{ run_id?: string; vouchers?: number; unmapped_accounts?: string[]; ready?: boolean; pushed?: number; failed?: number; skipped?: number; errors?: string[] }>(
      "/api/v1/reports/accounting-export/push", { method: "POST", body: JSON.stringify(input) }),
};


export type CourierWebhook = { token: string; path: string };
export const courierApi = {
  webhook: () => request<CourierWebhook>("/api/v1/settings/courier-webhook"),
  rotateWebhook: () => request<CourierWebhook>("/api/v1/settings/courier-webhook/rotate", { method: "POST", body: "{}" }),
};

export type CommerceRun = {
  id: string; imported: number; skipped: number; failed: number;
  error_message: string; created_at: string; finished_at: string | null;
};
export const commerceApi = {
  importOrders: (provider: "shopify" | "woocommerce", from = "") =>
    request<{ run_id: string; imported: number; skipped: number; failed: number; errors: string[] }>(
      `/api/v1/settings/integrations/commerce/${provider}/import`,
      { method: "POST", body: JSON.stringify({ from }) }),
  runs: (provider: string) => listRequest<CommerceRun>(`/api/v1/settings/integrations/commerce/${provider}/runs`),
};

export type HardwareDevice = {
  id: string; name: string; kind: string; token_prefix: string;
  machine_id: string; machine_name: string; auto_issue: boolean; enabled: boolean;
  last_seen_at: string | null; created_at: string; endpoint: string;
};
export type HardwareReading = {
  id: string; device_id: string; device_name: string; kind: string; value: string;
  unit: string; barcode: string; material_id: string; product_id: string;
  status: string; recorded_at: string;
};
export const hardwareApi = {
  devices: () => listRequest<HardwareDevice>("/api/v1/hardware/devices"),
  createDevice: (input: { name: string; kind: string; machine_id?: string; auto_issue?: boolean }) =>
    request<{ id: string; token: string; endpoint: string }>("/api/v1/hardware/devices", {
      method: "POST", body: JSON.stringify(input),
    }),
  updateDevice: (id: string, input: { name?: string; enabled?: boolean; auto_issue?: boolean }) =>
    request<{ status: string }>(`/api/v1/hardware/devices/${id}`, { method: "PATCH", body: JSON.stringify(input) }),
  deleteDevice: (id: string) => request<void>(`/api/v1/hardware/devices/${id}`, { method: "DELETE" }),
  rotateToken: (id: string) => request<{ token: string; endpoint: string }>(`/api/v1/hardware/devices/${id}/rotate-token`, { method: "POST", body: "{}" }),
  readings: (deviceID = "") => listRequest<HardwareReading>(`/api/v1/hardware/readings${deviceID ? `?device_id=${deviceID}` : ""}`),
};


export type TaxProfile = {
  regime: string; label: string; note: string; components: string[]; currency: string;
};
export const taxApi = {
  profile: () => request<TaxProfile>("/api/v1/settings/tax-profile"),
};

export type DunningRule = {
  ID: string; Name: string; DaysOffset: number; Enabled: boolean;
  TemplateSubject: string; TemplateBody: string;
};
export type DunningLog = {
  id: string; invoice_id: string; invoice_number: string; customer_name: string;
  rule_name: string; channel: string; status: string; recipient: string; created_at: string;
};
export const dunningApi = {
  rules: () => listRequest<DunningRule>("/api/v1/dunning/rules"),
  saveRules: (rules: { name: string; days_offset: number; enabled: boolean; template_subject: string; template_body: string }[]) =>
    request<DunningRule[]>("/api/v1/dunning/rules", { method: "PUT", body: JSON.stringify({ rules }) }),
  run: (dryRun = false) =>
    request<{ dry_run: boolean; rules: number; considered: number; queued: number; skipped: number }>(
      "/api/v1/dunning/run", { method: "POST", body: JSON.stringify({ dry_run: dryRun }) }),
  log: () => listRequest<DunningLog>("/api/v1/dunning/log"),
};


export type CustomerAdvance = {
  id: string; receipt_number: string; customer_id: string; customer_name: string;
  receipt_date: string; amount: string; allocated: string; available: string; is_advance: boolean;
};
export const advanceApi = {
  list: (customerID = "") => listRequest<CustomerAdvance>(`/api/v1/customer-receipts/advances${customerID ? `?customer_id=${customerID}` : ""}`),
  apply: (receiptID: string, invoiceID: string, amount: string) =>
    request<{ applied: string; invoice_paid: string }>(`/api/v1/customer-receipts/${receiptID}/apply-advance`, {
      method: "POST", body: JSON.stringify({ invoice_id: invoiceID, amount }),
    }),
};

export type SupplierScorecard = {
  supplier_id: string; code: string; name: string; orders: number; otif_orders: number;
  otif_percent: string; received_quantity: string; rejected_quantity: string;
  rejection_percent: string; avg_lead_days: string; current_price: string;
  previous_price: string; price_change_percent: string; open_orders: number;
  open_value: string; score: string; grade: string;
  monthly_prices: { month: string; avg_price: string; quantity: string }[];
};


export type ReorderSuggestion = {
  material_id: string; code: string; name: string; reorder_level: string; reorder_quantity: string;
  available: string; on_order: string; suggested_quantity: string;
  supplier_id: string; supplier_name: string; lead_time_days: number;
  unit_cost: string; auto_reorder: boolean;
};


export type PurchaseReturn = {
  id: string; return_number: string; supplier_id: string; supplier_name: string;
  grn_id?: string; grn_number?: string; return_date: string; status: string;
  reason: string; subtotal: string; tax_total: string; grand_total: string;
  debit_note_id?: string; debit_note_number?: string; created_at: string;
};
export type SupplierDebitNote = {
  id: string; note_number: string; note_date: string; supplier_id: string; supplier_name: string;
  amount: string; status: string; applied_bill_id?: string; applied_bill_number?: string;
  created_at: string;
};

export type MaterialLot = {
  id: string; material_id: string; material_code: string; material_name: string;
  lot_number: string; received_date: string; expiry_date: string; quality_status: string;
  available: string; days_left: number; expiry_status: string;
};
export type ExpiryAlert = {
  id: string; material_id: string; material_code: string; material_name: string;
  lot_number: string; expiry_date: string; quality_status: string;
  available: string; days_left: number; status: string;
};
export type FEFOResult = {
  material_id: string; location_id: string; requested_quantity: string;
  fulfilled_quantity: string; fully_fulfilled: boolean;
  lots: { lot_id: string; lot_number: string; expiry_date: string; quality_status: string;
    available: string; suggested_quantity: string }[];
};
export const lotApi = {
  list: (materialID = "") => listRequest<MaterialLot>(`/api/v1/lots${materialID ? `?material_id=${materialID}` : ""}`),
  create: (input: Record<string, unknown>) =>
    request<{ id: string }>("/api/v1/lots", { method: "POST", body: JSON.stringify(input) }),
  update: (id: string, input: Record<string, unknown>) =>
    request<{ status: string }>(`/api/v1/lots/${id}`, { method: "PATCH", body: JSON.stringify(input) }),
  alerts: (days = 30) => listRequest<ExpiryAlert>(`/api/v1/inventory/expiry-alerts?days=${days}`),
  fefo: (materialID: string, locationID: string, quantity: string) =>
    request<FEFOResult>(`/api/v1/inventory/fefo?material_id=${materialID}&location_id=${locationID}&quantity=${quantity}`),
  fefoIssue: (input: Record<string, unknown>) =>
    request<{ transaction_id: string; transaction_number: string; quantity: string }>("/api/v1/inventory/fefo-issue", {
      method: "POST", body: JSON.stringify(input),
    }),
};

export type CycleCountSchedule = {
  id: string; name: string; location_id: string; location_name: string;
  frequency: string; next_due: string; active: boolean;
  assignee_user_id: string; assignee_name: string; last_started_at: string | null; due: boolean;
};
export type StockCountDetail = {
  id: string; count_number: string; location_id: string; status: string; notes: string;
  variance_value: string; created_at: string;
  lines: { id: string; material_id: string; material_code: string; material_name: string;
    expected_quantity: string; counted_quantity: string; notes: string }[];
};
export const cycleCountApi = {
  schedules: () => listRequest<CycleCountSchedule>("/api/v1/inventory/cycle-counts"),
  saveSchedule: (input: Record<string, unknown>) =>
    request<{ id: string }>("/api/v1/inventory/cycle-counts", { method: "POST", body: JSON.stringify(input) }),
  updateSchedule: (id: string, input: Record<string, unknown>) =>
    request<{ status: string }>(`/api/v1/inventory/cycle-counts/${id}`, { method: "PATCH", body: JSON.stringify(input) }),
  deleteSchedule: (id: string) => request<void>(`/api/v1/inventory/cycle-counts/${id}`, { method: "DELETE" }),
  start: (id: string) => request<{ id: string; count_number: string }>(`/api/v1/inventory/cycle-counts/${id}/start`, { method: "POST", body: "{}" }),
  count: (id: string) => request<StockCountDetail>(`/api/v1/inventory/stock-counts/${id}`),
  updateLines: (id: string, lines: { id: string; counted_quantity: string; notes: string }[]) =>
    request<{ status: string }>(`/api/v1/inventory/stock-counts/${id}/lines`, { method: "PUT", body: JSON.stringify({ lines }) }),
  approval: (id: string) => request<{ required: boolean; status?: string; variance_value?: string; threshold?: string }>(`/api/v1/inventory/stock-counts/${id}/approval`),
  decide: (id: string, decision: "approve" | "reject", reason = "") =>
    request<{ status: string }>(`/api/v1/inventory/stock-counts/${id}/variance-decision`, { method: "POST", body: JSON.stringify({ decision, reason }) }),
};

export type AttendanceDevice = {
  id: string; name: string; identifier: string; token_prefix: string;
  location_id: string; enabled: boolean; last_seen_at: string | null;
  created_at: string; endpoint: string;
};
export const attendanceDeviceApi = {
  list: () => listRequest<AttendanceDevice>("/api/v1/attendance/devices"),
  create: (input: { name: string; identifier?: string; location_id?: string }) =>
    request<{ id: string; token: string; endpoint: string }>("/api/v1/attendance/devices", {
      method: "POST", body: JSON.stringify(input),
    }),
  update: (id: string, input: { name?: string; enabled?: boolean }) =>
    request<{ status: string }>(`/api/v1/attendance/devices/${id}`, { method: "PATCH", body: JSON.stringify(input) }),
  remove: (id: string) => request<void>(`/api/v1/attendance/devices/${id}`, { method: "DELETE" }),
  rotate: (id: string) => request<{ token: string; endpoint: string }>(`/api/v1/attendance/devices/${id}/rotate-token`, {
    method: "POST", body: "{}",
  }),
  importRows: (input: { csv?: string; rows?: { external_user_id: string; punch_time: string; direction?: string }[] }) =>
    request<{ imported: number; skipped: number; failed: number }>("/api/v1/attendance/import", {
      method: "POST", body: JSON.stringify(input),
    }),
};

export type ComplianceDoc = {
  id: string; delivery_id: string; doc_type: string; document_number: string; title: string;
  issuer: string; issued_date?: string; expiry_date?: string; result: string; status: string;
  attachment_id?: string; attachment_name?: string; download_url?: string; notes: string;
  visible_to_buyer: boolean; created_at: string;
};
export const complianceDocApi = {
  list: (deliveryID: string) => listRequest<ComplianceDoc>(`/api/v1/deliveries/${deliveryID}/compliance-docs`),
  create: (deliveryID: string, input: Record<string, unknown>) =>
    request<{ id: string }>(`/api/v1/deliveries/${deliveryID}/compliance-docs`, { method: "POST", body: JSON.stringify(input) }),
  remove: (deliveryID: string, docID: string) =>
    request<void>(`/api/v1/deliveries/${deliveryID}/compliance-docs/${docID}`, { method: "DELETE" }),
};

export type Vehicle = {
  id: string; code: string; name: string; vehicle_type: string; registration: string;
  capacity_kg: string; capacity_volume: string; driver_name: string; driver_phone: string;
  active: boolean; notes: string;
};
export type DeliveryRun = {
  id: string; run_number: string; run_date: string; vehicle_id: string; vehicle_name: string;
  driver_name: string; status: string; total_weight: string; notes: string; stops: number;
};
export const deliveryRouteApi = {
  vehicles: () => listRequest<Vehicle>("/api/v1/vehicles"),
  createVehicle: (input: Record<string, unknown>) =>
    request<{ id: string }>("/api/v1/vehicles", { method: "POST", body: JSON.stringify(input) }),
  updateVehicle: (id: string, input: Record<string, unknown>) =>
    request<{ status: string }>(`/api/v1/vehicles/${id}`, { method: "PATCH", body: JSON.stringify(input) }),
  runs: (date = "") => listRequest<DeliveryRun>(`/api/v1/delivery-runs${date ? `?date=${date}` : ""}`),
  createRun: (input: Record<string, unknown>) =>
    request<{ id: string; run_number: string; total_weight: string }>("/api/v1/delivery-runs", {
      method: "POST", body: JSON.stringify(input),
    }),
  runAction: (id: string, action: "dispatch" | "complete" | "cancel") =>
    request<{ status: string }>(`/api/v1/delivery-runs/${id}/${action}`, { method: "POST", body: "{}" }),
};

export type CustomerComplaint = {
  id: string; complaint_number: string; customer_id: string; customer_name: string;
  sales_order_id: string; order_number: string; customer_return_id: string; return_number: string;
  complaint_date: string; category: string; severity: string; description: string;
  root_cause: string; corrective_action: string; status: string; owner_name: string;
  resolved_at: string | null; created_at: string;
};
export type CustomerQualityAnalytics = {
  from: string; to: string; complaints: number; open_complaints: number; returns: number;
  returned_quantity: string; dispositions: { restock: string; rework: string; scrap: string };
  by_category: { category: string; count: number }[];
  by_severity: { severity: string; count: number }[];
  top_customers: { customer_id: string; customer_name: string; count: number }[];
};
export const complaintApi = {
  list: (status = "") => listRequest<CustomerComplaint>(`/api/v1/customer-complaints${status ? `?status=${status}` : ""}`),
  create: (input: Record<string, unknown>) =>
    request<{ id: string; complaint_number: string }>("/api/v1/customer-complaints", { method: "POST", body: JSON.stringify(input) }),
  update: (id: string, input: Record<string, unknown>) =>
    request<{ status: string }>(`/api/v1/customer-complaints/${id}`, { method: "PATCH", body: JSON.stringify(input) }),
  analytics: (from: string, to: string) =>
    request<CustomerQualityAnalytics>(`/api/v1/reports/customer-quality?from=${from}&to=${to}`),
};

export type PurchaseApprovalRule = {
  id: string; name: string; min_amount: string; max_amount: string;
  min_approvals: number; active: boolean;
};
export type PurchaseApprovalStep = {
  id: string; step: number; status: string; decided_by: string; reason: string;
  decided_at: string | null;
};
export const purchaseApprovalApi = {
  rules: () => listRequest<PurchaseApprovalRule>("/api/v1/procurement/approval-rules"),
  saveRules: (rules: { name: string; min_amount: string; max_amount: string; min_approvals: number; active: boolean }[]) =>
    request<{ status: string }>("/api/v1/procurement/approval-rules", { method: "PUT", body: JSON.stringify({ rules }) }),
  steps: (poID: string) => listRequest<PurchaseApprovalStep>(`/api/v1/purchase-orders/${poID}/approvals`),
};

export type LandedCostAllocation = {
  goods_receipt_line_id: string; material_id: string; material_name: string;
  basis: string; allocated_cost: string;
};
export type LandedCostEntry = {
  id: string; entry_date: string; cost_type: string; amount: string;
  allocation_method: string; reference: string; notes: string; created_at: string;
  allocations: LandedCostAllocation[];
};
export const landedCostApi = {
  list: (grnID: string) => listRequest<LandedCostEntry>(`/api/v1/goods-receipts/${grnID}/landed-costs`),
  create: (grnID: string, input: Record<string, unknown>) =>
    request<{ id: string; amount: string }>(`/api/v1/goods-receipts/${grnID}/landed-costs`, {
      method: "POST", body: JSON.stringify(input),
    }),
  remove: (id: string) => request<void>(`/api/v1/landed-costs/${id}`, { method: "DELETE" }),
  report: (from: string, to: string) =>
    request<{ materials: { material_id: string; code: string; name: string; basis: string; landed_cost: string; entries: number }[]; total_landed_cost: string }>(
      `/api/v1/reports/landed-cost?from=${from}&to=${to}`),
};

export type StorageBin = {
  id: string; code: string; name: string; capacity_quantity: string; used_quantity: string;
  available_capacity: string; default_material_id: string; default_material_name: string;
};
export type BinStockRow = {
  bin_id: string; bin_code: string; bin_name: string; material_id: string;
  material_code: string; material_name: string; lot_id: string; lot_number: string; quantity: string;
};
export type PutAwaySuggestion = {
  bin_id: string; code: string; name: string; capacity_quantity: string;
  used_quantity: string; available_capacity: string; suggested_quantity: string; preferred: boolean;
};
export const binApi = {
  list: (warehouseID: string) => listRequest<StorageBin>(`/api/v1/warehouses/${warehouseID}/bins`),
  create: (warehouseID: string, input: Record<string, unknown>) =>
    request<{ id: string }>(`/api/v1/warehouses/${warehouseID}/bins`, { method: "POST", body: JSON.stringify(input) }),
  update: (warehouseID: string, binID: string, input: Record<string, unknown>) =>
    request<{ status: string }>(`/api/v1/warehouses/${warehouseID}/bins/${binID}`, { method: "PATCH", body: JSON.stringify(input) }),
  remove: (warehouseID: string, binID: string) =>
    request<void>(`/api/v1/warehouses/${warehouseID}/bins/${binID}`, { method: "DELETE" }),
  stock: (warehouseID: string) => listRequest<BinStockRow>(`/api/v1/warehouses/${warehouseID}/bin-stock`),
  suggestions: (warehouseID: string, materialID: string, quantity: string) =>
    request<{ bins: PutAwaySuggestion[]; fully_allocated: boolean }>(
      `/api/v1/warehouses/${warehouseID}/put-away/suggestions?material_id=${materialID}&quantity=${quantity}`),
  putAway: (warehouseID: string, input: Record<string, unknown>) =>
    request<{ status: string }>(`/api/v1/warehouses/${warehouseID}/put-away`, { method: "POST", body: JSON.stringify(input) }),
};


export type AQLPlan = {
  id: string; code: string; inspection_level: string; aql: string; lot_min: number;
  lot_max: number; sample_size: number; accept_number: number; reject_number: number;
};
export type InspectionMeasurement = {
  id: string; characteristic: string; unit: string; sample_number: number;
  measured_value: string; lower_limit: string; upper_limit: string; passed: boolean; notes: string;
};
export const aqlApi = {
  plans: () => listRequest<AQLPlan>("/api/v1/quality/aql-plans"),
  resolve: (lotSize: string) => request<AQLPlan & { lot_size: string }>(`/api/v1/quality/aql-plan?lot_size=${lotSize}`),
};

export type RFQ = {
  id: string; rfq_number: string; title: string; due_date: string; status: string;
  lines: number; quotes: number; awarded_quote_id: string; purchase_order_id: string; created_at: string;
};
export type RFQLine = {
  id: string; material_id: string; material_code: string; material_name: string;
  description: string; quantity: string; unit: string; target_price: string;
};
export type RFQQuote = {
  id: string; supplier_id: string; supplier_name: string; quote_date: string;
  valid_until: string; currency: string; lead_time_days: number; payment_terms: string;
  status: string; total: string;
};
export type RFQDetail = {
  id: string; rfq_number: string; title: string; due_date: string; status: string;
  notes: string; awarded_quote_id: string; purchase_order_id: string;
  lines: RFQLine[]; quotes: RFQQuote[];
};
export const rfqApi = {
  list: () => listRequest<RFQ>("/api/v1/rfqs"),
  create: (input: Record<string, unknown>) =>
    request<{ id: string; rfq_number: string }>("/api/v1/rfqs", { method: "POST", body: JSON.stringify(input) }),
  get: (id: string) => request<RFQDetail>(`/api/v1/rfqs/${id}`),
  quote: (id: string, input: Record<string, unknown>) =>
    request<{ id: string }>(`/api/v1/rfqs/${id}/quotes`, { method: "POST", body: JSON.stringify(input) }),
  comparison: (id: string) => request<{ lines: { rfq_line_id: string; best_unit_rate: string; rates: { supplier_name: string; unit_rate: string }[] }[] }>(`/api/v1/rfqs/${id}/comparison`),
  award: (id: string, quoteID: string) =>
    request<{ status: string }>(`/api/v1/rfqs/${id}/award`, { method: "POST", body: JSON.stringify({ quote_id: quoteID }) }),
};

export type InspectionPhoto = {
  id: string; attachment_id: string; filename: string; mime_type: string; caption: string;
  annotation: Record<string, unknown>; defect_id: string; download_url: string; created_at: string;
};
export type CAPAAction = {
  id: string; capa_number: string; title: string; source_type: string; inspection_id: string;
  defect_id: string; complaint_id: string; problem: string; root_cause: string;
  corrective_action: string; preventive_action: string; owner_name: string; due_date: string;
  status: string; effectiveness_notes: string; closed_at: string | null; created_at: string;
};
export const evidenceApi = {
  photos: (inspectionID: string) => listRequest<InspectionPhoto>(`/api/v1/qc/inspections/${inspectionID}/photos`),
  addPhoto: (inspectionID: string, input: Record<string, unknown>) =>
    request<{ id: string }>(`/api/v1/qc/inspections/${inspectionID}/photos`, { method: "POST", body: JSON.stringify(input) }),
  removePhoto: (id: string) => request<void>(`/api/v1/qc/inspection-photos/${id}`, { method: "DELETE" }),
  capa: (status = "") => listRequest<CAPAAction>(`/api/v1/quality/capa${status ? `?status=${status}` : ""}`),
  createCAPA: (input: Record<string, unknown>) =>
    request<{ id: string; capa_number: string }>("/api/v1/quality/capa", { method: "POST", body: JSON.stringify(input) }),
  updateCAPA: (id: string, input: Record<string, unknown>) =>
    request<{ status: string }>(`/api/v1/quality/capa/${id}`, { method: "PATCH", body: JSON.stringify(input) }),
};

export type LegalHold = {
  id: string; name: string; scope: string; entity_id: string; reason: string; matter_ref: string;
  status: string; placed_by: string; placed_at: string; released_by: string;
  released_at: string | null; release_notes: string;
};
export const legalHoldApi = {
  list: () => listRequest<LegalHold>("/api/v1/compliance/legal-holds"),
  create: (input: Record<string, unknown>) =>
    request<{ id: string }>("/api/v1/compliance/legal-holds", { method: "POST", body: JSON.stringify(input) }),
  release: (id: string, notes: string) =>
    request<{ status: string }>(`/api/v1/compliance/legal-holds/${id}/release`, { method: "POST", body: JSON.stringify({ notes }) }),
};

export type SubcontractBill = {
  id: string; outsourced_operation_id: string; work_order_number: string; supplier_id: string;
  supplier_name: string; bill_number: string; bill_date: string; invoice_quantity: string;
  invoice_amount: string; accepted_quantity: string; expected_amount: string;
  quantity_variance: string; amount_variance: string; status: string; notes: string; created_at: string;
};
export type SubcontractQuality = {
  supplier_id: string; code: string; name: string; jobs: number; sent_quantity: string;
  accepted_quantity: string; rejected_quantity: string; rejection_percent: string;
  charges: string; average_turnaround_days: string; bill_variance: string; disputed_bills: number;
};
export const subcontractApi = {
  operations: () => listRequest<OutsourcedOperation>("/api/v1/procurement/outsourced-operations"),
  bills: () => listRequest<SubcontractBill>("/api/v1/subcontract-bills"),
  createBill: (input: Record<string, unknown>) =>
    request<{ id: string }>("/api/v1/subcontract-bills", { method: "POST", body: JSON.stringify(input) }),
  reconcile: (id: string) =>
    request<{ status: string; expected_amount: string; amount_variance: string; quantity_variance: string }>(
      `/api/v1/subcontract-bills/${id}/reconcile`, { method: "POST", body: "{}" }),
  quality: (from: string, to: string) =>
    request<{ suppliers: SubcontractQuality[] }>(`/api/v1/reports/subcontract-quality?from=${from}&to=${to}`),
};

export type ProductionRisk = {
  summary: { overdue_orders: number; at_risk_orders: number; delayed_stages: number; bottlenecks: number };
  orders: { id: string; order_number: string; description: string; customer_name: string; status: string;
    planned_start: string; planned_end: string; days_left: number; target_quantity: string;
    completed_quantity: string; progress_percent: string; severity: string; reason: string }[];
  stages: { id: string; order_number: string; name: string; status: string; planned_end: string;
    days_late: number; planned_quantity: string; good_quantity: string; progress_percent: string;
    assigned_worker: string; severity: string }[];
  bottlenecks: { name: string; active_stages: number; wip_quantity: string; delayed_stages: number }[];
};
export const productionRiskApi = {
  get: () => request<ProductionRisk>("/api/v1/reports/production-at-risk"),
};

export type Skill = { id: string; code: string; name: string };
export type WorkerSkill = { skill_id: string; code: string; name: string; proficiency: string; certified_on: string; years_experience: string };
export type TrainingRecord = {
  id: string; title: string; provider: string; training_date: string; expiry_date: string;
  status: string; certificate_attachment_id: string | null; notes: string; created_at: string;
};
export const skillApi = {
  list: () => listRequest<Skill>("/api/v1/skills"),
  create: (input: { code: string; name: string }) =>
    request<{ id: string }>("/api/v1/skills", { method: "POST", body: JSON.stringify(input) }),
  workerSkills: (workerID: string) => listRequest<WorkerSkill>(`/api/v1/workers/${workerID}/skills`),
  setWorkerSkills: (workerID: string, skills: Record<string, unknown>[]) =>
    request<{ status: string }>(`/api/v1/workers/${workerID}/skills`, { method: "PUT", body: JSON.stringify({ skills }) }),
  training: (workerID: string) => listRequest<TrainingRecord>(`/api/v1/workers/${workerID}/training`),
  addTraining: (workerID: string, input: Record<string, unknown>) =>
    request<{ id: string }>(`/api/v1/workers/${workerID}/training`, { method: "POST", body: JSON.stringify(input) }),
};

export type WorkerAttendanceRow = {
  attendance_date: string; shift: string; status: string; hours: string; overtime_hours: string; notes: string;
};
export type WorkerPayslip = {
  id: string; run_id: string; period_start: string; period_end: string; status: string;
  amount: string; base_amount: string; bonus: string; deductions: string; advance_recovery: string;
  arrears: string; paid_days: string; hours: string; overtime_hours: string; notes: string;
};

export type GanttStage = {
  id: string; order_number: string; description: string; priority: string;
  stage_name: string; sequence: number; status: string; planned_start: string;
  planned_end: string; planned_quantity: string; good_quantity: string;
  worker: string; work_center: string; work_center_id: string;
};
export const productionGanttApi = {
  get: (from: string, to: string) =>
    request<{ from: string; to: string; stages: GanttStage[]; conflicts: number }>(
      `/api/v1/production/gantt?from=${from}&to=${to}`),
  schedule: (id: string, plannedStart: string, plannedEnd: string, force = false) =>
    request<{ planned_start: string; planned_end: string }>(`/api/v1/work-order-stages/${id}/schedule`, {
      method: "PATCH", body: JSON.stringify({ planned_start: plannedStart, planned_end: plannedEnd, force }),
    }),
};


export type OrderApprovalRule = { id: string; name: string; min_amount: string; max_amount: string; active: boolean };
export const orderApprovalApi = {
  rules: () => listRequest<OrderApprovalRule>("/api/v1/settings/order-approval-rules"),
  saveRules: (rules: { name: string; min_amount: string; max_amount: string; active: boolean }[]) =>
    request<{ status: string }>("/api/v1/settings/order-approval-rules", { method: "PUT", body: JSON.stringify({ rules }) }),
  decide: (id: string, decision: "approve" | "reject", notes = "") =>
    request<{ approval_status: string }>(`/api/v1/orders/${id}/approval`, { method: "POST", body: JSON.stringify({ decision, notes }) }),
};

export type UnitConversion = {
  id: string; from_unit_id: string; from_code: string; from_name: string;
  to_unit_id: string; to_code: string; to_name: string; factor: string;
};
export const unitConversionApi = {
  list: () => listRequest<UnitConversion>("/api/v1/units/conversions"),
  save: (input: { from_unit_id: string; to_unit_id: string; factor: string }) =>
    request<{ id: string }>("/api/v1/units/conversions", { method: "POST", body: JSON.stringify(input) }),
  remove: (id: string) => request<void>(`/api/v1/units/conversions/${id}`, { method: "DELETE" }),
  convert: (from: string, to: string, quantity: string) =>
    request<{ converted: string; factor: string }>(`/api/v1/units/convert?from=${from}&to=${to}&quantity=${quantity}`),
};

export type SampleRevision = {
  id: string; revision_number: number; notes?: string; status: string;
  submitted_at?: string; reviewer_notes?: string; decided_at?: string; created_at: string;
};
export type Sample = {
  id: string; sample_number: string; customer_id?: string; customer_name?: string;
  style_name: string; description?: string; status: string; current_revision: number;
  requested_date: string; due_date?: string; approved_at?: string; rejection_reason?: string;
  created_at: string; updated_at: string; version: number;
};
export const samplesApi = {
  list: (status = "", q = "") => listRequest<Sample>(`/api/v1/samples?status=${encodeURIComponent(status)}&q=${encodeURIComponent(q)}`),
  create: (input: { customer_id?: string; style_name: string; description?: string; requested_date?: string; due_date?: string }) =>
    request<Sample>("/api/v1/samples", { method: "POST", body: JSON.stringify(input) }),
  get: (id: string) => request<{ sample: Sample; revisions: SampleRevision[] }>(`/api/v1/samples/${id}`),
  addRevision: (id: string, notes: string) =>
    request<{ revision_number: number }>(`/api/v1/samples/${id}/revisions`, { method: "POST", body: JSON.stringify({ notes }) }),
  submit: (id: string) => request<{ status: string; revision_number: number }>(`/api/v1/samples/${id}/submit`, { method: "POST", body: "{}" }),
  decide: (id: string, decision: "approve" | "reject", notes = "") =>
    request<{ status: string; revision_number: number }>(`/api/v1/samples/${id}/decision`, {
      method: "POST", body: JSON.stringify({ decision, notes }),
    }),
};


export type DiscountScheme = {
  id: string; code: string; name: string; discount_type: "percent" | "fixed";
  discount_value: string; min_subtotal: string; active: boolean;
};
export const discountSchemeApi = {
  list: () => listRequest<DiscountScheme>("/api/v1/settings/discount-schemes"),
  save: (input: { code: string; name: string; discount_type: string; discount_value: string; min_subtotal: string; active: boolean }) =>
    request<{ id: string; code: string }>("/api/v1/settings/discount-schemes", {
      method: "POST", body: JSON.stringify(input),
    }),
  remove: (id: string) => request<void>(`/api/v1/settings/discount-schemes/${id}`, { method: "DELETE" }),
};

export type Contractor = {
  id: string; code: string; name: string; phone?: string; specialty?: string;
  rate_type: "per_piece" | "per_hour" | "per_day" | "fixed";
  rate: string; status: string; notes?: string;
};
export type ContractorOutput = {
  id: string; contractor_id: string; contractor_name: string; work_order_id?: string;
  operation: string; output_date: string; quantity: string; rejected_quantity: string;
  hours: string; rate: string; amount: string; status: string; settlement_id?: string;
  notes?: string; created_at: string; approved_at?: string;
};
export type ContractorSettlement = {
  id: string; settlement_number: string; contractor_id: string; contractor_name: string;
  period_start: string; period_end: string; output_amount: string; deductions: string;
  net_amount: string; status: string; notes?: string; created_at: string;
  approved_at?: string; paid_at?: string;
};
export const contractorApi = {
  list: (status = "") => listRequest<Contractor>(`/api/v1/contractors?status=${encodeURIComponent(status)}`),
  create: (input: { name: string; phone?: string; specialty?: string; rate_type: string; rate: string; notes?: string }) =>
    request<Contractor>("/api/v1/contractors", { method: "POST", body: JSON.stringify(input) }),
  outputs: (contractorID = "", status = "") =>
    listRequest<ContractorOutput>(`/api/v1/contractor-outputs?contractor_id=${encodeURIComponent(contractorID)}&status=${encodeURIComponent(status)}`),
  createOutput: (input: { contractor_id: string; operation: string; output_date: string; quantity: string; rejected_quantity?: string; hours?: string; rate?: string; notes?: string }) =>
    request<ContractorOutput>("/api/v1/contractor-outputs", { method: "POST", body: JSON.stringify(input) }),
  approveOutput: (id: string) =>
    request<ContractorOutput>(`/api/v1/contractor-outputs/${id}/approve`, { method: "POST", body: "{}" }),
  settlements: (contractorID = "") =>
    listRequest<ContractorSettlement>(`/api/v1/contractor-settlements?contractor_id=${encodeURIComponent(contractorID)}`),
  createSettlement: (input: { contractor_id: string; period_start: string; period_end: string; deductions: string; notes?: string }) =>
    request<{ settlement: ContractorSettlement }>("/api/v1/contractor-settlements", { method: "POST", body: JSON.stringify(input) }),
  act: (id: string, action: "approve" | "pay") =>
    request<{ settlement: ContractorSettlement }>(`/api/v1/contractor-settlements/${id}/action`, {
      method: "POST", body: JSON.stringify({ action }),
    }),
};

export type TenantHealthRow = {
  tenant_id: string; slug: string; name: string; status: string; created_at: string;
  subscription_status: string; trial_end?: string; period_end?: string;
  onboarding_status: string; last_activity_at: string; days_inactive: number;
  active_users: number; customers: number; orders: number; invoices: number;
  orders_30d: number; gmv_30d: string; score: number;
  band: "healthy" | "watch" | "at_risk" | "critical";
  components: Record<string, number>;
};
export type TenantHealthSummary = {
  total: number; healthy: number; watch: number; at_risk: number;
  critical: number; inactive: number; avg_score: number;
};
export type TenantHealthResponse = { summary: TenantHealthSummary; tenants: TenantHealthRow[] };
export type TenantFunnelStage = { stage: string; count: number; percent_of_total: number };
export type TenantFunnel = { total: number; stages: TenantFunnelStage[] };

export type UsageMetric = {
  key: string; label: string; used: number; unit: string;
  limit?: number; enforcement: string; percent: number;
};
export type UsageResponse = { storage_gb: string; metrics: UsageMetric[] };

export type MachineTelemetryOverviewRow = {
  machine_id: string; machine_code: string; name: string; machine_status: string;
  telemetry_state: "running" | "idle" | "offline" | "breakdown" | "maintenance" | "no_data";
  last_value?: string; last_unit?: string; last_reading_at?: string;
  readings_24h: number; avg_24h?: string; min_24h?: string; max_24h?: string;
  idle_after_minutes: number;
};
export type MachineTelemetryReading = {
  id: string; value?: string; unit?: string; status?: string; recorded_at: string;
};
export type MachineTelemetryDaily = {
  day: string; readings: number; running_readings: number; idle_readings: number;
  breakdown_readings: number; avg_value?: string; min_value?: string; max_value?: string;
  last_value?: string; last_unit?: string;
};
export type MachineTelemetryRule = {
  machine_id: string; min_value?: string; max_value?: string;
  idle_after_minutes: number; enabled: boolean;
};
export type MachineTelemetryDetail = {
  machine: { id: string; code: string; name: string; status: string };
  rule: MachineTelemetryRule;
  summary: { readings: number; avg: string; min: string; max: string };
  readings: MachineTelemetryReading[];
  daily: MachineTelemetryDaily[];
  range: { from: string; to: string };
};
export const machineTelemetryApi = {
  overview: () => listRequest<MachineTelemetryOverviewRow>("/api/v1/machines/telemetry"),
  detail: (id: string) => request<MachineTelemetryDetail>(`/api/v1/machines/${id}/telemetry`),
  saveRule: (id: string, input: { min_value: string; max_value: string; idle_after_minutes: number; enabled: boolean }) =>
    request<{ status: string }>(`/api/v1/machines/${id}/telemetry-rule`, {
      method: "PUT", body: JSON.stringify(input),
    }),
};

export type Partner = {
  id: string; code: string; name: string; contact_name?: string; email?: string;
  partner_type: "reseller" | "affiliate"; commission_type: "percent" | "fixed";
  commission_value: string; status: string; notes?: string;
  tenants: number; pending_commission: string;
};
export type PartnerCommission = {
  id: string; partner_id: string; partner_name: string; tenant_id: string; tenant_name: string;
  subscription_invoice_id: string; invoice_number: string; base_amount: string;
  commission_amount: string; currency: string; status: string; earned_at: string;
  settlement_id?: string; approved_at?: string; paid_at?: string;
};
export type PartnerSettlement = {
  id: string; settlement_number: string; partner_id: string; partner_name: string;
  period_start: string; period_end: string; commission_total: string; currency: string;
  status: string; notes?: string; approved_at?: string; paid_at?: string; created_at: string;
};
export type PartnerDetail = {
  partner: Partner;
  referrals: { tenant_id: string; tenant_name: string; slug: string; referral_code: string; attributed_at: string }[];
  commissions: PartnerCommission[];
  settlements: PartnerSettlement[];
};
export const partnerApi = {
  list: () => listRequest<Partner>("/api/v1/platform/partners"),
  create: (input: { code: string; name: string; contact_name?: string; email?: string; partner_type: string; commission_type: string; commission_value: string; notes?: string }) =>
    request<{ id: string; code: string; referral_link: string }>("/api/v1/platform/partners", {
      method: "POST", body: JSON.stringify(input),
    }),
  get: (id: string) => request<PartnerDetail>(`/api/v1/platform/partners/${id}`),
  accrue: () => request<{ created: number }>("/api/v1/platform/partner-commissions/accrue", { method: "POST", body: "{}" }),
  settlements: (partnerID = "") => listRequest<PartnerSettlement>(`/api/v1/platform/partner-settlements?partner_id=${encodeURIComponent(partnerID)}`),
  createSettlement: (input: { partner_id: string; period_start: string; period_end: string; notes?: string }) =>
    request<{ settlement: PartnerSettlement }>("/api/v1/platform/partner-settlements", {
      method: "POST", body: JSON.stringify(input),
    }),
  act: (id: string, action: "approve" | "pay") =>
    request<{ settlement: PartnerSettlement }>(`/api/v1/platform/partner-settlements/${id}/action`, {
      method: "POST", body: JSON.stringify({ action }),
    }),
};

export type TenantDomain = {
  id: string; domain: string; purpose: string; verification_token: string;
  status: string; ssl_status: string; last_checked_at?: string; verified_at?: string;
  record_name: string; expected_value: string;
};
export type SenderIdentity = {
  configured: boolean; from_name?: string; from_email?: string; reply_to?: string;
  status: string; verification_token?: string; last_checked_at?: string; verified_at?: string;
  record_name?: string; expected_value?: string; spf_record?: string;
};
export const domainApi = {
  list: () => listRequest<TenantDomain>("/api/v1/settings/domains"),
  create: (input: { domain: string; purpose: string }) =>
    request<{ id: string; record_name: string; expected_value: string }>("/api/v1/settings/domains", {
      method: "POST", body: JSON.stringify(input),
    }),
  verify: (id: string) => request<{ status: string; record_name: string; expected_value: string }>(
    `/api/v1/settings/domains/${id}/verify`, { method: "POST", body: "{}" }),
  remove: (id: string) => request<void>(`/api/v1/settings/domains/${id}`, { method: "DELETE" }),
  senderIdentity: () => request<SenderIdentity>("/api/v1/settings/sender-identity"),
  saveSenderIdentity: (input: { from_name: string; from_email: string; reply_to: string }) =>
    request<{ status: string; record_name: string; expected_value: string }>("/api/v1/settings/sender-identity", {
      method: "PUT", body: JSON.stringify(input),
    }),
  verifySenderIdentity: () => request<{ status: string; record_name: string; expected_value: string }>(
    "/api/v1/settings/sender-identity/verify", { method: "POST", body: "{}" }),
};

export type PortalCartLine = {
  id: string; product_id?: string; description: string; quantity: string;
  unit: string; unit_price: string; tax_rate: string; sort_order: number;
};
export type PortalCart = {
  id: string; tenant_id: string; supplier_name: string; name: string; currency: string;
  status: string; notes?: string; line_count: number; subtotal: string;
  updated_at: string; lines?: PortalCartLine[];
};
export type PortalCartInput = {
  account_id?: string; name?: string; notes?: string;
  lines?: { product_id?: string; description: string; quantity: string; unit?: string; unit_price?: string; tax_rate?: string }[];
};

// ---------------------------------------------------------------------------
// Sales & CRM (Super Admin)
// ---------------------------------------------------------------------------
export type CRMRecord = Record<string, any>;

export const crmApi = {
  overview: (query = "") => request<CRMRecord>(`/api/v1/platform/crm/overview?${query}`),
  filterOptions: () => request<CRMRecord>("/api/v1/platform/crm/filter-options"),
  auditLogs: () => listRequest<CRMRecord>("/api/v1/platform/crm/audit-logs"),
  settings: () => request<CRMRecord>("/api/v1/platform/crm/settings"),
  updateSettings: (input: CRMRecord) =>
    request<CRMRecord>("/api/v1/platform/crm/settings", { method: "PUT", body: JSON.stringify(input) }),
  updateWeights: (weights: CRMRecord[]) =>
    request<CRMRecord[]>("/api/v1/platform/crm/scoring-weights", { method: "PUT", body: JSON.stringify({ weights }) }),
  createStage: (input: CRMRecord) =>
    request<CRMRecord>("/api/v1/platform/crm/pipeline-stages", { method: "POST", body: JSON.stringify(input) }),
  updateStage: (code: string, input: CRMRecord) =>
    request<CRMRecord>(`/api/v1/platform/crm/pipeline-stages/${encodeURIComponent(code)}`, { method: "PATCH", body: JSON.stringify(input) }),

  imports: () => listRequest<CRMRecord>("/api/v1/platform/crm/imports"),
  importDetail: (id: string) => request<CRMRecord>(`/api/v1/platform/crm/imports/${id}`),
  uploadImport: (file: File) => {
    const form = new FormData();
    form.append("file", file);
    return request<CRMRecord>("/api/v1/platform/crm/imports", { method: "POST", body: form });
  },
  mapImport: (id: string, input: CRMRecord) =>
    request<CRMRecord>(`/api/v1/platform/crm/imports/${id}/mapping`, { method: "PATCH", body: JSON.stringify(input) }),
  confirmImport: (id: string, input: CRMRecord) =>
    request<CRMRecord>(`/api/v1/platform/crm/imports/${id}/confirm`, { method: "POST", body: JSON.stringify(input) }),
  cancelImport: (id: string) =>
    request<CRMRecord>(`/api/v1/platform/crm/imports/${id}/cancel`, { method: "POST", body: "{}" }),

  leads: (query = "") => listRequest<CRMRecord>(`/api/v1/platform/crm/leads?${query}`),
  lead: (id: string) => request<CRMRecord>(`/api/v1/platform/crm/leads/${id}`),
  createLead: (input: CRMRecord) =>
    request<CRMRecord>("/api/v1/platform/crm/leads", { method: "POST", body: JSON.stringify(input) }),
  updateLead: (id: string, input: CRMRecord) =>
    request<CRMRecord>(`/api/v1/platform/crm/leads/${id}`, { method: "PATCH", body: JSON.stringify(input) }),
  changeLeadStatus: (id: string, status_code: string, reason = "") =>
    request<CRMRecord>(`/api/v1/platform/crm/leads/${id}/status`, { method: "POST", body: JSON.stringify({ status_code, reason }) }),
  addLeadActivity: (id: string, input: CRMRecord) =>
    request<CRMRecord>(`/api/v1/platform/crm/leads/${id}/activities`, { method: "POST", body: JSON.stringify(input) }),
  scoreLead: (id: string, input: CRMRecord) =>
    request<CRMRecord>(`/api/v1/platform/crm/leads/${id}/score`, { method: "POST", body: JSON.stringify(input) }),
  replyLead: (id: string, notes = "") =>
    request<CRMRecord>(`/api/v1/platform/crm/leads/${id}/reply`, { method: "POST", body: JSON.stringify({ notes }) }),
  leadSequence: (id: string, action: "pause" | "resume", reason = "") =>
    request<CRMRecord>(`/api/v1/platform/crm/leads/${id}/sequence`, { method: "POST", body: JSON.stringify({ action, reason }) }),
  convertLead: (id: string, input: CRMRecord) =>
    request<CRMRecord>(`/api/v1/platform/crm/leads/${id}/convert`, { method: "POST", body: JSON.stringify(input) }),
  updateConversion: (id: string, input: CRMRecord) =>
    request<CRMRecord>(`/api/v1/platform/crm/leads/${id}/conversion`, { method: "PUT", body: JSON.stringify(input) }),
  addLeadFeature: (id: string, input: CRMRecord) =>
    request<CRMRecord>(`/api/v1/platform/crm/leads/${id}/feature-requests`, { method: "POST", body: JSON.stringify(input) }),
  removeLeadFeature: (id: string, linkID: string) =>
    request<CRMRecord>(`/api/v1/platform/crm/leads/${id}/feature-requests/${linkID}`, { method: "DELETE" }),

  companies: (q = "") => listRequest<CRMRecord>(`/api/v1/platform/crm/companies?q=${encodeURIComponent(q)}`),
  company: (id: string) => request<CRMRecord>(`/api/v1/platform/crm/companies/${id}`),

  followUps: (query = "") => listRequest<CRMRecord>(`/api/v1/platform/crm/follow-ups?${query}`),
  createFollowUp: (input: CRMRecord) =>
    request<CRMRecord>("/api/v1/platform/crm/follow-ups", { method: "POST", body: JSON.stringify(input) }),
  updateFollowUp: (id: string, input: CRMRecord) =>
    request<CRMRecord>(`/api/v1/platform/crm/follow-ups/${id}`, { method: "PATCH", body: JSON.stringify(input) }),
  completeFollowUp: (id: string, outcome = "") =>
    request<CRMRecord>(`/api/v1/platform/crm/follow-ups/${id}/complete`, { method: "POST", body: JSON.stringify({ outcome }) }),

  meetings: (query = "") => listRequest<CRMRecord>(`/api/v1/platform/crm/meetings?${query}`),
  createMeeting: (input: CRMRecord) =>
    request<CRMRecord>("/api/v1/platform/crm/meetings", { method: "POST", body: JSON.stringify(input) }),
  updateMeeting: (id: string, input: CRMRecord) =>
    request<CRMRecord>(`/api/v1/platform/crm/meetings/${id}`, { method: "PATCH", body: JSON.stringify(input) }),
  completeMeeting: (id: string, input: CRMRecord) =>
    request<CRMRecord>(`/api/v1/platform/crm/meetings/${id}/complete`, { method: "POST", body: JSON.stringify(input) }),

  offers: (query = "") => listRequest<CRMRecord>(`/api/v1/platform/crm/offers?${query}`),
  createOffer: (input: CRMRecord) =>
    request<CRMRecord>("/api/v1/platform/crm/offers", { method: "POST", body: JSON.stringify(input) }),
  updateOffer: (id: string, input: CRMRecord) =>
    request<CRMRecord>(`/api/v1/platform/crm/offers/${id}`, { method: "PATCH", body: JSON.stringify(input) }),
  setOfferStatus: (id: string, status: string, reason = "") =>
    request<CRMRecord>(`/api/v1/platform/crm/offers/${id}/status`, { method: "POST", body: JSON.stringify({ status, reason }) }),

  featureRequests: (query = "") => listRequest<CRMRecord>(`/api/v1/platform/crm/feature-requests?${query}`),
  createFeatureRequest: (input: CRMRecord) =>
    request<CRMRecord>("/api/v1/platform/crm/feature-requests", { method: "POST", body: JSON.stringify(input) }),
  updateFeatureRequest: (id: string, input: CRMRecord) =>
    request<CRMRecord>(`/api/v1/platform/crm/feature-requests/${id}`, { method: "PATCH", body: JSON.stringify(input) }),

  emailTemplates: () => listRequest<CRMRecord>("/api/v1/platform/crm/email-templates"),
  createEmailTemplate: (input: CRMRecord) =>
    request<CRMRecord>("/api/v1/platform/crm/email-templates", { method: "POST", body: JSON.stringify(input) }),
  updateEmailTemplate: (id: string, input: CRMRecord) =>
    request<CRMRecord>(`/api/v1/platform/crm/email-templates/${id}`, { method: "PATCH", body: JSON.stringify(input) }),
  deleteEmailTemplate: (id: string) =>
    request<void>(`/api/v1/platform/crm/email-templates/${id}`, { method: "DELETE" }),
  previewEmailTemplate: (id: string, input: CRMRecord) =>
    request<CRMRecord>(`/api/v1/platform/crm/email-templates/${id}/preview`, { method: "POST", body: JSON.stringify(input) }),
  testEmailTemplate: (id: string, input: CRMRecord) =>
    request<CRMRecord>(`/api/v1/platform/crm/email-templates/${id}/test`, { method: "POST", body: JSON.stringify(input) }),

  campaigns: () => listRequest<CRMRecord>("/api/v1/platform/crm/campaigns"),
  campaign: (id: string) => request<CRMRecord>(`/api/v1/platform/crm/campaigns/${id}`),
  createCampaign: (input: CRMRecord) =>
    request<CRMRecord>("/api/v1/platform/crm/campaigns", { method: "POST", body: JSON.stringify(input) }),
  updateCampaign: (id: string, input: CRMRecord) =>
    request<CRMRecord>(`/api/v1/platform/crm/campaigns/${id}`, { method: "PATCH", body: JSON.stringify(input) }),
  campaignAction: (id: string, action: "activate" | "pause" | "cancel", reason = "") =>
    request<CRMRecord>(`/api/v1/platform/crm/campaigns/${id}/${action}`, { method: "POST", body: JSON.stringify({ reason }) }),
  emailLogs: (query = "") => listRequest<CRMRecord>(`/api/v1/platform/crm/email-logs?${query}`),
  bounceEmailLog: (id: string, reason = "") =>
    request<CRMRecord>(`/api/v1/platform/crm/email-logs/${id}/bounce`, { method: "POST", body: JSON.stringify({ reason }) }),
  markEmailDelivered: (id: string) =>
    request<CRMRecord>(`/api/v1/platform/crm/email-logs/${id}/delivered`, { method: "POST", body: "{}" }),
  suppressions: () => request<CRMRecord>("/api/v1/platform/crm/suppressions"),
  createSuppression: (input: CRMRecord) =>
    request<CRMRecord>("/api/v1/platform/crm/suppressions", { method: "POST", body: JSON.stringify(input) }),
  deleteSuppression: (id: string) =>
    request<void>(`/api/v1/platform/crm/suppressions/${id}`, { method: "DELETE" }),
  exportLeads: (query: string) => {
    const params = new URLSearchParams(query);
    const format = params.get("format") === "xlsx" ? "xlsx" : "csv";
    params.delete("format");
    return downloadFile(`/api/v1/platform/crm/reports/export?format=${format}${query ? "&" + params.toString() : ""}`, `sewio-crm-leads.${format}`);
  },

  // Kit 2: engagement tracking, coupons, attribution, analytics
  couponCampaigns: () => listRequest<CRMRecord>("/api/v1/platform/crm/coupon-campaigns"),
  couponCampaign: (id: string) => request<CRMRecord>(`/api/v1/platform/crm/coupon-campaigns/${id}`),
  createCouponCampaign: (input: CRMRecord) =>
    request<CRMRecord>("/api/v1/platform/crm/coupon-campaigns", { method: "POST", body: JSON.stringify(input) }),
  updateCouponCampaign: (id: string, input: CRMRecord) =>
    request<CRMRecord>(`/api/v1/platform/crm/coupon-campaigns/${id}`, { method: "PATCH", body: JSON.stringify(input) }),
  generateCoupons: (id: string, input: CRMRecord) =>
    request<CRMRecord>(`/api/v1/platform/crm/coupon-campaigns/${id}/generate`, { method: "POST", body: JSON.stringify(input) }),
  coupons: (query = "") => listRequest<CRMRecord>(`/api/v1/platform/crm/coupons?${query}`),
  updateCoupon: (id: string, input: CRMRecord) =>
    request<CRMRecord>(`/api/v1/platform/crm/coupons/${id}`, { method: "PATCH", body: JSON.stringify(input) }),
  couponRedemptions: (query = "") => listRequest<CRMRecord>(`/api/v1/platform/crm/coupon-redemptions?${query}`),
  validatePublicCoupon: (input: CRMRecord) =>
    request<CRMRecord>("/api/v1/public/crm/coupons/validate", { method: "POST", body: JSON.stringify(input) }),
  attributions: (query = "") => listRequest<CRMRecord>(`/api/v1/platform/crm/attributions?${query}`),
  reconcileAttribution: (id: string, input: CRMRecord) =>
    request<CRMRecord>(`/api/v1/platform/crm/attributions/${id}/reconcile`, { method: "POST", body: JSON.stringify(input) }),
  campaignAnalytics: (query = "") => request<CRMRecord>(`/api/v1/platform/crm/analytics/campaigns?${query}`),
  engagementWeights: () => listRequest<CRMRecord>("/api/v1/platform/crm/engagement-weights"),
  updateEngagementWeights: (weights: CRMRecord[]) =>
    request<CRMRecord[]>("/api/v1/platform/crm/engagement-weights", { method: "PUT", body: JSON.stringify({ weights }) }),
  crmNotifications: () => listRequest<CRMRecord>("/api/v1/platform/crm/notifications"),
};

export async function crmLeadImportUpload(file: File) {
  return crmApi.uploadImport(file);
}
export type NotificationAdminRecord = Record<string, any>;

export const notificationManagementApi = {
  overview: () => request<NotificationAdminRecord>("/api/v1/platform/notifications/overview"),
  events: () => listRequest<NotificationAdminRecord>("/api/v1/platform/notifications/events"),
  createEvent: (input: NotificationAdminRecord) =>
    request<NotificationAdminRecord>("/api/v1/platform/notifications/events", { method: "POST", body: JSON.stringify(input) }),
  updateEvent: (key: string, input: NotificationAdminRecord) =>
    request<NotificationAdminRecord>(`/api/v1/platform/notifications/events/${encodeURIComponent(key)}`, { method: "PATCH", body: JSON.stringify(input) }),
  templates: () => listRequest<NotificationAdminRecord>("/api/v1/platform/notifications/templates"),
  createTemplate: (input: NotificationAdminRecord) =>
    request<NotificationAdminRecord>("/api/v1/platform/notifications/templates", { method: "POST", body: JSON.stringify(input) }),
  template: (id: string) => request<NotificationAdminRecord>(`/api/v1/platform/notifications/templates/${id}`),
  updateTemplate: (id: string, input: NotificationAdminRecord) =>
    request<NotificationAdminRecord>(`/api/v1/platform/notifications/templates/${id}`, { method: "PATCH", body: JSON.stringify(input) }),
  duplicateTemplate: (id: string, input: NotificationAdminRecord = {}) =>
    request<NotificationAdminRecord>(`/api/v1/platform/notifications/templates/${id}/duplicate`, { method: "POST", body: JSON.stringify(input) }),
  activateTemplate: (id: string) =>
    request<NotificationAdminRecord>(`/api/v1/platform/notifications/templates/${id}/activate`, { method: "POST", body: "{}" }),
  previewTemplate: (id: string, input: NotificationAdminRecord = {}) =>
    request<NotificationAdminRecord>(`/api/v1/platform/notifications/templates/${id}/preview`, { method: "POST", body: JSON.stringify(input) }),
  testTemplate: (id: string, input: NotificationAdminRecord) =>
    request<NotificationAdminRecord>(`/api/v1/platform/notifications/templates/${id}/test`, { method: "POST", body: JSON.stringify(input) }),
  templateVersions: (id: string) => listRequest<NotificationAdminRecord>(`/api/v1/platform/notifications/templates/${id}/versions`),
  templateChanges: (query = "") => listRequest<NotificationAdminRecord>(`/api/v1/platform/notifications/template-changes${query ? `?${query}` : ""}`),
  approveTemplateChange: (id: string, input: NotificationAdminRecord = {}) =>
    request<NotificationAdminRecord>(`/api/v1/platform/notifications/template-changes/${id}/approve`, { method: "POST", body: JSON.stringify(input) }),
  rejectTemplateChange: (id: string, input: NotificationAdminRecord = {}) =>
    request<NotificationAdminRecord>(`/api/v1/platform/notifications/template-changes/${id}/reject`, { method: "POST", body: JSON.stringify(input) }),
  settings: () => request<NotificationAdminRecord>("/api/v1/platform/notifications/settings"),
  saveSettings: (input: NotificationAdminRecord) =>
    request<NotificationAdminRecord>("/api/v1/platform/notifications/settings", { method: "PUT", body: JSON.stringify(input) }),
  testProvider: (to: string) =>
    request<NotificationAdminRecord>("/api/v1/platform/notifications/provider/test", { method: "POST", body: JSON.stringify({ to }) }),
  deliveries: (query = "") => listRequest<NotificationAdminRecord>(`/api/v1/platform/notifications/deliveries${query ? `?${query}` : ""}`),
  retryDelivery: (id: string) =>
    request<NotificationAdminRecord>(`/api/v1/platform/notifications/deliveries/${id}/retry`, { method: "POST", body: "{}" }),
  organizations: () => listRequest<NotificationAdminRecord>("/api/v1/platform/notifications/organizations"),
  organizationDetail: (id: string) => request<NotificationAdminRecord>(`/api/v1/platform/notifications/organizations/${id}`),
  analytics: () => request<NotificationAdminRecord>("/api/v1/platform/notifications/analytics"),
  audit: (query = "") => listRequest<NotificationAdminRecord>(`/api/v1/platform/notifications/audit${query ? `?${query}` : ""}`),
  suppressions: () => listRequest<NotificationAdminRecord>("/api/v1/platform/notifications/suppressions"),
  createSuppression: (input: NotificationAdminRecord) =>
    request<NotificationAdminRecord>("/api/v1/platform/notifications/suppressions", { method: "POST", body: JSON.stringify(input) }),
  deleteSuppression: (id: string) =>
    request<void>(`/api/v1/platform/notifications/suppressions/${id}`, { method: "DELETE" }),
};

export const organizationNotificationApi = {
  get: () => request<NotificationAdminRecord>("/api/v1/settings/notifications"),
  updateEvent: (key: string, input: NotificationAdminRecord) =>
    request<NotificationAdminRecord>(`/api/v1/settings/notifications/events/${encodeURIComponent(key)}`, { method: "PUT", body: JSON.stringify(input) }),
  updateCustomer: (key: string, input: NotificationAdminRecord) =>
    request<NotificationAdminRecord>(`/api/v1/settings/notifications/customer/${encodeURIComponent(key)}`, { method: "PUT", body: JSON.stringify(input) }),
  updateTemplate: (key: string, input: NotificationAdminRecord) =>
    request<NotificationAdminRecord>(`/api/v1/settings/notifications/events/${encodeURIComponent(key)}/template`, { method: "PUT", body: JSON.stringify(input) }),
  resetTemplate: (key: string) =>
    request<NotificationAdminRecord>(`/api/v1/settings/notifications/events/${encodeURIComponent(key)}/template`, { method: "DELETE" }),
  preview: (key: string, input: NotificationAdminRecord = {}) =>
    request<NotificationAdminRecord>(`/api/v1/settings/notifications/preview/${encodeURIComponent(key)}`, { method: "POST", body: JSON.stringify(input) }),
  history: (query = "") => listRequest<NotificationAdminRecord>(`/api/v1/settings/notifications/history${query ? `?${query}` : ""}`),
  retryHistory: (id: string) =>
    request<NotificationAdminRecord>(`/api/v1/settings/notifications/history/${id}/retry`, { method: "POST", body: "{}" }),
};
