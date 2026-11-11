# Durable email intake

Integration surface:

- `New(pool, Options, authManager, emailSender, prepare, process)`
- `HandleWebhook`: mount outside Identify/CSRF; POST only; align ingress body
  limit with the 32 MiB application bound.
- `Run(ctx)`: start once per server; one extraction worker and an independent
  SMTP/cleanup worker. Both stop on cancellation. `ProcessOnce` is a deterministic
  test/operator iteration (cleanup, one intake, one delivery).
- `PrepareFunc` must honor cancellation, normalize/render one selected source,
  return bounded `llm.ReceiptInput` and a stored preview path (empty for text).
  Intake persists that path with the normal owner-scoped store, queues failed
  persistence for deletion, then invokes `ProcessFunc`.
- `ProcessFunc` must honor the six-minute context deadline, retain global paid
  admission/accounting controls, and persist extracted bill data. Its commit is
  independent of intake finalization: the durable pre-call checkpoint ensures
  recovery never repeats an ambiguous/completed paid call. Recovery preserves
  any committed extraction and sends a manual-review draft.
- Finalization atomically resets the private draft's seven-day expiry, creates
  auth's 20-minute one-use **account login** link and queues its reply. Ingestion
  never attaches email, merges users, creates sessions, or creates public tokens.
  Auth redemption must require explicit confirmation and extend the redeemed bill
  to permanent owner-managed storage. Only unclaimed drafts have a seven-day `draft_expires_at` deadline; ordinary and redeemed bills do not expire.

## Provider contract and conservative policy

Inspected public provider source:

- https://github.com/forwardemail/forwardemail.net/blob/master/helpers/on-data-mx.js
- https://github.com/forwardemail/forwardemail.net/blob/master/helpers/get-headers.js
- https://github.com/postalsys/mailauth/blob/v4.12.0/lib/dmarc/verify.js

Use `?raw=false`. The webhook serializes mailparser's `from.value`, `messageId`,
`text`, `html` (string or false), attachments' Node Buffer content; it overrides
`headers` with the original string-valued header object, adds actual
`recipients: string[]`, `session.sender` (SMTP envelope), and top-level mailauth
`dmarc`, `spf`, `dkim`, `arc` objects. HMAC-SHA256 hex authenticates exact raw JSON
bytes before parsing, with current/previous key rotation.

Only top-level `dmarc.status.result == "pass"` is accepted, with an exact
attestation of the single outer sender's domain. Newer mailauth puts it in
`status.header.from`; provider-pinned mailauth 4.12.0 puts the organizational
domain in `header.from` and exact author domain in `header.d`. The latter shape
requires `header.d` equal to the outer domain and a dot-delimited `header.from`
suffix. Missing/mismatched attestation fails closed, never suffix-only acceptance.
Inner Authentication-Results is never authoritative. **ARC-only mail is rejected**:
the public webhook does not export the provider's `session.isTrustedArc` verdict,
and a cryptographic ARC pass alone is not an attested trusted/aligned sender.
Unknown/mismatched metadata, null envelope, auto/list/bounce mail and own-address
loops get durable terminal records with no extraction or backscatter reply.
Tests use source-derived synthetic fixtures, not captured hosted-provider mail;
real sanitized fixtures and end-to-end forwarding remain rollout gates.

Selection prefers one attached PDF/image, then one substantive inline image
(at least 8 KiB), then meaningful text or bounded non-rendering HTML-to-text.
Multiple plausible sources or any unsupported non-inline attachment produce a
manual draft without paid work. No attachment validation failure falls back to
message prose. Remote URLs/attributes are never fetched or rendered.

## Bounds and retention

Durable admission is serialized with a transaction advisory lock, fails closed
on database failure, and checks rolling 24-hour counts: 10 messages per sender,
200 globally (also the sole configured recipient), 1000 nonterminal jobs, and
256 MiB retained source bytes. Duplicates do not consume new capacity. Maximum
HTTP body 32 MiB; at most two concurrently buffered/parsed webhook requests per
Service (excess requests get 503 + Retry-After before body allocation); decoded
attachment 10 MiB; decoded total 15 MiB; 20 parts;
selected text 100 KiB; HTML conversion input 1 MiB. Buffer-array expansion means
some nominally permitted attachments will exceed the encoded limit first.

Selected source bytes live only in Postgres, are due for purge at terminal+24h
(or seven-day abandonment), and cleanup runs every two seconds while enabled.
Thirty-day digest/status tombstones remain for replay detection. Intake raw model
response bytes expire after seven days; spend/accounting rows remain. Existing
bill cleanup owns preview deletion; intake reaps temporary anonymous users only
when they have no bills, sessions, email or passkeys. User merge/deletion cannot
cascade intake/outbox records. The shared `Store.CleanupEmailIntakes` also runs
from global hourly cleanup even when intake admission is disabled. It clamps
still-unclaimed bills to seven days and prunes sign-in history after seven days.

A processing checkpoint gets a 15-minute fenced lease, exceeding the complete
six-minute prepare/extract context. Expired leases finish manual review without
another paid callback. SMTP has a two-minute fenced lease and 30-second timeout,
stable Message-ID, at most six attempts, and 1/2/4/8/16-minute bounded backoff.
SMTP 5xx (`textproto.Error` or go-mail's `ErrorCode()`) is permanent; 4xx/network
errors retry. Stop rather than send/reissue a link that would expire before its
next attempt. Plaintext tokens are erased on delivered/dead/expired states.
SMTP acceptance followed by a crash can cause a duplicate with the same ID;
exactly-once SMTP delivery is not claimed.

Dead/expired rows are operator-visible via `email_outbox.state`; there is no
unauthenticated resend API. Do not print token/recipient columns to public logs.
A crash between the shared preparer's storage write and receipt-path persistence
can leave an orphan preview, as with the shared upload pipeline. Durable staging
of selected original source bytes does not eliminate that separate storage gap;
shared storage reconciliation is still needed.

## Validation

`go test ./internal/intake` runs pure/parser/HTTP tests. Real PostgreSQL tests
require `INTAKE_TEST_DATABASE_URL` pointing to a disposable database named
`email_worker` (guarded because tests truncate application tables). Migrations
are applied through the actual embedded migration runner. Integration tests cover
concurrent redelivery, quotas/storage caps, process recovery/fencing, atomic
login/outbox rollback, SMTP retry/permanent/expiry behavior, source/telemetry TTL,
preview persistence and merge-safe ownership. Integrated build/browser verification
is recorded in `docs/email-intake-runbook.md`; hosted Forward Email and real SMTP
inbox delivery remain rollout gates. This package does not deploy or mutate
provider settings.
