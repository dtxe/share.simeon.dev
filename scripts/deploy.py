#!/usr/bin/env python3
"""Build committed production images locally and load/roll them over SSH."""

import argparse
import gzip
import hashlib
import io
import shlex
import subprocess
import sys
import tarfile
import tempfile
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
SERVICES = ("image-converter", "backend", "frontend")


def run(command, **kwargs):
    return subprocess.run(command, check=True, **kwargs)


def git(*args):
    return run(["git", "-C", str(ROOT), *args], capture_output=True, text=True).stdout.strip()


def image(service, revision):
    return f"share-{service}:git-{revision}"


def ssh_command(host, script, directory, revision, mode, services):
    # SSH concatenates remote arguments into a shell command: quote every value.
    command = shlex.join(["bash", "-c", script, "--", directory, revision, mode, *services])
    return ["ssh", "-T", "-A", "-o", "BatchMode=yes", "--", host, command]


def build_command(service, revision):
    command = [
        "docker", "buildx", "build", "--platform", "linux/amd64", "--load",
        "--label", f"org.opencontainers.image.revision={revision}",
        "--tag", image(service, revision), "--file", f"docker/{service}.Dockerfile",
    ]
    if service != "image-converter":
        command.extend(["--target", "prod"])
    return command + ["."]


def snapshot(revision, directory):
    # A committed snapshot excludes secrets, ignored files, and concurrent edits.
    archive = run(["git", "-C", str(ROOT), "archive", revision], capture_output=True).stdout
    with tarfile.open(fileobj=io.BytesIO(archive)) as contents:
        # Git tree paths are relative; reject symlinks rather than dereferencing
        # a link outside the snapshot while building on older Python versions.
        for member in contents.getmembers():
            if member.issym() or member.islnk() or Path(member.name).is_absolute() or ".." in Path(member.name).parts:
                raise RuntimeError(f"unsafe build snapshot path: {member.name}")
        contents.extractall(directory)


def save_images(images, destination):
    # Finish and check the local export before starting a remote rollout.
    with destination.open("wb") as archive:
        save = subprocess.Popen(["docker", "image", "save", *images], stdout=subprocess.PIPE)
        try:
            with gzip.GzipFile(fileobj=archive, mode="wb", compresslevel=1) as compressed:
                while True:
                    chunk = save.stdout.read(1024 * 1024)
                    if not chunk:
                        break
                    compressed.write(chunk)
        except BaseException:
            save.terminate()
            save.wait()
            raise
        finally:
            save.stdout.close()
        status = save.wait()
        if status:
            raise RuntimeError(f"docker image save failed (exit {status}); no images sent")


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("services", nargs="*", help="backend, frontend, image-converter (default: all)")
    parser.add_argument("--host", default="ubuntu@vps8.simeon.dev")
    parser.add_argument("--remote-dir", default="/srv/share-app")
    parser.add_argument("--yes", action="store_true", help="skip the deployment confirmation")
    parser.add_argument("--dry-run", action="store_true", help="print plan without building or contacting the VPS")
    args = parser.parse_args(argv)
    if any(service not in SERVICES for service in args.services):
        parser.error("services must be backend, frontend, or image-converter")
    services = [service for service in SERVICES if not args.services or service in args.services]
    if not args.host or args.host.startswith("-") or not args.remote_dir.startswith("/"):
        parser.error("host must not start with '-', and remote-dir must be absolute")

    revision = git("rev-parse", "HEAD")
    print(f"Release {revision}\nTarget: {args.host}:{args.remote_dir}\nServices: {', '.join(services)}", flush=True)
    print("Uses production Compose only; no remote builds, git pushes, or database/Redis recreation.", flush=True)
    if args.dry_run:
        for service in services:
            print(shlex.join(build_command(service, revision)))
        print("Then: verify remote main contains this commit, load images, fast-forward, roll and wait for health.")
        return
    if git("status", "--porcelain"):
        raise RuntimeError("commit or stash local changes before deploying")
    if not args.yes and input("Backend startup may apply migrations and delete expired bills. Type 'deploy' to continue: ") != "deploy":
        raise RuntimeError("deployment cancelled")

    with tempfile.TemporaryDirectory(prefix="share-deploy-") as temporary:
        temporary = Path(temporary)
        source = temporary / "source"
        source.mkdir()
        snapshot(revision, source)
        remote_script = (source / "scripts/deploy-remote.sh").read_text()
        # Fail fast on SSH, incompatible hosts, unpublished commits or remote edits.
        run(ssh_command(args.host, remote_script, args.remote_dir, revision, "check", services))
        for service in services:
            run(build_command(service, revision), cwd=source)
        archive = temporary / "images.tar.gz"
        save_images([image(service, revision) for service in services], archive)
        # The remote script checks this digest while streaming into docker load.
        digest = hashlib.sha256()
        with archive.open("rb") as data:
            for chunk in iter(lambda: data.read(1024 * 1024), b""):
                digest.update(chunk)
        with archive.open("rb") as data:
            run(ssh_command(args.host, remote_script, args.remote_dir, revision,
                            digest.hexdigest(), services), stdin=data)
    print(f"Deployed {revision}. Revision-tagged images are retained for manual recovery.")


if __name__ == "__main__":
    try:
        main()
    except (OSError, RuntimeError, subprocess.CalledProcessError, EOFError, KeyboardInterrupt) as error:
        print(f"Deployment failed: {error}", file=sys.stderr)
        sys.exit(1)
