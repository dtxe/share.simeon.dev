## Review

**Recommendation: BLOCK pending the two P1 state/correctness fixes below.** The original UX problems are substantially addressed, but the passing tests miss consequential transitions.

### Coverage

Reviewed application code at `bf09914`, tests through `bd727dc`, and evidence packet at `3292529`, against the pre-remediation source.

- Read `sol.md`, `synthesis.md`, `fix-plan.md`, and `after/README.md`.
- Visually inspected **14 updated screenshots**: **04, 06, 07, 08, 09 desktop, 11, 13, 14, 16, 17, 18, 19, 22 desktop, 23**, plus their accessibility snapshots.
- Inspected the named frontend components, state orchestration, split/readiness implementations, backend publication/revocation paths, and supporting tests.
- Ran `cd frontend && pnpm exec vitest run`: **25/25 passed**.
- Ran three additional isolated, mocked jsdom reproductions from `/tmp`: **all reproduced the behaviors reported below**. These tests asserted the buggy outcomes; their passing does not indicate correctness.
- No repository files, shared browser, external services, or application data were changed. Backend/integration tests, build, and lint were not independently rerun.

This is screenshot/source-based expert review, **not representative-user testing**. The packet’s cookie-less HTTP checks are **not incognito-browser testing**.

### Correct

- **Incomplete publication is now explicitly gated.** Owner UI disables sharing; both create and rotation handlers enforce server readiness, including assignments of free items and entered-zero totals: `frontend/src/screens/Settle.tsx:118–121,185–186`, `backend/internal/httpapi/share.go:19–20,35–36,46–56`, `backend/internal/split/readiness.go:6–14`.
- **Existing links retain deliberate behavior.** Get-or-create preserves existing tokens and legacy hash-only links; rotation replaces them. Revocation independently clears both token fields with an ownership-constrained write: `backend/internal/store/store.go:594–645`, `backend/internal/store/share.go:7–14`.
- **Incomplete live links are prominently provisional.** Screenshot 17 shows the warning and unallocated amount; `frontend/src/screens/SharedView.tsx:38–45` derives that state from the current result.
- **The captured reconciliation example is consistent:** Alex $13.45, Blair $13.44, Casey $17.11 across assignment and results. Shared fixtures exercise both implementations; fraction approximation and adjustment explanations are built in: `frontend/src/lib/split.test.ts:6–11`, `frontend/src/components/PersonBreakdownCard.tsx:45–50,78–82`.
- **Disclosure and contextual naming materially improve.** Screenshots/snapshots 08, 11, 13–14 and 19 show contextual steppers, full link-audience disclosure, logout warning, labeled recovery fields, and named receipt actions. This is not an accessibility-compliance verdict.

### Original findings status

Screenshot numbers below reference `docs/ux-reviews/2026-11-09/after/`.

| Original critique | Status | Evidence / qualification |
|---|---|---|
| Invisible manual saving; Enter; automatic advance | **Partial** | Explicit Add/Enter, retained failure values and deliberate Done action are implemented. Screenshot 04 confirms error retention. First-session draft loss remains: F3. |
| Implicit incomplete-settlement consent | **Resolved** | Explicit incomplete-preview action; provisional warning and disabled sharing in 06–07; API readiness checks verified in source. |
| Shares versus quantities unclear | **Resolved** | Relative-share explanation, fractions and contextual controls in both views: 06, 08–09; `AssignSection.tsx:62–63,106–108,147–149`. |
| Preview/final rounding and allocation explanation | **Resolved for the original scenario** | Matching captured totals, shared rounding fixtures, approximation notation and built-in allocation explanation. Separate total-field synchronization regression: F2. |
| Sharing audience/disclosure incomplete | **Resolved** | Screenshot 11 and `ShareLinkDrawer.tsx:48–49,67–79` disclose names, amounts, breakdowns, notes, receipt photo and invalidation. |
| Contextual accessible names / upload target | **Resolved within reviewed scope** | Contextual stepper and price labels; named thumbnail; 44px re-upload implementation. Real assistive-technology testing remains deferred. |
| Extraction failure blames photo; retained-image retry | **Partial / explicitly deferred** | Screenshot 19 accurately says scanning failed and preserves manual fallback. Same-image retry remains an explicit design deferral. Loading regression: F1. |
| Recovery form loses purpose; logout consequences unclear | **Resolved at UI/policy level** | Screenshots 13–14; labeled fields, explanation, Cancel and conditional logout confirmation. Actual ceremonies/logout were not exercised here. |
| Empty-state workflow unclear | **Resolved** | Orientation and prerequisites implemented at `BillWorkspace.tsx:291–294,376–378`. |
| Synthesis: anonymous loss-of-access warning | **Resolved at UI/policy level** | Accurate access—not deletion—warning; enabled versus disabled passkeys distinguished: `ProfileDrawer.tsx:29,106–117`. |
| Synthesis: History amount ambiguous | **Resolved** | Explicit Total paid/Subtotal distinction: `History.tsx:71–73`. |

