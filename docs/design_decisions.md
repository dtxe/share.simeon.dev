# Design Decisions

Running log of decisions that aren't obvious from the code. Full original plan: see `docs/plan.md` (copied from the planning session) for complete context; this file is the trimmed, living version — update it when a decision changes instead of leaving it stale.

## Naming: "Cher" → "Share" (2026-07-05)
- App renamed from "Cher" to "Share." Prod deploy target is `share.simeon.dev`, under the user's main site at `simeon.dev`.
- Renamed: Go module path (`cher-app/backend` → `share/backend`), Postgres DB name/user (`cher`/`cher_app` → `share`/`share_app`, required wiping the local dev Postgres volume — only test data was lost), session cookie name (`cher_sid` → `share_sid`), passkey RP display name, `SMTP_FROM`, user-facing strings (page title, Welcome heading, SharedView footer), and the Docker Compose project name (`name: share` in `docker-compose.yml`, so containers/images/volumes are now `share-*`/`share_*` instead of `cher-app-*`/`cher-app_*`).
- **Deliberately not renamed**: the working directory (`/srv/cher-app`) stays as-is — renaming it would break the cwd of any in-progress agent session pointed at it. `docs/plan.md`'s body text (the original historical planning doc) also keeps its original "Cher" references except the title, since it's a frozen historical snapshot, not live config — see its as-built note.
- `.env.example` intentionally still uses localhost-shaped dev values (`PASSKEY_RP_ID=localhost`, `PASSKEY_ORIGIN=http://localhost:5173`, `PUBLIC_BASE_URL=http://localhost:5173`, `CORS_ALLOWED_ORIGIN=http://localhost:5173`). No prod compose/env file exists yet — when one is built, it should set these to `share.simeon.dev`-based values (`PASSKEY_RP_ID=share.simeon.dev`, `PASSKEY_ORIGIN=https://share.simeon.dev`, etc.) and a real `SMTP_FROM` address on that domain.

## Tabs and indefinite bill retention
- **Start with one bill.** Owners can start a private Tab after the first meal of a trip. Bills, Tabs, the unused bill workspace and split review open the same picker. Review preselects the current bill. Owners can add up to 50 bills in total and check people before using their combined amounts. Sharing remains a separate choice.
- **Add bills** lets owners start a bill in the Tab or append selected saved bills. Attaching saved bills preserves their original participants. The full editor handles removals. If another editor adds a receipt before the owner saves, refresh the membership and keep the remaining selections for review so the new receipt stays in the Tab.
- **Tabs** are saved, editable, shareable collections of existing bills. Each bill can have one payer per Tab. Recording a repayment logs money already sent between two confirmed Tab people. Neither operation changes the original bills or anyone’s share.
- Balances are available once every bill has a payer, a total, a complete split and confirmed people. A person’s credit equals bills covered plus repayments sent minus repayments received minus their share. A negative balance is what they still owe. Repayments survive membership changes. A person with payment records or a payer assignment cannot be merged away.
- Bill people remain bill-scoped. A Tab stores explicit mappings to canonical Tab people; normalized-name suggestions require confirmation. Renames keep mappings, while manually added bill people remain visibly pending until confirmed. Same-name people need not be the same person.
- **New bills started inside a Tab** by the owner or a guest preview confirmed people who are still on a current bill. At creation, the server copies each of those people once and maps the new rows directly to their Tab identities. Pending matches and people retained only for payment history are excluded. The list can be edited per bill. Items, portions and payers start empty.
- Aggregation sums the backend split engine's already-rounded per-bill cents in one consistent snapshot. Missing totals are incomplete, not subtotal fallbacks. Pending mappings and signed allocation gaps are shown separately; unassigned costs are never redistributed to make totals look complete.
- **UI statuses are separate pills, never app-generated parenthetical suffixes.** Names and titles remain user data. Unknown amounts are not displayed as zero; partial amounts are labelled separately. Owners get a concrete next action, while recipients do not get inaccessible edit controls.
- **No broad “may change” or live-update notices in the shared view.** These were explicitly rejected during the screenshot review. Keep missing-value labels and precise exclusion captions local, and show owners compact tasks rather than large caution panels. See `docs/reviews/tabs-ui/README.md` for the control/reveal decisions and before/after captures.
- **Content revisions exclude share-link operations.** Creating, replacing or turning off a link must not invalidate a metadata draft. Focused person confirmation resolves only the chosen bill entry, leaving other unreviewed people untouched.
- Read-only Tab links show per-person shares and balances, per-bill labels and payer names, public Tab notes, warnings and receipt photos, including on existing links. The API keeps source bill IDs, bill links, bill notes, item records and storage paths private. Each photo request checks the live view token, membership, owner and current receipt object. Photo URLs are scoped to one link and sent with no-store. Later edits update existing links; rotation and revocation are explicit.
- Owners can separately enable **Can edit** under Share Tab. The `/edit/te_…` link grants access without sign-in to the Tab title, note, people matching, and original bills including receipt uploads, items and splits. A bill shared across Tabs changes everywhere. Both view and edit links show payment history, including on existing links and after bills are removed. Each entry shows the sender, recipient, amount and time recorded. Only owners can set payers or record and remove repayments. Guests cannot access bill notes, manage links, delete bills or Tabs, attach bills from history, or remove memberships. New bills are created under the Tab owner and appended in one transaction, with the same 50-bill limit. Each guest link has a separate query cache. The server checks current membership and edit access on every bill mutation, including after image processing. Turning off or replacing one link leaves the other intact.
- **Bills and Tabs do not expire.** This supersedes the original 60-day bill retention. Authentication sessions, OTPs and WebAuthn ceremonies still expire. Bills stay stored even if an anonymous owner loses access; optional email/passkeys remain the recovery mechanism.
- Owners may explicitly delete a bill, transactionally queuing its receipt for deletion and removing its Tab memberships. Removing a bill from a Tab or deleting a Tab never deletes source bills. Empty Tabs are valid saved objects with an Add bills action.
- See `docs/tabs-plan.md` for the reviewed API/accounting contract. Removing the expiry column requires the matching application version; do not run an older binary against the new schema.

