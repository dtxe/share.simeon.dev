# Main integration verification

The Tabs feature was merged with the newer email-intake and bill-editor UX work on `main`.

## Integration resolutions

- Existing email migrations retain versions 0015/0016. Bill retention and Tabs now use 0017/0018; no deployed migration is rewritten.
- Regular and redeemed bills remain indefinite. Migration 0017 backfills a separate `draft_expires_at` only for still-unclaimed email drafts before dropping general bill expiry. Cleanup purges those private drafts and queues receipts without deleting ordinary or claimed bills.
- Email-link anonymous-account merges transfer Tabs as well as bills before deleting the source account. Successful email-link verification advances the frontend identity generation; unsuccessful switch confirmation does not.
- The newer editor's mounted-field synchronization, explicit dirty/server conflict handling, first-save draft/focus transfer and departed-scan navigation guards remain intact.
- Tab context and return controls are integrated with those draft, write and refetch guards. Both session/breakdown and Tab caches refresh after source edits.
- The shared link drawer preserves detailed bill-data disclosure and pending revocation guards while retaining explicit Tab creation and advanced-controls disclosure. It does not reintroduce broad may-change notices.

## Checks

- 30 Node behavioral tests and 40 Vitest component tests passed; production build and lint passed.
- Full Go suite and vet passed with isolated real Postgres/Redis, including email sign-in, email-intake worker and document-processing tests.
- Race checks passed for auth, migrations, API, intake, store, cleanup and split. Receipt race tests also passed in a separate bounded run after an aggregate test invocation timed out.
- Migration upgrade and down/up regression preserves historical bill data and receipts, protects ordinary/claimed bills and bounds unclaimed draft retention.
- Headed browser: created two bills, combined and confirmed Alex at $33.00, entered a source-bill total using the contextual editor, returned to the updated $33.80 Tab, explicitly created a link and verified the recipient view. No browser errors, broad notices or owner-only recipient controls were observed.

Browser evidence is retained in the local agent artifact directory `share-tabs-ui-review/merge-main/`. Test services used their own database/network and a distinct cookie name; existing local development stacks were not modified. No deployment was performed.
