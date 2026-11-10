## UX re-review: fix/ux-review, review ref 3292529 (app code bf09914)

I found no P0 or P1 issues. The fixes resolve all three P1 findings from the original review. Most P2s are fixed, and the deferred items were left out as promised. What remains is mostly P2 timing gaps in the code (two places where a user's state can be lost or go stale) plus copy and layout polish. **Verdict: OK with notes.**

### Coverage and limits

- **Read:** `reviews/opus.md`, `synthesis.md`, `fix-plan.md` and `after/README.md` in full. I also read the Sol and GLM finding lists so the status matrix covers all three reviewers.
- **Screenshots inspected visually (18):** after/01, 04, 06, 07, 08, 09 (desktop), 10, 11, 13, 14, 15, 16, 17, 18, 19, 22 (desktop), 23, 24.
- **Matching snapshots read:** 01–08, 10–19, 23, 24. I also read the metrics JSON files and `after/browser-errors.txt`.
- **Source read:**
  - Screens and app: `App.tsx`, `BillWorkspace.tsx`, `Settle.tsx`, `SharedView.tsx`, `main.tsx`
  - Sections: `ReceiptSection.tsx`, `AssignSection.tsx`, `TotalPaidSection.tsx`, `PeopleSection.tsx` (first part)
  - Components: `ProfileDrawer.tsx`, `ShareLinkDrawer.tsx`, `IncompleteSplit.tsx`, `AllocationExplanation.tsx`, `PersonBreakdownCard.tsx`, `ui/Section.tsx`, `ui/Stepper.tsx`
  - Lib and hooks: `readiness.ts`, `split.ts`, `money.ts`, `api.ts` (request/error handling), `useEnsureSession.ts`
  - Backend: `split/calculate.go`, `split/readiness.go`, the `share.go` changes, and the quantity handling in `receipt.go`
  - Diff of `8889131..bf09914` plus commit `bf09914`
- **Tests:** read the test files and `scripts/test_ux_api.py`, but did not run them. The README's "passed" claims are not independently verified here.
- **Not done:** no live browser, production, auth or LLM calls, no edits, no subagents.
- **Evidence labels:** **[Observed]** means seen in a screenshot or snapshot. **[Source]** means inferred from code. **[Hypothesis]** means a predicted user impact.

---

### Remaining findings (prioritized)

#### P2-1: A user's unsaved item text is silently lost on a new bill's first save, and the item-name field loses focus after the first item
- **[Source]** The two routes mount the workspace separately: `App.tsx:10` (`<BillWorkspace key="new" />`) and `:11` (`key={p.id}`). Every first successful write on `/` calls `openCreatedBill` and redirects to `/bill/:id`, which throws the screen away and rebuilds it. The calls are:
  - `BillWorkspace.tsx:195` (upload)
  - `:203` (add item)
  - `:225` (add people)
  - `:241` (total paid)
- **Two consequences:**
  1. **Lost text from another section [Source].** Say someone types "Dumplings / 6.00" but doesn't press Add item, then adds people or saves Total paid first. The item text disappears. The new screen comes up with no pending text, so the "Item not added yet" summary, the disabled Review button and the hint all reset. Nothing tells the user the row was dropped. That is the exact silent-omission failure the plan meant to prevent ("Pending text … must not disappear when collapsing/advancing sections").
  2. **Focus loss [Source].** `ReceiptSection.tsx:270` (`nameRef.current?.focus()`) runs on the old form after the redirect has been triggered. The rebuilt form never gets focus. **[Hypothesis]** On mobile the keyboard closes after the first item, which interrupts the stable multi-item entry the plan asked for.
- **Not caught by evidence.** Screenshot 03 only proves the section stayed open. The `ReceiptSection` tests use an isolated test harness, and the `BillWorkspace` tests only cover loading a bill that already exists. Neither covers the `/` → `/bill/:id` switch.
- **Precedent in the code:** `receiptFlow` is already kept in the query cache (`BillWorkspace.tsx:72,87`) so the scan state survives this same rebuild.
- **Smallest fix:** keep one workspace instance across the `new`→`id` switch (stable key for that transition), or store the pending item text outside the screen the way `receiptFlow` is stored. Then add a test that types text on `/`, adds a person, and checks the text and focus survive.
- **Related edge case [Source]:** the add-item form disappears while a scan is in progress on a bill with no items (`ReceiptSection.tsx:153`), so typed text is also lost then.

#### P2-2: The review screen can show out-of-date amounts after a fast tap, with a false "incomplete" warning that doesn't clear
- **[Source]** Workspace changes only refresh the bill data (`BillWorkspace.tsx:79–81`, and the share-count save at `:267`). They never refresh the server's per-person amounts (`['breakdown', id]`). The review screen loads those amounts once when it opens (`Settle.tsx:26`). Refetch-on-focus is off (`main.tsx:9`). Only the share, rotate and revoke paths refresh them (`Settle.tsx:66,95`).
- Total paid saves when the field loses focus (`TotalPaidSection.tsx:57`). Tapping the footer Review button while still in that field starts the save and opens the review screen at the same moment. The same happens when someone adjusts a share count and taps Review straight away.
- **[Hypothesis]** If the amounts load before the save lands, the user sees "Incomplete split — Enter the total paid…" with Total paid "—", or an old unassigned count. Sharing stays disabled until they go back and return. Person cards mix fresh item lines with old totals, so the "Tax/tip & rounding" line absorbs the difference.
- **Severity:** the server's 409 check prevents an unsafe link being published, so this costs confidence and is a dead end rather than a safety failure. The diff made it matter more: readiness now blocks sharing and shows a prominent warning. It is also untested.
- **Smallest fix:** refresh the amounts whenever the workspace refreshes the bill (and after share-count saves), and/or wait for pending saves before loading the review screen. Also move the share error at `Settle.tsx:178` next to the footer, because a 409 currently appears below the fold.

#### P2-3: Public pages show instructions meant for the bill owner
- **[Observed]** Public screenshots 15, 16 and 17 show "Add payment instructions in Notes if needed." Recipients can't edit Notes. **[Source]** `AllocationExplanation.tsx:5` is shared by `Settle.tsx:158` and `SharedView.tsx:68`.
- **[Source]** The public incomplete banner shows `readiness.reason` as-is (`IncompleteSplit.tsx:11`). If the owner deletes everyone after publishing, recipients would read the instruction "Add the people sharing this bill."
- **Fix:** give `AllocationExplanation` a `publicView` flag, and use neutral wording for public reasons (e.g. "Some items aren't assigned yet").

#### P2-4: The reasons for disabled or limited actions are often off-screen, and one reason is wrong
- **[Observed]** The readiness hint is a normal paragraph below the "Divvy up" section (`BillWorkspace.tsx:377`), not part of the fixed footer (`:380`). In 01 and 24 it sits under the footer, so the disabled CTA has no visible reason. Sol's original #9 is therefore only partly fixed.
- **[Observed]** In snapshots 03 and 24, the reason reads "Add items and people to review your split." even though an item already exists. The logic at `:377` lumps the "no items" and "no people" cases together.
- **[Observed]** In 06 and 24 the new CTA label "Preview incomplete split →" wraps at 390px and leaves the arrow alone on the second line. "0 of 1 assigned" also wraps.
- **Fix:** put a one-line reason inside the footer and separate the "Add people" case. Drop the arrow or shorten the label ("Preview (incomplete)").

#### P2-5: Explanatory text pushes results below the fold on mobile
- **[Observed]**
  - In 07 (incomplete preview), none of the per-person rows are visible in the first screen.
  - In 10, only Alex's header is visible.
  - The always-shown allocation paragraph runs about 6 lines. It includes jargon: "Remainder cents go to the largest fractional shares."
  - The assignment area (06, 08) also opens with two always-visible help paragraphs, and "the entered total's adjustment" is jargon too.
- **[Observed]** The incomplete review page has three edit controls: "← Edit split", a mid-page "Finish editing" (`Settle.tsx:162`), and the footer "Edit split". **[Hypothesis]** "Finish editing" reads as "I'm done, finalize", but it actually takes you back to editing.
- **Fix:** put the explanation behind a "How is this calculated?" toggle or below the person cards, use plainer wording ("an extra cent may go to one person"), and rename or remove "Finish editing" ("Assign remaining items").

#### P2-6: Small items not covered by the fix
These are report-only; none is a regression.
- **Unassigned free items block sharing [Source + Hypothesis].** Unassigned $0 items block sharing by design (`readiness.go`). The banner then shows "Unallocated: $0.00" under a "provisional amounts" heading. **[Hypothesis]** $0 lines from scanned receipts (modifiers, refills) will confuse people. Suggest "Assign or remove free items."
- **Raw server errors [Source].** Error responses that aren't JSON surface as the raw "request failed (502)" in the add-item error (`api.ts` `request`, and `ReceiptSection.tsx` catch). Only network failures got friendly copy.
- **Small trash target [Source].** The saved-item trash button is a bare 16px icon with no padding (`ReceiptSection.tsx:233`). The metrics didn't measure it. Saved rows still save when a field loses focus and show no error if that save fails. That behavior predates this work.
- **Ambiguous dates [Observed].** History rows still use ambiguous `11/10/2026` dates (12, 13). The title default was fixed to "Nov 10, 2026". This is GLM's P3.
- **Disclosure timing [Source].** The share drawer's audience disclosure appears after "Create share link" has already created the link. Before that, the disclosure is the hint at the bottom of the page. Users still read it before copying or sharing, which meets the plan, and revoking is available. Noting it only.

---

### Status of the original findings

| Original finding (source) | Status | Evidence |
|---|---|---|
| Item saving invisible; Enter ignored; auto-collapse (all P1) | **Resolved**; first-save rebuild remains (P2-1) | 01/02/04/23/24 snapshots: labeled form, Add item, pending note, "Item not added yet", review disabled; collapse no longer automatic (`BillWorkspace` effect skips `receipt`); tests for Enter, dedupe, failure retention |
| Incomplete split shared via second tap (all P1) | **Resolved** | 07: provisional banner, "Unallocated: $22.00", Create share link disabled; 409 check in `share.go` plus API tests; 17: incomplete live link labeled; 18: revoke-only control; floating overlay removed |
| Anonymous logout loses access (Opus P1) | **Resolved** for the warning path | 13: warning that says bills aren't deleted, Add email first / Cancel / Log out anyway; 14: labeled email form with purpose and Cancel; unit tests cover the feature-disabled-passkey case. Actual logout and OTP not exercised (deferred) |
| Share counters meaningless in person view (P2) | **Resolved** | 06, 08, 09: "1/3 shares · $2.00" in both views, "Shares are relative" text; per-item "Split this item equally among all 3 people" replaces the bulk overwrite (GLM #7) |
| Accessible names / labels (P2; GLM P1) | **Resolved** (snapshot level) | "Increase Casey's shares of Dumplings", "Price for Noodles", "Bill name · tap to edit", "Total paid, including tax and tip ($)", "View receipt photo", re-upload 44px. Trash target unmeasured (P2-6). Screen readers not verified |
| Preview $13.44 vs settlement $13.45; History shows subtotal (P2) | **Resolved** | 08/09 preview $13.45 / $13.44 / $17.11 match 10/15/16; frontend and backend share test cases; 12/13 "Total paid" label |
| Tax/tip rule unexplained; "1/3 = 33%" (P2) | **Resolved**, with copy issues (P2-3, P2-5) | 10/15/16 built-in explanation; "1/3 ≈ 33.3%" |
| Share drawer omits what's public (P2) | **Resolved** | 11: audience sentence including receipt photo; regenerate and revoke-only are clear secondary actions |
| Service failure blamed on the photo (Sol P2) | **Partial (as planned)** | 19: "Scanning failed. Your photo is saved — add items below or try another photo." Same-image retry **deferred** |
| Mixed terms: "unmatched", "dish(es)", "1 items" (Opus #8) | **Mostly resolved** | "unassigned" and plurals are consistent (grep finds no `unmatched`/`dish(es)`); "Divvy up" remains |
| Empty state lacks orientation / disabled reason (Sol #9) | **Partial** | 01 orientation line added; reason is off-screen (P2-4) |
| Account email form lacks label/purpose/cancel (Sol #8) | **Resolved** | 14 |
| Paid-by / who-to-pay (Opus #6, GLM #9) | **Deferred** (honored) | Copy now says "cost allocations, not payments"; not counted against this work |
| Date ambiguity (GLM P3) | **Partial** | Title fixed; History dates still ambiguous |
| Real-device keyboard/safe-area, screen reader, OTP/passkey, successful LLM scan, Tabs | **Deferred** (honored) | Not assessed as regressions |

### Regressions and new state gaps
- **Real gap that wasn't caught:** the cross-section text loss and focus loss on a new bill's first save (P2-1). The bf09914 fix handled reopening sections after the rebuild, but not text or focus surviving it.
- **Made more consequential by the diff:** out-of-date per-person amounts on the review screen (P2-2). The server check keeps it safe.
- **Minor visual regressions:** the wrapping "Preview incomplete split →" CTA (06, 24), and "Receipt & items" wrapping next to the new "Item not added yet" summary (23). The desktop wrapping in 09 was there before.
- **Checked and fine:**
  - The receipt section now stays open after adding an item.
  - Duplicate submissions are blocked.
  - A failed first session creation doesn't leave a broken session behind for the retry (`useEnsureSession` clears the in-flight request on error).
  - Settlement totals come from the server.
  - Rotation is gated and revocation is not.
  - `browser-errors.txt` is empty.

### Untested paths (reported honestly)
- The `/` → `/bill/:id` rebuild with pending text or focus.
- Workspace edits racing the review screen's amount load.
- Public-page incomplete rendering at component level (the browser evidence covers it).
- Share drawer revoke and rotate at component level.
- A 5xx response without JSON during add-item.
- Unassigned $0-item wording.

### Strengths
- Item entry is now explicit and recoverable: a labeled form, a visible "not added yet" state when the section is collapsed (23), the offline failure keeps the typed values (04), and the retry adds exactly one item (24).
- Incomplete results are handled carefully:
  - The "Unallocated" amount is shown in dollars.
  - Sharing is blocked in both the UI and the API.
  - Live links mark themselves provisional after later edits (17).
  - Revoke works without publishing a new link (18).
- Preview amounts now match settlement to the cent, using test cases shared by frontend and backend.
- The logout warning is accurate: it says you may lose access, not that bills are deleted, and it offers recovery first.
- Accessible names now include context throughout, and the touch-target fixes were measured.

### Recommendation
**OK with notes.** Neither must-fix blocks merge. Fix both before release if you can:
- **P2-1:** keep pending item text and focus across the first-save page switch.
- **P2-2:** refresh the review screen's amounts after workspace edits.

The rest is cheap copy and layout work:
- **P2-3:** public-facing explanation wording.
- **P2-4:** a visible reason in the footer and a correct "Add people" message.
- **P2-5:** collapse the explanations on mobile.

I made no repository edits.