## Stack
- **Go + chi** backend, **Postgres** (pgx/v5) durable store, **Redis** for ephemeral counters only (rate limits, LLM daily spend cap) — never identity data.
- **Vite + React**, Tailwind v4, custom app-specific primitives (`Button`, `Section`, `SegmentedControl`, `Stepper`, `Avatar`) plus `vaul` only for bottom drawers. No shadcn/ui catalog was installed; the shipped UI is bespoke and small. `wouter` for routing over react-router (app only has a handful of routes).
- **mise** pins Go/Node versions and defines dev tasks; docker compose is still the actual runtime.
- Go **1.26.12** is pinned in `.mise.toml`, `backend/go.mod` and all three Go image builders. Keeping the builds and vulnerability checks on the same supported patch release makes standard library findings comparable. Backend development uses Air on host port `8081`.
- **docker compose** services: postgres, redis, backend, frontend. OTP email always uses a configured real SMTP relay; no local SMTP catcher is part of the stack.

## GitHub Actions
- Direct pushes to `main` and pull requests run only Gitleaks. Image scanning is disabled.
- **Actions → Tests → Run workflow** runs frontend tests, build and lint, plus Go vet and race tests with disposable Postgres and Redis. The PDF renderer integration test still needs a separate hardened renderer and `DOCUMENT_RENDERER_TEST_URL`.
- **Dependency vulnerabilities** runs every Monday at 09:17 UTC or on demand. It checks Go call paths with `govulncheck` and the frontend lockfile with `pnpm audit --audit-level high`. Dependabot alerts and update PRs operate independently.

## Identity: anonymous by default, email/passkey as optional upgrades
Went through several rounds of direction before landing here — earlier sketches (bearer edit/view token pair, then client-id header, then mandatory OTP+passkey login) are all superseded.

