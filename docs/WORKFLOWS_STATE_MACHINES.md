# Workflows & State Machines — Garment Business SaaS
**Document ID:** GBS-WF-001 | **Version:** 1.0


## 1. State-machine principles
- States represent business lifecycle, not UI tabs.
- Transitions are commands with authorization, validation and audit.
- Invalid transitions return a conflict/validation response; do not silently mutate.
- Critical transitions emit domain events via transactional outbox.
- Terminal states may be reopened only by explicit privileged action and reason, where policy permits.
- Each entity stores current state; transition history is append-only.

## 2. Tenant/subscription lifecycle
```mermaid
stateDiagram-v2
  [*] --> PendingSetup
  PendingSetup --> Trial: onboarding completed / trial starts
  PendingSetup --> Active: paid activation
  Trial --> Active: payment / plan activation
  Trial --> Expired: trial expires
  Active --> PastDue: payment failure
  PastDue --> Active: payment recovered
  PastDue --> Suspended: grace period ends
  Active --> CancelScheduled: cancel at period end
  CancelScheduled --> Active: cancellation revoked
  CancelScheduled --> Closed: period ends
  Suspended --> Active: admin/owner recovery per policy
  Expired --> Active: subscription activated
  Closed --> [*]
```
Rules: subscription status and tenant access status are related but separate; entitlement middleware applies read-only/grace/blocked policy. Closure triggers retention/offboarding workflow, not immediate deletion.

## 3. Onboarding lifecycle
```mermaid
stateDiagram-v2
  [*] --> NotStarted
  NotStarted --> InProgress: start setup
  InProgress --> InProgress: save step
  InProgress --> ImportReview: import uploaded
  ImportReview --> InProgress: errors / revise mapping
  ImportReview --> InProgress: commit valid rows
  InProgress --> Completed: required configuration validated
  Completed --> InProgress: reopen checklist
```
- Progress can resume across sessions.
- Completion does not require optional catalogue/import steps.
- Import preview must not mutate business records until commit.

## 4. Customer lifecycle
```mermaid
stateDiagram-v2
  [*] --> Active
  Active --> Inactive: deactivate
  Inactive --> Active: reactivate
```
- Customer with historical transactions is never hard-deleted.
- Deactivation prevents new transactions by default but preserves history.

## 5. Quotation lifecycle
```mermaid
stateDiagram-v2
  [*] --> Draft
  Draft --> Sent: send
  Draft --> Cancelled: cancel
  Sent --> Accepted: customer accepts
  Sent --> Rejected: customer rejects
  Sent --> Expired: validity ends
  Sent --> Revised: revise
  Revised --> Sent: send revision
  Accepted --> Converted: convert to order
  Accepted --> Cancelled: cancel with reason
  Rejected --> [*]
  Expired --> [*]
  Cancelled --> [*]
  Converted --> [*]
```
- Accepted quote is not necessarily converted automatically.
- Revision creates a new snapshot/version; prior sent version remains retrievable.

## 6. Sales order lifecycle
```mermaid
stateDiagram-v2
  [*] --> Draft
  Draft --> Confirmed: confirm
  Draft --> Cancelled: cancel
  Confirmed --> OnHold: hold
  OnHold --> Confirmed: resume
  Confirmed --> Planning: plan production
  Planning --> InProduction: release/start work
  InProduction --> PartiallyCompleted: partial accepted/fulfilled
  PartiallyCompleted --> InProduction: continue production
  InProduction --> QC: production stage completed
  QC --> InProduction: fail / rework required
  QC --> ReadyToDispatch: accepted finished quantity available
  PartiallyCompleted --> ReadyToDispatch: accepted quantity ready
  ReadyToDispatch --> PartiallyDispatched: partial dispatch
  PartiallyDispatched --> ReadyToDispatch: remaining ready
  ReadyToDispatch --> Dispatched: full dispatch
  PartiallyDispatched --> Dispatched: all order quantity dispatched
  Dispatched --> Delivered: delivery confirmed
  Delivered --> Closed: commercial/operational closure
  Confirmed --> Cancelled: cancel with reason
  Planning --> Cancelled: cancel with reason
  OnHold --> Cancelled: cancel with reason
```
Rules:
- Status progression may be parallel across order lines; order summary derives from line/work-order/dispatch statuses.
- Order cannot be confirmed without customer, valid lines and dates.
- Confirmed changes to quantities, product, price or promise date create a revision and trigger impact review.
- Cancellation releases reservations, cancels unstarted work where possible, and preserves posted transactions. Started production/material consumption requires settlement handling.
- `Closed` is not equivalent to fully paid; commercial balance remains visible independently.

