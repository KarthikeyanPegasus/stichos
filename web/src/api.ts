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
  platform_admin?: boolean;
  expires_at: string;
};

export type AuthResponse = {
  session_token: string;
  expires_at: string;
  user: User;
  active_tenant?: Tenant;
  membership?: Membership;
  memberships: Membership[];
  permissions: string[];
};

export type PublicConfig = {
  google_sso_enabled: boolean;
  allow_signup: boolean;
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

async function request<T>(path: string, init: RequestInit = {}): Promise<{ data: T; meta?: Record<string, unknown> }> {
  const headers = new Headers(init.headers);
  if (init.body && !headers.has("Content-Type")) headers.set("Content-Type", "application/json");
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

/** Collection endpoints serialize an empty Go slice as null; normalize to an array. */
async function listRequest<T>(path: string, init: RequestInit = {}): Promise<{ data: T[]; meta?: Record<string, unknown> }> {
  const response = await request<T[]>(path, init);
  return { ...response, data: response.data ?? [] };
}

export const api = {
  config: () => request<PublicConfig>("/api/v1/auth/config"),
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
  register: (input: { email: string; password: string; display_name: string; business_name: string }) =>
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
  description: string;
  quantity: string;
  unit: string;
  unit_rate: string;
  tax_rate: string;
  line_subtotal: string;
  tax_amount: string;
  line_total: string;
  delivered_quantity: string;
};

export type SalesOrder = {
  id: string;
  order_number: string;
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
  gsm?: string;
  loop_length?: string;
  texture?: string;
  mill_name?: string;
  yarn_thickness_counts?: string;
  yarn_bag_count?: number;
  error_rate?: string;
  roll_weight?: string;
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
  type: "order_received" | "delivery_due" | "delivery";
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
  subtotal: string;
  tax_total: string;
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
  created_at: string;
  allocations?: ReceiptAllocation[];
};

export const salesApi = {
  dashboard: () => request<DashboardSummary>("/api/v1/dashboard/summary"),
  orders: (query = "") => listRequest<SalesOrder>(`/api/v1/orders${query}`),
  order: (id: string) => request<SalesOrder>(`/api/v1/orders/${id}`),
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
  createDelivery: (input: Record<string, unknown>) =>
    request<Delivery>("/api/v1/deliveries", { method: "POST", body: JSON.stringify(input) }),
  dispatchDelivery: (id: string) =>
    request<Delivery>(`/api/v1/deliveries/${id}/dispatch`, { method: "POST", body: "{}" }),
  deliverDelivery: (id: string) =>
    request<Delivery>(`/api/v1/deliveries/${id}/deliver`, { method: "POST" }),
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
  default_tax_rate: string; version: number;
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
  createProduct: (input: Record<string, unknown>) =>
    request<Product>("/api/v1/products", { method: "POST", body: JSON.stringify(input) }),
  materials: (query = "") => listRequest<Material>(`/api/v1/materials${query}`),
  createMaterial: (input: Record<string, unknown>) =>
    request<Material>("/api/v1/materials", { method: "POST", body: JSON.stringify(input) }),
  warehouses: () => listRequest<Warehouse>("/api/v1/warehouses"),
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
};
export type Defect = {
  id: string; inspection_id?: string; work_order_id?: string; code: string; description: string;
  severity: string; quantity: string; disposition: string; notes?: string; created_at: string;
};
export type ReworkOrder = {
  id: string; rework_number: string; defect_id?: string; work_order_id?: string; quantity: string;
  assigned_to?: string; status: string; due_date?: string; accepted_quantity: string;
  scrap_quantity: string; notes?: string; created_at: string;
};
export type CustomerReturn = {
  id: string; return_number: string; customer_id: string; customer_name: string;
  sales_order_id?: string; return_date: string; reason: string; status: string;
  notes?: string; created_at: string;
};

export const qualityApi = {
  templates: () => listRequest<QCTemplate>("/api/v1/qc/templates"),
  createTemplate: (input: Record<string, unknown>) =>
    request<{ id: string }>("/api/v1/qc/templates", { method: "POST", body: JSON.stringify(input) }),
  inspections: () => listRequest<Inspection>("/api/v1/qc/inspections"),
  createInspection: (input: Record<string, unknown>) =>
    request<Inspection>("/api/v1/qc/inspections", { method: "POST", body: JSON.stringify(input) }),
  defects: () => listRequest<Defect>("/api/v1/defects"),
  createDefect: (input: Record<string, unknown>) =>
    request<{ id: string }>("/api/v1/defects", { method: "POST", body: JSON.stringify(input) }),
  rework: () => listRequest<ReworkOrder>("/api/v1/rework-orders"),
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
  title: string; body: string; priority: string; read_at?: string; created_at: string;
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
  subscription: () => request<Subscription>("/api/v1/settings/subscription"),
  plans: () => listRequest<Plan>("/api/v1/plans"),
  changePlan: (plan_code: string) => request<Subscription>("/api/v1/settings/subscription/change", { method: "POST", body: JSON.stringify({ plan_code }) }),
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
  created_at: string; completed_at?: string;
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
  uploadCustomers: (file: File) => {
    const form = new FormData();
    form.set("file", file);
    return uploadRequest<ImportJobDetail>("/api/v1/imports/customers", form);
  },
  uploadImport: (type: string, file: File) => {
    const form = new FormData();
    form.set("file", file);
    const path = type === "opening_stock" ? "opening-stock" : type === "goods_receipts" ? "goods-receipts" : type;
    return uploadRequest<ImportJobDetail>(`/api/v1/imports/${path}`, form);
  },
  importJob: (id: string) => request<ImportJobDetail>(`/api/v1/imports/${id}`),
  confirmImport: (id: string) => request<ImportJobDetail>(`/api/v1/imports/${id}/confirm`, { method: "POST", body: "{}" }),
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
  created_at: string; entitlements: Array<{ feature_key: string; limit_value: number | null; enabled: boolean; enforcement: string }>;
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
  updateTenant: (id: string, status: string, reason: string) =>
    request<{ id: string; status: string }>(`/api/v1/platform/tenants/${id}`, {
      method: "PATCH",
      body: JSON.stringify({ status, reason }),
    }),
  plans: () => listRequest<PlatformPlan>("/api/v1/platform/plans"),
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
  amount: string; notes?: string;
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
  id: string; dataset: string; format: string; frequency: string;
  next_run_at: string; last_run_at?: string; active: boolean; created_at: string;
};
export const scheduledExportApi = {
  list: () => listRequest<ScheduledExport>("/api/v1/scheduled-exports"),
  create: (dataset: string, format: string, frequency: string) =>
    request<{ id: string }>("/api/v1/scheduled-exports", { method: "POST", body: JSON.stringify({ dataset, format, frequency }) }),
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
  sections: StorefrontSection[];
  logo_attachment_id: string;
  hero_attachment_id: string;
  gallery: string[];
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
};
export type StorefrontGalleryImage = { id: string; url: string };
export type PublicStorefront = {
  slug: string;
  business_name: string;
  currency: string;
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
export type CustomerAccount = {
  id: string;
  email: string;
  display_name: string;
  customer_id: string;
  customer_code: string;
  customer_name: string;
  phone: string;
  order_count: number;
  open_orders: number;
  total_value: string;
  last_order_at?: string;
};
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
  public: (slug: string) => request<PublicStorefront>(`/api/v1/public/storefront/${encodeURIComponent(slug)}`),
  placeOrder: (slug: string, input: {
    customer: { name: string; email: string; phone: string; company: string };
    lines: { product_id: string; quantity: string }[];
    notes: string;
    requested_date: string;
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
};

export const portalApi = {
  login: (email: string, password: string) =>
    request<{ email: string; suppliers: number }>("/api/v1/public/portal/login", {
      method: "POST", body: JSON.stringify({ email, password }),
    }),
  logout: () => request<void>("/api/v1/public/portal/logout", { method: "POST", body: "{}" }),
  summary: () => request<PortalSummary>("/api/v1/public/portal"),
  orders: () => listRequest<PortalOrder>("/api/v1/public/portal/orders"),
};
