# Undo a deleted bill item

Implemented for the owner’s bill workspace with migration 0019. Recovery starts
with deletions made by the updated backend. Rolling back the migration discards
pending recovery records and leaves active bill items intact.

**Keep TanStack Query. Give each deletion a short-lived restore action in Postgres.**
React only needs to track which action is pending and where to show it.

## What the owner sees

1. Tap the trash icon on Dumplings. Once the delete succeeds, the row disappears
   and the subtotal and assignments update. Show **Removed Dumplings · $12.00**
   with an **Undo** button above the fixed Review or Back to Tab controls.
2. Tap **Undo**. Dumplings returns to its original position with its original
   price, quantity, receipt or manual source, and shares. If Alex had two shares
   and Sam had one, they still do. Leave the entered total paid, other edits,
   open sections and unsaved drafts alone.
3. Announce the result politely without stealing focus. When a focused control
   disappears, move focus to a nearby row or the item entry field. Preserve
   native text undo in inputs.

The limits are **five recent deletions per bill, five minutes each**.
Show the latest deletion in the footer for about ten seconds, pausing while
focused or hovered. Keep all eligible actions under **Recently removed** in
Receipt & items, newest first, even after deleting the last item or reloading.
Label each Undo button with the item name and price for assistive technology.
This lets someone recover an earlier mistake while keeping a later deletion.

## Why the server handles Undo

[BillWorkspace](../../frontend/src/screens/BillWorkspace.tsx) already saves edits
immediately. [DeleteDish](../../backend/internal/store/store.go) deletes the row,
and [Postgres](../../backend/internal/db/migrations/0002_bills.up.sql) cascades
the deletion to its portions. Replaying a Redux snapshot would only change this
browser. The existing add endpoint appends a manual item with quantity one, and
separate requests to recreate shares could leave a partially restored bill.

Commit each action immediately so existing bill and Tab links reflect the saved
split on their next read. A browser timer would lose pending deletes on close.
Keep server data in Query and transient UI state in React. Revisit Redux Toolkit
if Share gains a multi-screen offline editor with a queue of unsaved commands.

## Implementation order

### 1. Fix subtotal consistency independently

Previously `DeleteDish` skipped subtotal recalculation, leaving
`bill_sessions.subtotal_cents` stale. The old helper needed a live dish ID and
its grouped sum returned no row for an empty bill.

- Capture the owner-checked bill ID before deletion. Within one transaction,
  lock that bill, remove the item, then recompute by bill ID using
  `COALESCE(SUM(ROUND(unit_price_cents * quantity)), 0)` without grouping.
  Update `updated_at` and leave `total_paid_cents` unchanged.
- Use the same bill-first lock order for add, update, bulk replacement,
  portion writes, person removal and restore. Recheck the target under the
  lock. This serializes competing edits while capturing assignments and
  recalculating totals. [ApplyExtractedReceipt](../../backend/internal/store/receipt_processing.go)
  already locks the bill.

### 2. Make a deletion recoverable

- Add paired up/down migrations for a private deleted-item table. Store a
  unique deletion ID, bill foreign key with cascading deletion, deletion order,
  expiry, saved dish fields and exact person ID/share pairs. Preserve decimal
  values. Exclude receipt bytes, share links and unrelated bill data.
- Keep `DELETE /api/dishes/{dishId}` and its existing success response. Save
  the snapshot **before** the cascade in the same transaction. Prune excess
  entries and reserve unexpired sort positions when appending new items.
  Deleting the last row then adding another must preserve their relative order.
- Extend only the owner’s `GET /api/sessions/{id}` detail with `recentlyRemoved`,
  an array of `{ deletionId, dishId, name, unitPriceCents, quantity, expiresAt }`.
  Return `[]` when empty. Exclude this field from History, Tabs and public views.
- Add `POST /api/sessions/{id}/dishes/restore` with body `{ deletionId }` under
  the existing owner and CSRF checks. Lock the owned bill and matching snapshot,
  check server expiry and verify every referenced person belongs to this bill.
  Insert the dish with a fresh ID so delayed edits targeting the deleted row
  cannot change it. Rebind all portions, recompute the subtotal and consume
  the snapshot in one transaction. Return 204. Failure rolls back every step.
- Return 404 for an inaccessible bill or unknown deletion. Return 409 for a
  known expired or conflicting snapshot. A second restore cannot duplicate an
  item. Never match people by name or silently drop assignments.
- Invalidate affected snapshots when an assigned person is removed and all
  snapshots on successful bulk replacement or extraction, in those transactions.
  A failed scan leaves Undo available. Filter expired records on read and
  restore, then purge them in the [hourly cleanup](../../backend/internal/cleanup/cleanup.go).

### 3. Wire the workspace

- Extend [api.ts](../../frontend/src/lib/api.ts) and render actions from session
  detail. Keep the brief footer notice keyed to the deletion just made in this
  workspace. Match it using the original `dishId` in the owner-only metadata.
  Hide expired actions and clear local notices on bill or identity
  change. Ignore late callbacks from an old workspace.
- [DishEditorRow](../../frontend/src/sections/ReceiptSection.tsx) saves on blur.
  Await an outstanding row save before deleting. On failure retain the draft,
  show an inline error and skip deletion. Guard against double taps, overlapping
  scans and pending portion writes, including optimistic rollbacks.
- Run delete and restore through `write`. Await invalidation of `['session', id]`,
  `['breakdown', id]`, `['tabs']` and `['myBills']`. Keep Review and Back to Tab
  blocked through reconciliation. An available Undo alone never blocks navigation.
- On a lost response, refetch before retrying. Offer retry if the action is
  still available. On 404 or 409 refresh and explain that the item can no longer
  be restored. If refresh fails, offer a refresh retry and keep stale amounts
  out of Review.

## Release checks

- **Go with isolated Postgres** — delete and restore a scanned item split 2:1,
  compare per-person cents before and after, and cover unassigned, free,
  negative and final rows. Verify rollback, duplicate requests, concurrent
  edits, wrong owner or bill, person removal, replacement, expiry and pruning.
- **Workspace tests** — exercise blur then trash, failed saves, rapid deletes,
  restoring the older item, reload, lost responses, pending Review, account
  switch and draft preservation. Use fake timers for the notice and expiry.
- **Mobile browser** — check keyboard focus, last-row recovery and footer
  clearance at 390×844. Verify History, Settle, an existing public link and a
  linked Tab after each action. Confirm public responses omit removed items
  and recovery metadata.

## Later actions

Next consider undoing **Split evenly** as one operation covering all affected
shares. It currently issues a write per person. Make it atomic first and reject
Undo if those shares have since changed. Person deletion also requires restoring
Tab mappings. Keep its confirmation, whole-bill deletion, receipt replacement
and general redo outside this first release.
