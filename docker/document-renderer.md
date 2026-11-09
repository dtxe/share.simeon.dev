# PDF renderer isolation contract

Run the renderer without credentials or application volumes, with a read-only
root filesystem, `cap_drop: [ALL]`, `no-new-privileges:true`, non-root user 10001,
`pids_limit: 32`, `mem_limit: 512m`, `cpus: 1`, and a size-limited private tmpfs
(`/tmp`, 64 MiB, mode 1777, nosuid,nodev,noexec). Connect only the backend and
renderer to an **internal** Docker network; do not publish its port or attach an
egress-capable network. The backend reaches `/render` on port 8080. No secrets,
cloud credentials, shell invocation, caller filenames, or arbitrary CLI options
are passed to Poppler. Its minimal environment also omits proxy variables.

Liberation fonts and system caches are installed at build time for PDFs referencing
standard fonts without embedding them. `XDG_CACHE_HOME` points inside the generated
per-request workspace so Fontconfig can operate with a read-only root filesystem;
that cache is deleted with the source PDF, never retained across requests.

The service limits each request to 10 MiB, 5 pages, 30 seconds, one concurrent
render, 3000 pixels per side / 9 MP per page, 10 MiB per JPEG. It rejects encrypted
PDFs even with an empty password. Temporary PDFs are deleted on all exit paths;
the tmpfs bounds scratch use even if a parser fails. Update/rebuild the maintained
Alpine Poppler package regularly. Container memory/CPU/tmpfs isolation is required
in addition to the application bounds against hostile parser inputs.

All ordered pages go into **one** extraction. Only the first-page JPEG is retained
as the bill receipt preview; the PDF and remaining pages are not stored. Text-only
receipts have no image preview. This does not add browser PDF uploads.
