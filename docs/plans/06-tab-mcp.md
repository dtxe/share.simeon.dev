# Manage Share receipts and Tabs from an agent

**Proposed.** Offer two ways to connect. Both use the same receipt pipeline,
bill editor and split engine. Keep the browser editor usable alongside the agent.

| Use case | Connector URL | What the user provides |
| --- | --- | --- |
| Edit one shared Tab | `https://share.simeon.dev/api/mcp` | Paste a **Can edit** link into chat. No Share sign-in required |
| Manage my own receipts and Tabs | `https://share.simeon.dev/api/mcp/owner` | Generate a personal token while signed in and save it once in the connector's bearer token field |

Use distinct connector names **Share Tab** and **My Share**. If both are
configured, a pasted link always selects Share Tab. Never retry a denied
guest action with the owner's credentials.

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
2. Per photo, call `upload_receipt_file` or `begin_receipt_upload` followed
   by a binary PUT. Pass the resulting `uploadId` to `attach_receipt` with
   no existing destination for a new bill. Before attaching, name the Tab
   and explain photo visibility once for the batch. Track each photo by its
   own IDs.
3. Poll `get_receipt_status` with the returned `scanId`. Call `get_bill`
   for saved dish IDs, actual total and latest bill revision. Compare with
   the original photo or `get_receipt_image` if a line looks wrong.
4. Call `edit_bill` once per bill for corrections, people and shares.
   Call `get_tab`, then `match_people` for all confirmed matches together.
   Finish with `get_tab` and report saved changes, amounts and open questions.

## Access and privacy

