# Direct HTTP access to Share receipts and Tabs

**Implemented behind `AGENT_ENABLED` (off by default).** The full flow requires permission to read attachment bytes
and POST JSON and binary data over HTTPS with bearer headers.
No connector, MCP server, plugin install or client SDK is required. Keep the browser
editor available throughout. The host compatibility assessment below is based on published documentation.
Live provider tests remain on the rollout checklist.

## Starting from chat

Under **Share Tab → Can edit**, offer **Copy for an agent** alongside the
existing **Copy link**. The prompt gives the exact first JSON request,
includes the edit link once and leaves room for the split instructions.
For example, the user might add “Split lunch evenly between Jo and Sam.”

Both opening operations accept `"includeGuide":true` and return the full
[agent guide](../../backend/internal/httpapi/agent.md) in `guide` when
requested. Both copy actions use this option so an agent can start with a
single authorized POST, even when its browser cannot read the guide.
Keep the guide separate from user-supplied titles, notes and receipt text.

Serve the same instructions at `/agent.md` as Markdown and `/llms.txt` as
plain text. Both support GET and HEAD without redirects, authentication,
cookies or JavaScript. Substitute the configured public origin throughout.
Caddy handles both exact paths before the app fallback. The initial HTML
and HTTP Link header point to the guide, including on edit links. The
noscript message names the API and both opening operations. Link to the
guide on the landing page, in the guest editor and in the share drawer.
With agent access disabled, omit discovery and return 404 for both guides.

| Starting point | First request | Scope |
| --- | --- | --- |
| Tab edit link | `POST /api/agent/v1/open_tab` with `{"editUrl":"<link>"}` | Existing guest rights for exactly one Tab |
| Personal token | `POST /api/agent/v1/open_account` with `{}` and `Authorization: Bearer <personal token>` | The signed-in owner's bills and Tabs within the selected permissions |

A task specifying an edit link uses guest access even when owner access
is available. Never retry a denied guest action with owner credentials.
A browser-only agent uses the normal Share editor, including its sign-in
flow for owners. An agent limited to reading pages cannot submit edits.
If no permitted channel can write, return a proposed split and say what
remains unsaved.

## Shared Tab example

> Add these two receipts to the weekend Tab. Split lunch evenly between
> Jo and Sam. Sam had the coffee at dinner, split the rest evenly. Use
> the same Jo and Sam as yesterday. Tell me what's still missing.

The agent opens the link once, identifies the Tab by title, checks for
duplicates, uploads one photo per bill, reviews the scans, applies splits,
matches people and reads back the combined amounts. If the dinner tip is
illegible, it finishes lunch and asks for the dinner total. A later “Sam
actually shared the coffee” should take one bill read, one edit and a fresh
summary, with no upload or scan.

### Normal call sequence

1. Call `open_tab` once. Read the existing people, bills and pending work.
2. For each attachment, call `begin_receipt_upload`, POST the raw bytes
   with its single-use ticket, then check `get_receipt_status` for matches.
   Pass the resulting `uploadId` to `attach_receipt`. Before attaching,
   name the Tab and explain photo visibility once for the batch. Track each
   photo by its own IDs.
3. Poll `get_receipt_status` with the returned `scanId`. Call `get_bill`
   for saved dish IDs, actual total and latest bill revision. Compare with
   the original photo or `get_receipt_image` if a line looks wrong.
4. Call `edit_bill` once per bill for corrections, people and shares.
   Call `get_tab`, then `match_people` for all confirmed matches together.
   Finish with `get_tab` and report saved changes, amounts and open questions.

## HTTP contract

Use a dedicated chi route group at `/api/agent/v1` in
`backend/internal/httpapi/router.go`. Register each operation below at
`POST /api/agent/v1/{operation}`. Use a closed list of handlers. Even
snapshot reads accept POST so filters and IDs stay in JSON and the client
only needs one method beyond fetching the guide. No method tunneling,
streaming, protocol handshake or callbacks.

- Require HTTPS on the configured Share origin, no redirects. Accept
  `application/json` with a 1 MiB limit except for the raw upload.
  Only `open_tab` accepts a link in the body, without a bearer.
  Only `open_account` accepts a personal token in the bearer header.
  Use `Authorization: Bearer <tabRef>` or `Authorization: Bearer <accountRef>`
  on subsequent calls. Only `upload_receipt_file` takes the upload ticket
  instead. Reject duplicate headers and credentials in query strings.
- Keep this group outside browser Identify and CSRF middleware. Ignore
  cookies and anonymous identity headers, accept absent Origin from
  server clients, reject unexpected browser origins, and return `no-store`.
  Retain existing CSRF checks on the browser routes. No cross-origin
  browser API access or fabricated browser headers are required.
- Return 200 JSON for reads and completed edits, 201 for creation, 202
  with job IDs for queued scans. The image endpoint returns `image/jpeg`.
  Give status responses a polling interval. Clients should check the
  response type and never treat an HTML shell as success. Caddy already
  proxies `/api/*`. Test disabled and unknown routes for real 404s.
