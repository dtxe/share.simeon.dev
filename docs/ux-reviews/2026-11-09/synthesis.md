# Usability review synthesis

## Review coverage

| Reviewer | Model requested | Evidence used | Report |
|---|---|---|---|
| Opus | `anthropic/claude-opus-5-5` | Screenshots, snapshots, measurements, narrow source checks | [Full report](reviews/opus.md) |
| Sol | `openai-codex/gpt-6.1-sol` | Screenshots, snapshots, measurements, narrow source checks | [Full report](reviews/sol.md) |
| GLM Latest | `fireworks/accounts/fireworks/routers/glm-latest` | **Text-only:** image reads failed; interaction notes, accessibility trees, measurements and narrow source checks | [Full report](reviews/glm-latest.md) |

The three runs were independent and received the same [evidence packet](README.md)
and rubric. The reports are preserved verbatim. GLM's successful text critique
is **not a third visual review**; its image-reading limitation was reported rather
than silently substituting a different model or claiming screenshot inspection.
The router alias is recorded, not an independently verified resolved model ID.

This is heuristic review of the existing interface, not representative-user
research or validation of the proposed Tabs redesign. No fixes were implemented.

## Overall assessment

The strongest part is the compact, ordered workspace: collapsible sections keep
summaries visible, the two assignment views support different workflows, and
settlement exposes item-level math rather than an unexplained total. Measured
assignment steppers are 44×44 pixels. Manual fallback and link revocation are
useful capabilities worth retaining.

The clearest shared criticism is **implicit behavior in a money-sensitive flow**:
users must infer when an item saves, what `1` means in assignment, whether a
partial result is final, why cents differ, and what sharing exposes.

## Prioritized findings

These are proposed priorities, not an approved implementation backlog.

| Priority | Finding and evidence | Agreement | Concrete direction |
|---|---|---|---|
| **P1** | **Item saving is invisible.** In [04](screenshots/04-mobile-pending-item-after-enter.png), Dumplings/$6 is typed but the subtotal is still $30. Enter did not submit; leaving the price field did. The first saved item also auto-collapsed receipt entry. | All three | Explicit Add action and Enter support; keep entry open for multiple items, with a deliberate Continue/Done action. |
| **P1** | **Incomplete settlement consent is implicit.** [08](screenshots/08-mobile-unassigned-warning.png) leaves the original CTA active; a second tap reaches [10](screenshots/10-mobile-settle-unassigned.png), showing $44 paid but only $22 allocated. Create share link is still enabled. | All three | Show unallocated dollars. Replace the second-tap bypass with an explicitly labeled incomplete preview/confirmation, or require resolution before publishing. |
| **P1 follow-up** | **Anonymous logout risks loss of access.** [19](screenshots/19-mobile-profile.png) offers Log out beside an unlinked identity with no warning. Code clears the current session. | Opus flags P1; Sol asks for clarified consequences | Warn before ending an unlinked session and offer recovery setup. Treat this as loss-of-access risk, **not deletion of bill data**. |
| **P2** | **Share counters lack a consistent meaning.** [26](screenshots/26-mobile-person-shares-scrolled.png) gives Casey `1` for both the entire salad and one-third of dumplings; the item view exposes fractions that the person view omits. | Opus, Sol; GLM emphasizes associated labels | Label controls Shares, show resulting fractions in both views, and explain relative shares versus ordered quantity. |
| **P2** | **Accessible names lack context.** Snapshots repeat Increase/Decrease and identify money fields by `0.00`; the title has no label/edit cue. Re-upload's sampled hit area is only 20px tall. | All three; GLM ranks labeling P1 | Name the person, item and operation; label money/title/email fields; enlarge the re-upload hit area. Verify with assistive technology before claiming compliance. |
| **P2** | **Money changes meaning across screens.** [27](screenshots/27-desktop-person-assignment.png) previews Alex $13.44; [13](screenshots/13-mobile-settle.png) settles $13.45. [18](screenshots/18-mobile-history.png) headlines $36 subtotal for the $44 bill without labeling that distinction. | All three on rounding; Opus/GLM on History | Match server reconciliation in previews or clearly mark approximation; explicitly label/show total paid in History. |
| **P2** | **Allocation rules are not built-in explanations.** Tax/tip proration is explained only by the synthetic user-written note. `1/3 = 33%` also presents a rounded percentage as exact. | All three on proration; Sol on percentage notation | State that tax/tip is proportional to item shares; explain remainder cents and use approximation notation for rounded percentages. |
| **P2** | **The share drawer omits disclosure scope.** [14](screenshots/14-mobile-share-drawer.png) provides actions but no summary of the names, amounts, item details and notes visible on [16–17](screenshots/17-mobile-public-breakdown.png). | All three | Explicit anyone-with-the-link disclosure; include receipt-photo visibility when applicable and explain rotation's effect. This is not an authorization-vulnerability finding. |
| **P2** | **Service failure can sound like a bad photo.** [25](screenshots/25-mobile-extraction-unavailable.png) says Couldn't read the receipt when the local service was deliberately unreachable. | Sol; Opus/GLM praise the available fallback | Preserve manual fallback while distinguishing unavailable processing from unreadable content where the API supports it; consider retrying the stored image. |

