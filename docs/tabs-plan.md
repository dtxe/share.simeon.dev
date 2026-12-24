# Tabs: implementation plan and API contract

UI follow-up: the original control layout below is superseded by the screenshot-driven decisions in `docs/reviews/tabs-ui/README.md`. In particular, use separate status pills, mode-specific controls, local missing-value facts and compact owner tasks—not broad public warning or live-update notices.

## Approved product decisions

- A **Tab** is a saved, editable collection of bills with cross-bill people mappings and aggregated amounts owed. Migration 0022 adds optional bill payers and Tab-level repayments. See `design_decisions.md` for balance semantics.
- Tabs are shareable using their own live, revocable read-only links.
- **Bills and Tabs never expire.** Remove bill expiry globally, preserving authentication/session/OTP/WebAuthn expiry and the receipt deletion outbox.
- Bills remain independently editable and can belong to multiple Tabs. Duplicate membership within one Tab is forbidden.
- People are bill-scoped. Name matching (trim + NFC + case-insensitive) is only a suggestion, explicitly confirmed. Same-name people can remain distinct. A person rename preserves an existing mapping; new people are pending rather than silently merged.

## UX

History has Bills/Tabs navigation and an accessible bill selection mode. Select one or more bills, name the Tab, then match people. Saved Tabs are discoverable in History. A Tab can later have zero bills. Show useful empty states instead of blocking removal.

Match people is a non-drag-only form: bill people are grouped under canonical Tab people; users can select another group, separate a person, and rename groups. Suggested same-name groups are clearly labelled as suggestions until Save confirms them. Pending source people after a source bill changes trigger a review banner. Keep pending amounts visible in the summary.

The receipt-style Tab summary shows bill count, known total paid, allocated amount, pending mapping amount and any allocation gap. People expand into per-bill contribution lines, using the backend's rounded values, not frontend dish calculations. Source bill links are owner-only. Offer title/notes editing, membership editing, people editing and sharing. Public notes are explicitly labelled. Every shared Tab page says that amounts and membership update when the owner edits the Tab or its bills.

Read-only pages show Tab title and notes, names, shares, balances, payment history, bill labels, payers and contributions, completeness warnings and receipt photos. Source bill notes, links, internal IDs, individual bill tokens and dish records stay private. Public access does not provision identity.

Owners can also enable an independent guest edit link. See `docs/design_decisions.md` for permissions and the effect of edits on shared source bills.

Add owner-confirmed bill deletion so indefinite retention does not leave users unable to remove bills/receipts. Delete is clearly distinct from removing membership in a Tab. Receipt deletion is queued transactionally; deleting a Tab does not delete bills.

## Accounting

Use one consistent database snapshot and run `internal/split` separately for each member bill, preserving existing person ordering. Sum the already-rounded integer-cent person values; do not round again or reallocate unassigned costs.

Missing `totalPaidCents` is distinct from zero: missing-total bills contribute no final amounts, retain a visible incomplete status, and never silently fall back to subtotal. Computed subtotals come from dish inputs, not possibly stale stored metadata. Zero-subtotal, discounts and signed residuals must remain honest.

- `subtotalCents`: sum of computed bill subtotals, including incomplete bills.
- `knownTotalPaidCents`: sum of non-null entered totals.
- `allocatedCents`: sum of existing split results for bills with a known total.
- `mappedCents`: allocated amounts linked to canonical Tab people.
- `pendingCents`: allocated but unmapped amounts. `mappedCents + pendingCents = allocatedCents`.
- `allocationGapCents`: `knownTotalPaidCents - allocatedCents`; retain the sign, do not invent an Unassigned person.
- `missingTotalCount`, `unassignedDishCount`, `pendingPeopleCount`, `complete`: explicit status fields. Completeness requires known totals, resolved mappings and assigned dishes; degenerate nonzero gaps also prevent completeness.

## Frozen API contract for parallel lanes

All owner requests use existing session/CSRF checks. Errors use the existing `{error: string}` shape, with 409 for stale revisions. Arrays are always arrays, never null. URLs below include `/api`.

### Owner routes

