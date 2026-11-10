I now have complete coverage of the requested verification areas. Compiling the final report.

## Review

**Evidence caveat — text/source only.** This session did not and cannot render PNG screenshots; no visual inspection of layout, color, contrast, or spacing was performed or is claimed. Evidence used: the original GLM-latest report and synthesis/fix-plan, the `after/` packet README, accessibility-tree snapshots (01, 04, 07, 08, 11, 13, 14, 16, 17, 18, 19, 23, 24), `assignment-metrics.json` / `upload-metrics.json` / `browser-errors.txt`, full source review of the changed files (`git diff bdc50eb..3292529`, app code `bf09914`), and independent test execution (below). DOM-tree claims are not independent visual confirmation.

### What I independently ran (all pass)

- `frontend: pnpm test` → 25/25 tests, test typecheck, production build, oxlint clean; main JS gzip 120.87 kB (matches the "~121 kB" claim).
- Backend in `golang:1.25` Docker (read-only mount, disposable cache): `go test ./internal/split/... ./internal/store/... ./internal/httpapi/...` → ok; `go vet` on the same packages → clean. (Not the full `go test ./...`; infra-dependent packages were not exercised.)
- `SHARE_UX_TEST_URL=http://localhost:18001 python3 scripts/test_ux_api.py` → **5/5 pass** against the isolated local app (synthetic bills only): publication 409s, unassigned-free-item 409, live partial-state disclosure, owner-only revoke while incomplete (unauthenticated DELETE → 404; old URL → 404 after revoke), complete rotation invalidation, explicit-zero-total allowance. This is my own execution, not a repeat of the packet's claim.
- Working tree left clean; no files edited.

### Status matrix — original findings

| # | Original finding (GLM-latest / synthesis) | Status | Evidence |
|---|---|---|---|
| 1 | P1 Enter doesn't save; blur-only commit, no Add control | **Resolved** | `ReceiptSection.tsx:239-286` — form `onSubmit`, explicit `Add item` button, `parseMoney` validation, in-flight dedup (`submittingRef`), error retains draft, refocus on success; `ReceiptSection.test.tsx` covers blur-no-save, Enter-save, failure retention, dedup, collapse retention, invalid price; snapshots 01–04 |
| 2 | P1 Unassigned guard bypassable; shareable incomplete public link | **Resolved** | Backend `share.go:46-53` `requireShareReady` → 409 on create/rotate; `readiness.go` `ReadyToShare` (items, people, total, no unassigned incl. free, reconciled); frontend `Settle.tsx` gates button on `splitReadiness`; `Settle.test.tsx` + my API-script run confirm |
| 3 | P1 Stepper/price controls lack contextual labels | **Resolved (text-level)** | `Stepper.tsx` `aria-label="Increase/Decrease ${label}"`; `AssignSection.tsx` passes `"${p.name}'s shares of ${d.name}"`; add-form has visible labels; `assignment-metrics.json` six 44×44 controls. Real screen-reader verification remains deferred (legit) |
| 4 | P2 Penny inconsistency preview vs settlement | **Resolved** | `split.ts previewOwed` mirrors backend largest-remainder; `calculate.go:76-81` deterministic dish order; `store.go` adds `ORDER BY sort_order, id`; shared fixture `testdata/preview.json` tested by both sides (backend 50-iteration loop + `split.test.ts`); snapshot 08 Alex $13.45 matches settle/public |
| 5 | P2 Tax/tip method never stated | **Resolved** | `AllocationExplanation.tsx` rendered on settle + public views (snapshots 07, 16, 17); remainder-cent and cost-allocation framing included |
| 6 | P2 Share drawer no privacy framing | **Resolved** | `ShareLinkDrawer.tsx` `Drawer.Description` full disclosure incl. receipt photo; snapshot 11 |
| 7 | P2 "Split them evenly" bulk surprise, no undo | **Resolved** | Bulk action removed (`git diff` removes `confirmUnassigned` block); per-item "Split this item equally among all N people" (`AssignSection.tsx:97-99`) |
| 8 | P2 History shows subtotal not total | **Resolved** | `History.tsx:71-74` shows total paid with explicit "Total paid"/"Subtotal" label; snapshot 13 rows |
| 9 | P2 No payer/directional debt framing | **Deferred (stated)** | fix-plan defers paid-by modeling; Notes guidance added instead. Correctly a product decision, not a bug |
| 10 | P3 Ambiguous date in title | **Partial** | Settle title now "Nov 10, 2026" (`Settle.tsx:126`); **History rows and public billDate still use default-locale `toLocaleDateString()`** — see Finding A |
| S1 | P1-followup anonymous logout loss of access | **Resolved (policy level)** | `ProfileDrawer.tsx` confirm flow with distinct passkey-disabled warning, "Add email first", Cancel; `ProfileDrawer.test.tsx` 4 tests; `hasEmail` only true after OTP-verified attach (`auth/merge.go`). Actual logout + recovery not exercised live — accurately disclosed in packet |
| S2 | P2 Share counters lack consistent meaning | **Resolved** | "Shares are relative, not quantities" explainer; `x/y shares · $Z` fractions in both views (`AssignSection.tsx` `ShareFraction`); snapshot 08 |
| S3 | P2 Service failure sounds like bad photo | **Resolved (wording)** | 429/503 get distinct copy; generic fallback no longer claims unreadable content and keeps the photo (`BillWorkspace.tsx:34-45`; snapshot 19). Same-image retry deferred (stated) |
| S4 | Partial public sharing disclosure | **Resolved** | Public API returns `unassignedDishIds`; `SharedView` + `IncompleteSplit publicView` banner "The bill owner is still editing"; verified live by my API-script run |
| S5 | Hydration race reopening receipt entry | **Resolved** | `BillWorkspace.tsx:114-129` `initialized` ref + first-incomplete logic; two regression tests in `BillWorkspace.test.tsx` |

