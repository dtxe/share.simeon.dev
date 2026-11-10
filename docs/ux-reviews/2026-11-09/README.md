# UX evidence packet — 2026-11-09

## Scope and provenance

This is the **existing bill-splitting UI**, not the proposed Tabs or email-intake
interfaces. Captured from source revision `bdc50ebc24c6bc28ede15f2a11abd67bbb337e5d`
on `feat/tabs`; that revision contains planning documents but no Tabs UI.
No application code was changed for this review.

- Browser: headed Chromium driven through `~/bin/agent-browser` and its stable
  repository session. The installed real CLI was resolved by adding the Node
  `v22.23.2` bin directory to PATH; the wrapper itself was not changed.
- Environment: isolated local Docker project `share-ux-review`, production
  backend/frontend Dockerfile targets, Postgres, Redis and image converter.
  URL: `http://localhost:18001`. No production bills or receipts were used.
- Viewports: **390×844** mobile-sized desktop Chromium and **1440×1000** desktop.
  This is not a real iPhone/Safari test, and no mobile keyboard was displayed.
- Initial screenshots follow the system's dark appearance. Light was selected
  through the real Profile drawer before screenshots 17, 21–27.
- All names, prices, notes, and receipt contents are synthetic. Visible share
  URLs point only to the disposable localhost example. No cookies, auth state,
  HAR files, real email addresses, or production receipt contents are included.
- Rate limits are disabled locally. Email UI is enabled with dummy local SMTP
  settings; no message was sent and no OTP/passkey ceremony was attempted.
- LLM endpoint is intentionally unreachable locally, so no paid provider calls
  were made. The failure screenshots are **deliberately induced**, not evidence
  that production extraction is broken. Successful LLM extraction, loading
  latency, receipt accuracy and re-upload after a successful scan were not tested.

## Scenario and interaction record

1. Open the empty workspace with no bill data.
2. Enter `Noodles`, `$18.00` in the manual item row. Pressing **Enter in the
   price field did not add the item**. Tabbing out did add it and automatically
   collapsed Receipt & items, expanding Who's in. Screenshot 04 repeats the
   pending-Enter state with Dumplings; its subtotal still excludes that row.
3. Paste Alex, Blair and Casey on separate lines and press **Add everyone**.
   The people section collapses and Total paid expands. No item/price column
   headings or explicit manual Add item submit button appear in the snapshots.
4. Reopen Receipt & items; add Salad `$12.00` and Dumplings `$6.00` by leaving
   each price field. Subtotal is `$36.00`. Enter total paid `$44.00` and leave
   the field; the summary shows `(+22.2%) incl. tax and tip`.
5. Open Noodles in **By item** and increment Alex and Blair once each. Switch
   to **By person** and expand Casey. Intermediate states show two unassigned
   dishes. The fixed Settle up CTA remains enabled.
6. Tap Settle up with unmatched dishes: an inline warning offers **Split them
   evenly** or **Keep editing**. A subsequent Settle up tap can reach the partial
   settlement screen shown in 10, which still warns that two dishes are
   unassigned. The handler in `BillWorkspace.tsx` can be consulted to distinguish
   the confirmation behavior from a presumed disabled action.
7. Continue editing. Assign Salad to Casey and split Dumplings evenly. Explicit
   scrolling was necessary to bring lower controls clear of the fixed footer
   during browser automation; several early off-screen automated clicks hit the
   footer instead. **Do not treat those automation misclicks as proof of a user
   click-target bug.** Screenshot 09 is a redundant warning state, not completion.
8. Final assignment: Alex/Blair each receive half the noodles and a third of
   dumplings; Casey receives the salad and a third of dumplings. Settlement
   returns Alex `$13.45`, Blair `$13.44`, Casey `$17.11` = `$44.00`.
   Workspace preview can display Alex `$13.44` before server reconciliation.
9. Rename the bill `Friday dinner — example`, add a note, and create a share
   link. Capture the drawer and read-only public route. The public route is in
   another tab of the same browser context: this is **not** an incognito/auth
   isolation test. Expand Alex's breakdown to inspect line items and tax/tip.
10. Visit History, open Profile, and open Add email without submitting. Select
    Light, return to the workspace, and capture desktop/mobile examples.
11. Upload the generated synthetic receipt before starting the converter to
    capture processing unavailable (23–24). Start the actual converter and
    upload again; image storage succeeds but the intentionally unreachable LLM
    produces the extraction-failure fallback in 25, including Re-upload photo
    and manual entry. The completed manual bill is not changed by these tests.

The test browser's displayed dates are captured as rendered; they are not
verified against a real receipt date or a controlled browser clock.

## Screenshots

Each image has a corresponding accessibility snapshot under `snapshots/`.
These are viewport captures, not whole-page composites; content below the fold
remains below the fold. Start with **01, 04, 05, 06, 08, 10, 11, 13, 14, 15,
16, 17, 19, 20, 25, 26, 27** for a representative review.