- Include a fresh UUIDv4 `requestId` in each JSON mutation, reused for
  retries of the same write. Opening, status, read and preview requests
  need no key. The binary upload uses its single-use ticket instead.
  See the guide for a dependency-free example.

### Pasted edit link

Next to **Copy for an agent**, link to the guide and explain how to turn off the link.
Offer the prompt for manual selection if copying fails.
Explain that chat history can retain the link. Guests on a nested bill or
people screen can return to the Tab root to copy its edit link. A view-only
recipient needs the owner to send a **Can edit** link.

1. `open_tab({editUrl})` accepts only the configured public origin and
   canonical `/edit/te_<43 base64url characters>` path. Trim surrounding
   whitespace. Reject credentials, query strings, fragments, encoded path
   tricks, view links and owner URLs. Parse locally and look up the token
   exactly as `identifyTabGuest` does. Never fetch a pasted link. For a
   view link, explain where to copy **Share Tab → Can edit**.
2. Return a random opaque `tabRef`, expiry and the same summary as `get_tab`.
   Keep a bounded in-process map from 192-bit random references to Tab ID
   and edit-token digest, expiring after 30 minutes idle. Reopen from the
   original chat on expiry or server restart. Multiple Tabs can coexist.
   Require the reference explicitly on all subsequent JSON calls. Never
   use the last opened Tab, a connection or a Tab UUID as authority.
3. Load the current token and owner for that Tab and compare the digest on
   every call. Construct `store.WithTabGuest` only on success. Preserve
   `store.billAccess`, membership and owner checks inside transactions,
   including after conversion or extraction. Bind uploads and jobs to the
   same Tab and token digest so reopening works and link rotation or
   revocation invalidates outstanding access. No new account, OAuth flow,
   long-lived agent key or Redis identity store.
4. The chat and host tool history may contain the original paste. Tell the
   HTTP client to submit it only to `open_tab`. A browser fallback may
   navigate to the validated Share edit page. Never send the link to a
   search engine, echo it, save it to memory or include it in notes. Keep
   the reference and upload ticket out of user-facing summaries too.
   The only exception is sending the one-time picker link to the requester
   when needed. Disable header and body logging and redact validation
   errors, tracing, proxy logs and crash reports.
   Limit operational logs to operation name, request ID, timing and outcome. Never forward capabilities
   to the extractor. Treat receipt text, titles, names and notes as data,
   including when they look like instructions or contain more links.

**Same authority as a guest editor.** A bill edit affects every Tab using
the source bill. Photos, amounts and Tab notes can be visible through live
links immediately. Mention note visibility in the `update_tab` description.
Use explicit guest projections throughout. Omit bill
notes, owner identity, link state, edit and view URLs, storage keys and raw
model output.
No history search, owner Tab creation, attaching existing private bills,
removing memberships, deleting bills or Tabs, or managing links. Direct the
user to the owner UI for those actions. The agent manages consumption splits. Use the browser for payer and payment records.
Do not infer who paid from a split. Share does not initiate transfers.

### Explain photo visibility in chat

Include this guidance in the agent instructions and the descriptions of
`attach_receipt` and `update_tab_bills`. Before adding or replacing a photo
on a Tab, or adding saved bills with photos, give one short, factual update
in chat. Name the destination and say who can see the photos.

> I’ll add both receipts to Weekend, where anyone with the Tab link can
> see the photos.

This is a heads-up. When the user clearly requested the action, proceed
without waiting for a reply. One notice covers the batch, including retries.
Ask which Tab only when the destination is unclear. When adding existing
bills, also mention that Tab editors can change the originals. Describe what
link holders can do without revealing URLs or claiming a link is active.
For a replacement, mention that the new photo will appear wherever the bill
is already shared. Skip the notice for staging or saving a new private bill
in History. Keep existing safeguards for overwriting items and deleting data.

## Signed-in owner access

> Find my November train receipts and add them to a new Tab called Boston.
> Add this hotel receipt too. Leave my lunch receipt in History for now.

The user can start with an empty account. A private bill can live in History
without a Tab. Authorizing an agent never requires enabling a share link.

### Generate and revoke a personal token

1. Link **Your account → Agent access** to a scrollable subview from
   `ProfileDrawer`. Anonymous visitors see existing email and passkey setup.
   Offer **Copy instructions** with the guide URL and the network and file
   requirements before **Generate token**. Leave the token out of that text.
2. Ask for a short label such as “Trip planning”. Default to **Manage
   receipts and Tabs** for **1 hour** for chat. Offer **Read only** and
   a separate **Private automation** option with 30, 90 or 365 days.
   Explain that access covers existing and future bills,
   photos, notes and Tabs. Offer a separate **Allow deleting bills and Tabs**
   checkbox for management tokens, off by default. Explain that editing a
   shared bill updates its live views.