## 7. Material planning and reservation
```mermaid
stateDiagram-v2
  [*] --> NotCalculated
  NotCalculated --> Calculated: calculate BOM demand
  Calculated --> Reviewed: planner review
  Reviewed --> Reserved: reserve available stock
  Reviewed --> PurchaseRequired: shortage identified
  PurchaseRequired --> Reserved: receipt posted / reserve stock
  Reserved --> Issued: material issued to production
  Reserved --> Released: order cancelled / plan changed
  Issued --> Reconciled: consumption and returns reconciled
  Calculated --> Revised: BOM/order revision
  Reviewed --> Revised: plan revision
  Revised --> Calculated: recalculate
```
- Demand = order/work-order quantity × BOM component quantity adjusted by yield/waste and unit conversions.
- Available = on-hand − active reservations − configured safety stock; policy must define whether safety stock is reservable.
- Planning does not change stock; reservations affect availability; issue/consumption affects ledger/on-hand.
- BOM revision is frozen on released work orders.

## 8. Inventory transaction lifecycle
```mermaid
stateDiagram-v2
  [*] --> Draft
  Draft --> PendingApproval: submit (if approval required)
  Draft --> Posted: post (if no approval)
  PendingApproval --> Posted: approve/post
  PendingApproval --> Rejected: reject
  Draft --> Cancelled: cancel
  Rejected --> Draft: revise/resubmit
  Posted --> Reversed: reversal transaction
```
Transaction types include receipt, issue, return, transfer, adjustment, production consumption, production return, finished-goods receipt, dispatch and customer-return disposition.
- Posted transactions immutable.
- Transfer posts paired source/destination lines atomically.
- Negative stock blocked unless explicit policy and permission.
- Reversal references original transaction and reason.

## 9. Procurement lifecycle
### Requisition
```mermaid
stateDiagram-v2
  [*] --> Draft
  Draft --> Submitted: submit
  Submitted --> Approved: approve
  Submitted --> Rejected: reject
  Approved --> Converted: convert to PO
  Draft --> Cancelled: cancel
  Rejected --> Draft: revise
  Converted --> [*]
```
### Purchase order
```mermaid
stateDiagram-v2
  [*] --> Draft
  Draft --> PendingApproval: submit
  Draft --> Cancelled: cancel
  PendingApproval --> Approved: approve
  PendingApproval --> Rejected: reject
  Approved --> Sent: send supplier
  Sent --> PartiallyReceived: receipt posted
  Sent --> FullyReceived: full receipt posted
  PartiallyReceived --> PartiallyReceived: partial receipt
  PartiallyReceived --> FullyReceived: remaining received
  Sent --> Closed: close without receipt / authorized
  PartiallyReceived --> Closed: close remainder / authorized
  Rejected --> Draft: revise
```
- Receipt may occur against sent/approved PO depending configured policy.
- Over-receipt requires configured tolerance and authorization.
- PO closure with remaining quantity records reason; cannot erase receipt history.
### Goods receipt
```mermaid
stateDiagram-v2
  [*] --> Draft
  Draft --> Inspected: submit receipt
  Inspected --> Posted: approve accepted quantities
  Inspected --> Rejected: reject receipt
  Draft --> Cancelled: cancel
  Rejected --> Draft: correct
  Posted --> [*]
```
Receipt posting creates ledger entries and updates PO received/rejected quantities atomically.

