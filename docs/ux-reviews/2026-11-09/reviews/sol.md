## Review

### Overall assessment
Share has a coherent, compact interface and a useful auditable breakdown. Its main weakness is **implicit behavior**: saving an item, interpreting share counters, proceeding with missing assignments, and understanding final amounts require inference.

This is an expert heuristic review of the existing UI at `bdc50eb`, not user research. I viewed 14 screenshots plus supporting snapshots and measurements. Tabs and proposed email-intake work are excluded.

**Evidence paths below are relative to `docs/ux-reviews/2026-11-09/`.** Observations are directly evidenced; anticipated user consequences are hypotheses.

### Strengths
- **Correct:** Collapsible sections preserve context through summaries and completion ticks (`screenshots/06-mobile-item-shares.png`).
- **Correct:** Item/person views support different assignment strategies; measured assignment steppers are 44×44 pixels (`assignment-targets.json`).
- **Correct:** Settlement exposes individual food shares and tax/tip amounts rather than only unexplained totals (`screenshots/13-mobile-settle.png`, `17-mobile-public-breakdown.png`).
- **Correct:** Notes explicitly disclose link visibility, sharing supports revocation, and extraction failure offers manual entry (`screenshots/13-mobile-settle.png`, `14-mobile-share-drawer.png`, `25-mobile-extraction-unavailable.png`).

### Prioritized findings

#### 1. P1 — Manual item saving is invisible and violates the Enter expectation
**Evidence:** `screenshots/04-mobile-pending-item-after-enter.png`; matching snapshot; README scenario 2.

**Observed:** Dumplings/$6 appears entered, but the subtotal remains $30. Enter did not save; leaving the price field did. There is no explicit Add item submit button or price heading. The recorded first save also automatically advanced to people.

**Likely consequence:** Someone may believe an item is included when it is not, or experience the section change as an interruption during multi-item entry.

**Remedy:** Provide an explicit Add item action and Enter submission. Keep receipt entry open for successive items; use a separate Continue action. Label the fields Item and Price.

#### 2. P1 — The incomplete-split confirmation does not identify the actual continuation action
**Evidence:** `screenshots/08-mobile-unassigned-warning.png`, `10-mobile-settle-unassigned.png`; `frontend/src/screens/BillWorkspace.tsx:266–272`.

**Observed:** The warning offers “Split them evenly” and “Keep editing,” while the unchanged Settle up button remains active. A second press navigates to settlement. That screen shows a $44 total alongside partial allocations and still offers Create share link.

**Likely consequence:** Repeating the primary action can feel like retrying, not consenting to an incomplete result. A provisional calculation could be mistaken for the complete bill.

**Remedy:** Replace the implicit second-click bypass with an explicitly labeled “Preview incomplete split” action, subordinate to fixing assignments. Show the unallocated dollar amount and clearly distinguish incomplete results before sharing.

#### 3. P2 — Assignment counters do not explain shares versus quantities
**Evidence:** `screenshots/06-mobile-item-shares.png`, `26-mobile-person-shares-scrolled.png`.

**Observed:** By-item shows Alex and Blair each with counter `1` and fraction `1/2`. By-person shows Casey’s counter `1` for Dumplings without showing that this represents one-third. The instruction explains switching views, not the counter’s meaning.

**Likely consequence:** Users may interpret `1` as one dish, serving, or whole item rather than a relative share.

**Remedy:** Label the controls “Shares,” explain “1 share each = equal split,” and show resulting fractions in both views. Include an example such as “2 shares and 1 share → ⅔ and ⅓.”

#### 4. P2 — Amount reconciliation and allocation rules are insufficiently explained
**Evidence:** `screenshots/26-mobile-person-shares-scrolled.png`, `13-mobile-settle.png`, `17-mobile-public-breakdown.png`; README scenario 8.

**Observed:** The workspace previews Alex at $13.44; settlement changes this to $13.45 while Blair remains $13.44. The breakdown renders `1/3 = 33%`. Proportional tax/tip explanation appears in the synthetic author-written note, not as an inherent explanation alongside the calculation.

**Likely consequence:** Equal shares with unequal final cents may look erroneous; users may mistake the total’s 22.2% uplift for a tip percentage.