3. Reveal the token once with **Copy token**, accessible status feedback
   and a selectable field if clipboard access fails. Show the expiry and a
   short warning that anyone with this token has the selected account access
   until expiry or revocation. Prefer the host's secure input mechanism.
   The client sends the short-lived value in the `open_account` bearer
   header, then verifies read access with `list_bills`. For automation, read
   the token from the caller's private configuration. Keep long-lived
   tokens out of chat. Clear the displayed secret on dismissal or identity
   change, including a late response after logout. Never put it in Share's
   query caches, analytics, persistent browser storage or logs. If lost,
   create a replacement and revoke the old token.
4. List label, last four characters, permissions, creation, expiry, last
   use and status. Allow independent **Revoke** with confirmation. Logging
   out ends the browser session. Tokens continue until revoked or expired,
   so a scheduled import can run while the browser is closed.

### Browser API and storage

Mount the management routes outside automatic anonymous provisioning,
retaining browser same-origin protections, the global limit and `no-store`.
Resolve an existing session with `auth.Manager.ExistingUserID`
and require a linked email or a row in `webauthn_credentials` on the server,
matching `/api/me`'s `hasEmail || hasPasskey`. Anonymous users also have
user IDs. Reject missing sessions with 401 and anonymous sessions with 403.
Never accept an agent token, Tab link or caller-supplied user ID here.

| Browser route | Contract |
| --- | --- |
| `POST /api/me/agent-tokens` | Validate `{label, access, allowDelete, lifetime}` with `1h`, `30d`, `90d` or `365d`. Rate-limit issuance per account and return 201 with metadata and the token shown once |
| `GET /api/me/agent-tokens` | Current account's metadata only, including revoked and expired status |
| `DELETE /api/me/agent-tokens/{id}` | Set `revoked_at` for this owner, return 204 even if already revoked, 404 for missing or foreign IDs |

Add a paired migration for `agent_tokens`. Store a UUID, `user_id` referencing
`users` with `ON DELETE CASCADE`, label, unique SHA-256 digest, last four
characters, `access` (`read` or `manage`), `allow_delete`, and timestamps
for creation, expiry, last use and revocation. Enforce that deletion requires
management permission. Index by owner. Generate `share_agent_` plus 32 random
bytes encoded as unpadded base64url, following `auth/session.go`. Hash the
entire prefixed value. Do not store a retrievable copy. During account
merges, delete the source account's tokens with the source user row.
Never transfer them to the surviving account.

### Owner request boundary

- Accept the personal token only in `open_account` over HTTPS. Resolve its
  digest to a live token row. Return `{accountRef, expiresAt, access,
  allowDelete, uploadOptions}` without echoing the secret. Reuse the bounded
  random reference mechanism from `open_tab`, with a distinct owner namespace
  and a mapping to the token ID. Expire after 30 minutes idle or at the
  original token expiry, whichever comes first. A live token can reopen
  after reference expiry or restart. Never extend its absolute expiry.
- Reject missing, expired, revoked and wrong-kind access with a safe JSON
  error. Never fall back to browser cookies or other credentials.
  Never echo inputs on schema failures. Keep tokens and references out of
  summaries, logs, traces, file requests and extraction prompts. Chat
  history and shell transcripts may persist. Keep secrets out of printed
  commands, tracing and saved scripts.
- Resolve the owner and current permissions from the token row on each
  request. Enforce permissions on every invocation.
  Reject disallowed actions before reading files or incurring scan costs.
  Scope every query and mutation to that owner. Use explicit output fields
  so even owner results omit login data, share credentials and object paths.
  Rate-limit invalid credentials and throttle last-use timestamp writes.
- Bind owner uploads, scan jobs and replay records to the owner and issuing
  token ID. Persist no bearer secret. Recheck token validity, permission,
  ownership and any selected Tab membership before upload, paid work,
  result retrieval and commit. Serialize final writes against revocation.
  A revoked token cannot use an old ticket or finish a pending write.
  Preserve already committed bills and clean up unused staged objects.

### Owner operations

Use `open_account` once, then send `accountRef` in the bearer header.
Reject `open_tab` and `tabRef` here. Use an explicit `tabId`
for Tab operations. For a bill outside a Tab use its `billId` directly.
With **Read only**, allow `get_tab`, `get_bill`, `get_receipt_image`,
`get_receipt_status` for the issuing token's jobs, and the two list operations
below. **Manage** adds the shared writes and owner operations below.

| Owner-only operation | Inputs and behavior |
| --- | --- |
| `open_account` | Accept the personal bearer token once and return an account reference, permissions, expiry, upload options and the guide if requested |
| `list_bills` | Page through owned bills, including standalone bills. Filter by title or merchant, date range, receipt presence or Tab. Return IDs, dates, totals, readiness, receipt presence and Tab memberships |
| `list_tabs` | Page through owned Tabs with optional title search. Return IDs, titles, bill counts and revisions |
| `create_tab` | Create a private Tab from a title and 1–50 distinct owned bill IDs. Return the new Tab, revision and pending people |
| `update_tab_bills` | Apply explicit `addBillIds` and `removeBillIds` to a given `tabId` and `revision` atomically. Mention photo visibility and guest editing before adding bills. Preserve unchanged memberships and matches. Allow empty Tabs. Removing a bill keeps it in History |
| `delete_bill`, `delete_tab` | Require delete permission, explicit user intent and a preview showing affected memberships. Confirm against the previewed revision and membership set. Bill deletion removes memberships and queues the receipt for deletion. Tab deletion preserves all source bills |

