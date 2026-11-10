# Tabs UI audit and remediation

2026-11-10 · headed `agent-browser` · primarily 390×844 · fictional bills in an isolated local stack.

Fresh Opus 5.5 and Kimi reviews examined the screenshots before reading implementation details. Their findings, the exercised flow, and subsequent user direction informed the changes. Both completed a remediation re-check; Opus's remaining total-caption blocker was corrected and re-checked. Sol reviewed the focused person-resolution API and its follow-up regression tests.

## Before / after

| Browsing bills | Person status |
| --- | --- |
| **Before:** creation form and selection controls shown before the user starts creating a Tab. | **Before:** parenthetical identity/status text and an unknown share shown as zero. |
| <img src="images/browse-before.png" width="280" alt="Old bill history with an always-visible Tab creation form"> | <img src="images/person-before.png" width="280" alt="Old pending person with parenthetical qualifiers and a zero amount"> |
| **After:** browsing first; New Tab reveals selection, followed by naming. | **After:** separate status pills and an unknown-amount label, without broad notices. |
| <img src="images/browse-after.png" width="280" alt="Bill history with a New Tab action and no permanent creation form"> | <img src="images/person-after.png" width="280" alt="Person name, bill context and separate status pills without an invented zero"> |

## Resolved interaction issues

- **People confirmation:** the owner can act directly on a new bill entry. A focused question lists existing people with bill context or a different-person option. Confirmation resolves only that entry; other unreviewed people remain untouched. [Screenshot](images/confirm-person.png)
- **Matching:** named person cards replace numbered groups. Separation is a visible action and inserts the new card beside its source. Rename appears only when requested. Combining uses explicit radio choices with bill evidence, including when names duplicate.
- **Information hierarchy:** people and aligned amounts are the answer. Technical reconciliation is under a disclosure; complete Tabs do not show zero-valued diagnostic rows. [Ready owner](images/ready-owner.png)
- **Mode-specific controls:** editing shows only draft controls, not Share, matching or deletion. A real stale save preserves the draft and lets the owner review the latest version before applying it. [Edit mode](images/edit-mode.png)
- **Sharing:** opening the sheet does not create a link. Copy and Send are primary; replacing and turning off the link are behind Manage link access and explicitly confirmed. Share-token changes do not invalidate a content draft. [Sharing](images/share.png)
- **Fixing a source bill:** issue-specific actions open the relevant section and retain the Tab context and return path. Pending writes disable return/settle actions. Failed total saves keep the input and offer retry; invalid input cannot save a fake zero.
- **Empty states:** no Tab-creation form before there are bills, and no healthy-looking zero total or irrelevant people/share controls on an empty saved Tab.

## Final user-directed presentation rules

1. **No app-generated bracketed or parenthetical qualifiers.** Statuses and counts are separate pills; names and titles are preserved exactly as entered.
2. **A status is not an action.** Owner states have an explicit resolution control. Recipients do not get edit controls they cannot use.
3. **Unknown is not zero.** Unknown amounts use a label, known partial amounts use So far, and actual zero remains zero. The total caption names every excluded bill and unassigned amount. Known but unconfirmed shares remain visible separately so displayed amounts reconcile.
4. **No broad “may change”, “before paying” or live-update notices.** The user rejected these as low-value for the normal shared flow. The final recipient view leads with the note and totals, retaining only local factual states and a concise exclusion line. Owner work appears as compact tasks, not a large warning box. [Final public view](images/public.png)
5. **Reveal controls when relevant.** Selection before naming; rename/combine controls on request; Cancel/Save in edit mode; advanced link access behind a disclosure.

The final no-broad-notices choice supersedes the initial reviewers' recommendations for prominent public warning panels. The underlying public data still refreshes; removing boilerplate does not hide unknown values or change calculations.

## Verification

- 27 frontend behavioral tests; TypeScript/Vite build and zero-warning lint.
- Full backend Go suite and vet on disposable Postgres/Redis; race tests for API/auth/store/cleanup/split.
- Concurrent single-person resolution: one success and one stale conflict, with no orphan group or unintended mapping changes.
- Non-owner sharing attempts rejected; a metadata save after revocation cannot reactivate an old token.
- Browser exercised creation, whole-row selection, naming, separation, renaming, combining, individual and bulk confirmation, missing-total entry, assignment, delayed writes, conflict recovery, copying and turning off a link.
- Browser checked normal-fixture UI for parenthetical qualifiers, invented zero amounts, broad notices and inappropriate public edit controls.

All screenshots use fictional local data. The full screenshot set, independent reports and step-by-step evidence remain in the local agent artifact directory `share-tabs-ui-review`; the representative images above are retained with the repository. No production deployment was performed.
