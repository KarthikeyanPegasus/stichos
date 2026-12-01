# Notification Matrix — Garment Business SaaS
**Document ID:** GBS-NOT-001 | **Version:** 1.0


## 1. Notification policy
- Business event is committed first; notification is generated from the transactional outbox.
- Notification delivery never determines whether a business transaction succeeded.
- Recipient selection is tenant-configurable by role, user, location and ownership; defaults below are recommendations.
- Channels: **IN** in-app, **EM** email, **WA** WhatsApp (opt-in and approved template as required), **SMS**.
- User preference, tenant policy, consent, plan entitlements, verified destinations and provider availability determine delivery.
- Deduplicate using event/entity/recipient/channel plus event ID. Avoid sending repeated alerts for the same unresolved condition; send update/resolve events when useful.
- Priority: P1 urgent operational risk; P2 important action; P3 informational.
- All times localized to tenant timezone. Quiet hours apply to non-critical notifications; critical alerts follow tenant policy.

## 2. Event matrix
| Event key | Trigger/condition | Default recipient | Channels | Priority | Message context/action |
|---|---|---|---|---|---|
| `tenant.onboarding.completed` | Setup completes | Owner | IN, EM | P3 | Business ready; open dashboard |
| `subscription.trial.ending` | Configured days before trial ends | Owner | IN, EM | P2 | Trial end, plan/renew CTA |
| `subscription.payment.failed` | Provider reports failure | Owner/Billing Admin | IN, EM | P1 | Failure summary, retry/update payment |
| `subscription.suspended` | Tenant access suspended | Owner | IN, EM | P1 | Reason and recovery link |
| `user.invited` | Invitation created | Invitee; inviter copy | EM; IN to inviter | P2 | Accept invite, expiry |
| `user.joined` | Invite accepted | Owner/Admin | IN, EM optional | P3 | User and assigned roles |
| `order.created` | Order saved/confirmed per configured trigger | Owner, Sales, Manager | IN; EM/WA optional | P2 | Order no, customer, amount, promised date, open order |
| `order.confirmed` | Confirmation succeeds | Owner, Sales, Planner | IN | P2 | Order summary, next steps |
| `order.revised` | Material revision committed | Owner, Sales, Planner | IN; EM optional | P2 | Revision, changed fields, impact |
| `order.on_hold` | Hold applied | Owner, Manager, affected Planner | IN | P2 | Reason, order link |
| `order.cancelled` | Cancellation committed | Owner, Sales, Planner, Store | IN | P2 | Reason, reservation/work impact |
| `order.delivery_due_soon` | X days before promised date; order not complete | Owner, Manager, Planner | IN, EM optional | P2 | Due date, remaining quantity, status |
| `order.overdue` | Promised date passed and fulfillment incomplete | Owner, Manager, Sales | IN, EM/WA optional | P1 | Days late, remaining, next action |
| `order.delivery_date_changed` | Promise date revised | Owner, Sales, Planner | IN | P2 | Old/new dates, reason |
| `order.ready_to_dispatch` | Accepted finished quantity ready | Dispatch, Sales, Manager | IN | P2 | Quantity ready, create dispatch |
| `order.delivered` | Delivery confirmation posted | Owner, Sales | IN | P3 | Delivered quantity/date |
| `quotation.sent` | Quote sent | Owner/Sales | IN | P3 | Quote/customer/validity |
| `quotation.accepted` | Accepted status recorded | Owner, Sales, Planner | IN | P2 | Convert to order CTA |
| `quotation.expiring` | Validity near expiry | Sales owner | IN, EM optional | P3 | Quote expiry/follow-up |
| `payment.received` | Customer receipt successfully posted | Owner, Accountant, Sales owner | IN; EM optional | P2 | Amount, customer, method, allocation, receipt |
| `payment.allocated` | Receipt allocation posted | Accountant, Owner | IN | P3 | Invoice allocation and remaining balance |
| `invoice.issued` | Invoice posted/issued | Owner, Accountant, Sales | IN; EM/WA to customer optional | P2 | Invoice no, total, due date, PDF/link |
| `invoice.due_soon` | Invoice within configured reminder window | Accountant, Sales owner | IN, EM optional | P2 | Outstanding, due date, follow-up |
| `invoice.overdue` | Invoice due date passed with outstanding | Owner, Accountant, Sales | IN, EM/WA optional | P1/P2 | Amount, days overdue, customer ledger |
| `customer.credit_limit_warning` | Order/payment exposure reaches threshold | Sales, Owner | IN | P2 | Credit exposure, approval link |
| `purchase.requisition.submitted` | Requisition submitted | Approver(s) | IN | P2 | Amount/lines, approval CTA |
| `purchase.requisition.approved` | Approved | Requester, Procurement | IN | P3 | Approved items, create PO |
| `purchase.requisition.rejected` | Rejected | Requester | IN | P2 | Reason, revise CTA |
| `purchase.po.approval_required` | PO submitted above approval threshold | Approver(s) | IN | P2 | PO value/supplier, approval CTA |
| `purchase.po.sent` | PO sent to supplier | Owner, Requester | IN | P3 | PO summary |
| `purchase.delivery_due` | Supplier expected date approaching | Storekeeper, Procurement | IN | P2 | PO and expected receipt |
| `purchase.receipt.shortage` | Receipt has short/partial quantity | Procurement, Storekeeper | IN | P2 | Ordered/received/remaining |
| `purchase.receipt.rejected_material` | QC rejects material | Procurement, Owner, Store | IN | P1/P2 | Material/lot/qty/reason |
| `inventory.low_stock` | Available stock falls below threshold | Storekeeper, Owner | IN; EM optional | P2 | Material, balance, reorder suggestion |
| `inventory.order_shortage` | Demand planning shows shortfall | Planner, Storekeeper, Procurement | IN | P1/P2 | Required, available, net shortage, linked order |
| `inventory.adjustment.approval_required` | Adjustment submitted | Approver | IN | P2 | Variance and reason |
| `inventory.adjustment.posted` | Adjustment posted | Storekeeper, Owner | IN | P3 | Stock delta and reference |
| `inventory.expiry_approaching` | Tracked lot approaching expiry | Storekeeper, Owner | IN | P2 | Lot, quantity, expiry date |
| `production.work_order.released` | Work order released | Supervisor, assigned workers (as configured) | IN | P2 | WO, product, quantity, stage, due dates |
| `production.stage.started` | Stage started | Supervisor, Planner | IN | P3 | Stage/order status |
| `production.output.recorded` | Entry posted | Supervisor, Planner | IN | P3 | Good/reject/rework quantity and totals |
| `production.stage.delayed` | Stage misses plan or threshold | Owner, Manager, Planner | IN, EM optional | P1 | Stage, delay, cause, affected due dates |
| `production.order.at_risk` | Forecast indicates promised date risk | Owner, Manager, Sales | IN | P1 | Risk reason, remaining work, suggested actions |
| `production.work_order.completed` | WO completed | Planner, QC, Dispatch | IN | P2 | Output and QC/dispatch next step |
| `production.material.issued` | Material issue posted | Storekeeper, Supervisor | IN | P3 | Material, quantity, WO |
| `production.material.variance` | Actual consumption outside tolerance | Owner, Planner, Storekeeper | IN | P2 | BOM vs actual, variance, reason |
| `worker.assignment.created` | Worker assigned | Worker, Supervisor | IN; WA optional | P3 | Assignment, shift, work location |
| `worker.attendance.exception` | Absent/late/attendance correction flagged | Supervisor | IN | P2 | Worker/date/exception |
| `machine.breakdown` | Breakdown status recorded | Supervisor, Maintenance, Planner, Owner (critical) | IN; EM/SMS optional | P1 | Machine, downtime, affected jobs |
| `machine.maintenance.due` | Preventive maintenance due window | Maintenance, Owner | IN | P2 | Machine, due date, checklist |
| `machine.maintenance.overdue` | Maintenance past due | Maintenance, Owner, Supervisor | IN | P1/P2 | Due date, machine status, action |
| `qc.failed` | Inspection failed | Supervisor, Planner, QC Lead, Owner as rule | IN | P1 | Failure, quantities, hold/rework action |
| `qc.rework.created` | Rework ticket created | Assigned Supervisor/Worker, QC | IN | P2 | Defect, qty, due date, task |
| `qc.rework.overdue` | Rework misses due date | Supervisor, Owner | IN | P1 | Overdue rework, order impact |
| `dispatch.created` | Dispatch record saved | Owner, Sales, Accountant | IN | P3 | Dispatch no, qty, customer |
| `dispatch.shipped` | Dispatch posted | Owner, Sales, Customer (optional) | IN; EM/WA optional | P2 | Tracking, challan, shipment detail |
| `dispatch.delivery.exception` | Delivery fails/is delayed | Sales, Owner, Dispatch | IN | P1/P2 | Carrier status, next action |
| `customer.return.received` | Return recorded | Sales, QC, Store | IN | P2 | Return qty, inspection/disposition |
| `expense.approval_required` | Expense submitted | Approver | IN | P2 | Category, amount, submitter |
| `expense.approved/rejected` | Decision | Requester, Accountant | IN | P2 | Decision/reason |
| `report.export.ready` | Export job complete | Requester | IN | P3 | Download link and expiry |
| `report.export.failed` | Export job failed | Requester | IN | P2 | Retry/support link |
| `system.import.completed` | Import committed | Requester | IN | P3 | Counts and summary |
| `system.import.failed` | Import failed/validation issues | Requester | IN | P2 | Error report link |
| `system.backup/maintenance` | Planned tenant-impacting maintenance | Tenant owner/admin | IN, EM | P2 | Window and impact |