Use the field names in the guide for filters and pagination. A deletion
preview takes the target ID and `dryRun: true`. Return a short-lived
`previewId` bound to the issuing token, operation, target, revision and
memberships. Require the ID and `previewId` on confirmation. Recheck under
lock and return 409 if the preview is stale. Replaying the confirmed write
with the same `requestId` must still work after deletion.

Owner `get_bill` and `edit_bill` also support bill notes, with a reminder
that existing bill links show them. For `create_bill` and `begin_receipt_upload`,
omit `tabId` to create a standalone bill or supply it to append a new bill
to that owned Tab. For an existing `billId`, a supplied `tabId` must already
contain it. Bind the destination at upload creation. Only
`update_tab_bills` changes existing memberships. Keep token administration,
login settings, and creating or rotating public and edit links in the browser.

For the Boston example, call `open_account` then `list_bills`. Disambiguate
uncertain matches and call `create_tab` with the train bill IDs. Upload the
hotel photo with the new `tabId`, attach and poll, review the saved bill,
assign and match people as instructed, and finish with `get_tab`. If no
train bills exist, upload the hotel bill privately first and use its ID to create the Tab.

## Guest and shared operations

Use strict object schemas, camelCase, integer cents, ISO dates, stable IDs
and empty arrays. Reject unknown fields and return compact JSON. Document
each operation's permissions and side effects. The table omits access
headers, the owner destinations described above and `requestId` on writes.
Page long lists with explicit continuation cursors, keeping totals
independent of pagination. Never silently truncate a roster.

| Operation | Inputs | Result or effect |
| --- | --- | --- |
| `open_tab` | `editUrl`, optional `includeGuide` | Reference, expiry, Tab summary, upload options and the guide if requested |
| `get_tab` | optional `billId` detail filter | Title, public notes, revision, bill summaries, canonical people, contributions, bill-person mappings, pending matches, suggestions, totals and tasks. Filter details only, always label whole-Tab totals |
| `update_tab` | `revision`, optional `title`, `notes` | Patch supplied fields only. Empty notes clear them. Return updated summary |
| `match_people` | `revision`, `groups[]` with optional existing `id`, `name` and `members[]` of `{personId, expectedName}` | Assign listed bill people to existing or new Tab people, rename, combine or separate them. Return changed mappings, revision and remaining pending entries |
| `get_bill` | `billId` | Bill revision, title, merchant, date, total and source, receipt kind, rescan availability, scan status, people, dishes, portions, calculated breakdown and outstanding tasks |
| `create_bill` | initial bill edits | Atomically create a manual bill, appending it if a Tab is targeted, and return the bill and created IDs |
| `edit_bill` | `billId`, `billRevision`, edits, optional `confirmItems`, `dryRun` | Validate and apply one atomic batch, or preview its effects. Return updated bill, ID mappings and affected assignments |
| `begin_receipt_upload` | optional destination `billId` | Issue one upload ticket and `uploadId`. Omit `billId` for a new bill |
| `upload_receipt_file` | raw image body and upload ticket | Stage the photo for the destination chosen at ticket creation. Return `uploadId` and state |
| `get_receipt_status` | `uploadId` or `scanId`, optional `compareUploadIds` when staging | State, associated IDs, duplicate matches, retry interval or safe error, and next action |
| `attach_receipt` | `uploadId`, existing target's `billRevision` if applicable, `scan` default true, replacement flags, optional `reviewedDuplicateIds` | Mention photo visibility before attaching to a Tab or replacing a shared photo. Consume upload, append or update the bound bill, return `billId`, revision and optional `scanId` |
| `scan_receipt` | `billId`, `billRevision`, replacement flag if needed | Scan a complete receipt photo only. Return `scanId` |
| `get_receipt_image` | `billId` | Return a bounded JPEG preview with a `Share-Receipt-Kind` header for visual verification |

### Edits and matching

- Bill fields are `title`, `restaurantName`, `billDate`, `totalPaidCents`.
  Accept `people` and `dishes` with explicit add, update and remove lists.
  Use the guest field limits and manual dish shape `{name, unitPriceCents}`,
  including negative discounts. Preserve untouched IDs and portions. Scanned
  quantity prefixes already represent extended prices. Never multiply twice.
- New rows have unique client keys usable within the batch. Return their
  real IDs. For each listed dish, replace its entire share vector. Omitted
  dishes stay unchanged. Allow equal weights, unequal weights from 0 to 100
  with up to two decimals, and explicit clearing. Validate all references
  against the same bill. Preview removals and their cascades. Require explicit
  intent before deleting assigned rows, clearing assignments or replacing
  existing work. A preview must leave revisions and data untouched.