**Remedy:** Use matching reconciliation for preview and final amounts. Explain proportional allocation and remainder cents; use `≈33.3%`, not an exact equality to 33%.

#### 5. P2 — Sharing explains notes visibility, but not the full audience and disclosure scope
**Evidence:** `screenshots/14-mobile-share-drawer.png`, `16-mobile-public-split.png`, `17-mobile-public-breakdown.png`.

**Observed:** The drawer exposes copy/share/revoke actions without an audience explanation. The public view displays every participant’s name, amount, and expandable item details. The nearby privacy statement specifically describes notes.

**Likely consequence:** An owner may underestimate what a forwarded link reveals.

**Remedy:** State in the drawer: “Anyone with this link can view names, amounts, item breakdowns, and notes.” Explain that regeneration invalidates the previous link. This is a disclosure issue, not evidence of an authorization defect.

#### 6. P2 — Repeated controls lack contextual accessible names
**Evidence:** `screenshots/26-mobile-person-shares-scrolled.png`, `snapshots/26-mobile-person-shares-scrolled.txt`, `snapshots/04-mobile-pending-item-after-enter.txt`; `browser-metrics.json`.

**Observed:** Multiple steppers are named only “Increase”/“Decrease”; item-price textboxes are identified as “0.00.” Re-upload photo measures 148×20 pixels, although assignment steppers measure 44×44.

**Likely consequence:** Navigating controls by name may be ambiguous, and the short re-upload target may be harder to activate on touch.

**Remedy:** Use contextual names such as “Increase Casey’s Dumplings shares” and “Dumplings price.” Enlarge the re-upload action’s hit area. These are specific accessibility concerns, not a WCAG compliance verdict.

#### 7. P2 — Extraction failure conflates unreadable content with unavailable processing
**Evidence:** `screenshots/25-mobile-extraction-unavailable.png`; README provenance and scenario 11.

**Observed:** An intentionally unreachable extraction service produces “Couldn’t read the receipt — add items below.” The offered upload action is “Re-upload photo,” despite an already stored thumbnail.

**Likely consequence:** Users may blame their photo and repeatedly upload it when retrying processing would be more appropriate.

**Remedy:** Distinguish temporary processing failure from unreadable content where the error permits it. Offer “Retry scan” using the retained image, alongside manual entry and replacing the photo. The induced outage does **not** establish production unreliability.

#### 8. P2 — Account recovery setup loses its explanation inside the form
**Evidence:** `screenshots/19-mobile-profile.png`, `20-mobile-email-form.png`; matching snapshots.

**Observed:** The account says “Email — not linked” and presents Log out. After choosing Add email, the form contains only an email placeholder and Send code, without a persistent field label, purpose, or cancellation action.

**Likely consequence:** Users may not understand whether this is account creation, recovery, or marketing enrollment—or the consequences of leaving an unlinked session.

**Remedy:** Label the email field, retain the cross-device/recovery explanation, explain the verification-code step, and provide Cancel. Clarify logout consequences before confirmation; actual logout behavior was not tested.

#### 9. P2 — The empty state names sections without stating the task or next steps
**Evidence:** `screenshots/01-mobile-empty.png`, `snapshots/01-mobile-empty.txt`.

**Observed:** The first screen says “The bill,” offers scanning/manual entry, and exposes several collapsed sections. Settle up is disabled without an accompanying reason.

**Likely consequence:** New visitors must infer the workflow and what Settle up produces.

**Remedy:** Add one short orientation: “Add items, add people, then assign who shared what.” Explain the disabled action’s prerequisites and consider “Review split” if no payment occurs.

### Top three next changes
1. Make manual entry explicit and keyboard-submit friendly.
2. Replace implicit incomplete-settlement consent with an unmistakable provisional-result flow.
3. Explain shares and money allocation consistently across assignment and settlement.

### Important unknowns
No representative-user testing, native mobile/keyboard testing, screen-reader interaction, successful extraction/retry evaluation, auth ceremony, or isolated public-link authorization verification was performed. Public capture used the same browser context. Footer automation misclicks are not treated as user-target defects.

**Merge verdict: OK with notes** for this review artifact; the P1 findings warrant fixing before release. This is not an implementation release gate.