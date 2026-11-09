# Email receipt intake

Status: proposed implementation plan; no application changes yet.

## Goal and proposed MVP

Forward a receipt to a configured address, such as `receipts@share.simeon.dev`.
Share reads a receipt in the message body, an inline image, an attached image,
or a PDF, creates a draft bill, and emails back **“Review and split”**. Opening
that link lets the recipient claim the draft, correct items, add people, assign
shares, and generate the existing read-only share link.

- Inbound: Forward Email HTTPS webhook, not a mailbox poller or SMTP server.
- Outbound: any standards-compatible SMTP relay, independently configured from
  Forward Email. Keep mandatory TLS (STARTTLS or implicit TLS).
- No account creation or login required in the default anonymous mode.
- One email creates at most one bill. A multi-page PDF may represent one receipt.
- Do not publish the receipt automatically. The reply contains a private claim
  link; public sharing remains an explicit action in the existing workspace.
- Failure to extract should still produce an editable draft where safe, with
  clear instructions to correct items or upload another receipt.

Out of scope initially: multiple independent receipts in one email, ZIP files,
password-protected PDFs, `.eml` attachments, automatic restaurant-email syncing,
processing replies as bill edits, and inferred people/assignments from prose.
Existing browser PDF upload need not ship with inbound PDF support.

## Existing building blocks and gaps

| Area | Current code | Planned change |
| --- | --- | --- |
| Delivery | `backend/internal/email`: `SendOTP`, generic SMTP transport | General message sending and receipt-ready/failure templates; preserve OTP behavior |
| Extraction | `internal/extraction`, `internal/llm`: one image input | Typed text/multi-image document input; preserve schema, recovery, accounting and call bounds |
| Orchestration | `internal/httpapi/receipt.go`: accounting, persistence and compression in handler | Shared receipt-processing service callable by HTTP and workers |
| Identity | `internal/auth`: anonymous users, OTP/passkey upgrade, owner-scoped queries | Bill-scoped, one-time draft claim; no implicit account login |
| Storage | `internal/receipts`: normalized JPEG in private local/S3 storage, deletion outbox | Private short-lived intake payloads and PDF rendering; preserve authorized receipt serving |
| UI | `frontend/src/screens/BillWorkspace.tsx`, existing share drawer | Claim landing/confirmation and intake status; reuse editing/sharing screens |
| Routing | `internal/httpapi/router.go`, `docker/Caddyfile` | Separate signed webhook route; browser claim APIs retain normal CSRF protections |

## End-to-end architecture

```text
Forward Email
  -> POST /api/inbound/forwardemail (separate router mount)
  -> bound body, verify signature, validate recipient and trusted sender metadata
  -> atomically persist intake/job (deduplicated)
  -> HTTP 200 promptly

Postgres-backed worker
  -> select receipt source and normalize text/images/PDF
  -> create one private draft and process with shared extraction service
  -> commit bill result + private claim + outbound outbox row

SMTP outbox worker
  -> send Review and split email, retry transient delivery failures

Recipient
  -> /intake#token=... -> explicit claim POST -> /bill/:id
  -> review, assign, settle -> existing /s/:viewToken when explicitly shared
```

Use Postgres as the durable queue, with `FOR UPDATE SKIP LOCKED`, leases,
bounded attempts and backoff. Redis remains rate/spend counters only. Initially
run bounded workers alongside the existing server; no new queue infrastructure
or independently deployed service is necessary. Stop workers gracefully on
shutdown and recover expired leases after restart.

## 1. Forward Email adapter

Configure one explicit alias with a webhook destination. Use a plan/configuration
that supplies a webhook verification key; do not expose unsigned intake.

- Verify `X-Webhook-Signature` as hex HMAC-SHA256 over the **exact HTTP body**,
  using a constant-time comparison, before JSON parsing. Support current and
  previous keys during rotation, loaded through the existing `_FILE` mechanism.
- Use parsed body/attachment fields with `?raw=false` to avoid receiving a second
  full MIME copy. Forward Email serializes attachment content as Node Buffer
  objects (`{"type":"Buffer","data":[...]}`), not ordinary base64 strings.
  Write an explicit Go adapter and validate byte values, sizes and counts.
- Capture sanitized real-provider fixtures before locking the adapter contract:
  recipients, sender, Message-ID, text/HTML, inline content IDs, attachments,
  authentication results and stable delivery metadata.
- Validate the actual delivered recipient against the configured intake alias;
  do not trust only the message's `To` header or enable a catch-all accidentally.