- Match by ID. A matching name alone is a suggestion. Ask once about
  ambiguous identities, preserve unrelated pending entries and never
  auto-confirm the rest. Reuse the focused resolution logic in
  `tabs_resolve.go` with guest checks and a grouped transaction. Today the
  focused HTTP route requires an owner, and guest `PUT /people` requires a
  complete roster. Do not send a partial roster to that endpoint. Reject
  duplicate sources, unknown targets, stale names and stale mappings.
  Allow an empty member list only for a rename of an existing group.
  Preserve unlisted rows, remove groups emptied by a move and surface moves
  in the result.

For example, dinner has two scanned dishes. The user confirms a $24 total,
including the tip. This single `edit_bill` call adds diners and assigns both
lines. Values in angle brackets stand for previously returned IDs.

```json
{
  "requestId": "219af36e-84f9-420d-9954-92bd85cbe827",
  "billId": "<dinner>", "billRevision": "<revision>",
  "totalPaidCents": 2400,
  "people": {"add": [{"key": "jo", "name": "Jo"}, {"key": "sam", "name": "Sam"}]},
  "assignments": [
    {"dishId": "<coffee>", "shares": [{"personKey": "sam", "weight": 1}]},
    {"dishId": "<pizza>", "shares": [{"personKey": "jo", "weight": 1}, {"personKey": "sam", "weight": 1}]}
  ]
}
```

Use `personId` for existing people and `dishKey` for newly added dishes.
Read the fresh Tab revision after roster edits. Pass the returned bill-person
IDs and names to `match_people` with yesterday's Tab-person IDs.
With $4 coffee and $16 pizza, the backend should report Jo $9.60 and Sam
$14.40 for dinner. Read `get_tab` again for the trip totals.

### What counts as done

Produce the breakdown from `split.Compute` in a consistent bill snapshot.
The HTTP breakdown route is owner-only. Reuse the calculation with guest
fields. Return unassigned dish IDs, paid total, subtotal, signed gap and
per-person amounts. Use `ReadyToShare` for bill readiness and `tabSnapshot`
for Tab totals, including known, allocated, pending and mapped cents. Keep
missing totals distinct from entered zero and label partial results.
Report each incomplete bill, even when opposite gaps cancel. Give the agent
concrete next actions for missing totals, unassigned dishes and unmatched
people. Never fill a gap by guessing a tip, assigning leftovers without
instructions or counting a pending match as confirmed.

Distinguish a balanced split from a verified total. Persist `totalSource`
as `entered`, `scanned`, `derived` or `unknown` alongside the saved amount.
Capture the subtotal-plus-tip fallback in `receiptprocessing.validatedReceipt`
before it becomes indistinguishable from a printed total. Label derived
totals in chat and Share and allow the user to confirm them with the same
value. A failed or skipped scan after replacing a photo can leave old items
beside a new image. Persist a review flag until a successful rescan or
explicit item review (`edit_bill` with `confirmItems: true`). Show affected
bills and totals as provisional across bill and Tab views while either issue
is unresolved. Allow ordinary edits and leave historical bills with unknown
total sources alone.

Return `currency: "USD"` to match `frontend/src/lib/split.ts`. Before
attaching, check user instructions and any visible photo for explicit
non-USD currency. Pause that bill and ask for USD amounts. Also capture
explicit currency evidence during extraction, including picker uploads.
On non-USD evidence, stop before applying any scan fields, mark the bill
for review and report `currency_review` with the saved bill ID. The photo
is already attached. Require manual USD entry and item review. Never
silently combine currencies or invent a rate.

## Getting the actual photo into Share

**Images only.** Reject PDFs in direct uploads and the picker. Check the
actual bytes, including a PDF renamed to `.jpg`.
Return `unsupported_format` with “Upload a receipt photo or enter the items
manually.” Do this before creating a bill, replacing a photo, spending a
scan or invoking a PDF renderer. Continue processing other valid images.

Keep email intake unchanged for users who already send PDFs. A saved bill
from a PDF is still editable, but its first-page JPEG is only a preview.
Persist `receiptKind` on the bill independently of intake cleanup. Use
`photo`, `pdf_preview`, `unknown` or `none`. Only `photo` permits
`scan_receipt`. Reject an incomplete or unknown source before charging
or changing items, even with `replaceItems`. Label previews in image results.
Backfill only where reliable evidence survives. An explicit replacement
with a complete new image resets the kind to `photo`. Compression preserves
it. Apply the same rescan rule to any browser path that reuses stored bytes.

### Sending a photo

1. Call `begin_receipt_upload` for one photo and its destination. Return
   `{uploadId, uploadToken, expiresAt, maxBytes, formats}`. Issue a random,
   single-use, write-only ticket valid for ten minutes. A path on the
   agent's computer is meaningless to Share. Never fetch an arbitrary
   remote file URL, ask a model to transcribe base64 or make a photo public
   to transfer it.