- `GET /me/tabs` -> `TabListItem[]`.
- `POST /tabs` body `{title: string, billIds: string[]}` -> `TabDetail` (201). Require 1..50 unique owned bills at creation. Initially all bill people are pending, then the UI confirms suggestions via the people endpoint.
- `GET /tabs/:id` -> `TabDetail`.
- `PATCH /tabs/:id` body `{revision: string, title?: string, notes?: string, billIds?: string[]}` -> `TabDetail`. Membership is a complete ordered replacement, 0..50 unique owned bills; prune removed bill-person mappings atomically.
- `PATCH /tabs/:id` also accepts a revision with exactly one payment operation. Set `payer: {billId, personId}` with a Tab person ID or an empty string to clear. Record `payment: {fromId, toId, amountCents}` between different Tab people, up to 50 times the single-bill total limit. Undo with `removePaymentId`. Each returns the updated Tab and advances its revision.
- `PUT /tabs/:id/people` body `{revision: string, people: {id?: string, name: string, personIds: string[]}[]}` -> `TabDetail`. Full atomic replacement of canonical groups and mappings. Existing canonical IDs are Tab-scoped; omitted IDs create new groups. Require every current source person mapped exactly once; reject stale roster or stale Tab edits as 409. No cross-owner/nonmember links. Enforce containment using composite foreign keys between source person+bill, member bill+Tab, and canonical person+Tab, not independent FKs alone. Use a NOT NULL owner FK with NO ACTION so a missed account-merge path fails instead of silently losing Tabs.
- `POST /tabs/:id/people/resolve` body `{revision: string, personId: string, tabPersonId?: string, name?: string}` -> `TabDetail`. Confirms only one currently unmapped member-bill person. An existing Tab person is selected by `tabPersonId`; otherwise create a separate person from the trimmed optional name or source name. Other pending entries remain pending. Ownership, containment and stale-revision checks are atomic.
- `DELETE /tabs/:id` -> 204, removes the Tab, payments, mappings and token. Source bills remain.
- `POST /tabs/:id/share` -> existing share response shape `{viewToken, shareUrl, shareLinkExists, shareLinkAvailable}` with `/t/:token` URL; idempotent get-or-create.
- `POST /tabs/:id/share/rotate` -> same shape with new token, invalidates previous token.
- `DELETE /tabs/:id/share` -> 204, revokes public access without generating a replacement token.
- `POST /tabs/:id/edit-link` returns `{editUrl}` for the current or newly created guest link. POST to its `/rotate` suffix to replace it. DELETE the edit link to revoke it.
- `DELETE /sessions/:id` -> 204; deletes owned bill and queues receipt deletion in the same transaction. Membership/maps cascade; remaining Tabs stay saved and show their current member set. Empty saved Tabs are deliberately supported (rather than blocking removal of the last bill), with a clear Add bills action; this is a simplification over Opus's alternative minimum-one rule.

### Owner DTOs

`TabListItem = {id, title, billCount, createdAt, updatedAt}`.

`TabDetail = {id, title, notes: string|null, revision: string, createdAt, updatedAt, shareLinkExists: boolean, shareUrl: string|null, editUrl?: string, bills: TabBill[], payments: {id, fromId, toId, amountCents, createdAt}[], people: TabPerson[], billPeople: TabBillPerson[], suggestedPeople: {name: string, personIds: string[]}[], totals: TabTotals}`.

`suggestedPeople` is a backend-generated initial grouping of pending source people only. Match exact normalized names (trim, NFC, collapse internal whitespace, case-insensitive), only when unambiguous and never two people from the same bill. Do not suggest fuzzy matches. Existing confirmed mappings always win. Suggestions are never persisted until the user saves.

`TabBill = {id: string, payerId: string|null, title: string, billDate: string|null, subtotalCents: number, totalPaidCents: number|null, allocatedCents: number, allocationGapCents: number, unassignedDishCount: number, missingTotal: boolean}`.

`TabPerson = {id: string, balanceCents: number|null, name: string, owedCents: number, contributions: {billId: string, owedCents: number}[]}`.

`TabBillPerson = {id: string, billId: string, name: string, tabPersonId: string|null, owedCents: number}`.

`TabTotals` has all accounting fields above, with `complete: boolean`.

`revision` is an opaque string checked on every destructive replacement/metadata save. It must reflect Tab configuration changes AND source person roster/member deletion changes so a stale editor cannot silently overwrite a new source person. Backend chooses storage/hash strategy; frontend passes the last fetched revision unchanged. Source amounts may change without a conflict; summary stays authoritative. Share-token creation, rotation and revocation do not advance the content revision or invalidate a content draft.

