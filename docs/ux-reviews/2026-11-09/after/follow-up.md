# Re-review disposition and corrective pass

## First re-review, baseline `3292529`

| Reviewer | Coverage | Verdict | Report |
|---|---|---|---|
| Opus (`anthropic/claude-opus-5-5`) | 18 screenshots, snapshots, source; tests read | OK with notes | [Verbatim report](reviews/opus.md) |
| Sol (`openai-codex/gpt-6.1-sol`) | 14 screenshots, source; 25 tests plus three isolated reproductions | **Block: two P1 state bugs** | [Verbatim report](reviews/sol.md) |
| GLM Latest (`fireworks/accounts/fireworks/routers/glm-latest`) | Text/source only; frontend, selected backend and local API tests run | OK with notes | [Verbatim report](reviews/glm-latest.md) |

The disagreement was resolved by evidence, not majority vote: Sol demonstrated
first-scan competing writes and stale-total overwrite in isolated reproductions.
Both were accepted as blockers. All three identified remaining draft-lifetime
problems. The initial passing tests were insufficient for lifecycle transitions.

## Corrective implementation

Application revision for this pass: `a2ad9ef` (including `c00a05a`, `8332ffb`,
`ffab362`). No backend policy or production configuration changes in this pass.

| Finding | Correction | Regression / browser evidence |
|---|---|---|
| Sol F1: first scan remained Uploading while extraction was pending, allowing manual writes that extraction could replace | Mirror new-route flow updates into visible state and the created bill cache. Disable editing during scan; keep Add row mounted. A pending manual draft blocks scan until explicitly added/discarded. | Held-extraction component test asserts Reading, readonly fields and no add request. [26](screenshots/26-mobile-first-scan-locked-reading.png) shows the actual headed browser under a deliberately delayed extraction request. |
| Sol F2: clean previously edited total ignored newer server values and overwrote them on blur | Track actual unsaved dirtiness, not ever-edited state. Clean editors follow authoritative changes. Dirty conflicts require Use updated total or an explicit overwrite. Blur within the editor's Save/Discard controls does not preempt the chosen action. | Four total-editor tests cover hidden clean updates, conflicts, discard and deliberate overwrite. [27](screenshots/27-mobile-total-saved-clean.png) saves $45; [28](screenshots/28-mobile-new-server-total-adopted.png) adopts $44 while the editor was hidden. Subsequent blur leaves server total 4400 cents. |
| Sol F3 / Opus P2-1 / GLM B: pending item lost across first-session navigation; first-add focus lost | Cache draft text outside the remounted form, transfer it to the created bill before navigation, clear committed drafts, and restore intended input focus. Pending draft opens receipt entry on hydration. | Keyed-root-route tests cover pending draft plus first people save and successful first item/focus. [25](screenshots/25-mobile-draft-survives-first-people-save.png): Dumplings/$6 survives adding Alex and navigating to the created bill. |
| Opus P2-2: review could race an unfinished write or stay on a stale cached breakdown | Track direct writes and all pending portion mutations; await refreshes and disable review until writes/refresh finish. Invalidate both session and breakdown after edits. Unsaved/failed total edits block review. | Workspace test holds total save pending, checks disabled review, then verifies cached breakdown invalidation and re-enabled action. |
| Opus P2-3: owner instructions leaked into public copy | Public explanation is read-only; public readiness reasons are neutral missing-data statements. | Public-copy component tests; [30](screenshots/30-mobile-public-guidance.png). |
| Opus P2-4: wrong/offscreen prerequisite and wrapping action | Put the precise reason inside the fixed footer; distinguish missing items from missing people. Shorten action to Preview incomplete / Review split and assignment count to x/y. | [25–28](screenshots/25-mobile-draft-survives-first-people-save.png); matching snapshots show footer reason and shorter action. |
| Opus P2-5: explanatory overload and confusing Finish editing action | Keep short proportional-allocation copy visible; put detail behind How is this calculated? Remove the redundant mid-page Finish editing button. | [29](screenshots/29-mobile-compact-review.png), [30](screenshots/30-mobile-public-guidance.png); component test verifies collapsed details. |
| GLM A: ambiguous History/public dates | Use named months; History prefers receipt bill date when available, otherwise explicitly Updated. Preserve calendar dates across timezones. | Date helper test; source `lib/date.ts`, `History.tsx`, `SharedView.tsx`. |
| Additional lifecycle check | A scan completing after leaving the workspace must not redirect the user back. | Mounted-instance guard plus held-extraction/navigation regression test. |

### Browser methodology for new captures

- 25 used real UI input/add-people requests on a new synthetic bill.
- 26 used a **15-second client-side delay before sending the extraction request**,
  not a functioning LLM or measured model latency. The real local upload succeeded;
  after the delay the deliberately unreachable local LLM failed as expected.
  The temporary fetch wrapper was restored. Controls were genuinely disabled in
  the rendered DOM; no competing manual add was forced through it.
- 27–28 used a real $45 save, then a local API write of $44 simulating another
  editor while Total paid was collapsed. A temporary Alex rename triggered the
  normal workspace refresh; the name was restored. The hidden clean editor
  adopted $44 and did not overwrite it on blur. Final bill is back to $44.
- All captures remain synthetic/local headed Chromium, 390×844, with matching
  snapshots. There was no paid scan, real auth ceremony or production access.
- 01–24 remain historical first-pass evidence; 25–30 document this corrective
  pass. The old reports are preserved, not edited to imply they approved changes
  they never inspected.

## Validation after corrections

- `cd frontend && pnpm test`: **38/38 passed**, including test typecheck,
  production build and oxlint. Main JS gzip ~122.3 kB; optional HEIC chunk warning
  remains. No runtime test framework is added to the production entry point.
- Both local production images are healthy; frontend rebuilt for this pass.
- The five real local API regression tests still pass. Backend code did not
  change in this corrective pass; earlier full backend tests/vet passed.
- [Final browser page errors](browser-errors-final.txt): none recorded.

## Remaining non-blocking or explicitly deferred work

- Existing saved-item editing still uses blur autosave and needs better validation,
  save-error presentation and a larger trash target; consistent Enter behavior
  there is GLM's P3. This was not newly introduced by these entry-form fixes.
- Partial people-add failure can leave failed names in a collapsed section
  (pre-existing GLM D); native revoke confirmation differs stylistically from
  inline rotation confirmation (GLM E).
- Unassigned free items intentionally require assignment/removal even if the
  unallocated amount is $0. Actual OTP/passkey ceremonies, native mobile/Safari,
  real screen-reader/contrast testing, successful live extraction and same-image
  retry remain outside this pass, as do payer/reimbursement modeling and Tabs.

## Final verification

**Sol closed the blocking verdict for the reviewed corrections.**
[Verbatim verification report](reviews/sol-verification.md).

It reran all **38 frontend tests**, test typecheck, production build and lint;
replayed corrected F1/F2/F3 reproductions; checked two portion writes settling
out of order; and inspected screenshots 25, 26, 28, 29 and 30. No remaining
blockers were found in that targeted scope. It also verified that late scan
failure after departure does not redirect back to the workspace.

Final acceptance: the original high-priority findings and the subsequently
reproduced state bugs are addressed. The non-blocking/deferred work above remains
explicitly open. Opus/GLM's initial OK-with-notes reports and Sol's first BLOCK
report are retained as history, not rewritten as unanimous final approval.
This remains expert review plus local tests, not real-user research or a claim
that live auth, successful LLM extraction or native-device testing occurred.