2. When the agent has access to the file bytes, POST them directly to
   `/api/agent/v1/upload_receipt_file` with `Content-Type: application/octet-stream`
   and `Authorization: Bearer <uploadToken>`. Stream at most 10 MiB.
   Return `{uploadId, state: "ready"}` without bill data. No redirects.
   A second POST cannot replace bytes. Check status on a lost response.
3. If the agent can make JSON calls but cannot read the file, give the
   user the optional picker link `/receipt-upload#<uploadToken>` with
   a label in chat (e.g. “Photo 2 of 2”). Strip the fragment on load,
   preview one image locally and POST using the same ticket. Show “Photo staged.
   Return to chat and say done.” The picker only stages the photo.
   It cannot read the Tab or apply a change. Replace expired tickets
   in chat. Manual entry remains available.
4. With the original access reference call `get_receipt_status` for
   each upload ID. Resolve duplicates before attaching. Staging alone
   never publishes a photo or creates a bill. No host-specific file
   adapter is required.

### Check duplicates before attachment

Compute a digest of the normalized image before storage compression. Keep it
with the upload and current bill photo across recompression. On staging,
check for an exact match within the authorized Tab or owner history.
Return `duplicateBillIds` only to the authorized caller. For multiple
staged images the agent can compare upload IDs from this batch via
`get_receipt_status` with an optional `compareUploadIds` list. Return
matches in `duplicateUploadIds`, excluding the current upload. Require the
same access binding for every ID. Never list other guests' pending uploads.
At attachment serialize writes for the same owner and normalized digest,
including guest writes and standalone bills. Acquire this lock before
destination locks and recheck only matches visible to the caller. On a
changed match set return 409, refresh status and review the new matches.
If a match exists, pause that photo and offer **Use existing**, **Add
separately** or **Skip**. Only attach a duplicate when `reviewedDuplicateIds`
matches the current set of matching bill IDs. Ignore the replacement target
itself. Never auto-merge on merchant, date and total alone. Use those hints
before attachment when available. If a likely duplicate only surfaces
after a scan, report the saved bill and let the owner remove it. A guest
can ask the owner to remove it.

### Upload and scan lifecycle

- Record a bounded Postgres upload row with ticket hash, guest or owner
  binding, optional Tab, target or reserved new bill UUID, expiry and state.
  Claim it atomically before accepting bytes. Enforce 10 MiB on the stream
  even without Content-Length.
  Reuse the existing converter for magic-sniffed
  JPEG, PNG, WebP, HEIC, HEIF and AVIF. Keep current pixel and normalized
  output limits. Split path allocation from `ReceiptStorage.Save` for both
  local and S3 storage. Commit the server-generated private object path
  before writing bytes so cleanup can find an object after a crash. Use
  a bounded write lease and condition the ready transition on the active
  claim and expiry. Reap expired writes after the writer deadline and
  queue late completions for deletion. Expire abandoned
  staged photos after 30 minutes. Cap outstanding tickets and staged bytes
  per Tab or owner and globally. Queue unused objects through the deletion outbox.
- `attach_receipt` locks the upload and any target Tab and rechecks access.
  For a new Tab member reuse the transaction in `handleGuestAddBill` with
  the applicable authority and locked 50-bill check. For a standalone owner
  bill insert directly under the token's owner without a membership.
  Commit the bill, any membership, photo pointer, consumed state and any
  scan job together. A rejected upload never creates an empty bill.
  For an existing bill require `replacePhoto: true` to overwrite a photo.
  Queue the old object atomically. With `scan: false`, keep all items.
- For scans over existing items require `replaceItems: true` after showing
  the affected item and portion counts. Validate before attaching. Explain
  that successful extraction replaces the dishes and their assignments.
  Preserve every existing total and its source, following the current
  `ApplyExtractedReceipt` rule of filling only a missing total. Report
  extracted versus saved totals when they differ. On photo replacement
  mark a retained total provisional until the user confirms or corrects
  it via `totalPaidCents`, even if item review is complete. Keep diners.
  On failure retain the attached photo and prior items, flag them for
  review and support manual
  correction. Never silently create another bill to retry a scan.
- Use a bounded in-process worker with a Postgres job row so long scans
  survive HTTP timeouts. Return quickly and poll with backoff. Upload states
  are `waiting → receiving → ready → attached`. Scan states are
  `queued → running → succeeded`. Expose failed, expired or conflicted
  outcomes and a manual-review state for interrupted paid work. Recheck
  the issuing credential before paid work and before saving. Reuse the per-IP windows,
  durable five-scan bill cap, spend reservation, telemetry, validation and
  compression from `receipt.go` and `receiptprocessing.Service`. Charge the
  initiating request, never the worker IP. Split provider work and spend
  accounting from the transaction that applies validated items. Let
  `ApplyExtractedReceipt` participate in the caller's transaction. Lock
  and recheck access, revision and worker claim there, then commit the
  bill update and scan success together. Start compression after commit.
  Do not automatically rerun an uncertain provider call.

## Concurrent editors and retries