## What needs qualification

- **Partial public sharing:** captured UI shows enabled sharing on a partial
  settlement. Parent source verification found no completeness gate in
  `handleCreateShare` / `GetOrCreateShareToken`; these authorize ownership and
  create/reuse a token. However, the browser capture did **not** create and inspect
  a public link for the partial bill. The completed public example is separate.
  Do not call the incomplete public scenario browser-verified.
- **Anonymous logout:** Opus says it "loses their bills." The implementation
  deletes the current session, not the bills. Loss of owner access is plausible
  for a user with no recovery method or other session, but logout/recovery was
  not exercised. State the conditional risk precisely.
- **Step counts and visual spacing:** GLM could not render PNGs. Its DOM-based
  critique supports label and interaction findings, not independent contrast,
  layout or spacing measurements.
- **Extraction recovery:** reviewers agree the interface avoids a dead end.
  Sol separately notes that the diagnosis and next action may be misleading.
  These are compatible findings, not a disagreement about production reliability.
  Retrying a stored image is a suggested product change; the current documented
  design intentionally requires re-upload after most failed scans.
- **Footer behavior:** early automation clicks beneath the fixed footer hit the
  CTA. Explicit scrolling resolved the interaction. This is not proof of a
  real-user obstruction defect or a native mobile keyboard issue.
- **Payer/directional debt:** Opus/GLM suggest explaining whom to pay. That may
  warrant a new paid-by concept; it should not be smuggled in as a small copy fix
  without deciding whether the app models allocation, reimbursement, or both.

## Recommended next three changes

1. **Make manual entry explicit:** Add/Enter support, field labels, and a stable
   multi-item entry flow without automatic collapse after the first save.
2. **Make readiness explicit:** show unallocated money and require a deliberate,
   clearly labeled decision before incomplete results can be treated as final or
   shared. Include anonymous loss-of-access protection in the next safety pass.
3. **Make shares and money explicit:** contextual stepper labels, consistent
   fractions, matching/marked preview rounding, and built-in tax/tip explanation.

Then clarify sharing privacy and account-recovery language. Keep the existing
summary cards, dual assignment views, auditable breakdown and manual fallback.

## Follow-up validation

- First-time users entering several items manually: discover save, keep track of
  pending rows, and understand progression without coaching.
- People assigning a shared item with unequal shares: predict the fraction and
  final tax/tip-inclusive amount in either view.
- Incomplete bill: users must not mistake repeated primary-action taps for
  informed consent, or treat a partial result as a complete bill.
- Anonymous session: verify logout consequences and recovery alternatives without
  exposing or destroying real user data.
- Real iOS/Android keyboard, safe-area and screen-reader testing; measured
  contrast and focus behavior rather than screenshot-based compliance claims.
- Real successful extraction/loading and retained-image retry design; public
  viewing in a genuinely separate context, including a receipt photo.

No application changes, production mutations, pushes, or deployments were made
for the critique. Capture data is synthetic and local.