- **Anonymous is not a special case.** Every visitor is a real `users` row (nullable email) from their first request, auto-provisioned by the `Identify` middleware. One session mechanism serves anonymous and authenticated users identically — no separate code path.
- **Transport: httpOnly cookie**, not localStorage/header, chosen because the app renders LLM-extracted text and receipt data in the DOM — an XSS-readable identity value (localStorage or a non-httpOnly cookie) would be a real exfiltration risk. `ANON_IDENTITY_TRANSPORT=header` mode exists for split-origin deployments but isn't the default.
- **Email OTP and passkeys are optional, never mandatory** (`ANON_ACCOUNTS_ENABLED=true` default; operators can flip it to force login). They exist purely so a user can get their bill history back on another device — not a gate on using the app.
- **Passkey registration is an in-place upgrade** of the current anonymous user row (no separate signup). Passkey login resolves credential → user and repoints the session; because passkeys sync via the platform's own credential manager (iCloud Keychain, Google Password Manager), this gives real cross-device continuity without ever collecting an email.
- **OTP merge behavior is decisive, not a menu**: verifying an email with no prior owner just attaches it to the current row in place. Verifying an email that's already attached to a different row triggers an atomic merge of bills, Tabs and credentials, revokes source sessions and issues a fresh session. Anonymous-to-passkey-account and email-link sign-in merges preserve Tabs the same way.
- **Public share links stay a separate mechanism**: a 128-bit `crypto/rand` view token (`bv_` prefix) is stored alongside its SHA-256 lookup hash so owners can retrieve an existing URL. The regular share operation is get-or-create; an explicit, confirmed rotation replaces the token and invalidates all earlier URLs. Creation/rotation now require a nonempty, fully assigned, reconciled split with an entered total, checked in the API as well as the UI. Revoke-only remains available even while incomplete (`DELETE /sessions/:id/share`). Links are live views, not immutable snapshots: later edits can make a split incomplete, so owner/public pages prominently label provisional amounts and unallocated money. Legacy hash-only links remain active but cannot be displayed or replaced without that confirmation. Public routes remain isolated from session/auth machinery. Direct bill access requires the owner’s session. The separate Tab guest routes check the edit link and current membership without provisioning an identity.

## Email receipt intake and account-wide sign-in
- Forward Email posts signed JSON to a separate `/api/inbound/forwardemail` mount,
  outside browser Identify/CSRF. Exact-body HMAC verification, recipient matching,
  provider-attested aligned DMARC and loop suppression precede durable admission.
  ARC-only mail fails closed because the provider payload does not expose trusted
  ARC-sealer policy. Outbound delivery is independently configurable generic SMTP
  with mandatory verified TLS; a trusted TLS relay may explicitly disable AUTH.
- Email ingestion is not authentication. A private draft has a temporary owner;
  only redeeming a 256-bit, hash-stored, single-use **20-minute email sign-in link**
  proves mailbox access. The operator approved whole-account access because this
  is equivalent to existing OTP proof, superseding the initial bill-only claim
  proposal. Replies warn not to forward private sign-in links. Public sharing is
  still a separate explicit read-only capability.
- The fragment token is removed from browser history and retained only in memory.
  GET/prefetch does not redeem it; a CSRF-protected explicit confirmation does.
  Consumption, target-account resolution, draft import, anonymous-only merge and
  session rotation are transactional. A different authenticated account requires
  explicit switch confirmation and is never merged. Expired-link recovery derives
  the mailbox/draft from the prior token, not a caller-provided bill ID.
- Postgres holds bounded source bytes, intake jobs and the SMTP outbox; Redis stays
  ephemeral counters. This is simpler than adding a second staging-object lifecycle
  at the app's scale. Admission bounds queue size and retained source bytes. Jobs
  use fenced leases and checkpoint before paid work; ambiguous interrupted calls
  become manual-review drafts instead of unbounded automatic paid retries.
  SMTP retries reuse Message-ID but cannot promise exactly-once inbox delivery.
- Text and ordered image pages use the same extraction schema, call bounds,
  accounting and recovery as browser images. PDFs render in a separate hardened
  Poppler sidecar (five pages, 10 MiB, 30 seconds, concurrency one); image-converter
  PDF delegates stay disabled. Extraction sees all pages; the bill preview retains
  only the first page. Source upload bounds and the existing **20 MiB normalized
  image output** bound are distinct.
- Original intake payloads are scheduled for purge after 24 hours terminal/7 days
  abandoned; dedupe tombstones last 30 days and raw intake model responses 7 days.
  Global cleanup also runs with intake disabled, clamps unclaimed draft expiry to
  7 days even after interrupted processing, and prunes expired sign-in history.
  Only private unclaimed intake drafts have a `draft_expires_at` deadline; regular and redeemed bills remain stored until owner deletion. Migration 0017 preserves existing draft deadlines while removing general bill expiry, and migration 0018 adds Tabs after the existing email migrations. See `email-intake-runbook.md`
  for configuration, limits, operational verification and retention cadence.