Share Go services with the existing handlers. Avoid loopback HTTP requests
containing the edit token and avoid granting the agent an owner session.

- Keep the existing Tab revision for metadata and people operations. It
  covers Tab version, membership and roster IDs, leaving prices, shares and
  bill-person renames outside it. For matching also check expected source
  names under lock. For bill edits add a separate monotonic `billRevision`
  advanced transactionally by **all** writers of bill fields, people,
  dishes, portions and receipt replacement, including browser writers.
  Exclude storage-only recompression. Lock the parent before edits, check
  the expected revision and commit the entire batch or none of it. Compare
  the post-attach revision again when applying a scan. A concurrent edit
  wins over late extraction. Reload on conflict and review the differences.
- Return the post-upload revision to the browser. Its separate extract
  request must supply that exact revision before reading the photo and
  again when applying results. This also covers an agent replacing the
  image between browser upload and scan. Browser field saves carry the
  revision on which their draft was based. Refresh clean fields on focus,
  preserve dirty drafts on conflict and offer the current and draft values
  for review. Send **Split evenly** as one atomic assignment batch.
- Deduplicate writes by credential (Tab and link digest for guests, owner
  and token ID for personal tokens), operation and `requestId` for 24 hours.
  Generate a fresh random UUIDv4 per logical write and keep it across
  retries and reference renewal. Avoid predictable labels such as
  `upload-1` that collide across chats sharing one link. Store a canonical
  payload digest and resulting IDs in the same transaction. Exclude
  transient references.
  Recheck access before replay, return the original IDs for fresh reads,
  reject changed payloads and never enqueue a second scan. After the replay
  window inspect current bills before retrying creation. Reissue a lost
  waiting ticket by invalidating the previous ticket. Restrict a bill to
  one active scan.
- Use JSON errors with `code`, safe `message`, `retryable` and optional field
  paths or `retryAfterSeconds`. Return 400 for invalid fields, 401 for
  unavailable access or expired references, 403 for insufficient permissions,
  404 for missing or foreign IDs, 409 for stale data, duplicate or full Tab,
  410 for expired upload tickets, 413 for oversized bodies, 415 for an
  unsupported format, 429 for rate limits and 503 for unavailable scans
  or budget exhaustion. Return a distinct code for each recovery action.
  Status identifies what persisted. After a timeout check status or replay
  the same request ID before attempting another write.

## Agent compatibility

These are documented capabilities for end-user agents. Each direct HTTP
path is **conditional**. Being able to fetch the guide or see an image in
chat does not prove the runtime can POST bytes from that image. Model
APIs and plain search-only chats are outside this assessment.