Use a remote [Streamable HTTP](https://modelcontextprotocol.io/specification/2026-07-28/basic/transports/streamable-http)
handler in the Go server. Use the Go MCP SDK with a protocol version tested
against each host. Support tool discovery before opening a Tab. Mount both
MCP endpoints and the upload endpoint separately from browser Identify and CSRF in
`backend/internal/httpapi/router.go`. Keep the existing browser protections.
Allow server clients without Origin, reject unapproved Origins, ignore
cookies and anonymous identity headers, cap bodies and send `no-store`.
Caddy already proxies `/api/*`. Verify JSON responses through the proxy.

### Pasted edit link

1. `open_tab({editUrl})` accepts only the configured public origin and
   canonical `/edit/te_<43 base64url characters>` path. Trim surrounding
   whitespace. Reject credentials, query strings, fragments, encoded path
   tricks, view links and owner URLs. Parse locally and look up the token
   exactly as `identifyTabGuest` does. Never fetch a pasted link. For a
   view link, explain where to copy **Share Tab → Can edit**.
2. Return a random opaque `tabRef`, expiry and the same summary as `get_tab`.
   Keep a bounded in-process map from 128-bit random references to Tab ID
   and edit-token digest, expiring after 30 minutes idle. Reopen from the
   original chat on expiry or server restart. Multiple Tabs can coexist.
   Require the reference explicitly on every subsequent tool. Never use
   the last opened Tab, an MCP connection or a Tab UUID as authority.
3. Load the current token and owner for that Tab and compare the digest on
   every call. Construct `store.WithTabGuest` only on success. Preserve
   `store.billAccess`, membership and owner checks inside transactions,
   including after conversion or extraction. Bind uploads and jobs to the
   same Tab and token digest so reopening works and link rotation or
   revocation invalidates outstanding access. No new account, OAuth flow,
   long-lived agent key or Redis identity store.
4. The chat and host tool history may contain the original paste. Tell the
   agent to pass it only to `open_tab`, never browse it, quote it back,
   save it to memory or include it in notes. Keep the reference and upload
   ticket out of user-facing summaries too. Disable argument/body logging
   and redact validation errors, tracing, proxy logs and crash reports.
   Log tool name, request ID, timing and outcome. Never forward capabilities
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
user to the owner UI for those actions. Share tracks consumption. It cannot
infer who paid or initiate transfers.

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

> Find my November train receipts and add them to a new Tab called Lisbon.
> Add this hotel receipt too. Leave my lunch receipt in History for now.

The user can start with an empty account. A private bill can live in History
without a Tab. Connecting an agent never requires enabling a share link.

### Generate and revoke a personal token

1. Add **Your account → MCP access** in `ProfileDrawer`. For anonymous
   visitors show the existing email and passkey setup actions. After sign-in,
   show the owner endpoint, active tokens and **Generate token**.
2. Ask for a short label such as “Muse on my phone”. Default to **Manage
   receipts and Tabs** with a 90-day expiry. Also offer **Read only** and
   30 or 365 days. Explain that access covers existing and future bills,
   photos, notes and Tabs. Offer a separate **Allow deleting bills and Tabs**
   checkbox for management tokens, off by default. Explain that editing a
   shared bill updates its live views.
3. Show the secret once with **Copy token** and **Copy server URL** as
   separate actions. Tell users to choose bearer authentication in the
   connector, paste the token in its credential field and test with
   `list_bills`. Keep personal tokens out of chat, tool arguments and URLs.
   Clear the secret on dismissal or identity change, including a late
   response after logout. Never put it in query caches, analytics, storage
   or logs. If lost, create a replacement and revoke the old token.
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
Never accept an MCP token, Tab link or caller-supplied user ID here.

| Browser route | Contract |
| --- | --- |
| `POST /api/me/mcp-tokens` | Validate `{label, access, allowDelete, expiresInDays}`, rate-limit issuance per account and return 201 with metadata and the one-time `token` |
| `GET /api/me/mcp-tokens` | Current account's metadata only, including revoked and expired status |
| `DELETE /api/me/mcp-tokens/{id}` | Set `revoked_at` for this owner, return 204 even if already revoked, 404 for missing or foreign IDs |

Add a paired migration for `mcp_tokens`. Store a UUID, `user_id` referencing
`users` with `ON DELETE CASCADE`, label, unique SHA-256 digest, last four
characters, `access` (`read` or `manage`), `allow_delete`, and timestamps
for creation, expiry, last use and revocation. Enforce that deletion requires
management permission. Index by owner. Generate `share_mcp_` plus 32 random
bytes encoded as unpadded base64url, following `auth/session.go`. Hash the
entire prefixed value. Do not store a retrievable copy. During account
merges, delete the source account's tokens with the source user row.
Never transfer them to the surviving account.

### Owner request boundary

- Require exactly one `Authorization: Bearer <personal-token>` header over
  HTTPS on every owner request, including discovery. Return 401 for absent,
  invalid, expired or revoked credentials. Reject owner credentials on the
  guest endpoint. The binary PUT still accepts only its upload ticket.
  Do not issue browser sessions or accept credentials from cookies, query
  parameters or MCP arguments. Redact Authorization at ingress and in
  application traces. Never forward it to file hosts or the extractor.
- This is manual [bearer header](https://www.rfc-editor.org/rfc/rfc6750#section-2.1)
  configuration. Test each host's credential support. A client requiring
  [MCP OAuth discovery](https://modelcontextprotocol.io/specification/2026-07-28/basic/authorization)
  needs a separate OAuth integration for account access. Keep the guest
  route available and never suggest pasting a personal token as a workaround.
- Resolve a live token to its owner, token ID and permissions per request.
  Filter tool discovery by permissions and enforce them again on invocation.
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

### Owner tool contract

On the owner endpoint omit `open_tab` and `tabRef`. Use an explicit `tabId`
for Tab operations. For a bill outside a Tab use its `billId` directly.
With **Read only**, expose `get_tab`, `get_bill`, `get_receipt_image`,
`get_receipt_status` for the issuing token's jobs, and the two list tools
below. **Manage** adds the shared writes and owner operations below.

| Owner-only tool | Inputs and behavior |
| --- | --- |
| `list_bills` | Page through owned bills, including standalone bills. Filter by title or merchant, date range, receipt presence or Tab. Return IDs, dates, totals, readiness, receipt presence and Tab memberships |
| `list_tabs` | Page through owned Tabs with optional title search. Return IDs, titles, bill counts and revisions |
| `create_tab` | Create a private Tab from a title and 1–50 distinct owned bill IDs. Return the new Tab, revision and pending people |
| `update_tab_bills` | Apply explicit `addBillIds` and `removeBillIds` to a given `tabId` and `revision` atomically. Mention photo visibility and guest editing before adding bills. Preserve unchanged memberships and matches. Allow empty Tabs. Removing a bill keeps it in History |
| `delete_bill`, `delete_tab` | Require delete permission, explicit user intent and a preview showing affected memberships. Confirm against the previewed revision and membership set. Bill deletion removes memberships and queues the receipt for deletion. Tab deletion preserves all source bills |

Owner `get_bill` and `edit_bill` also support bill notes, with a reminder
that existing bill links show them. For `create_bill` and both upload tools,
omit `tabId` to create a standalone bill or supply it to append a new bill
to that owned Tab. For an existing `billId`, a supplied `tabId` must already
contain it. Bind the destination at upload creation. Only
`update_tab_bills` changes existing memberships. Keep token administration,
login settings, and creating or rotating public and edit links in the browser.

For the Lisbon example, call `list_bills`, disambiguate uncertain matches,
then `create_tab` with the train bill IDs. Upload the hotel photo with the
new `tabId`, attach and poll, review the saved bill, assign and match people
as instructed, and finish with `get_tab`. If no train bills exist, upload
the hotel bill privately first and use its ID to create the Tab.

## Shared tool contract

Publish strict object schemas with descriptions and examples per
[MCP tools](https://modelcontextprotocol.io/specification/2026-07-28/server/tools).
Use camelCase, integer cents, ISO dates, stable IDs and empty arrays.
Return structured results with a concise text equivalent usable by text-only
clients. Mark reads, writes and destructive operations accurately. Reject
unknown fields. The table omits the guest `tabRef` after open, the owner
destination fields described above and `requestId` on writes.
Keep summaries compact. Page long lists with explicit continuation cursors,
keeping totals independent of pagination. Never silently truncate a roster.

| Tool | Inputs | Result or effect |
| --- | --- | --- |
| `open_tab` | `editUrl` | Reference, expiry, Tab summary and upload options |
| `get_tab` | optional `billId` detail filter | Title, public notes, revision, bill summaries, canonical people, contributions, bill-person mappings, pending matches, suggestions, totals and tasks. Filter details only, always label whole-Tab totals |
| `update_tab` | `revision`, optional `title`, `notes` | Patch supplied fields only. Empty notes clear them. Return updated summary |
| `match_people` | `revision`, `groups[]` with optional existing `id`, `name` and `members[]` of `{personId, expectedName}` | Assign listed bill people to existing or new Tab people, rename, combine or separate them. Return changed mappings, revision and remaining pending entries |
| `get_bill` | `billId` | Bill revision, title, merchant, date, total, receipt presence, scan status, people, dishes, portions, calculated breakdown and outstanding tasks |
| `create_bill` | initial bill edits | Atomically create a manual bill, appending it if a Tab is targeted, and return the bill and created IDs |
| `edit_bill` | `billId`, `billRevision`, edits, optional `dryRun` | Validate and apply one atomic batch, or preview its effects. Return updated bill, ID mappings and affected assignments |
| `begin_receipt_upload` | optional destination `billId` | Issue one upload ticket and `uploadId`. Omit destination for a new bill |
| `upload_receipt_file` | host file object, optional `billId` | Native attachment adapter where available. Return staged `uploadId` |
| `get_receipt_status` | `uploadId` or `scanId` | State, associated IDs, retry interval or safe error, and next action |
| `attach_receipt` | `uploadId`, existing target's `billRevision` if applicable, `scan` default true, replacement flags | Mention photo visibility before attaching to a Tab or replacing a shared photo. Consume upload, append or update the bound bill, return `billId`, revision and optional `scanId` |
| `scan_receipt` | `billId`, `billRevision`, replacement flag if needed | Scan the stored photo without uploading again. Return `scanId` |
| `get_receipt_image` | `billId` | On demand, return a bounded JPEG preview as MCP image content for visual verification, without a credentialed URL |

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
  "tabRef": "<ref>", "requestId": "dinner-split-1",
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

## Getting the actual photo into Share

Make upload independent of any particular chat product. The MCP
[file transfer proposal](https://blog.modelcontextprotocol.io/posts/exploring-file-uploads-and-downloads-in-mcp/)
is optional. A path on an agent's computer is meaningless to the Go server.
Never ask the model to transcribe base64, make a receipt public or send the
edit link to a file service.

1. **Host with file access and HTTP.** `begin_receipt_upload` returns
   `{uploadId, method, url, uploadToken, expiresAt, maxBytes, formats}`.
   The agent's file tool streams the selected attachment as the raw body
   of `PUT /api/mcp/receipt-upload` on the configured Share origin, using
   `Authorization: Bearer <uploadToken>` and `Content-Type: application/octet-stream`.
   No redirects. Use a random, single-use, write-only ticket valid for ten
   minutes for this upload alone. Return `{uploadId, state: "ready"}`.
   Check status after a lost response. A second PUT cannot replace bytes.
2. **Host with native file inputs.** Map the host's file object into the
   same staging service. For [ChatGPT file parameters](https://developers.openai.com/plugins/reference),
   declare `_meta["openai/fileParams"] = ["file"]` and the four documented
   fields, requiring only `file_id` and `download_url`. Enable this adapter
   only for verified HTTPS file origins. Constrain outbound connections to
   approved public destinations, validate resolved addresses at dial time,
   disable redirects, credentials and proxies, bound time and bytes and
   discard temporary URLs. Never expose a generic URL fetch tool.
3. **Host without either capability.** Offer a Share file picker at
   `/receipt-upload#<uploadToken>` as an explicit fallback. Strip the
   fragment on load, select one image, PUT with the same ticket, then let
   the agent continue from status. The picker can only stage a file. It
   cannot read or edit the Tab. If the user provides text instead, use
   manual bill entry. Start with browser-supported receipt images. PDF
   rendering would require a separate integration with email intake.

### Upload and scan lifecycle

- Record a bounded Postgres upload row with ticket hash, guest or owner
  binding, optional Tab, target or reserved new bill UUID, expiry and state.
  Claim it atomically before accepting bytes. Enforce 10 MiB on the stream
  even without Content-Length.
  Use `ReceiptStorage.Save` and the existing converter for magic-sniffed
  JPEG, PNG, WebP, HEIC, HEIF and AVIF. Keep current pixel and normalized
  output limits. Store only the private object pointer. Expire abandoned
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
  Preserve entered totals as `ApplyExtractedReceipt` does. Report extracted
  versus saved totals when they differ. Keep diners. On failure retain the
  attached photo and prior items, flag them for review and support manual
  correction. Never silently create another bill to retry a scan.
- Use a bounded in-process worker with a Postgres job row so long scans
  survive MCP timeouts. Return quickly and poll with backoff. Upload states
  are `waiting → receiving → ready → attached`. Scan states are
  `queued → running → succeeded`. Expose failed, expired or conflicted
  outcomes and a manual-review state for interrupted paid work. Recheck
  the issuing credential before paid work and before saving. Reuse the per-IP windows,
  durable five-scan bill cap, spend reservation, telemetry, validation and
  compression from `receipt.go` and `receiptprocessing.Service`. Charge the
  initiating request, never the worker IP. Commit scan success with the
  bill update. Do not automatically rerun an uncertain provider call.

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
- Deduplicate writes by credential (Tab and link digest for guests, owner
  and token ID for personal tokens), tool and caller-generated `requestId`
  for 24 hours. Store a canonical payload digest and resulting
  IDs in the same transaction. Exclude transient references and file URLs.
  Recheck access before replay, return the original IDs with fresh state,
  reject changed payloads and never enqueue a second scan. After the replay
  window inspect current bills before retrying creation. Reissue a lost
  waiting ticket by invalidating the previous ticket. Restrict a bill to
  one active scan. Flag likely duplicate merchant/date/total combinations
  for review without automatically merging legitimate repeat purchases.
- Use tool errors with `isError`, `code`, safe message, `retryable` and
  optional `retryAfterSeconds` or field paths. Distinguish expired reference,
  unavailable access, stale revision, full Tab, invalid input, expired upload,
  rate limit, budget and failed scan. Hide foreign versus nonexistent IDs.
  Status must identify what already persisted. After a timeout, look up the
  operation or replay the same request ID before attempting a new write.

## Delivery and acceptance

1. **Prove the host path first.** Behind a disabled-by-default feature flag,
   exercise discovery, open, read, write and a disposable image upload from
   Muse and Dots separately. Record protocol version, connector setup,
   attachment transport, permissions, timeout and image-result support.
   Check [Muse connector guidance](https://platform.muse.ai/docs) and
   [ChatGPT custom MCP setup](https://help.openai.com/en/articles/12584461-connecting-custom-mcp-servers-in-chatgpt).
   A host passes autonomous upload only if the original attachment reaches
   Share without re-selection. Report picker-only support separately.
2. **Build the common operations.** Extract guest and owner authorization,
   snapshots and transaction helpers. Add paired up/down migrations for
   revisions, request deduplication, uploads and jobs. Implement manual
   editing and matching, then staging, attachment, scan and recovery.
   Keep cleanup running when disabled. Apply global, invalid-link and
   bill-creation limits as in the browser. Document setup with a synthetic
   link and the example conversation.
3. **Add personal access.** Ship the token migration, browser management
   API, owner endpoint and account tools together. Enable token creation
   only when the owner endpoint is enabled. Keep revocation available if
   owner MCP calls are temporarily disabled. Document which hosts accept
   a bearer token independently of which support direct attachments.
4. **Verify before enabling.** Run Go tests, race tests and vet against
   isolated Postgres and Redis, plus picker tests, frontend build and lint.
   Exercise real Caddy and converter containers with a fake extraction
   provider. Compare the example's IDs, cents, pending states and image
   with the owner and read-only views. Then repeat on both target agents.
   Include the following regressions.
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
