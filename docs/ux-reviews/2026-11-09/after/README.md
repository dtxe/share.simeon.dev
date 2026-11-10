# UX fix re-review packet

Follow-up to the [original reviews](../README.md#independent-review),
[synthesis](../synthesis.md), and [implementation plan](../fix-plan.md).

This is the first remediation packet (01–24). See the
[re-review disposition and corrective pass](follow-up.md) for subsequent fixes,
new evidence (25–30), and final verification status.

## Scope and provenance

- Application code: `bf09914`; review baseline including expanded API tests:
  `bd727dccc247498bb4765f4319e2e66a475505a3`, branch `fix/ux-review`.
- Same headed agent-browser repository session and isolated local Docker project
  `share-ux-review`, `http://localhost:18001`. Both production image targets were
  rebuilt and run locally. No production reads/mutations, pushes or deployments.
- Mobile-sized Chromium **390×844**, desktop **1440×1000**. Not native mobile;
  keyboard/safe-area/Safari and real assistive technology remain unverified.
- All bills, people, prices, notes and receipt images are synthetic. No auth
  cookies, state exports, HARs or real email addresses are committed.
- LLM deliberately unreachable; SMTP dummy configuration. No paid scan, email
  delivery, OTP/passkey ceremony or actual anonymous browser logout was attempted.
- Most screenshots were initially captured at `9f921d8`. Screenshot 04 was
  refreshed after the clearer connection-error copy; 13–14 after the account
  copy correction; 08–09 after the hydration regression fix. Other captured
  presentations are unchanged by those patches. Source is the final authority.
- Public **browser** captures share the owner's context. Separately, the real
  HTTP regression tests use a cookie-less client for every public request and
  verify no Set-Cookie response. Do not call this incognito browser verification.

## Changes and observed checks

1. **Manual entry:** item name/price labels, explicit Add item, Enter submission,
   retained draft/error on failure, submission deduplication, Done adding items.
   Blur no longer creates items. The receipt section stays open after saving.
   Collapsed sections remain mounted so pending input survives a toggle; a
   pending-item summary and disabled review action make it visible.
2. **Readiness:** Review split / Preview incomplete split replaces the implicit
   second-tap bypass. A direct incomplete preview prominently labels provisional
   amounts and unallocated money; sharing is disabled. The API returns 409 for
   incomplete create/rotation, including unassigned free items. A zero entered
   total for a fully assigned free bill is allowed.
3. **Existing public links:** temporarily unassigning the salad through the local
   API made the live public page show an incomplete warning and $14.67 unallocated.
   The assignment was then restored. Revocation is independently available while
   incomplete; regression tests verify ownership and old-link invalidation.
4. **Shares and money:** contextual stepper labels, fractions/item-share amounts
   in both views, explicit relative-share explanation and per-item even split.
   Largest-remainder previews now match settlement: Alex **$13.45**, Blair
   **$13.44**, Casey **$17.11**, totaling **$44**. History explicitly labels total
   paid versus subtotal. Owner/public pages explain proportional adjustments and
   remainder cents; thirds display `≈33.3%`, not `=33%`.
5. **Account:** unlinked logout requires warning/explicit confirmation, with Add
   email first and Cancel. The real browser exercised the warning, recovery
   choice and cancellation, not logout itself. Unit tests cover confirmation,
   available passkeys, and distinct warning when passkey login is feature-disabled.
   Email fields have purpose, labels and cancellation. OTP delivery is untested.
6. **Sharing and failures:** audience disclosure in the drawer before copying/sharing
   a link, confirmed rotation and revoke-only control. Receipt button is named;
   re-upload target measured **44px** high. Generic scan failure retains the
   photo without claiming its content is unreadable; same-image retry is deferred.
7. **Hydration:** browser testing caught an initialization-effect race reopening
   receipt entry on an existing complete bill. Fixed with regression tests for
   complete and incomplete server-data hydration, then verified in the browser.

### Main scenario

The original Noodles $18 / Salad $12 / Dumplings $6 example was recreated through
manual UI entry. Noodles assigned to Alex/Blair, Salad to Casey, Dumplings shared
by all three; total paid $44. Name: `Friday dinner — fixed`.

A separate empty workspace was taken offline before its first item save to
verify failed session creation retains Dumplings/$6. Its section was collapsed
and reopened; both values survived. Reconnecting and retrying created exactly
one visible item and kept receipt entry open (04, 23–24).

Initial automation used an ambiguous price selector and offscreen coordinates;
that temporary synthetic fixture was corrected before accepted captures. As in
the original packet, offscreen automation clicks sometimes hit the fixed footer.
Controls were subsequently centered in the viewport. These are **not evidence of
real-user click-target defects**. The aborted network-route experiment did not
reliably induce failure; accepted failure evidence uses explicit offline mode,
which was restored to online afterward.

## Screenshots

Every screenshot has a same-stem accessibility snapshot under `snapshots/`.
Viewport captures only; below-fold content is not composited into the image.

| # | Screenshot | State |
|---|---|---|
| 01 | [Mobile empty](screenshots/01-mobile-empty.png) | Orientation, labeled form, explicit actions |
| 02 | [Pending item](screenshots/02-mobile-pending-item.png) | Not included until Add/Enter |
| 03 | [Enter saved](screenshots/03-mobile-enter-saved-stays-open.png) | First Noodles item saved; receipt stays open |
| 04 | [Save failure](screenshots/04-mobile-add-error-draft-kept.png) | Offline first save; values retained and human-readable error |
| 05 | [Total field](screenshots/05-mobile-total-labeled.png) | Labeled, no subtotal-as-placeholder illusion |
| 06 | [By item](screenshots/06-mobile-item-shares.png) | Relative shares, fractions, contextual controls |
| 07 | [Incomplete preview](screenshots/07-mobile-incomplete-preview.png) | $22 unallocated; Create share link disabled |
| 08 | [By person](screenshots/08-mobile-person-shares.png) | Casey 1/1 salad vs 1/3 dumplings; Alex preview $13.45 |
| 09 | [Desktop assignment](screenshots/09-desktop-person-shares.png) | Same calculation and person view |
| 10 | [Complete review](screenshots/10-mobile-complete-review.png) | Labeled title, allocation explanation, notes |
| 11 | [Share drawer](screenshots/11-mobile-share-disclosure.png) | Disclosure, larger copy target, rotation/revoke actions |
| 12 | [History](screenshots/12-mobile-history-total.png) | $44 explicitly labeled Total paid |
| 13 | [Logout warning](screenshots/13-mobile-anonymous-logout-warning.png) | Loss-of-access warning and recovery/cancel choices |
| 14 | [Recovery email](screenshots/14-mobile-recovery-email.png) | Explanation, persistent label, Cancel |
| 15 | [Public split](screenshots/15-mobile-public-breakdown.png) | Built-in allocation explanation, all participant totals |
| 16 | [Public expanded](screenshots/16-mobile-public-expanded.png) | Fraction approximation and tax/tip/rounding line |
| 17 | [Edited public bill](screenshots/17-mobile-public-incomplete-after-edit.png) | Incomplete warning on a previously valid live link |
| 18 | [Incomplete owner](screenshots/18-mobile-revoke-while-incomplete.png) | Revoke still available while sharing is disabled |
| 19 | [Scan failure](screenshots/19-mobile-scan-service-failure.png) | Deliberate unavailable LLM; photo kept, manual fallback |
| 20 | [Dark review](screenshots/20-mobile-dark-review.png) | Dark theme, complete bill |
| 21 | [Dark breakdown](screenshots/21-mobile-dark-breakdown.png) | Final numbers, fractions and adjustment line |
| 22 | [Desktop review](screenshots/22-desktop-review.png) | Complete review at desktop viewport |
| 23 | [Collapsed draft](screenshots/23-mobile-collapsed-draft-summary.png) | Item not added yet summary; review disabled |
| 24 | [First-save retry](screenshots/24-mobile-first-save-retry.png) | One saved Dumplings item after reconnect/retry |

## Validation

- `cd frontend && pnpm test`: **25 tests**, test typecheck, production build and
  oxlint passed. Existing optional HEIC chunk-size warning remains. Main JS gzip
  is about 121 kB; this is slightly above a literal decimal 120-kB target, below
  120 KiB. No claim that this work removes pre-existing dependency advisories.
- Backend `go test ./... && go vet ./...`: passed in Go 1.25.11 Docker, using
  disposable `share_ux_tests` Postgres and Redis DB 15, separate from app data.
  Shared rounding fixtures cover full/partial, unequal, free and negative items.
- `SHARE_UX_TEST_URL=http://localhost:18001 python3 scripts/test_ux_api.py`:
  **5 integration tests passed**, including API publication rejection, complete
  rotation, cookie-less public reads, owner-only revocation and explicit zero.
- Both production image targets built and local health checks passed.
- [Assignment metrics](assignment-metrics.json): six contextual controls, 44×44;
  mobile document width does not exceed the viewport.
- [Upload metrics](upload-metrics.json): named thumbnail and 44px re-upload action.
- [Browser page errors](browser-errors.txt): no unhandled page errors recorded.
  Deliberate offline/LLM network failures are not production reliability evidence.

## Re-review

Completed independent reviews:
- [Opus](reviews/opus.md) — visual/source; OK with notes.
- [Sol](reviews/sol.md) — visual/source and reproductions; blocked on two P1 state bugs.
- [GLM Latest](reviews/glm-latest.md) — text/source only; OK with notes.

Sol's reproduced blockers were accepted despite the other verdicts, fixed, and
then [verified closed by Sol](reviews/sol-verification.md), with 38 frontend tests
and additional isolated reproductions passing. See the
[corrective pass and final disposition](follow-up.md). The first reports above
are preserved verbatim and do not constitute approval of later changes.