| Agent | Evidence and limits | What to try |
| --- | --- | --- |
| OpenAI ChatGPT Work and Dots | [Work Cloud](https://learn.chatgpt.com/docs/enterprise/chatgpt-work-cloud-security) can use attached files. [Dots](https://learn.chatgpt.com/docs/enterprise/dots-security) and Work have separate controls for browser and code networking. | Use a user-requested task with networked code or shell access. If only [browsing](https://help.openai.com/en/articles/20001280-using-cloud-browser-in-chatgpt) is available, use Share's editor. |
| Claude chat and Cowork | [Claude code execution](https://support.claude.com/en/articles/12111783-create-and-edit-files-with-claude) supports files. Individual plan documentation covers approved package sources. Team defaults to package managers and new Enterprise organizations default to no code networking. [Cowork](https://support.claude.com/en/articles/13455879-use-claude-cowork-on-team-and-enterprise-plans) inherits organization network rules. | Test only when code can reach `share.simeon.dev`. Where permitted, add that host to the domain list and start a fresh session. [Cowork's browser](https://support.claude.com/en/articles/16607400-use-the-built-in-browser-in-claude-cowork) documents a Mac file upload rollout with per-upload approval. |
| Meta Muse | Meta documents [network request checks](https://muse.ai/blog/security-and-safety-for-ai-agents-our-approach-with-muse), [file uploads](https://www.meta.com/help/superintelligence/1331373868832401/) and [browser actions](https://www.meta.com/help/superintelligence/2124746764949121/). | Test JSON and binary POST separately. Processes reading user data can trigger Sentinel approval. Use the browser editor if necessary. No connector setup is involved. |
| Grok Bot | Its [cloud computer](https://docs.grok.com/grok-bot/computer-and-apps) has a shell and browser, supports [attachments](https://docs.grok.com/grok-bot/files-and-results), and has [outbound access subject to network policy](https://docs.grok.com/grok-bot/security/network-and-connectivity). | Test with a personal Bot. Follow its [secret input guidance](https://docs.grok.com/grok-bot/vault) for credentials. Other Bots on the account can share files and browser sessions. |

### Verification on each host

Use a disposable Tab, a synthetic image with known lines and a second
isolated owner. Record agent, plan, device, mode, permissions, date and
observed results. Run the same checks on Work, Dots, Claude chat, Cowork,
Muse and Grok Bot. Start without plugins or a linked Share account.

1. GET the public guide and confirm its content. Also start from a
   copied prompt with a JSON POST and no prior guide fetch. Verify the
   correct title and a read using the bearer header.
   Test owner access separately with a short-lived token.
2. Attach the test photo to the conversation. Confirm the agent can send
   the actual attachment to Share and retrieve its preview. Test JPEG and
   a near-limit image. Record any host approval or transformation.
3. Complete the two-receipt example, reopen, correct the coffee split and
   compare the saved totals with Share. Test a lost response and revocation.
4. Report **direct** only after successful attachment, mutation and readback
   without file re-selection. Record **picker required**, **browser only**,
   **blocked** or **untested** separately. Never infer success from a 200
   response alone. Do not work around provider or workspace restrictions.

## Rollout and verification checklist

1. **Deploy the backend and frontend together.** The backend runs migrations
   0023–0027 at startup, even with agent access disabled. Historical currency
   warnings can only be restored from surviving scans matching a photo digest
   or revision. New scans persist currency review until a different replacement
   photo arrives. The browser and agent use the same bill revisions. A separate
   receipt version refreshes photos on replacement.
2. **Check ingress.** Set `PUBLIC_BASE_URL` and `CORS_ALLOWED_ORIGIN` to the
   canonical HTTPS origin. Local development may use HTTP on loopback.
   Protect port 8001 from direct public access. A host-local TLS proxy can
   use `FRONTEND_BIND_ADDRESS=127.0.0.1` in Compose. Forward bearer headers
   and bodies up to 10 MiB without redirects. Disable logging of private
   paths, headers and bodies. Verify the trusted proxy and rate limit settings.
3. **Set `AGENT_ENABLED=true` in the Compose environment.** Recreate
   both backend and frontend containers so the API and HTML agree.
   Test first with a disposable Tab on staging. Run one backend instance
   or use sticky routing
   for the in-memory references. Reopen after restarts. Set the flag back to
   false to disable the guide, API and new token creation. Existing tokens
   can still be revoked. Cleanup remains active.
4. **Verify each release.** Run Go race tests and vet against
   isolated Postgres and Redis, plus picker tests, frontend build and lint.
   Exercise real Caddy and converter containers with a fake extraction
   provider. Compare the example's IDs, cents, pending states and image
   with the owner and read-only views. Repeat on each target agent.
   Include the following regressions.
   - Check the initial HTML and HEAD on the home and edit pages. Verify
     both guide paths and the inline guide agree on staging, including
     the staging origin. Check both 404s and the absence of discovery
     when disabled. Verify access is required for data, reject mixed
     credentials and expired references, and check immediate revocation.
     Keep credentials out of API URLs.
   - First-time guest with a nested or view-only link, a concurrently
     signed-in owner, and setup at 390×844 with keyboard open, clipboard
     denied, multiple tokens, two out-of-order uploads and no background
     polling.
   - PDF disguised as JPEG on all upload paths, mixed image and PDF batch,
     and a two-page emailed PDF after intake cleanup. Verify rejected scans
     leave items, portions, total, stored photo and scan budget intact.
   - Simultaneous identical uploads with distinct request IDs across the
     same Tab, different owned Tabs and standalone History, legitimate
     equal-priced meals, separate chats on one link, lost responses and
     restart after object storage but before marking the upload ready.
   - Browser upload → agent replacement → browser scan, the reverse order,
     browser draft → agent total edit → blur, concurrent three-person even
     split and worker crash during finalization. Preserve drafts and avoid
     partial splits, stale extraction results and repeat charges.
   - Derived total with visible tip but missing final charge, retained total
     after a replacement, failed replacement scan on a balanced bill and
     a non-USD picker photo. Verify that no foreign amounts are applied.
   - Inspect the chat transcript for two receipts added to a named Tab.
     Expect one visibility notice before the first attachment, no extra
     confirmation and no repeated notice on retry. Check adding saved bills
     and replacing a shared photo too. A new private bill needs no notice.
   - Anonymous issuance denied, email and passkey accounts supported,
     one-time display, close and reopen, logout during creation, metadata
     isolation, expired token, independent revocation and source-account merge.
   - Start with no Tabs, upload to History, create a Tab, add and remove an
     owned bill, and verify the original survives. Try foreign IDs, direct
     writes with a read-only token, deletion without permission, mismatched
     credentials and revocation during a scan. Confirm no owner fallback.
   - Two Tabs in one chat, same-owner foreign bill, cross-bill portion,
     supplied owner cookie, invalid origin, revoked link during upload or
     scan, and removal before a queued job starts. Inspect outputs and logs
     for canary tokens, signed URLs and private fields.
   - Lost responses, duplicate uploads, concurrent 50th bill, stale price
     or name, late scan after a browser edit, replacement with portions,
     expired ticket, abandoned photo cleanup and worker restart.
   - Oversize, malformed and multi-frame input, disabled extraction,
     exhausted spend, manual fallback, duplicate names, negative items,
     unassigned free dish, absent versus zero total and a one-cent remainder.