No regressions introduced by the diff were found in the gated flows; the auto-advance effect correctly exempts `receipt` from auto-collapse, and `useEnsureSession`'s removed navigation is compensated at all four call sites.

### Remaining findings

**Finding A — P2: Ambiguous locale dates persist in History and the public view.**
`frontend/src/screens/History.tsx:68` (`new Date(bill.updatedAt).toLocaleDateString()`) and `frontend/src/screens/SharedView.tsx:48` (billDate) render default-locale "11/10/2026" — visible in after-snapshots 13/14 rows. The original finding 10 explicitly called out history; only the editable title default was fixed. History also headlines `updatedAt` rather than the bill date.
*Smallest fix:* use `toLocaleDateString(undefined, { month: 'short', day: 'numeric', year: 'numeric' })` in both places (same helper as `Settle.tsx:124-126`); optionally show `billDate` when present in History.

**Finding B — P2: A pending manual-item draft is silently discarded when a receipt scan starts on a new bill.**
`ReceiptSection.tsx:159-168`: when `stage === 'parsing' && dishes.length === 0`, the dish list **and `AddDishRow` unmount** (replaced by shimmer rows), destroying the typed draft — before any scan outcome. Additionally, `BillWorkspace.tsx:194-195` navigates in `finally` once a session exists, and `App.tsx:10-11` keys `BillWorkspace` by route (`key="new"` → `key={p.id}`), remounting the component and any surviving local state. The scan button is not disabled or warned while `receiptHasDraft` is true. This contradicts the stated invariant that pending text "must not disappear when collapsing/advancing sections" (fix-plan decision 1) — scanning is another way of advancing, and the packet's failure evidence (04) exercised offline-before-session-creation, which never reaches this path. Recoverable but a retype cost in the most common recovery scenario (scan fails → manual entry of what they'd already typed).
*Smallest fix:* keep `AddDishRow` mounted during parsing (render shimmer above it), and either lift the draft out of the row or block scan initiation with a confirm while a draft is pending. A component test mirroring the 04 scenario but with the scan started (not offline ensure failure) would lock it in.

**Finding C — P3: Editing an existing item still commits only on blur; Enter does nothing.**
`ReceiptSection.tsx` `DishEditorRow` (name/price inputs, `onBlur={commit}`, not in a form). The new interaction model teaches "Enter saves" in the add form; users correcting an extracted item's price get no Enter commit. Blur still saves, so no data loss — an inconsistency, not a loss.
*Smallest fix:* wrap the row in a form or add `onKeyDown` Enter→commit, matching the add form.

**Finding D — P3 (report-only, pre-existing): "Who's in" auto-collapses on the first successful person even when other names failed to add.**
`BillWorkspace.tsx` auto-advance collapses `people` when `complete.people` flips true; `PeopleSection` retains failed names in a textarea that is now hidden inside the collapsed section with only an "N people" summary cue. Reachable only on partial per-name add failure; the auto-collapse behavior predates this diff (only `receipt` was newly exempted). Consider a "N couldn't be added" warn summary analogous to "Item not added yet".

**Finding E — P3 (report-only): two revoke-confirmation idioms.**
`Settle.tsx` `confirmRevoke` uses native `window.confirm` while drawer rotation uses a styled inline confirmation. Cosmetic consistency; native confirm is also the least styleable on mobile.

### Deferrals respected (not counted as findings)

Paid-by/reimbursement modeling, same-image retry (wording no longer promises it), Tabs/email intake, error-code taxonomy, real-device keyboard/Safari/safe-area, real assistive-technology/contrast certification, live OTP/passkey ceremonies, and successful live LLM extraction are all explicitly deferred in `fix-plan.md` and honestly re-stated as unverified in the after packet. I found no place where the code contradicts these deferral boundaries (e.g., no half-built paid-by field, no fake retry affordance).

### Strengths

- **Defense-in-depth readiness gating**: the same policy is enforced in the UI (`splitReadiness`), the API (`requireShareReady` → 409), and the domain (`ReadyToShare`), with the unassigned-free-item and explicit-zero-total edge cases both tested at every layer.
- **Shared rounding fixtures** (`testdata/preview.json`) consumed by both backend (50-iteration determinism loop) and frontend tests — the strongest possible guard against preview/settlement drift; I re-verified the arithmetic in snapshots 16/17/18 ($13.45/$13.44/$17.11; $14.67 unallocated after unassigning the $12 salad).
- **Revoke-without-replace** is a genuinely better design than forced rotation, and ownership is enforced inside the SQL write, verified by an unauthenticated-DELETE test.
- Draft/error persistence, dedup, and focus restoration in `AddDishRow` are careful (ref-based in-flight guard, `onDraftChangeRef` to avoid effect loops).
- Honest evidence packet: limitations (shared browser context for public captures, offline-mode failure induction, unexercised logout) are disclosed rather than overclaimed.

### Merge verdict: **OK with notes**

No P0 or P1 issues remain in the reviewed scope. Findings A and B are concrete, small-scope P2s worth fixing in a follow-up commit on this branch (both are single-file changes with obvious tests); C–E are report-only. The stated deferrals are legitimate product/testing decisions, not implementation gaps. This verdict is text/source-level only; visual, real-device, and assistive-technology validation remains with the Opus/Sol visual re-reviews and the deferred test passes.