| # | Screenshot | State |
|---|---|---|
| 01 | [Mobile empty](screenshots/01-mobile-empty.png) | First-time workspace |
| 02 | [People entry](screenshots/02-mobile-add-people.png) | After first manually saved item |
| 03 | [Total entry](screenshots/03-mobile-total-empty.png) | Subtotal placeholder, total not entered |
| 04 | [Pending item](screenshots/04-mobile-pending-item-after-enter.png) | Enter pressed; not yet saved by blur |
| 05 | [Unassigned items](screenshots/05-mobile-unassigned.png) | Total entered, no assignments |
| 06 | [Item shares](screenshots/06-mobile-item-shares.png) | Noodles shared by two people |
| 07 | [Person view](screenshots/07-mobile-person-shares.png) | Casey expanded, lower controls below fold |
| 08 | [Unassigned warning](screenshots/08-mobile-unassigned-warning.png) | First settlement warning |
| 09 | [Repeated warning](screenshots/09-mobile-unassigned-warning-repeat.png) | Redundant state; not completion |
| 10 | [Partial settlement](screenshots/10-mobile-settle-unassigned.png) | Two unassigned items still warned about |
| 11 | [Scrolled item controls](screenshots/11-mobile-item-shares-scrolled.png) | Salad assigned to Casey |
| 12 | [Complete assignment](screenshots/12-mobile-assignment-complete.png) | Three of three dishes assigned |
| 13 | [Settlement](screenshots/13-mobile-settle.png) | Final breakdown, one person expanded |
| 14 | [Share drawer](screenshots/14-mobile-share-drawer.png) | Public link, copy/share/rotation actions |
| 15 | [Desktop settlement](screenshots/15-desktop-settle.png) | Named bill with public note |
| 16 | [Public split](screenshots/16-mobile-public-split.png) | Default public recipient view |
| 17 | [Public breakdown](screenshots/17-mobile-public-breakdown.png) | Light theme; Alex expanded |
| 18 | [History](screenshots/18-mobile-history.png) | Anonymous recovery prompt, one saved bill |
| 19 | [Profile](screenshots/19-mobile-profile.png) | Account/appearance choices |
| 20 | [Email form](screenshots/20-mobile-email-form.png) | No code sent |
| 21 | [Light workspace](screenshots/21-mobile-light-workspace.png) | Complete bill on re-entry |
| 22 | [Desktop workspace](screenshots/22-desktop-light-workspace.png) | Collapsed completed sections |
| 23 | [Processing unavailable](screenshots/23-mobile-scan-unavailable.png) | Converter deliberately absent |
| 24 | [Desktop processing failure](screenshots/24-desktop-processing-unavailable.png) | Same induced condition |
| 25 | [Extraction fallback](screenshots/25-mobile-extraction-unavailable.png) | Stored image; LLM deliberately unavailable |
| 26 | [Scrolled person controls](screenshots/26-mobile-person-shares-scrolled.png) | Casey's per-item steppers |
| 27 | [Desktop person view](screenshots/27-desktop-person-assignment.png) | Assignment controls and preview amounts |

Additional evidence:
- [Synthetic receipt input](synthetic-receipt.png): generated test-only upload
  used for the deliberately induced failure states.
- `browser-metrics.json`: browser/viewport metadata and sampled link/button boxes
  from the light extraction-failure screen.
- `assignment-targets.json`: measured labeled controls from person assignment.
- `browser-errors.txt`: uncaught page errors; an empty file means none reported.
  Deliberate failed network requests are not being characterized as product defects.

## Independent review request

Requested reviewers:
- Opus: `anthropic/claude-opus-5-5`
- Sol: `openai-codex/gpt-6.1-sol`
- GLM Latest: `fireworks/accounts/fireworks/routers/glm-latest`

Each reviewer gets the same packet and rubric, without seeing other critiques:
assess first-use comprehension, information hierarchy, manual entry, assignment
semantics, error recovery, readiness to settle, amount explanations, public-share
privacy, mobile ergonomics, and obvious accessibility/labeling concerns. Cite
screenshots and interaction evidence, distinguish observations from hypotheses,
and propose concrete changes without implementing them. This is expert heuristic
review, not representative-user research, WCAG certification, or a production E2E
release gate.

Completed results:
- [Cross-review synthesis and priorities](synthesis.md)
- [Opus report](reviews/opus.md) — visual review plus supporting evidence
- [Sol report](reviews/sol.md) — visual review plus supporting evidence
- [GLM Latest report](reviews/glm-latest.md) — **text-only**: PNG reads failed in
  that reviewer session, so it used snapshots, notes, measurements and code.

The reports are preserved verbatim; the synthesis qualifies untested claims
such as anonymous loss of access and incomplete public sharing. No fixes were
implemented during that initial review.

## Remediation follow-up

- [Fix plan](fix-plan.md)
- [Implemented changes, fresh browser evidence and re-review](after/README.md)

The original packet above is historical evidence, not the post-fix interface.