- Mount outside the browser API's Identify/CSRF middleware despite the `/api`
  prefix. Webhook authentication is the signature, not cookies or Origin.
  Give it separate ingress limits; a per-IP extraction limit would incorrectly
  group every sender behind Forward Email's infrastructure.
- Return **200**, not 202, only after durable persistence; duplicate deliveries
  also return 200. Storage/DB unavailability returns 5xx for redelivery. Invalid
  signatures return an authentication error. Authenticated unsupported content
  is recorded as terminal and acknowledged, not retried indefinitely.
- Start with a 32 MiB HTTP JSON limit, 10 MiB per decoded attachment, 15 MiB total
  decoded content, 20 MIME parts and 100 KiB selected text. Buffer-array JSON is
  much larger than the attachment itself: enforce both encoded and decoded
  limits and align reverse-proxy limits. Measure peak memory and adjust before
  launch; a nominal 10 MiB attachment need not fit the encoded limit.

Deduplication: use a confirmed stable provider delivery ID if available. Otherwise
use a versioned digest of normalized outer sender, intake recipient, Message-ID,
and canonical content/attachment digests. Do not rely on Message-ID alone or a
whole-webhook hash (delivery metadata can change). A unique DB constraint is the
race-safe gate. Keep a payload digest as separate diagnostic evidence. Retain a
content-free deduplication tombstone for 30 days after payload deletion; signatures
have no assumed timestamp/replay guarantee. Sender quotas also cover replays.

