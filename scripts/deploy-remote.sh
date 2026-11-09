#!/usr/bin/env bash
# Invoked by deploy.py over SSH; stdin is the compressed image archive.
set -euo pipefail
umask 077

remote_dir=$1
revision=$2
mode=$3
shift 3
services=("$@")
[[ $revision =~ ^[0-9a-f]{40}$ ]] || { echo 'Invalid revision' >&2; exit 1; }
[[ $mode == check || $mode =~ ^[0-9a-f]{64}$ ]] || { echo 'Invalid archive digest' >&2; exit 1; }
((${#services[@]})) || exit 1
for service in "${services[@]}"; do
    case "$service" in backend|frontend|image-converter) ;; *) exit 1 ;; esac
done
for command in git docker python3 flock gzip curl; do
    command -v "$command" >/dev/null || { echo "Missing remote tool: $command" >&2; exit 1; }
done
cd "$remote_dir"
git_dir=$(git rev-parse --absolute-git-dir)
exec 9>"$git_dir/share-deploy.lock"
flock -n 9 || { echo 'Another deployment is active' >&2; exit 1; }
[[ -z $(git status --porcelain) ]] || { echo 'Remote checkout is dirty; refusing deployment' >&2; exit 1; }
[[ $(docker info --format '{{.OSType}}/{{.Architecture}}') =~ ^linux/(amd64|x86_64)$ ]] || {
    echo 'This command currently builds only for a Linux amd64 VPS' >&2; exit 1;
}
# Agent forwarding is enabled for this fetch; origin/main must already contain
# the exact local commit. Never reset a newer/diverged remote checkout.
GIT_TERMINAL_PROMPT=0 git fetch origin main </dev/null
git cat-file -e "$revision^{commit}"
git merge-base --is-ancestor "$revision" FETCH_HEAD || { echo 'Push this commit to origin/main first' >&2; exit 1; }
git merge-base --is-ancestor HEAD "$revision" || { echo 'Remote cannot fast-forward to this release' >&2; exit 1; }
if [[ $mode == check ]]; then
    echo 'Remote preflight passed'
    exit 0
fi

# Verify the stream, including its digest, before changing Compose or containers.
# pipefail propagates transfer/decompression/load errors to stop the rollout.
python3 -c '
import hashlib, sys
h = hashlib.sha256()
while True:
    data = sys.stdin.buffer.read(1024 * 1024)
    if not data:
        break
    h.update(data)
    sys.stdout.buffer.write(data)
sys.stdout.buffer.flush()
if h.hexdigest() != sys.argv[1]:
    raise SystemExit("Image archive checksum mismatch; rollout stopped")
' "$mode" | gzip -dc | docker image load
for service in "${services[@]}"; do
    image="share-$service:git-$revision"
    [[ $(docker image inspect "$image" --format '{{.Os}}/{{.Architecture}}') == linux/amd64 ]] || {
        echo "Wrong platform for $image" >&2; exit 1;
    }
    [[ $(docker image inspect "$image" --format '{{index .Config.Labels "org.opencontainers.image.revision"}}') == "$revision" ]] || {
        echo "Wrong revision label for $image" >&2; exit 1;
    }
done

old_revision=$(git rev-parse HEAD)
git merge --ff-only "$revision"
manifest="$git_dir/share-deploy-images.json"
# Persist image selection across partial deployments. Use this manifest for all
# subsequent Compose commands; bare compose commands use mutable default tags.
python3 - "$manifest" "$revision" "${services[@]}" <<'PY'
import json, os, shutil, sys, tempfile
path, revision, *services = sys.argv[1:]
manifest = {"services": {}}
if os.path.exists(path):
    with open(path) as f:
        manifest = json.load(f)
for service in services:
    manifest["services"][service] = {"image": f"share-{service}:git-{revision}"}
    if service == "backend":
        manifest["services"]["receipt-migrate"] = {"image": f"share-backend:git-{revision}"}
fd, candidate = tempfile.mkstemp(dir=os.path.dirname(path), prefix="share-deploy-images-")
try:
    with os.fdopen(fd, "w") as f:
        json.dump(manifest, f, indent=2)
        f.write("\n")
    # Validate the new production configuration without printing secrets.
    import subprocess
    subprocess.run(["docker", "compose", "-p", "share", "-f", "docker-compose.yml", "-f", candidate, "config", "--quiet"], check=True)
    if os.path.exists(path):
        shutil.copyfile(path, path + ".previous")
    os.replace(candidate, path)
finally:
    if os.path.exists(candidate):
        os.unlink(candidate)
PY
printf '%s\n' "$old_revision" > "$git_dir/share-deploy.previous-revision"
compose=(docker compose -p share -f docker-compose.yml -f "$manifest")
if ! "${compose[@]}" up -d --no-deps --no-build --pull never --wait --wait-timeout 120 "${services[@]}"; then
    echo "Rollout failed; no automatic rollback (migrations may have run). Inspect containers and $manifest.previous." >&2
    "${compose[@]}" ps
    exit 1
fi
curl -fsS --max-time 15 http://127.0.0.1:8001/healthz
printf '\n'
"${compose[@]}" ps
printf 'Production rollout complete: %s\n' "$revision"
