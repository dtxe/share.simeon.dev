# Local-build production deployment

```sh
# Commit, test, and push the release to origin/main first.
./scripts/deploy.py                   # build and deploy all three app images
./scripts/deploy.py backend           # backend only
./scripts/deploy.py backend frontend  # leave converter unchanged
./scripts/deploy.py --dry-run         # print plan; no Docker/SSH activity
```

`mise run deploy` is an alias for the default command. The script asks you to type
`deploy`; `--yes` skips the prompt for an already-authorized deployment. Starting
the backend can apply migrations and immediately clean up expired bills/receipts.
The script does **not** push Git commits or run tests/security scans for you.

## Requirements

- Local: Python 3 (stdlib only), Git, Docker with Buildx and support for building
  `linux/amd64` images (Docker Desktop supports this on Apple Silicon).
- Remote: Bash, Python 3, Git, Docker Compose v2 with `up --wait`, `flock`, gzip,
  and curl. VPS8's existing stack, `.env`, secrets, and volumes must already exist.
- Working SSH access and an SSH agent able to fetch the repository on VPS8.
  The command uses your normal SSH configuration, including the Cloudflare proxy,
  with agent forwarding for the Git fetch. Only forward to a trusted host.
- Local and remote checkouts must be clean. The local commit must already be
  available from `origin/main`, and the remote checkout must fast-forward to it.

Defaults: `ubuntu@vps8.simeon.dev`, `/srv/share-app`. Override them with `--host`
and `--remote-dir` when deploying to a compatible Linux amd64 host.

## What it does

1. Takes a **committed Git snapshot**, so ignored `.env` files, secrets, uploads,
   and subsequent working-tree edits cannot enter the build context. Git symlinks
   are rejected rather than followed outside the snapshot.
2. Checks remote access, architecture, checkout, and commit availability before
   building. A deployment lock prevents overlapping remote rollouts.
3. Builds the existing Dockerfiles locally, explicitly selecting the production
   targets for backend/frontend and `linux/amd64` for every image. Docker retains
   its normal local build cache. Images are tagged `share-<service>:git-<full-sha>`
   and labeled with that revision; no registry is required.
4. Exports and compresses the images locally, then sends the completed archive
   directly through SSH. VPS8 streams it into `docker image load`, verifies the
   transfer checksum and image revision/architecture, and **never compiles code**.
5. Fast-forwards the remote checkout to the exact release commit. Writes image
   selections to `.git/share-deploy-images.json`, preserving selections for
   unselected services. A backend deployment also updates the `receipt-migrate`
   image selection; it does not execute that operations service.
6. Uses **only** `docker-compose.yml` plus that image manifest, explicitly
   excluding the automatic development override. Runs selected services with
   `--no-build --no-deps --pull never --wait`, then checks Caddy's `/healthz` route
   to the backend. It does not rebuild/recreate Postgres or Redis, change remote
   configuration/secrets, or prune images/volumes.

A failure stops the command with a nonzero exit code. A failed build/export never
starts a rollout. A failed transfer does not change Git/Compose or containers
(loaded images may remain). Health failure can leave a partially updated stack;
there is **no automatic rollback**, because database migrations may already have
run. The health check proves backend/proxy availability, not a full receipt scan.

## Subsequent remote Compose operations

Image selections persist in a JSON Compose override inside `.git`, not tracked
configuration. Use it with future operational commands:

```sh
cd /srv/share-app
docker compose -p share -f docker-compose.yml \
  -f "$(git rev-parse --absolute-git-dir)/share-deploy-images.json" ps
```

Do **not** run bare `docker compose up`: it loads the development override. Even
`docker compose -f docker-compose.yml up` without the image manifest selects the
old mutable default tags rather than the deployed revision tags.

On subsequent deployments, the previous image manifest is saved as
`.git/share-deploy-images.json.previous`, and the previous Git revision is in
`.git/share-deploy.previous-revision`. Previous images remain available. These
files support **manual** recovery after checking migration compatibility; they
are not a database backup. The first deployment has no previous manifest.

## VPS8 startup after reboot

The existing `share-app.service` runs in `/srv/share-app`. After the first full
deployment, install its systemd drop-in so boot uses the same image manifest
as manual deployments. Without it, an old `:latest` backend may not recognize
the current database migration. Shutdown uses `stop` rather than `down` to
preserve container logs. Reinstall the drop-in if it changes.

```sh
cd /srv/share-app
docker compose -p share -f docker-compose.yml -f .git/share-deploy-images.json config --images
# Confirm all three app images have git-<sha> tags and are loaded locally.
sudo install -D -m 0644 docker/share-app.service.d/deployed-images.conf \
  /etc/systemd/system/share-app.service.d/deployed-images.conf
sudo systemctl daemon-reload
sudo systemd-analyze verify share-app.service
systemctl show share-app.service -p ExecStart -p ExecStop --no-pager
```

Reloading systemd does not restart the live stack. Startup waits for healthy
services and fails rather than building or pulling missing images.

## Testing the wrapper without production access

```sh
PYTHONDONTWRITEBYTECODE=1 python3 -m unittest discover -s scripts -p 'test_*.py' -v
bash -n scripts/deploy-remote.sh
```

Tests execute the real remote shell script against temporary Git repositories
and fake Docker/curl/flock executables. They do not contact SSH or production.