Provider reference: [Forward Email webhook FAQ](https://forwardemail.net/en/faq#how-do-i-use-webhooks).
The FAQ and public source differ on timeout/retry details; verify behavior with
the configured hosted service, keep the handler fast, and do not encode an
assumed retry count. See [inbound implementation](https://github.com/forwardemail/forwardemail.net/blob/master/helpers/on-data-mx.js)
and [request helper](https://github.com/forwardemail/forwardemail.net/blob/master/helpers/retry-request.js).

## 2. Receipt source selection and extraction

Deterministic selection before any paid model call:

1. One supported PDF or attached receipt image: use it, ignoring message prose
   except for bounded context where explicitly needed. Sniff actual file type.
2. Otherwise, a single substantive CID/inline image: use existing normalization.
3. Otherwise, prefer meaningful `text/plain`; fall back to HTML converted to
   plain text with table/line structure preserved.

Ignore only clearly non-receipt decorations. If there are multiple plausible
receipts or no usable content, do not guess or spend on every candidate: return
an explanation and a draft for manual entry/re-upload. Do not fall back to the
merchant footer after an attached PDF fails validation. Preserve forwarded
receipt content; stripping every quoted block would discard the intended input.

Never load remote HTML images, links, styles, or attachment URLs. Never render
inbound HTML in the app or run a browser against it. Treat email/PDF text as
untrusted data, not instructions to the model or tools. Model tools remain the
existing constrained extraction/calculator tools, with no network actions.

Introduce `ReceiptInput` (bounded text and/or ordered image pages) across the
strategy/provider boundary instead of pretending text or a PDF is JPEG bytes.
Update baseline, feedback and truncation recovery to preserve the complete
original document, and update benchmarks/fakes/tests. Keep the existing receipt
schema and integer-cent validation. Limit pages and input size, not just calls.

PDF support:

- Add a separate hardened document-renderer sidecar using a pinned maintained
  PDF renderer. Do not enable PDF/Ghostscript delegates in the image converter.
- MVP: render all pages of a PDF to bounded JPEGs, including scanned PDFs; avoid
  model-provider-specific native PDF APIs and an extra text-extraction branch.
- Proposed bound: 5 pages, 10 MiB PDF, fixed renderer concurrency of 1, strict
  CPU/memory/temp-disk/output-pixel limits and a 30-second timeout. Reject
  encrypted, corrupt or oversized documents without partial silent extraction.
- No network, credentials, shell interpolation or client-controlled filenames;
  non-root process, restricted filesystem, ephemeral workspace, explicit cleanup.
- Pass all receipt pages together as one bounded document, not one independently
  billed strategy run per page. Validate actual model multi-image support.

Extract a shared processing service from `handleExtract`: admission, durable
extraction-run tracking, reservation/reconciliation, strategy execution, validated
item/metadata persistence and image compression. Browser extraction must retain
its existing behavior. Email uses sender/job quotas rather than browser IP/session
identity, while sharing the global LLM budget and per-document call/cost bounds.

Commit extracted dishes, metadata and the job checkpoint transactionally. Do not
let a restarted job overwrite human edits or extract again after the draft is
released for claiming. Record upstream-call initiation durably; a worker crash
after sending a model request is ambiguous and must not trigger unbounded paid
re-execution. Treat ambiguous spend conservatively and finish with a usable
manual-review draft unless a bounded retry is explicitly budgeted. Delivery
retries must never rerun extraction.

## 3. Private draft claim, not account-wide magic login

The sender's email header is not proof of account ownership—even when the
webhook is signed. Do not find an existing user by that address and issue a
session for that account. Do not attach/merge email identities during ingestion.

- Create each intake draft under a temporary owner without an authenticated
  browser session. The worker does not create a public view token.
- Generate a random 256-bit claim token, store its hash, scope it to exactly one
  draft, and expire it 7 days after the reply is queued. Retain the sendable
  token only in the protected outbox payload until delivery/expiry.
- Put the token in a URL fragment, remove it from browser history immediately,
  and keep it in memory until submission. No token in access logs, analytics,
  referrers or error reports. Claim responses use `Cache-Control: no-store`.
- GET only renders a generic landing page; it never consumes the token. Require
  an explicit “Open this bill” action and same-origin CSRF-protected POST so
  mail link scanners/prefetchers cannot claim it by fetching a URL.
- On POST, atomically consume the token and transfer only this bill to the
  current browser identity. Concurrent claim attempts have one winner. An
  already-signed-in user imports the bill without changing accounts or moving
  any existing history. Anonymous-disabled mode requires normal login first.
- Once claimed, editing uses the current owner/session checks; the token grants
  no recurring edit or account access. A refresh uses the current session;
  a different device must use existing account recovery, not replay the claim.
- OTP/passkey history recovery remains an optional separate action. Warn that
  forwarding the private reply before claiming gives its holder the draft.

Expire unclaimed drafts on a short schedule (proposed: 7 days after claim-link
expiry), clean up temporary owner rows, and keep claimed bills on the existing
bill lifecycle. Use the existing deletion outbox for associated receipt objects.

## 4. Provider-neutral SMTP replies

Generalize `internal/email` to send a message DTO (recipient, subject, text/HTML,
Message-ID, optional Reply-To/In-Reply-To/References) rather than only `SendOTP`.
Keep OTP template construction separate and preserve its public behavior/tests.

- Reuse `SMTP_HOST`, `SMTP_PORT`, `SMTP_USER`, `SMTP_PASS[_FILE]`, `SMTP_FROM`
  and `SMTP_TLS_MODE`; no dependency on Forward Email's outbound API or SMTP.
- Add explicit auth mode configuration (`auto` / `none`) for relays that accept
  unauthenticated delivery over trusted TLS; reject inconsistent credentials.
  Require certificate verification and TLS 1.2+ for all supported production modes.
- Validate delivery config when OTP **or intake** is enabled. Currently SMTP
  validation is conditional on `EMAIL_OTP_ENABLED`; intake must work without OTP.
- Ready reply: short explanation, private “Review and split” URL, claim expiry,
  and “Review the items, add people, then create a share link.” No attached
  original receipt or automatically published split.
- Failure reply: clear safe reason and next action; include the manual draft link
  where possible. Never expose raw provider/parser errors or echo untrusted HTML.
- Send only to one validated outer sender, never the merchant inside forwarded
  content, arbitrary Reply-To, To/CC lists, or an address proposed by the LLM.
- Add `Auto-Submitted: auto-replied`; suppress replies to bounces, null reverse
  paths, auto-submitted/list messages, own sending addresses and loop markers.
  Sanitize and bound all thread headers; generate subjects locally.
- Outbox row is committed with the final draft state. Retry network/4xx failures
  with backoff; dead-letter permanent 5xx failures. Keep a stable outbound
  Message-ID across retries. SMTP acceptance is not inbox delivery; a crash
  after acceptance may cause a duplicate reply. Do not claim exactly-once SMTP.

Configure outbound SPF/DKIM/DMARC for the selected relay separately from the
Forward Email inbound MX/alias. Define an operator path for failed delivery and
expired links; do not silently create an unauthenticated resend endpoint.

## 5. Durable records, retention and abuse controls

Add migrations with up/down pairs under `backend/internal/db/migrations`:

- `email_intakes`: dedupe key, recipient, sender, bounded trusted auth metadata,
  payload reference/digest, source selection, bill ID, processing state,
  attempt/lease/backoff fields, safe error category and expiry timestamps.
- `bill_claims`: bill ID, unique token hash, expiry, consumed timestamp; redemption
  and bill transfer happen in one transaction.
- `email_outbox`: unique logical message key per intake/type, stable Message-ID,
  protected template payload, delivery state, attempts, lease/backoff and expiry.

Persist small payloads in Postgres or stage large content in private local/S3
storage using random object names and a separate intake namespace. Choose one
storage implementation in phase 1; the recommendation is private object storage
for payload bytes and Postgres for metadata/jobs. Acknowledge only after both
are durable. Handle orphaned staged objects and transaction failures with the
existing deletion-outbox pattern plus a staging reconciliation sweep.

Delete original message bodies, PDFs and unused attachments within 24 hours of
terminal processing; hard-expire abandoned staging after 7 days. Retain only
necessary safe status metadata/dedupe tombstones afterwards. Accepted receipt
previews follow bill expiry. Document existing extraction telemetry retention:
raw model responses can echo email text, so new intake data must not acquire an
unbounded retention path through telemetry.

Trust only Forward Email's authenticated payload metadata, never sender-inserted
`Authentication-Results`. Before launch, prove the adapter's DMARC alignment or
validated ARC policy using real fixtures. MVP should quarantine/drop mail without
acceptable aligned authentication: no paid extraction and no backscatter reply.
Authentication is an abuse gate, not permission to read an existing account.

Add sender, recipient and global admission/extraction/reply quotas, queue-depth
and staging-storage limits, and worker concurrency limits. Fail closed for paid
work when quota/spend controls are unavailable. Keep malformed-file and token
security limits active even when development rate limits are disabled. Log IDs,
categories and timings—not bodies, addresses, attachment names or claim links.
Track queue age, processing latency, extraction cost, duplicate deliveries,
auth failures, delivery retries and dead letters without high-cardinality PII.

## Implementation sequence and acceptance gates

1. **Shared processing + outbound foundation.** Extract receipt orchestration;
   generalize SMTP messages/auth config; add regression tests proving existing
   browser extraction accounting, compression, authorization and OTP still work.
2. **Intake persistence + Forward Email adapter.** Migrations, private staging,
   exact-body signature checks, trusted metadata, deduplication, leases and a
   durable 200 response. Test real sanitized webhook fixtures and redelivery.
3. **Text/document input.** Generalize strategy/provider requests; implement safe
   HTML-to-text and source selection; add hardened PDF renderer and multi-page
   receipt preview storage/serving. Preserve existing single-image routes; use
   explicit authorized page routes for PDF previews rather than exposing PDFs
   or incorrectly labeling them JPEG. Benchmark real body/PDF/image fixtures.
4. **Claims + reply outbox.** Atomic claim consumption/ownership transfer,
   scan-safe landing page, draft/failure replies, retry/dead-letter behavior,
   workspace status and existing edit-to-share flow.
5. **Hardening + rollout.** Cleanup, staging reconciliation, sender/global quotas,
   loop/backscatter protections, metrics, `.env.example`, Compose secrets/renderer
   wiring, Caddy routing/body limits and operator runbook. Gate behind
   `EMAIL_INTAKE_ENABLED=false` by default; start with allowlisted senders, then
   enable general use after end-to-end verification.

Tests must cover: plain/HTML forwarded receipts, CID images, one/multi-page and
scanned PDFs, ambiguous sources, corrupt/encrypted/oversized files, remote-content
and prompt-injection attempts, signature byte sensitivity, wrong recipient,
auth failures, replay/concurrent delivery, DB/storage outages, worker restart at
each checkpoint, ambiguous upstream calls, exhausted budgets, SMTP TLS/auth and
transient/permanent failures, auto-reply loops, concurrent/expired/used claims,
link scanners, cross-account isolation and expiry cleanup. Use real Postgres/
Redis with test-isolated keys, hardened renderer container tests, and a fake SMTP
server inside the test harness (no permanent dev SMTP catcher).

Final acceptance: forward real body-only, image and multi-page PDF receipts
through Forward Email; receive via the configured SMTP relay; explicitly claim
in a fresh browser; correct items, assign people and share; open the share link
without cookies and verify it remains read-only. Repeat a webhook and restart a
worker without creating a second bill or replaying completed extraction. Browser
verification uses the project's headed `~/bin/agent-browser` workflow. Provider/DNS
changes, deployment and live infrastructure actions require operator confirmation.

## Defaults to confirm before implementation

- Exact intake address and outbound From/Reply-To identities.
- One private claim link, with public sharing only after review (recommended).
- Bill-scoped import rather than automatic account-wide login (recommended).
- Five-page PDF limit, seven-day claim lifetime and proposed retention windows.
- Policy for legitimate mail that cannot pass the validated DMARC/ARC gate.
