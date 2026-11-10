## Review

**The previous BLOCK verdict is closed for this targeted scope at `ce9314b`.**

### Finding disposition

| Finding | Status | Verified correction |
|---|---|---|
| **F1 — competing manual writes during first extraction** | **Resolved** | New-bill progress now mirrors the cached flow (`BillWorkspace.tsx:106–114`). Editing is disabled during scanning, and submission has an explicit guard (`BillWorkspace.tsx:334`; `ReceiptSection.tsx:267–269`). The Add row remains mounted; an existing draft requires Add/Discard before scanning (`ReceiptSection.tsx:56–57,160–174,308`). |
| **F2 — stale hidden total overwrites authoritative updates** | **Resolved** | Clean editors adopt authoritative changes; dirty conflicts require an explicit choice (`TotalPaidSection.tsx:33–40,53–63,102–112`). Internal Save/Discard actions avoid blur preemption (`:93–95`). The original hidden-editor reproduction now adopts $20 and performs no stale $12 write. |
| **F3 — draft lost during first-session navigation** | **Resolved** | Draft text and intended focus transfer before keyed navigation (`BillWorkspace.tsx:64–76`). The pending draft opens receipt entry after hydration (`:145–147`). The reproduced people-first transition now retains Dumplings/$6 and restores focus. |

### Additional synchronization checks

- Direct writes remain pending through session/breakdown invalidation: `BillWorkspace.tsx:60–62,99–103,222–267`.
- All matching portion mutations are counted; their settlement awaits refresh. Review remains disabled until completion: `BillWorkspace.tsx:59,269–295,305–313,425`.
- Late scan completion cannot redirect a departed workspace because navigation checks mounted-instance state: `BillWorkspace.tsx:54–55,72–76,217–218`. Success-after-departure passes the repository regression; failure-after-departure also passed my isolated verification.

### Verification performed

- Read `after/follow-up.md` and inspected `3292529..ce9314b`.
- Ran **`cd frontend && pnpm test`**:
  - **38/38 tests passed**
  - Test typecheck, production build and oxlint passed
  - Existing large-chunk warning remains.
- Ran **four additional isolated, mocked jsdom checks** from `/tmp`: corrected F1, F2 and F3 reproductions, plus two concurrent portion writes settled out of order. **All passed.**
- Visually inspected screenshots **25, 26, 28, 29 and 30**, with matching accessibility snapshots. They support the documented retained draft, locked Reading state, adopted total and revised guidance.
- Working tree remained clean; no tracked files or shared browser were changed.

### Remaining blockers

No issues found.

### Recommendation

**Merge verdict: OK for the reviewed corrections.** This closes my earlier blocking findings, not untested paths. Screenshot 26 demonstrates simulated transport delay—not successful extraction or measured LLM latency. Live successful extraction, native-mobile behavior, assistive technology and auth ceremonies remain outside this verification.