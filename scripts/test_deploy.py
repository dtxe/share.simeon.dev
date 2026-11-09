"""Offline deployment tests. Never contact SSH, Docker, or a real server."""

import contextlib
import gzip
import hashlib
import importlib.util
import io
import json
import os
from pathlib import Path
import shlex
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch

SCRIPTS = Path(__file__).resolve().parent
spec = importlib.util.spec_from_file_location("deploy", SCRIPTS / "deploy.py")
deploy = importlib.util.module_from_spec(spec)
spec.loader.exec_module(deploy)
REVISION = "a" * 40


class LocalTests(unittest.TestCase):
    def test_build_targets_platform_and_revision(self):
        for service in deploy.SERVICES:
            command = deploy.build_command(service, REVISION)
            self.assertIn("linux/amd64", command)
            self.assertIn(f"share-{service}:git-{REVISION}", command)
            self.assertIn(f"org.opencontainers.image.revision={REVISION}", command)
            self.assertIn("--load", command)
            if service != "image-converter":
                self.assertEqual(command[command.index("--target") + 1], "prod")
            else:
                self.assertNotIn("--target", command)

    def test_ssh_quotes_remote_paths_as_single_argument(self):
        directory = "/srv/a b'; touch /tmp/unwanted"
        command = deploy.ssh_command("ubuntu@vps8.simeon.dev", "echo hi", directory, REVISION, "check", ["backend"])
        self.assertIn("BatchMode=yes", command)
        self.assertIn(directory, shlex.split(command[-1]))
        self.assertEqual(shlex.split(command[-1])[-1], "backend")

    def test_dry_run_does_not_contact_docker_or_ssh(self):
        with patch.object(deploy, "git", return_value=REVISION), patch.object(deploy, "run") as run, contextlib.redirect_stdout(io.StringIO()) as output:
            deploy.main(["backend", "--dry-run"])
        run.assert_not_called()
        self.assertIn("linux/amd64", output.getvalue())
        self.assertNotIn("docker/frontend.Dockerfile", output.getvalue())

    def test_dirty_checkout_aborts_before_ssh(self):
        with patch.object(deploy, "git", side_effect=[REVISION, " M file"]), patch.object(deploy, "run") as run, contextlib.redirect_stdout(io.StringIO()):
            with self.assertRaisesRegex(RuntimeError, "commit or stash"):
                deploy.main(["--yes"])
        run.assert_not_called()

    def test_declined_confirmation_aborts_before_ssh(self):
        with patch.object(deploy, "git", side_effect=[REVISION, ""]), patch("builtins.input", return_value="no"), patch.object(deploy, "run") as run, contextlib.redirect_stdout(io.StringIO()):
            with self.assertRaisesRegex(RuntimeError, "cancelled"):
                deploy.main([])
        run.assert_not_called()

    def test_build_and_export_finish_before_remote_activation(self):
        commands = []
        archive_data = gzip.compress(b"images", mtime=0)

        def snapshot(revision, destination):
            (destination / "scripts").mkdir()
            (destination / "scripts/deploy-remote.sh").write_text("remote script")

        def record(command, **kwargs):
            commands.append(command)
            if command[0] == "ssh" and shlex.split(command[-1])[-2] != "check":
                self.assertTrue(kwargs["stdin"].read())

        def export(images, destination):
            self.assertEqual(images, [f"share-backend:git-{REVISION}"])
            commands.append(["export"])
            destination.write_bytes(archive_data)

        with patch.object(deploy, "git", side_effect=[REVISION, ""]), patch.object(deploy, "snapshot", side_effect=snapshot), patch.object(deploy, "run", side_effect=record), patch.object(deploy, "save_images", side_effect=export), contextlib.redirect_stdout(io.StringIO()):
            deploy.main(["backend", "--yes"])
        self.assertEqual([command[0] for command in commands], ["ssh", "docker", "export", "ssh"])
        self.assertEqual(shlex.split(commands[0][-1])[-2], "check")
        self.assertEqual(shlex.split(commands[-1][-1])[-2], hashlib.sha256(archive_data).hexdigest())

    def test_snapshot_uses_only_committed_files(self):
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary) / "repo"
            root.mkdir()
            subprocess.run(["git", "init", "-q", str(root)], check=True)
            (root / "tracked").write_text("committed")
            subprocess.run(["git", "-C", str(root), "add", "."], check=True)
            subprocess.run(["git", "-C", str(root), "-c", "user.name=Test", "-c", "user.email=test@example.test", "-c", "commit.gpgsign=false", "commit", "-qm", "test"], check=True)
            (root / "tracked").write_text("changed after snapshot")
            (root / ".env").write_text("NOT_A_REAL_SECRET")
            destination = Path(temporary) / "snapshot"
            destination.mkdir()
            with patch.object(deploy, "ROOT", root):
                deploy.snapshot("HEAD", destination)
            self.assertEqual((destination / "tracked").read_text(), "committed")
            self.assertFalse((destination / ".env").exists())

    def test_export_is_compressed_and_completed(self):
        with tempfile.TemporaryDirectory() as temporary:
            docker = Path(temporary) / "docker"
            docker.write_text("#!/bin/sh\nprintf saved-images\nsleep 0.1\n")
            docker.chmod(0o755)
            archive = Path(temporary) / "images.gz"
            with patch.dict(os.environ, {"PATH": temporary + os.pathsep + os.environ["PATH"]}):
                deploy.save_images(["test"], archive)
            self.assertEqual(gzip.decompress(archive.read_bytes()), b"saved-images")

    def test_export_failure_is_not_accepted(self):
        with tempfile.TemporaryDirectory() as temporary:
            docker = Path(temporary) / "docker"
            docker.write_text("#!/bin/sh\nprintf incomplete\nexit 7\n")
            docker.chmod(0o755)
            with patch.dict(os.environ, {"PATH": temporary + os.pathsep + os.environ["PATH"]}):
                with self.assertRaisesRegex(RuntimeError, "save failed"):
                    deploy.save_images(["test"], Path(temporary) / "images.gz")