## Findings

### F1 — P1: First scan leaves manual entry active during destructive extraction

**Location:** `frontend/src/screens/BillWorkspace.tsx:83–91,181–195`; `frontend/src/sections/ReceiptSection.tsx:153–169`.

Navigation for a new bill is now delayed until extraction finishes. However, after obtaining the bill ID, flow updates go to `['receiptFlow', id]`, while `/` still displays `newReceiptFlow`. Consequently, the displayed state remains **Uploading…**, never entering **parsing**.

**Observed reproduction:** With `api.uploadReceipt` resolved and `api.extract` still pending, the screen continued showing Uploading and allowed submitting **Manual/$6**, calling `api.addDish` on that same bill.

**Source-backed consequence:** Successful extraction subsequently invokes `ReplaceDishes` (`backend/internal/httpapi/receipt.go:356–379`). That concurrently saved manual item can therefore be replaced without notice. The incorrect progress display is not merely cosmetic.

**Smallest remedy:** Mirror flow updates into the currently displayed new-bill state until navigation. Prevent manual writes during upload/parsing, or explicitly preserve and reconcile them.

**Required test:** Start a first scan on `/`, hold extraction pending, assert Reading/loading state and that no competing manual item write can occur.

### F2 — P1: Persistently mounted Total paid can overwrite a newer authoritative value

**Location:** `frontend/src/components/ui/Section.tsx:39`; `frontend/src/sections/TotalPaidSection.tsx:17–25,31–41,53–57`.

Keeping every section mounted changes the lifetime of `TotalPaidSection`. Its `userEdited` flag stays true forever after the first edit, so subsequent authoritative totals are ignored—even after a successful save and while the section is closed.

**Observed isolated reproduction:**

1. Edit and successfully save $12.
2. Collapse Total paid.
3. Supply an authoritative $20 total.
4. Reopen: the field still contains $12.
5. Blur without changing it: another $12 save occurs.

A second-session update followed by a workspace query invalidation makes this state reachable. A failed first total save followed by extraction filling the still-absent server total is another source-supported path. **An ordinary rescan does not overwrite an already stored total**; `receipt.go:402–409` explicitly prevents that.

**Smallest remedy:** Track unsaved dirtiness rather than “ever edited.” Synchronize clean fields with authoritative updates; handle genuine dirty/server conflicts explicitly instead of silently submitting stale values.

**Required test:** Save, collapse, receive a newer total, reopen and blur; verify the newer value remains authoritative.

### F3 — P2: First successful write elsewhere discards the retained item draft

**Location:** `frontend/src/screens/BillWorkspace.tsx:56–58,214–225,237–241`; `frontend/src/App.tsx:10–11`.

The new draft survives accordion toggling, but not the first route transition. Adding people or saving a total on `/` navigates to the created bill and remounts the workspace under a different key.

**Observed reproduction:** Enter Dumplings/$6 without submitting, collapse Receipt, open Who’s in, then Add everyone successfully. The resulting bill workspace has an empty item form: both pending values disappeared.

This contradicts the fix-plan requirement that pending input survive advancing sections. `ReceiptSection.test.tsx:62–68` covers toggling only, not this transition.

**Smallest remedy:** Transfer the pending draft across first-session navigation, or require an explicit Add/discard decision before that transition.

## Test adequacy and limitations

The new tests provide useful coverage of submission deduplication, failure retention, readiness, hydration, assignment labels and rounding fixtures. The API script also exercises incomplete publication, rotation, live-link state and owner-only revocation.

The missing cases are **cross-component lifecycle transitions**: new-session navigation, extraction awaiting completion, and authoritative updates to hidden editors. None of the existing 25 tests covers the three reproductions above.

Native mobile keyboard/Safari behavior, screen-reader interaction, successful live extraction, OTP/passkey ceremonies and representative-user comprehension remain unverified or explicitly deferred.

- **Fixed:** None; read-only review.
- **Merge verdict: BLOCK.** Correct F1 and F2 and add regression coverage before accepting the implementation. F3 should also be addressed before declaring draft preservation complete.