## 3. Recipient resolution
- Tenant owner: tenant membership with Owner role; owner can configure additional recipients.
- Manager: role/permission set plus optional location scope.
- Responsible user: entity owner/assigned user.
- Approver: configured approval chain, threshold and location.
- Store/production roles: recipients scoped to relevant warehouse, work center, location or stage.
- External customer/supplier: only when explicitly enabled for that event, with verified contact and consent.
- If no recipients are resolved, record the event and delivery result; do not silently discard it.

## 4. Channel rules
### In-app
- Default for all operational events.
- Persist notification, unread state, entity link and recipient.
- Read state is per user.
### Email
- Verified address; use transactional templates.
- Prefer email for documents, reminders, onboarding, subscription and important event summaries.
- Link is tenant-scoped and requires authentication unless explicitly designed as a secure expiring public link.
### WhatsApp
- Opt-in, approved template and provider policy compliance.
- Avoid sending confidential invoice/customer details beyond necessary context.
- Provide a deep link to the authenticated application where practical.
### SMS
- Reserve for urgent or fallback events and verified phone numbers.
- Include concise context and no sensitive financial or customer data beyond policy.

## 5. Priority and delivery SLA guidance
| Priority | Example | Target initial delivery | Retry policy |
|---|---|---|---|
| P1 | breakdown, critical delay, failed QC, overdue critical payment | Queue immediately; target under 1 minute for in-app, provider channel best effort | Immediate retries then backoff; escalate to delivery failure state |
| P2 | new order, payment, stock shortage, due reminder, approval | Queue immediately; target under 5 minutes | Exponential backoff with jitter; max attempts configurable |
| P3 | completed task, routine report, informational update | Queue within 15 minutes | Retry transient failures; lower urgency |