# Fake external tools let us execute the actual remote shell code offline.
FAKE_TOOL = """#!PYTHON
import json, os, sys
from pathlib import Path
name = Path(sys.argv[0]).name
args = sys.argv[1:]
with open(os.environ['EVENTS'], 'a') as f:
    f.write(json.dumps([name, *args]) + '\\n')
if name == 'flock':
    raise SystemExit(int(os.environ.get('LOCK_FAIL', '0')))
if name == 'curl':
    print('ok')
    raise SystemExit(int(os.environ.get('CURL_FAIL', '0')))
if args[:1] == ['info']:
    print(os.environ.get('ARCH', 'linux/x86_64'))
elif args[:2] == ['image', 'load']:
    sys.stdin.buffer.read()
    raise SystemExit(int(os.environ.get('LOAD_FAIL', '0')))
elif args[:2] == ['image', 'inspect']:
    if 'Labels' in args[-1]:
        print(os.environ.get('IMAGE_REVISION', os.environ['REVISION']))
    else:
        print('linux/amd64')
elif 'up' in args:
    raise SystemExit(int(os.environ.get('UP_FAIL', '0')))
elif 'config' in args:
    raise SystemExit(int(os.environ.get('CONFIG_FAIL', '0')))
"""


class RemoteTests(unittest.TestCase):
    def setUp(self):
        self.temporary = tempfile.TemporaryDirectory()
        self.addCleanup(self.temporary.cleanup)
        self.root = Path(self.temporary.name)
        self.origin = self.root / "origin.git"
        self.local = self.root / "local"
        self.remote = self.root / "remote repo"
        self.git("init", "--bare", "-q", str(self.origin))
        self.git("clone", "-q", str(self.origin), str(self.local))
        self.git("-C", str(self.local), "checkout", "-qb", "main")
        (self.local / "docker-compose.yml").write_text("name: share\nservices: {}\n")
        self.commit("initial")
        self.git("-C", str(self.local), "push", "-q", "origin", "main")
        self.git("clone", "-qb", "main", str(self.origin), str(self.remote))
        (self.local / "marker").write_text("new release")
        self.commit("release")
        self.revision = self.git("-C", str(self.local), "rev-parse", "HEAD")
        self.git("-C", str(self.local), "push", "-q", "origin", "main")
        self.bin = self.root / "bin"
        self.bin.mkdir()
        for name in ("docker", "curl", "flock"):
            tool = self.bin / name
            tool.write_text(FAKE_TOOL.replace("PYTHON", sys.executable))
            tool.chmod(0o755)
        self.events = self.root / "events"
        self.env = {**os.environ, "PATH": str(self.bin) + os.pathsep + os.environ["PATH"], "EVENTS": str(self.events), "REVISION": self.revision}
        self.archive = gzip.compress(b"fake saved Docker images")
        self.digest = hashlib.sha256(self.archive).hexdigest()

    def git(self, *args):
        result = subprocess.run(["git", *args], check=True, capture_output=True, text=True)
        return result.stdout.strip()

    def commit(self, message):
        self.git("-C", str(self.local), "add", ".")
        self.git("-C", str(self.local), "-c", "user.name=Test", "-c", "user.email=test@example.test", "-c", "commit.gpgsign=false", "commit", "-qm", message)

    def invoke(self, services=("backend",), mode=None, **env):
        result = subprocess.run(["bash", str(SCRIPTS / "deploy-remote.sh"), str(self.remote), self.revision, mode or self.digest, *services], input=self.archive, capture_output=True, env={**self.env, **env})
        self.output = result.stdout.decode() + result.stderr.decode()
        return result.returncode

    def commands(self):
        return [json.loads(line) for line in self.events.read_text().splitlines()] if self.events.exists() else []

    def assert_no_rollout(self):
        self.assertFalse(any("up" in command for command in self.commands()), self.output)

    def test_preflight_does_not_load_or_change_checkout(self):
        before = self.git("-C", str(self.remote), "rev-parse", "HEAD")
        self.assertEqual(self.invoke(mode="check"), 0, self.output)
        self.assertEqual(self.git("-C", str(self.remote), "rev-parse", "HEAD"), before)
        self.assert_no_rollout()
        self.assertNotIn(["docker", "image", "load"], self.commands())

    def test_deploy_preserves_partial_image_selection_and_ops_image(self):
        manifest = self.remote / ".git/share-deploy-images.json"
        prior = {"services": {"frontend": {"image": "share-frontend:prior"}}}
        manifest.write_text(json.dumps(prior))
        self.assertEqual(self.invoke(), 0, self.output)
        result = json.loads(manifest.read_text())
        self.assertEqual(result["services"]["frontend"], prior["services"]["frontend"])
        self.assertEqual(result["services"]["backend"]["image"], f"share-backend:git-{self.revision}")
        self.assertEqual(result["services"]["receipt-migrate"], result["services"]["backend"])
        self.assertEqual(json.loads(Path(str(manifest) + ".previous").read_text()), prior)
        commands = self.commands()
        up = next(command for command in commands if "up" in command)
        for flag in ("--no-build", "--no-deps", "--wait"):
            self.assertIn(flag, up)
        self.assertIn("never", up)
        self.assertEqual(up[-1], "backend")
        self.assertNotIn("postgres", up)
        self.assertNotIn("redis", up)
        self.assertTrue(any("http://127.0.0.1:8001/healthz" in command for command in commands))
        self.assertEqual(self.git("-C", str(self.remote), "rev-parse", "HEAD"), self.revision)
        for command in commands:
            self.assertNotIn("build", command)
            self.assertNotIn("docker-compose.override.yml", command)

    def test_all_services(self):
        self.assertEqual(self.invoke(services=deploy.SERVICES), 0, self.output)
        up = next(command for command in self.commands() if "up" in command)
        self.assertEqual(up[-3:], list(deploy.SERVICES))

    def test_bad_archive_digest_stops_rollout(self):
        self.assertNotEqual(self.invoke(mode="b" * 64), 0)
        self.assert_no_rollout()
        self.assertFalse((self.remote / "marker").exists())

    def test_load_failure_stops_rollout(self):
        self.assertNotEqual(self.invoke(LOAD_FAIL="1"), 0)
        self.assert_no_rollout()

    def test_wrong_image_revision_stops_rollout(self):
        self.assertNotEqual(self.invoke(IMAGE_REVISION="wrong"), 0)
        self.assert_no_rollout()
        self.assertFalse((self.remote / "marker").exists())

    def test_config_validation_failure_preserves_manifest(self):
        manifest = self.remote / ".git/share-deploy-images.json"
        prior = '{"services":{"frontend":{"image":"share-frontend:prior"}}}'
        manifest.write_text(prior)
        self.assertNotEqual(self.invoke(CONFIG_FAIL="1"), 0)
        self.assert_no_rollout()
        self.assertEqual(manifest.read_text(), prior)
        self.assertEqual(list(manifest.parent.glob("share-deploy-images-*")), [])

    def test_wrong_architecture_stops_rollout(self):
        self.assertNotEqual(self.invoke(ARCH="linux/aarch64"), 0)
        self.assert_no_rollout()

    def test_lock_failure_stops_rollout(self):
        self.assertNotEqual(self.invoke(LOCK_FAIL="1"), 0)
        self.assert_no_rollout()

    def test_remote_dirty_tree_stops_rollout(self):
        (self.remote / "operator-change").write_text("keep me")
        self.assertNotEqual(self.invoke(), 0)
        self.assert_no_rollout()
        self.assertEqual((self.remote / "operator-change").read_text(), "keep me")

    def test_unpublished_commit_stops_rollout(self):
        (self.local / "marker").write_text("unpublished")
        self.commit("unpublished")
        self.revision = self.git("-C", str(self.local), "rev-parse", "HEAD")
        self.assertNotEqual(self.invoke(), 0)
        self.assert_no_rollout()

    def test_newer_remote_is_not_reset(self):
        self.git("-C", str(self.remote), "fetch", "-q", "origin", "main")
        self.git("-C", str(self.remote), "merge", "-q", "--ff-only", self.revision)
        (self.remote / "marker").write_text("newer remote")
        self.git("-C", str(self.remote), "add", ".")
        self.git("-C", str(self.remote), "-c", "user.name=Test", "-c", "user.email=test@example.test", "-c", "commit.gpgsign=false", "commit", "-qm", "newer")
        self.assertNotEqual(self.invoke(), 0)
        self.assert_no_rollout()
        self.assertEqual((self.remote / "marker").read_text(), "newer remote")

    def test_failed_health_exits_nonzero_without_automatic_rollback(self):
        self.assertNotEqual(self.invoke(UP_FAIL="1"), 0)
        self.assertIn("no automatic rollback", self.output)
        self.assertEqual(sum("up" in command for command in self.commands()), 1)

    def test_proxy_health_failure_is_not_success(self):
        self.assertNotEqual(self.invoke(CURL_FAIL="22"), 0)
        self.assertNotIn("Production rollout complete", self.output)


if __name__ == "__main__":
    unittest.main()