## 10. Production work order lifecycle
```mermaid
stateDiagram-v2
  [*] --> Draft
  Draft --> Planned: schedule
  Draft --> Cancelled: cancel
  Planned --> Released: release
  Planned --> OnHold: hold
  Released --> InProgress: start
  Released --> OnHold: hold
  InProgress --> OnHold: hold
  OnHold --> Planned: resume before release
  OnHold --> Released: resume released work
  OnHold --> InProgress: resume active work
  InProgress --> Completed: good quantity meets target / authorized close
  InProgress --> PartiallyCompleted: close partial quantity
  PartiallyCompleted --> InProgress: continue/reopen with reason
  Completed --> Closed: settle costs and close
  Released --> Cancelled: cancel with reason
  Planned --> Cancelled: cancel with reason
```
- Release freezes route/BOM revisions and validates resource/material policy.
- Stage status is tracked separately; WO status is an aggregate plus explicit command.
- Completion requires stage reconciliation, QC disposition and quantity reconciliation according to tenant rules.
- Partial completion must specify remaining quantity disposition.

## 11. Production stage lifecycle
```mermaid
stateDiagram-v2
  [*] --> Pending
  Pending --> Ready: predecessors/handoff satisfied
  Ready --> InProgress: start
  InProgress --> Paused: pause
  Paused --> InProgress: resume
  InProgress --> AwaitingQC: submit for inspection
  AwaitingQC --> Accepted: pass
  AwaitingQC --> Rework: fail/rework disposition
  AwaitingQC --> Rejected: scrap/reject disposition
  Rework --> Ready: rework complete / re-inspect
  Accepted --> Completed: handoff/close
  Rejected --> Completed: disposition recorded
```
- Stage input, good, rework and reject quantities reconcile.
- Handoff amount cannot exceed available stage output.
- QC-required stages cannot be accepted without required inspection.

## 12. Production entry lifecycle
```mermaid
stateDiagram-v2
  [*] --> Draft
  Draft --> Submitted: submit
  Draft --> Cancelled: cancel
  Submitted --> Approved: approve
  Submitted --> Rejected: reject/correction required
  Approved --> Posted: post output/ledger effects
  Rejected --> Draft: edit and resubmit
  Posted --> Reversed: reverse with reason
```
Depending on tenant policy, submitted entries may auto-approve/post. Posted output must not be double counted; retries use idempotency keys.

## 13. Workforce assignment lifecycle
```mermaid
stateDiagram-v2
  [*] --> Planned
  Planned --> Assigned: assign worker/shift
  Assigned --> Active: begin task
  Active --> Completed: finish
  Assigned --> Cancelled: cancel
  Active --> Paused: pause
  Paused --> Active: resume
```
Assignment conflicts, skill mismatch, shift and attendance warnings are validated. Override requires permission/reason.

## 14. Machine maintenance lifecycle
```mermaid
stateDiagram-v2
  [*] --> Scheduled
  Scheduled --> Due: due date reached
  Due --> InMaintenance: work starts
  InMaintenance --> Completed: work completed
  Completed --> Scheduled: next maintenance set
  Scheduled --> Cancelled: cancel
```
Machine operational status is a separate state: available, in-use, breakdown, maintenance, inactive. Maintenance records and downtime remain permanent history.

