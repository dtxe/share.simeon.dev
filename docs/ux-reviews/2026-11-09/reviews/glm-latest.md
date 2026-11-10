## Review

**Evidence caveat:** image rendering was unavailable in this session (the `read` tool rejected the PNGs), so this critique is based on the packet README interaction record, the corresponding `snapshots/*.txt` accessibility trees of the rendered DOM (which encode the same states as the screenshots, e.g. `01`, `04`, `05`, `06`, `08`, `10`, `11`, `13`, `14`, `16`, `17`, `18`, `19`, `20`, `22`, `25`, `26` — more than the required coverage), `browser-metrics.json`, `assignment-targets.json`, and narrow source verification (`BillWorkspace.tsx`, `ReceiptSection.tsx`). Visual layout, color/contrast, and spacing claims are therefore hypotheses, not observations.

### Overall assessment

The core flow — receipt/items → people → total → divvy → settle → share — is well-sequenced with strong progressive disclosure, live status in collapsed section headers, and honest math (prorated tax/tip, cent-level remainder allocation). The two most consequential weaknesses are at the seams: manual item entry commits only on blur (Enter silently does nothing), and the "unassigned dishes" guard is a two-tap speed bump that can be bypassed into a settlement and a *shareable public link* whose numbers don't add up. Labeling/accessibility of the stepper controls is the third clear gap.

### Strengths

- **Guided hierarchy**: section summaries carry state forward ("3 items, $36.00 subtotal", "3 people", "$44.00 (+22.2%) incl. tax and tip", "All matched") — snapshots 06, 22. Users can verify progress without expanding anything.
- **Dual assignment views with shared framing**: "Same split, two views — use whichever is faster" (06), and live progress "1 of 3 assigned" in the fixed footer (06, 11, 26).
- **Transparent per-person math**: "1/2 = 50% · Noodles $9.00 / Taxes and tip $2.45 / Total $13.45" (13, 17). The proration is verifiable: Alex's food is 11/36 ≈ 30.6% → $2.45 of $8 tax/tip.
- **Graceful extraction failure**: 25 keeps the stored receipt thumbnail, states "Couldn't read the receipt — add items below," and offers "Re-upload photo" plus the normal manual rows — excellent recovery without dead-ending.
- **Recovery affordance on partial settlement**: 10's "2 dish(es) still unassigned — tap to fix" returns users to editing rather than hiding the problem.
- **Tap targets**: steppers and primary buttons measure 44×44 (`assignment-targets.json`, `browser-metrics.json`).
- **Notes privacy hint**: "Visible to anyone with the share link." under the notes field (10, 13).

### Findings

1. **P1 — Manual item entry: Enter doesn't save; blur-only commit with no visible Add control.**
   *Evidence:* Snapshot 04 — Dumplings/6.00 typed, subtotal still $30.00; README step 2. Source: `ReceiptSection.tsx:259` (AddDishRow) commits only via `onBlur` on the price field; no `onKeyDown` handler anywhere in `frontend/src` (grep verified).*
   *Observed fact.* On mobile, users habitually tap Enter/Next on the keyboard; the row stays "pending" and the subtotal disagrees with what's on screen. Focus-dependent saving also risks loss if the user navigates away.
   *Remedy:* Commit on Enter in the price (and name) field; keep blur-commit as fallback; or add a small "Add" affordance on the row.

2. **P1 — The unassigned-items guard is bypassable, and a public share link can be created from an incomplete bill.**
   *Evidence:* Snapshots 05/08 (Settle up enabled at "0/1 of 3 assigned"), 10 (settlement reached with 2 unassigned: Alex $11.00 + Blair $11.00 + Casey $0.00 = $22 ≠ $44 total, while "Create share link" sits enabled next to the warning). Source: `BillWorkspace.tsx:268-272` — second `goToSettle` tap navigates regardless.*
   *Observed fact (bypass); hypothesis (users will trust the per-person numbers).* Recipients of a shared link see amounts that silently omit $22 and Casey's real share.
   *Remedy:* On the settle screen, show the unallocated remainder explicitly ("$22.00 not yet assigned") and disable "Create share link" (with explanatory text) until assignment is complete, or force resolution on exit.

3. **P1 — Stepper and price controls lack contextual accessible labels.**
   *Evidence:* `assignment-targets.json` — six controls labeled only "Decrease"/"Increase". Snapshot 01 — price field's only label is placeholder "0.00"; snapshot 06 — screen-reader sequence "Alex 1 / 2 Decrease 1 Increase" with no dish context.*
   *Observed fact.* Screen-reader and voice-control users cannot tell which person/dish a stepper affects or what the price field is for; the visually obvious initial-chip (A/B/C) mapping is verbalized as a bare letter.
   *Remedy:* `aria-label` like "Increase Blair's share of Noodles"; label price/name inputs (visible or `aria-label`).