Titles: trimmed 1..100 Unicode characters. Canonical names: trimmed 1..50 Unicode characters. Notes: trimmed, max 500 Unicode characters, blank clears. Reject invalid UUIDs/bodies and bounded payloads without 500s. Reject amount sums outside safe frontend integer range.

### Guest editor routes

Under `/api/tab-edit/:token`, GET reads the Tab, PATCH updates its title and note, and PUT to `/people` saves mappings. These writes use the same revision checks as owner edits. POST to `/sessions` appends a new bill and returns `{id}`. The bill editor routes under this prefix require current membership in the linked Tab. Unsafe methods require the standard CSRF checks.

### Public routes

`GET /api/tab-view/:token` -> `PublicTabView = {title, notes, bills: PublicTabBill[], people: PublicTabPerson[], paymentHistory: SharedTabPayment[], totals: TabTotals}`. No identity middleware; invalid-token throttling mirrors bill shares; no-store caching on private/live share responses.

`GET /api/tab-view/:token/receipts/:receiptKey` serves the current JPEG for that link. Removal, photo replacement and link rotation invalidate old photo URLs.

Both view and edit links return `paymentHistory` newest first, even for an empty Tab. Each `SharedTabPayment` contains `{fromName, toName, amountCents, createdAt}`. Only the owner can set payers, record payments or remove them.

`PublicTabBill = {key: string, receiptKey: string|null, payerName: string|null, title: string, billDate: string|null, subtotalCents: number, totalPaidCents: number|null, allocatedCents: number, allocationGapCents: number, unassignedDishCount: number, missingTotal: boolean}`.

`PublicTabPerson = {key: string, balanceCents?: number|null, name: string, owedCents: number, pending: boolean, contributions: {billKey: string, owedCents: number}[]}`.

Include pending bill people as distinct provisional public rows labelled with their bill title, so the visible rows still sum to allocatedCents. Hide canonical groups with zero remaining links unless they have an outstanding balance. Public queries poll every 30 seconds while visible, refetch on focus, and show a last-checked timestamp.

Keys are response-local/tab-local opaque references, not source UUIDs. Tokens use independent `tv_` + 128-bit crypto-random values with plaintext retrieval and SHA-256 lookup. GET/rotate must not leak their tokens into unrelated DTOs. Public state is live and may be incomplete; warnings cannot be omitted.

### Frontend routes/cache

- `/history` Bills/Tabs navigation; `?view=tabs` may select Tabs.
- `/tab/:id`, `/tab/:id/people`, public `/t/:token`, guest editor `/edit/:token`.
- New Tab can be created from History selection (title entry there or a small creation form); navigate to people matching before presenting final totals.
- Put owner Tab list/detail queries under `['tabs', ...]`. Invalidate that prefix after all source bill mutations. Cancel/remove owner-scoped caches and reset local selection/editing state on login/logout/account merge; do not retain another owner's cached data. Public queries are separate and refetch on focus/periodically with a modest interval.

## Work lanes

1. Backend Tabs: migration `0018_tabs`, store/aggregation/mappings/tokens, owner+public HTTP routes, both account merge paths, tests. Own new backend Tab files, `auth/merge.go`, `httpapi/router.go` (Tab routes only).
2. Retention/deletion: migration `0017_remove_bill_expiry`, remove bill expiry SQL/cleanup/tests, add explicit owner bill deletion and receipt queuing, change public invalid-link wording. Own existing store/cleanup files, deletion handler and tests. Do not edit router.go: parent wires the DELETE route after merge. No edits to historic migrations.
3. Frontend: Tab typed API, History/creation/matching/summary/public screens, membership/metadata/share/delete affordances, centralized invalidation and identity cache clearing, build/lint/browser-ready states. Own frontend only except public invalid-link wording (retention lane does that one string).

Parent integrates one feature branch, updates design/status docs and runs independent Sol/GLM checkpoint and final reviews. No production deployments/workflows are authorized.

## Required validation

Test ownership and cross-Tab mapping rejection, duplicate membership, atomic rollback/stale revisions, source people addition/deletion/rename, shared bill membership, repeatable aggregation under edits, per-bill rounding ties and signed discounts, missing/zero total, zero subtotal/unassigned dishes, pending mappings, get-or-create/rotation token separation, public allowlist/no identity cookies, both merge paths/session revocation, historic bill preservation after migration, auth-artifact expiry and receipt outbox processing. Verify mobile/keyboard matching, saved Tab discovery/editing, shared live updates/warnings, mutation refresh and identity cache clearing in a headed browser.