## 15. QC, defect and rework lifecycle
### Inspection
```mermaid
stateDiagram-v2
  [*] --> Draft
  Draft --> InProgress: inspect
  InProgress --> Passed: all required checks pass
  InProgress --> Failed: one or more required checks fail
  InProgress --> Cancelled: cancel with reason
  Failed --> ReworkRequired: disposition rework
  Failed --> Scrap: disposition scrap
  Failed --> Hold: disposition hold
```
### Rework
```mermaid
stateDiagram-v2
  [*] --> Open
  Open --> Assigned: assign
  Assigned --> InProgress: start
  InProgress --> AwaitingInspection: submit
  AwaitingInspection --> Accepted: pass
  AwaitingInspection --> ReworkAgain: fail
  ReworkAgain --> Assigned: reassigned
  Open --> Cancelled: cancel with reason
  Accepted --> Closed: close
```
## 16. Dispatch and delivery lifecycle
```mermaid
stateDiagram-v2
  [*] --> Draft
  Draft --> Packed: pack
  Packed --> Dispatched: dispatch
  Draft --> Cancelled: cancel
  Packed --> Cancelled: cancel before dispatch
  Dispatched --> InTransit: tracking update
  Dispatched --> Delivered: delivery confirmation
  InTransit --> Delivered: delivery confirmation
  Dispatched --> DeliveryException: failed delivery
  InTransit --> DeliveryException: failed delivery
  DeliveryException --> InTransit: retry delivery
  DeliveryException --> Returned: return to sender
  Delivered --> [*]
```
- Dispatch quantities must reconcile to packed/accepted finished goods.
- Partial dispatch produces multiple dispatch records or lines and preserves order balance.
- Stock is reduced on dispatch posting; delivery confirmation does not double-decrement.

## 17. Invoice lifecycle
```mermaid
stateDiagram-v2
  [*] --> Draft
  Draft --> Issued: issue
  Draft --> Cancelled: cancel draft
  Issued --> PartiallyPaid: payment allocation
  Issued --> Paid: fully allocated
  Issued --> Overdue: due date passed and balance remains
  PartiallyPaid --> Paid: balance settled
  PartiallyPaid --> Overdue: due date passed
  Overdue --> PartiallyPaid: payment received
  Overdue --> Paid: balance settled
  Issued --> Cancelled: legal cancellation workflow
  Paid --> [*]
```
- Invoice issue snapshots parties, lines, tax, bank and totals.
- Issued invoice edits prohibited; credit/debit note or cancellation rules apply.
- Status `Overdue` is derived by due date and outstanding balance, not merely a manual toggle.
- Payment allocation is independent of dispatch status unless tenant policy constrains it.

## 18. Customer receipt lifecycle
```mermaid
stateDiagram-v2
  [*] --> Draft
  Draft --> Posted: post receipt
  Draft --> Cancelled: cancel
  Posted --> PartiallyAllocated: allocate partial
  Posted --> Allocated: allocate full amount
  PartiallyAllocated --> Allocated: finish allocation
  Posted --> Reversed: reverse
  PartiallyAllocated --> Reversed: reverse with allocation reversal
```
Receipt amount, allocated and unallocated amounts must reconcile. Payment event notifications occur after successful posting.

## 19. Customer return lifecycle
```mermaid
stateDiagram-v2
  [*] --> Requested
  Requested --> Received: receive return
  Received --> Inspected: inspect
  Inspected --> Approved: disposition approved
  Approved --> Posted: stock/credit disposition posted
  Requested --> Rejected: reject request
  Received --> Rejected: reject after inspection
  Posted --> [*]
```
Returned stock is quarantined until inspection/disposition. Credit note and inventory changes are separate linked actions.

## 20. Notification delivery lifecycle
```mermaid
stateDiagram-v2
  [*] --> Queued
  Queued --> Processing: worker claims
  Processing --> Sent: provider accepts
  Processing --> RetryScheduled: transient error
  Processing --> Failed: permanent/max attempts
  RetryScheduled --> Processing: retry due
  Sent --> Delivered: provider delivery receipt (if supported)
  Sent --> DeliveryFailed: provider failure receipt
```
- Delivery status does not change business transaction status.
- Idempotency keys and dedupe window prevent duplicate deliveries.
- Retry uses exponential backoff with jitter and provider-specific rate limits.
- Permanent failures are visible in operational logs; sensitive payloads are redacted.
## 21. Status mapping and UI display
UI labels may be friendlier but must map to stable backend codes. Status transitions are documented in API/OpenAPI and covered by automated tests. Aggregate statuses (order, work order) must have documented calculation rules and never be editable as arbitrary text.
