# Email receipt intake

## What users do

Forward one receipt to the configured intake address. Supported sources are email
text/HTML, an attached or inline image, and a PDF of up to five pages. The reply
contains **a single-use account sign-in link, valid for 20 minutes**. It opens the
imported bill after an explicit confirmation. Do not forward that private reply:
its link grants access to account history, just like an email OTP.

Review extracted amounts, add people, assign items and use the existing Share
button. No public share link is created or sent automatically. Unsupported or
ambiguous receipts become manual-entry drafts with an explanatory reply. Messages
failing sender authentication or loop checks are suppressed without a reply.

An expired link can request a replacement to its original mailbox. The server
derives the mailbox and draft from the prior token; callers cannot select a
foreign bill. A different signed-in account requires an explicit switch and is
never merged into the target account. Anonymous history can merge, as with OTP.

## Configuration and deployment

Live DNS, provider configuration and deployments require operator confirmation;
these are instructions, not actions already performed by the implementation.

1. Set up an explicit alias (not a catch-all) with Forward Email. Use its HTTPS
   webhook recipient, pointing to:

   ```text
   https://YOUR_APP/api/inbound/forwardemail?raw=false
   ```

   Keep attachments enabled. The adapter uses parsed fields and Node Buffer
   attachment objects, not a duplicate raw MIME payload. The Forward Email setup
   must provide a webhook signing key; unsigned intake is not supported.

2. Copy the domain's **Webhook Signature Payload Verification Key** into
   `secrets/forwardemail_webhook_key.txt`, readable only by the operator. Never
   commit this file. The receiver verifies HMAC-SHA256 over exact JSON bytes.

3. Set application configuration (see `.env.example`):

   ```dotenv
   EMAIL_INTAKE_RECIPIENT=receipts@YOUR_DOMAIN
   PUBLIC_BASE_URL=https://YOUR_APP
   CORS_ALLOWED_ORIGIN=https://YOUR_APP
   EMAIL_PROVIDER=smtp
   SMTP_HOST=YOUR_RELAY
   SMTP_PORT=587
   SMTP_TLS_MODE=starttls
   SMTP_AUTH_MODE=auto
   SMTP_USER=YOUR_USER
   SMTP_FROM=Share <share@YOUR_DOMAIN>
   ```

   Put the SMTP password in the existing `secrets/smtp_pass.txt`. Port 465 with
   `SMTP_TLS_MODE=smtps` is also supported. Trusted relays without SMTP AUTH use
   `SMTP_AUTH_MODE=none` with both username and password empty; TLS and certificate
   verification remain mandatory. Outbound SMTP need not use Forward Email.
   Configure SPF, DKIM and DMARC for whichever relay sends outbound email.

4. Enable the optional Compose overlay, which mounts the signing secret and runs
   the hardened PDF renderer on the internal conversion network:

   ```sh
   docker compose -f docker-compose.yml -f docker-compose.email-intake.yml up -d --build
   ```

   Add `-f docker-compose.override.yml` only for a deliberately local development
   stack. The overlay enables `EMAIL_INTAKE_ENABLED=true`; the ordinary base stack
   defaults to disabled and requires no new secret file or renderer. Intake works
   with `EMAIL_OTP_ENABLED=false`. Set an LLM key and verify configured model
   text/multi-image support before expecting extraction to succeed.

5. Verify signed body-only, image and multi-page PDF messages end to end. Test a
   duplicate webhook: only one bill/reply should result. Confirm a fresh browser
   signs in only after the button click, then verify a separately generated share
   URL without cookies. Check outbound relay acceptance and actual inbox delivery
   separately. No hosted-provider delivery is implied by local test results.

For key rotation, configure `FORWARDEMAIL_PREVIOUS_WEBHOOK_KEY[_FILE]` temporarily
alongside the new key, using an additional mounted Docker secret if using `_FILE`.
After provider redelivery overlap is complete, remove the previous key. Never put
keys in endpoint query strings.

## Limits and unsupported cases

- HTTP payload: 32 MiB; each decoded attachment: 10 MiB; aggregate decoded content:
  15 MiB; MIME parts: 20; selected text: 100 KiB. Buffer-array JSON has significant
  overhead, so a 10 MiB file can exceed the HTTP limit.
- PDF: five pages, 30-second rendering deadline, bounded JPEG dimensions and a
  single renderer process at a time. Encrypted/corrupt PDFs fail closed. The saved
  bill preview shows the **first page only**; extraction sees every accepted page.
- No remote images/URLs are fetched. ZIPs, attached `.eml` files, multiple plausible
  receipt attachments and unrelated document formats are not processed as receipts.
- Provider-attested aligned **DMARC pass** is required. ARC-only messages are not
  accepted: Forward Email's payload does not expose a trusted ARC-sealer policy.
  Ordinary manual forwarding from an authenticated mailbox is the intended flow.