SLA targets are product goals, not guaranteed third-party channel delivery.

## 6. Retry, dedupe and failure handling
- Outbox events written within the same database transaction as business changes.
- Dispatcher claims jobs safely using row locking/lease semantics.
- Provider calls occur outside business transaction.
- Retry transient timeout, rate-limit and 5xx errors; respect provider retry-after.
- Permanent invalid destination/template/consent failures do not retry automatically.
- Exponential backoff with jitter and maximum attempt count; configurable per channel.
- Dead-letter/failure state with error code, sanitized detail and admin visibility.
- Manual retry requires authorization; preserves original idempotency context but creates controlled retry attempt.
- Delivery webhook signatures verified; webhook processing idempotent.
- Notification creation and delivery are deduplicated using event ID + recipient + channel.

## 7. Template variables and examples
Templates support only approved typed variables, e.g. `{{business_name}}`, `{{order_number}}`, `{{customer_name}}`, `{{promised_delivery_date}}`, `{{amount}}`, `{{currency}}`, `{{invoice_number}}`, `{{payment_reference}}`, `{{entity_url}}`. Variable values are escaped; tenant template preview shows unresolved/invalid variables. Do not allow arbitrary code or unsafe HTML.

### New order — in-app/email
Subject: New order {{order_number}} received
Body: {{customer_name}} placed order {{order_number}} for {{order_quantity}}. Promised delivery: {{promised_delivery_date}}. Review order: {{entity_url}}.

### Payment received
Subject: Payment received — {{customer_name}}
Body: Receipt {{receipt_number}} for {{amount}} {{currency}} was posted on {{payment_date}}. Allocation: {{allocation_summary}}. View receipt: {{entity_url}}.

### Delivery risk
Subject: Order at risk — {{order_number}}
Body: {{order_number}} is forecast to miss {{promised_delivery_date}}. Remaining quantity: {{remaining_quantity}}. Risk: {{risk_reason}}. Review plan: {{entity_url}}.

## 8. User preferences
- Users choose channels for event groups where tenant policy permits.
- Frequency: immediate, digest (where supported), or disabled for non-critical events.
- Quiet hours and timezone.
- Tenant owners configure mandatory business alerts and recipient defaults.
- Notification preferences do not replace application access controls.

## 9. Notification center UX
- Unread count and list sorted by event time.
- Filter by priority, type, unread and date.
- Mark read/unread, mark all read, archive/retention if supported.
- Click opens source entity and relevant action.
- Group repeated alerts by entity/event when appropriate; retain event history.
- Show channel delivery status only where useful and authorized.
## 10. Monitoring metrics
- Outbox backlog and oldest event age.
- Delivery success/failure by provider/channel/event.
- Retry volume and dead-letter count.
- Provider latency and rate-limit counts.
- Notification dedupe rate.
- In-app unread count distribution.
- Alert on sustained backlog, provider outage or abnormal failure rate.
