## UX review: Share bill-split UI (bdc50eb, existing flows only)

This is an expert heuristic review. I looked at 20 screenshots (01, 02, 04, 05, 06, 08, 10, 11, 13, 14, 15, 16, 17, 19, 20, 23, 25, 26, 27) and the snapshot text files, plus `assignment-targets.json` and `browser-metrics.json`. I also read a few source files to confirm behaviour. No real users were tested and no native mobile device or sign-in flow was checked.

### Overall assessment
The core flow is easy to follow: four collapsible sections in order (Receipt & items → Who's in → Total paid → Divvy up), each showing a short summary when closed, then a settlement screen with a clear breakdown. The weak points are:
- **Manual item entry** fights the user.
- **A partial split can be settled and shared** with very little friction.
- **Share counts are hard to read** in the "By person" view.
- **One account action can lose data** without warning.

Most fixes are small.

### Strengths
- **Collapsed sections stay readable.** Each shows a check mark and a summary like "3 items, $36.00 subtotal", "3 people" or "$44.00 (+22.2%)" (05, 22, 27).
- **Two assignment views with live amounts.** "By item" and "By person" update per-person totals as you go, and the hint "Same split, two views" helps (06, 26).
- **Clear settlement breakdown.** Each line shows the fraction and percent ("1/2 = 50% Noodles $9.00"), then a tax-and-tip line and a total. The public page shows the same breakdown (13, 17).
- **Good failure recovery.** When the receipt can't be read, the photo is kept, there's a "Re-upload photo" option, and the message points to manual entry ("add items below"). The processing-unavailable state is also clear (23, 25).
- **Notes field says who can see it** ("Visible to anyone with the share link.") (10). Regenerating a link asks for confirmation and says old URLs stop working (`ShareLinkDrawer.tsx:34-45`).
- **Steppers are 44×44**, and the page logged no errors (`browser-errors.txt` is empty).

### Findings (in priority order)

**1. P1 — Manual entry ignores Enter and closes itself.**
- **Evidence:** 04 and README steps 2 and 4. The Dumplings row stays pending and the subtotal of $30.00 leaves it out. In 02, the Receipt section collapsed after the first item. Source: `ReceiptSection.tsx:252-268` saves only when the price field loses focus. `BillWorkspace.tsx:125-146` closes the section as soon as `dishes.length > 0`.
- **Observed:** Enter does nothing. Tabbing out saves the item, then the section collapses and "Who's in" opens. To add items 2 and 3 you have to reopen the section. The pending row has no "unsaved" cue.
- **Hypothesis:** a name typed without ever focusing the price field is never saved.
- **Consequence:** People typing a long receipt by hand lose their place, may think items were added when they weren't, and get a wrong subtotal.
- **Fix:** Wrap the row in a form so Enter adds the item from either field, and add a visible Add (+) button. Don't auto-collapse this section; advance only when the user taps a "Done adding items" button.

**2. P1 — An incomplete split can be settled and shared in two taps.**
- **Evidence:** 08 and 10, snapshot `10-…txt`. Code: `BillWorkspace.tsx:267-273` (the second tap goes through) and `Settle.tsx:153` (share button never disabled).
- **Observed:** The settlement screen shows Total paid $44.00, but Alex $11 + Blair $11 + Casey $0.00 add up to $22. "Create share link" is still fully enabled. The warning in 08 is a floating panel that covers the person list (Casey's row is hidden). A second tap on Settle up skips it without saying so.
- **Consequence:** A link can go out where the amounts don't add up to the bill, so the payer is short $22 and the recipients can't tell.
- **Fix:**
  - Label the bypass honestly ("Settle with 2 dishes unassigned").
  - Show an "Unassigned: $22.00" row in the totals box.
  - Ask for confirmation, or disable sharing, while the amounts don't reconcile.
  - Place the warning inline rather than as an overlay.

**3. P1 — "Log out" for a user with no email or passkey silently loses their bills (confirmed in code, not tapped during capture).**
- **Evidence:** 19 shows "Email — not linked" next to a red "Log out" with no confirmation. Code: `ProfileDrawer.tsx:34-40,83`, and `session.go:166` deletes the only session.
- **Consequence:** The anonymous history in 18/19 likely can't be recovered after one tap.
- **Fix:** For anonymous users, hide Log out or replace it with a confirmation: "You'll lose access to N bills. Add an email first?"

**4. P2 — The "By person" view shows share counts with nothing to compare them to.**
- **Evidence:** 26 and 27 show Casey with Dumplings "1" and Salad "1", though she has 1/3 of one and all of the other. "By item" does show "1/2" and "1/1" (06, 11). "Split evenly" sets everyone to 1 and replaces any existing counts (`BillWorkspace.tsx:262-264`).
- **Hypothesis:** "1" reads as a quantity ordered, or as "fully assigned".
- **Consequence:** Mistakes with uneven splits, such as someone thinking they assigned all the dumplings.
- **Fix:** In both views, show "1 of 3 shares · $2.00" next to each stepper, and title the column "Shares".

**5. P2 — Amounts disagree across screens.**
- **Evidence:** History shows $36.00 (the subtotal) for a $44.00 bill (19; `History.tsx:71`). The workspace preview shows Alex $13.44 (26, 27), but settlement shows $13.45 (13, 15).
- **Consequence:** Small mismatches like these undermine trust in a money app.
- **Fix:** Show the total paid in History. Either use the server's rounding in the preview or mark preview amounts as approximate ("≈").

**6. P2 — The tax/tip method is never explained to recipients.**
- **Evidence:** In 05 and 17, per-person "Taxes and tip $2.45" appears without saying how it was worked out. The only explanation in 16/17 is the synthetic note the tester typed. The public page also doesn't say who paid or who to pay unless the note does.
- **Consequence:** Recipients may question the extra 22% or not know where to send money.
- **Fix:** Add one system line: "Tax & tip split in proportion to each person's items (+22.2%)". Add a "Paid by" field, or prompt for it in Notes.

**7. P2 — The share drawer doesn't say what becomes public.**
- **Evidence:** 14 shows only the URL, a Share… button, and a small, low-contrast "Revoke and regenerate link". `SharedView.tsx:85-87` puts the receipt photo on the public page if one was uploaded. The public page in 16/17 shows all names and amounts.
- **Hypothesis:** Users won't expect the receipt photo to be public; this run's bill had no photo, so it wasn't seen.
- **Fix:** Add a line in the drawer: "Anyone with this link can see: names, amounts, notes, receipt photo." Make revoking a clearly visible secondary button.

**8. P2 — The same idea goes by five different names.**
- **Evidence:**
  - "2 unmatched" in the Divvy up header (02, 04)
  - "unassigned" badges (05)
  - "By item (2 left)" on the tab (06)
  - "2 dish(es) unassigned" in the warning (08)
  - "items" in the receipt section, which also says "1 items" (02)
  - In 04 the footer reads "0 of 2 assigned" while three rows are visible.
  - "Divvy up" is informal wording.
- **Fix:** Pick one term ("item", "unassigned"), handle singular and plural properly, and count pending rows or mark them as unsaved.

**9. P2 — Labels and screen-reader names are weak.**
- **Evidence:**
  - Price fields are named only by their placeholder, "0.00". The Total paid field's name is "30.00", which is its placeholder (the subtotal) and looks like a value already entered (04 and its snapshot).
  - Steppers are just "Decrease" / "Increase", with no person or item (`assignment-targets.json`, snapshot 26).
  - The settlement title is an editable text box with no label and no visible edit cue, so renaming the bill isn't discoverable (snapshot 10, screenshot 13).
  - The receipt thumbnail button has no name, and "Re-upload photo" is only 20px tall (`browser-metrics.json`).
- **Fix:**
  - Use names like "Price for Noodles" and "Increase Alex's share of Noodles".
  - Give Total paid a visible label and no placeholder that looks like a number.
  - Add a pencil icon and "Bill name" label to the title.
  - Name the thumbnail and make Re-upload at least 44px tall.

### Top 3 next changes
1. Make item entry work like a form (Enter or an Add button) and stop auto-collapsing the Receipt section (Finding 1).
2. Show unassigned money explicitly on the settlement screen, and require deliberate confirmation before a link that doesn't add up can be shared (Finding 2).
3. Protect anonymous users from Log out (Finding 3). Then fix the share-count display and History total (Findings 4–5).

### Important unknowns
- How real users read share counts, "Divvy up", or the partial-settle warning. This needs testing with people.
- Behaviour in iOS Safari and Android Chrome: the keyboard covering the fixed footer, safe areas, and whether Enter or "Go" on a decimal keypad works.
- The UI after a successful receipt scan (reviewing extracted items, delayed loading), which couldn't be captured.
- The public page in a truly separate browser context, and how it looks with a receipt photo.
- Actual screen-reader output and contrast measurements. Accessibility findings here come from the snapshot text, not from running assistive technology.
- Whether a name typed without a price is silently lost. This is inferred from the code, not observed.