4. **P2 — Cross-screen penny inconsistency in the same person's amount.**
   *Evidence:* Snapshot 26 (workspace preview) shows Alex **$13.44**; snapshots 13/16/17 (settlement/public) show Alex **$13.45**. README step 8 confirms preview-vs-reconciliation.*
   *Observed fact (discrepancy); hypothesis (client-side rounding differs from server remainder allocation).* Users comparing screens will see numbers that don't match and lose trust in the math.
   *Remedy:* Use the identical rounding/remainder algorithm for preview and settlement (share the util), or suppress per-person preview cents until server-reconciled.

5. **P2 — The tax/tip allocation method is never stated anywhere in the UI.**
   *Evidence:* Snapshots 06/13/17 show "Taxes & tip $8.00" and per-person "Taxes and tip" lines, but no text says it's prorated proportionally to food share; the only explanation is the *user-written* example note "Tax and tip are split in proportion to food" (16).*
   *Observed fact (absence of explanation; proration itself verified arithmetically).* First-time users can't predict or verify the headline amounts without expanding breakdowns.
   *Remedy:* One line under "Taxes & tip" — "Split in proportion to each person's food" — with a tooltip/detail on the mechanics.

6. **P2 — Share drawer gives no privacy framing before publishing everyone's item-level data.**
   *Evidence:* Snapshot 14 — drawer contains only the raw URL, Copy, "Share…", "Revoke and regenerate link"; no statement of what the link exposes. Snapshot 16/17 — public page reveals all participants' names, full item breakdowns, and amounts. The only privacy copy in the whole flow is the notes-field hint.*
   *Observed fact.* Creators may not realize they're publishing what each friend ate and spent.
   *Remedy:* One sentence in the drawer ("Anyone with this link sees everyone's names, items, and amounts"), and distinguish the destructive "Revoke and regenerate" visually from Copy.

7. **P2 — "Split them evenly" bulk-assigns all unassigned dishes to everyone, with no undo.**
   *Evidence:* Snapshot 08 warning; source `BillWorkspace.tsx:364-368` — `splitEvenly(dishId)` gives **every** person 1 share for each unassigned dish, applied to all unassigned at once.*
   *Observed fact (behavior); hypothesis (users expect per-dish choice).* Someone who didn't eat a dish gets assigned a share; combined with finding 2, this can flow straight into a public link.
   *Remedy:* Scope it per-dish (or list the dishes and people affected in the warning), and offer undo.

8. **P2 — History lists the subtotal, not the total paid.**
   *Evidence:* Snapshots 18/19 — "Friday dinner — example 11/10/2026 **$36.00**" while the bill's actual settlement total is $44.00 (13).*
   *Observed fact.* Users scanning history to recall "what did that dinner cost/settle to" see the wrong headline number.
   *Remedy:* Show total paid (or both: "$36 + $8 tax/tip = $44").

9. **P2 — Settlement never identifies who paid or what the amounts mean directionally.**
   *Evidence:* Snapshots 13/16 — per-person totals with no payer attribution or "owes X to Y" framing anywhere in the rendered states (10, 13, 14, 15, 16, 17).*
   *Observed fact (absence in all evidence); hypothesis (recipients must already know who to reimburse).* Public-link recipients see their number but not whom to pay.
   *Remedy:* Optional "paid by" selector; render "Alex owes Blair $13.45" style framing on settle/public views.

10. **P3 — Ambiguous default date in the bill title.**
    *Evidence:* Snapshots 10/13 — editable title defaults to "Bill · 11/10/2026" (Nov 10 vs Oct 11 ambiguity), repeated in history (18).*
    *Observed fact.* Minor comprehension cost, worse for non-US users. *Remedy:* "Nov 10, 2026" format.

### Top 3 next changes

1. Make manual item entry commit on Enter (finding 1) — small, high-frequency pain at the very first interaction.
2. Gate the settle/share path: explicit unallocated-remainder display and disabled "Create share link" until all dishes are assigned (finding 2, partially 7).
3. Contextual accessible labels for steppers and money/name inputs (finding 3) — cheap, unlocks whole user classes.

### Important unknowns

- Real-device mobile ergonomics: keyboard behavior, footer overlap on small screens, thumb reach — packet explicitly disclaims these, and I additionally could not view the visual PNGs (layout/contrast unverified).
- Focus order, keyboard navigation, and screen-reader announcement sequencing are not captured by these snapshots; findings 3's severity could move either way.
- Successful LLM extraction path (latency, accuracy, re-upload after success) and email/OTP/passkey flows were untested per packet; Tabs/email plans out of scope.
- Whether the "Keep editing" flow (vs. the observed double-tap bypass) is the common path is unknown without usage data; no real-user testing was performed or claimed.