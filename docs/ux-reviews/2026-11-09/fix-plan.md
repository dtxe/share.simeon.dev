# UX fixes: implementation plan

Based on all three [reports](README.md#independent-review) and the
[synthesis](synthesis.md). Applies to the existing workspace, not Tabs.

**Status:** implemented, locally built/tested and independently re-reviewed.
[Results, corrections and final verification](after/follow-up.md). The deferrals
below remain explicit; nothing was pushed or deployed.

## Decisions

1. **Explicit manual entry.** Add item is a form with labeled fields, Enter
   submission, validation, in-flight deduplication and recoverable errors. Blur
   no longer silently creates items. Keep receipt entry open while adding;
   a Done adding items action advances deliberately. Pending text is visibly
   unsaved and must not disappear when collapsing/advancing sections.
2. **No implicit incomplete finalization.** Rename the owner CTA Review split.
   Incomplete previews remain available, explicitly labeled. Always show the
   unallocated money and missing prerequisites. Sharing/rotation requires items,
   people, a total, complete assignments and reconciled amounts, checked in the
   UI and API. Existing public links are live views: if later editing makes them
   incomplete, prominently label their current result provisional as well.
   Provide revoke-only access even for incomplete bills; revocation must not
   force the owner to publish a replacement link.
   Remove the floating second-tap warning and bulk assignment surprise; keep
   per-item even splitting with clear scope.
3. **Protect anonymous access.** Require an explicit warning/confirmation before
   logging out without email/passkey recovery, offering Add email and Cancel.
   Do not claim that logout deletes bills. Source verification shows the passkey
   feature flag gates login as well as registration: warn distinctly when a
   stored passkey is temporarily unavailable, not that none is linked. Label account
   fields, explain email verification and offer cancellation/error feedback.
4. **Explain shares and reconcile money.** Both assignment views show Shares and
   resulting fractions, with contextual accessible names. Mirror backend
   largest-remainder preview rounding, make accumulation order deterministic,
   and test shared rounding fixtures. Final settlement remains server-authoritative.
   History labels total paid or subtotal explicitly. Explain proportional tax,
   tip/discount and remainder cents in owner/public views. Use approximation
   notation for rounded percentages.
5. **Clarify audience and errors.** Explain all public-link contents, including
   receipt photos, before copy/share; make link rotation a real secondary action
   with confirmation. Label title, total, thumbnail and upload actions. Give the
   empty workspace a short workflow explanation. Avoid blaming the photo for
   generic server/network extraction failures; preserve manual fallback.

## Validation and delivery

- Add frontend unit/component tests for submit/deduplication/failure retention,
  rounding, readiness, share controls, anonymous logout and assignment labels.
- Backend tests cover the API publication readiness policy; real isolated local
  API checks verify rejected partial create/rotation, complete publication and
  live public-link behavior after edits. No production changes or paid scans.
- Build/typecheck/lint frontend and run backend tests using isolated local infra.
- Exercise the changed flows in headed agent-browser at mobile/desktop sizes;
  capture fresh screenshots and accessibility snapshots in `after/`.
- Obtain independent fresh-context re-reviews from Opus, Sol and GLM Latest,
  preserving model/evidence limitations. Address actionable regressions and
  record any remaining issues instead of declaring automatic approval.
- Commit logical units on one feature branch; do not push or deploy.

## Explicit deferrals

- Paid-by/reimbursement modeling, new receipt retry endpoint, error-code taxonomy,
  Tabs/email intake, and a visual redesign are not part of this fix.
- Same-image retry is not added: existing extraction spend/admission and destructive
  item replacement semantics need separate design. Generic failure wording will
  be accurate without promising a retry mechanism that does not exist.
- Real-device keyboard/Safari, successful live LLM extraction, actual OTP/passkey
  ceremonies, and screen-reader/contrast certification remain unverified. Local
  browser tests and heuristic re-review are not substitutes for those checks.