## LLM integration
- **Provider interface** (`internal/llm.Provider`), not a hardcoded Fireworks call — `fireworks/` is the default impl, `openai/` is a sibling proving swappability (Fireworks' endpoint is OpenAI-wire-compatible, so this costs little).
- Default model: `accounts/fireworks/models/kimi-k2p7-code` via Fireworks' `chat/completions`, image sent as base64 `image_url` content part, and a forced `extract_receipt` tool call used for reliable structured extraction (restaurant name, date, totals, items) instead of prompt+regex parsing. MiniMax M3 remains a supported Fireworks model option.
- Extraction prompts use concise private reasoning: short fragments, no filler or restatement, exact receipt text/numbers, and no skipped accuracy checks.
- LLM pricing is split by input/output tokens. Supported-model pricing is built into config for MiniMax M3 (`0.03` input / `0.12` output cents per 1K tokens) and Kimi K2.7 Code (`0.095` input / `0.4` output cents per 1K tokens); custom models must set both split cost env vars explicitly.
- Reasoning is hard-capped via Fireworks' Anthropic-compatible `thinking: {"type":"enabled","budget_tokens": ...}` at 4000 tokens, with `max_tokens` set to 6000. The 2000-token remainder reserves capacity for `extract_receipt`, but does not guarantee the result fits; long receipts can still hit `finish_reason:"length"`. Both supported Fireworks models (MiniMax M3 and Kimi K2.7 Code) accept this form (live-verified); the integer form of `reasoning_effort` documented elsewhere in Fireworks' spec is rejected by both with 400 "expected string," and the qualitative string `reasoning_effort:"low"` is not a hard cap, so neither is used. Unknown models (e.g. via `LLM_PROVIDER=openai` against a non-Fireworks endpoint) get no `thinking` field — which would 400 on endpoints that don't understand it — and instead keep the prompt-level `minimizeReasoningPromptSuffix` asking the model to call the extraction tool directly. A `finish_reason:"length"` warn-log reports metadata only (never raw reasoning).
- Extraction requests use the OpenAI-compatible `prompt_cache_key` and initially offer both `extract_receipt` and an `interim_calculation` tool. If the calculator is selected alone, the backend validates and computes its subtotal locally, then sends the matching tool result before forcing the final extraction call. Fireworks can instead return both tools in one turn. When both were offered and their IDs are distinct and nonempty, use the single final receipt without running or replaying the redundant calculator. Reject other multi-call responses. Token usage is aggregated across all initiated calls.
- **Bounded truncation recovery**: any `finish_reason:"length"` response is non-authoritative, including apparently complete JSON. Immediately retry once per extraction operation, forcing `extract_receipt` (no calculator), retaining the original image/history and lowering supported-model thinking to the live-verified 1024-token floor. Discard all truncated tool calls; never execute them or fabricate tool acknowledgements. Complete calculator history requires exactly one call with a real ID; ambiguous/missing-ID calls fail closed.
- Textual `reasoning_content` and visible content from the truncated turn are replayed as explicitly untrusted partial notes in ordinary assistant text, followed by a user instruction to verify against the image and finalize. We do **not** replay partial notes as native preserved thinking: Fireworks documents reasoning replay in tool loops, but some providers (e.g. Z.ai) reject truncated thinking as invalid. Absent/null/unsupported structured reasoning is ignored; recovery still uses the original image. Notes remain in exact raw-response telemetry, not logs or error strings; raw tool arguments and upstream HTTP error bodies are no longer interpolated into diagnostic errors either, since they may echo notes. The wire-format fallback is unit-tested and passed a synthetic forced-truncation smoke test with the Fireworks GLM Flash router; recovery on a real receipt remains unverified. It cannot guarantee recovery or eliminate prompt injection from untrusted notes.
- Baseline permits at most **3 total upstream calls** (initial, calculator-final, one recovery), reserving **6 cents**. Feedback keeps a **shared 4-call / 8-cent bound**, not 3 calls per operation: its second operation gets only the unused slots, and forces extraction immediately if only one remains. A truncated recovery, or truncation with no slots left, fails the operation without another upstream call. Feedback preserves its first usable receipt if its correction operation fails. The per-receipt default cap remains **8 cents**; the existing 2-cent-per-possible-call admission reservation and per-turn actual/unknown-cost reconciliation are unchanged (reservation is not a hard ceiling on actual provider charges).
- Extraction telemetry stores the exact upstream chat-completions response body as `BYTEA` for each initiated provider turn (including responses followed by local tool/JSON validation errors), rather than re-marshaled receipt arguments. Request payloads, including base64 image data, are never stored. Responses are bounded at 4 MiB plus one sentinel byte for diagnostics. The calculator accepts only a narrowly tolerated integral decimal price such as `1200.0`; quoted/currency prices remain invalid.
- **Cost controls are load-bearing, not decorative**: a global Redis-backed daily spend cap (`LLM_DAILY_SPEND_CAP_CENTS`, default $1/day), with an upfront reservation for the strategy's maximum possible calls before extraction begins and reconciliation against per-turn usage afterward, plus per-IP and per-session extraction caps. This exists because receipt extraction is the one endpoint that costs real money per call and has no natural rate limit otherwise.
- **Rate limits are explicitly configurable** with `RATE_LIMITS_ENABLED` (default `true`). Local Compose development sets it to `false` to avoid friction; this bypasses only rate/cost controls (global IP, session creation, OTP, invalid share-token, extraction windows and durable bill cap, and LLM spend caps), never authentication, authorization, CSRF, input validation, or other security controls. Production extraction IP limits are independent Redis fixed windows of 10/hour, 20/day, and 50/30-day-month, and the 429 response names the exhausted window and threshold.
- Same modularity pattern applied to **email delivery** (`internal/email.Provider`, SMTP default) — swap providers via env vars only.

## Receipt upload handling
- Conversion is client-first: browsers convert/rescale to JPEG at **quality 95** when they can (including native iOS HEIC decoding), bounded to a 4096-pixel side and `4096*2160` pixels. If client conversion fails or stalls for 10 seconds, the original goes through the same upload size check and internal converter. Production allows `blob:` for images, not workers or scripts: a blocked HEIC worker could otherwise leave the browser waiting forever before creating a bill.
- The converter accepts JPEG, PNG, WebP, HEIC, HEIF, and AVIF by magic bytes, never by a client MIME type or extension. Source safety bounds are 10 MiB, an 8192-pixel maximum side, and 40 MP. Its output is strict: JPEG quality 95, max side 4096, and max `4096*2160` pixels (including conservative rounding headroom).
- Normalization auto-orients, converts to sRGB, composites transparency over white, strips metadata, and rejects multi-frame input. The main backend stays distroless and CGO-free; conversion runs in an isolated Alpine sidecar using hardcoded ImageMagick CLI argv rather than Go bindings. It uses stdin/stdout only: no shell, no user-controlled paths, and no network/credential access.
- After a **successful** LLM extraction, the stored receipt is asynchronously re-downscaled to a max 2000-pixel longest edge and re-encoded at **JPEG quality 70**. Local storage installs a sibling file and S3 writes a sibling object; the DB pointer is then CAS-swapped and the old object is queued for deletion. The LLM still gets the normalized q95 original for extraction; storage and public share links serve the smaller compressed version.
- Server-generated filenames only (`{uuid}.jpg`) — no client-controlled byte ever touches a filesystem path.

### Receipt storage and OVH migration
- Receipt storage is selectable with `RECEIPT_STORAGE=local|s3`, defaulting to S3. Local mode is for development and tests. Production sends the existing owner/public receipt URLs through Caddy's normal API proxy; Go authorizes the request and streams the private S3 object without exposing an object URL. S3 production defaults are OVH endpoint `https://s3.bhs.io.cloud.ovh.net`, bucket `share-app`, region `bhs`, prefix `receipts/`, and virtual-hosted host `share-app.s3.bhs.io.cloud.ovh.net`.
- S3 credentials are an exact JSON object with `userName`, `accessKey`, and `secretKey`, normally supplied through Docker's `S3_CREDENTIALS_FILE=/run/secrets/s3_credentials` backed by `./secrets/s3_credentials.json`. The one-shot `receipt-migrate` command copies only DB-referenced local files, refuses size/digest conflicts and overwrites, reports orphans, and verifies full byte hashes.
- Receipt authorization stays in Go: owner routes check the session and bill ownership, while public routes validate the unguessable view token. Backend S3 calls use server-side credentials; the bucket remains private and needs no CORS policy.
- Compression and replacement write a sibling object, CAS the DB pointer, and enqueue the old object for durable deletion. Bill deletion, upload compensation, and failed deletes use the same retrying deletion outbox. Versioning/noncurrent lifecycle settings require explicit operator review; current objects must not expire by age because bills do not expire.

## Split calculation
- Scans keep bill-wide fees such as an SF employee mandate out of the items people assign. The item subtotal excludes fees even when the restaurant prints them above its subtotal. The charged total already includes them, so the existing proportional split shares them alongside tax and tip.
- Backend (`internal/split`) is the single source of truth, integer cents throughout, largest-remainder rounding so per-person amounts always sum exactly to the entered total paid. Frontend has a mirrored formula (`lib/split.ts`) but only for instant local preview — the Settle screen always reconciles against the backend before showing a number as final. Both use largest-remainder allocation with stable people ordering; backend accumulation follows ordered dishes instead of randomized map iteration. Shared JSON fixtures test full/partial, unequal, free and negative-item cases. History explicitly labels total paid, falling back to a labeled subtotal when no total is entered.
- Dishes with zero assigned shares are surfaced as "unassigned" warnings, never silently dropped from the math.
- Money columns in Postgres are `BIGINT` cents (`unit_price_cents`, `total_paid_cents`, `subtotal_cents`), not `NUMERIC(10,2)` as an earlier architecture-pass sketch had it — matches "integer cents throughout" exactly and sidesteps numeric/float rounding entirely, at the cost of the DB values not being human-readable as currency without dividing by 100.

## Implementation notes (things that bit us during scaffolding)
- `go:embed` cannot reference parent directories (`../../migrations` fails) — migrations live at `backend/internal/db/migrations/`, embedded from within the `db` package itself, not at the top-level `backend/migrations/` an earlier sketch assumed.
- `golang-migrate`'s `iofs` source requires `{version}_{name}.up.sql` / `.down.sql` filenames, not bare `.sql` — every migration needs both files even though we only call `.Up()` at boot.
- Header-transport identity mode (`ANON_IDENTITY_TRANSPORT=header`) returns the new session token via an `X-Anon-Session-Token` response header (CORS-exposed) rather than a JSON body field — keeps the `Identify` middleware fully generic across every handler instead of coupling it to specific response shapes.

## Frontend: thin client over the live API, not a local-first reducer
The original plan sketch (from before the identity model was finalized) assumed a client-side-first architecture: a big local reducer + localStorage, touching the backend only a few times (extract, share). That's superseded — since every anonymous visitor already gets a real, persisted `bill_sessions` row as soon as the bill needs server state, there's no reason to also maintain a parallel local copy of the same state. The frontend is now a straightforward React Query client against the live API: every screen reads/writes through `lib/api.ts`, and `lib/split.ts`'s local math is used only for instant assignment preview, never as a store of record. This is simpler to reason about and means refresh/back-button "just work" for free (the server, not localStorage, is what survives a reload).

## Frontend redesign: single bill workspace
The latest UI redesign supersedes the original multi-step mobile wizard (`/people`, `/items`, `/assign`, `/results`) and the earlier "focus + rail" assign screen. The shipped owner flow is now:

- `/` and `/bill/:id` render the same `BillWorkspace`, a single narrow mobile canvas with collapsible sections for receipt/items, people, total paid, and assignment. Legacy step URLs redirect into this workspace so old links don't strand users.
- Section completion drives progressive disclosure: the first incomplete section opens automatically, people/total sections can auto-collapse on completion, and manual toggles are respected. Receipt entry advances only with Done adding items, not the first saved item; collapsed sections stay mounted to retain drafts. Initialization records hydrated completion before transition effects so loading an existing bill does not override section selection. The assignment section stays open when every item is assigned because users may still need to adjust shares.
- Receipt upload and manual item entry share the same editable item list. New manual items use an explicit Add/Enter form (no blur-only creation), with labeled fields, validation, duplicate-submit protection and retained drafts on failure. Session creation no longer navigates until the first item write succeeds, avoiding unmounting an unsaved form on write failure. Draft text/focus transfers through the query cache when a first write in another section creates the bill. New-bill scan progress mirrors its cached ID flow; editing is disabled while extraction could replace items, and a pending manual draft requires Add/Discard before scanning. A departed screen cannot redirect on late scan completion. Upload immediately runs extraction; while the LLM is parsing, the UI shows a spinner plus shimmer rows so a multi-second model call doesn't look frozen.
- People entry favors bulk paste (`one name per line`) plus inline rename/delete instead of one-chip-at-a-time choreography.
- Assignment is now a compact two-mode segmented control: **By item** expands one dish to per-person steppers and a "Split evenly" action; **By person** expands one person to per-dish steppers. This keeps the same underlying shares map and two-way editing without a persistent bottom people rail.
- Total paid is inline in the workspace, not a drawer. It defaults from extracted/entered subtotal when useful, shows the tax/tip delta inline, and stays editable before settlement. Clean editors follow authoritative updates; genuine dirty/server conflicts require an explicit choice. Unsaved totals and pending writes/refetches block review. Workspace edits invalidate both session and calculated-breakdown caches.
- `/bill/:id/settle` is the results screen: title editing, subtotal/tax-tip/total receipt summary, public bill notes, person breakdown accordions, optional receipt thumbnail, fixed edit/share actions, and the `ShareLinkDrawer` for copy/native-share. Notes are deliberately free-form but explicitly labeled as visible to anyone with the share link.
- `/history` is a separate lightweight bill list. Account/history recovery lives in `ProfileDrawer` from the header, not in a welcome-screen banner. Anonymous logout warns about loss of access (not deletion) and offers recovery setup/cancellation. A stored passkey with sign-in feature-disabled gets a distinct temporary-unavailability warning. Email verification fields retain purpose, labels and cancellation.
- `/s/:token` remains chrome-free and read-only, but now mirrors the settle presentation with public notes and pre-expanded/expandable person cards when public dish detail is available. Notes are plain text only and are intentionally public to link holders.

## Undo for deleted and edited bill items

Item deletion takes effect immediately in the live split. Postgres keeps the last
five removed items per bill for five minutes each, including exact assignments.
Only the owner’s bill detail lists recovery options. React Query refreshes those
options on reload, while the workspace shows a temporary Undo button for its own
latest deletion. No additional client store is needed.

Delete and restore serialize with assignment changes on the bill row. Restoring
uses a fresh item ID to isolate delayed requests while retaining the original
order, source, quantity, price and shares. A successful item list replacement
clears recovery records. Removing a person invalidates records referencing that
person. Expiry is enforced on read and restore, with physical removal in the
hourly sweep. See the [undo plan](plans/06-undo-deleted-items.md) for details.

Migration 0021 gives saved name and price changes a separate five-edit limit
per bill and a five-minute window per edit. Only fields changed by that save
are reversed. A rename can be undone independently of a later price change.
For repeated edits to one field, the owner undoes the newest first. The server
checks both edit order and current values under the bill lock, so changing a
price away and back cannot make a stale Undo valid. Undo preserves assignments
and the entered total paid.

Removing an item hides its edits. Restoring it reattaches any remaining history
with fresh IDs and the original expiry times. Replacing the item list clears
both histories. Changes made by a Tab guest are recoverable by the owner.
Guest and read-only links omit both histories and cannot invoke Undo.

## Frontend visual language
The shipped redesign uses a restrained receipt-led system rather than generic app chrome: warm paper background (`#faf9f7`), white paper cards, dashed dividers, green accent, and JetBrains Mono as the global typeface. `.font-receipt` is still applied explicitly to money, counts, URLs, and receipt-like summaries so numeric UI gets tabular figures even if the global font changes later.

Theme colors use semantic Tailwind v4 tokens (`background`, `surface`, `foreground`, `border`, `primary`, status colors, overlays, and skeleton colors), rather than hard-coded utility colors in components. The Profile drawer persists an Appearance choice under `share-theme`: System removes the root override and follows `prefers-color-scheme`, while Light and Dark set `html[data-theme]` before the first paint.

The production Caddy CSP must allow the Google Fonts stylesheet and font files (`style-src ... https://fonts.googleapis.com`; `font-src ... https://fonts.gstatic.com`) or this visual decision silently degrades in prod.