- Durable admission caps: 10 messages/sender/day, 200 globally/day, 1,000 queued or
  processing messages, and 256 MiB retained source bytes. Login resend has separate
  mailbox/global and per-IP limits. Shared LLM reservation/call bounds and daily
  spend caps apply. A dependency outage does not bypass paid-work admission.
- Automatic messages, lists, bounces, null reverse paths and own-address loops are
  suppressed. Reply-To and quoted merchant addresses never select the recipient.

## State, retries and privacy

Postgres stores intake source bytes temporarily, job checkpoints and the outbound
outbox. Redis remains rate/spend counters only. No new external queue is required.
`email_intakes` and `email_outbox` expose safe state/error categories for operator
inspection. Do not dump bodies, tokens, addresses or raw model responses into logs.

A webhook receives HTTP **200 only after durable admission**; duplicates also get
200. DB/capacity failures return 503 for redelivery. Signature failures reject the
request. Forward Email timeout/retry behavior must be checked against the hosted
provider; do not assume that every non-200 is retried identically.

Workers use leases and fencing. A checkpoint precedes extraction; if a process
crashes during an ambiguous paid call, recovery sends a manual-review draft rather
than silently paying to repeat it. Successful extraction is not rerun for SMTP
retries. SMTP uses stable Message-IDs and bounded backoff. A crash after SMTP
acceptance can still cause duplicate email—exactly-once delivery is not promised.
Never resend an expired account-access token.

Retention is automatic:

- Original source bytes and sender/thread metadata are scheduled for purge after
  24 hours terminal; abandoned sources expire after seven days. Cleanup runs on
  worker iterations and the global hourly sweep, including when intake is disabled.
- Plaintext outbound tokens are erased on delivery or terminal expiry/failure.
- Deduplication tombstones are retained for 30 days.
- Unclaimed drafts expire seven days after intake, even when interrupted receipt
  processing temporarily extended their bill expiry. Redeemed bills receive the
  normal indefinite, owner-managed lifecycle. Only still-unclaimed private drafts have a seven-day `draft_expires_at` deadline; redemption clears that deadline. Unused temporary owners and sign-in rows older than
  seven days are pruned; recent expired links remain available for safe recovery.
- Intake extraction raw-response bytes are cleared after seven days; cost/attempt
  accounting remains. Associated receipt images follow bill deletion through the
  existing durable receipt deletion queue.

As with existing browser uploads, a process crash between writing a preview object
and recording its DB path can leave an orphan object. The deletion outbox retries
known-path cleanup but is not an atomic transaction with object storage. Review
unreferenced storage during normal storage reconciliation; automatic bucket-wide
orphan reconciliation is not added by this feature.

For a failed delivery, inspect safe outbox state and relay logs without exporting
tokens. Do not manually replay a paid extraction or send a stale link. Use normal
replacement-link/account recovery when a recipient has a prior reply; otherwise
ask them to forward a new message after the transport issue is corrected.

## Local verification

Backend validation uses disposable dependencies only:

```sh
cd backend
# Each DSN must point to a disposable DB. Some integration tests clear fixtures.
TEST_DATABASE_URL=... EMAIL_LINK_TEST_DATABASE_URL=... INTAKE_TEST_DATABASE_URL=... \
  REDIS_URL=... go test -p 1 ./...
go vet ./...
cd ../frontend && pnpm test
```

For a renderer container on an internal network with the production hardening
settings, run its real-Poppler regression from a Go container on that network:

```sh
DOCUMENT_RENDERER_TEST_URL=http://document-renderer:8080 \
  go test -count=1 -run TestHardenedRendererStandardFontPDF -v ./internal/document
```

This covers standard non-embedded Helvetica receipt text (not just blank PDFs),
ordered one/five-page rendering and six-page/corrupt rejection. Fonts are installed
at build time; writable Fontconfig caches live only inside each request's private
workspace and are deleted with the source PDF.

Local acceptance on 2026-11-09: backend tests with all three disposable DB settings
and Redis, vet, frontend tests/build/lint, production backend/frontend/renderer image
builds, Caddy/Compose validation, real hardened Poppler tests, and headed-browser
explicit login/manual draft editing/assignment/sharing/account-switch/replacement
fragment checks passed. The signed intake-to-account-history/public-share integration
uses fake model/delivery boundaries. Browser smoke deliberately used an unavailable
local model endpoint to exercise safe manual fallback, not a paid provider. Hosted
Forward Email and real outbound inbox delivery remain an operator verification step.

To pause admission, disable the provider alias/webhook first, then set
`EMAIL_INTAKE_ENABLED=false` and deploy through the normal confirmed procedure.
This is a durable-data feature: rollback must preserve tables/source data until
queued messages and outbox records have been reviewed. Do not run down migrations
against a live intake queue merely to disable the feature.
