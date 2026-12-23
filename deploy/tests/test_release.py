"""Offline release contract tests. All Docker and HTTP operations are simulated."""
from argparse import Namespace
import hashlib
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch
from urllib.error import HTTPError
from io import BytesIO

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
import release


class TestRelease(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.args = Namespace(command="upgrade", root=Path(tmp.name).resolve() / "releases",
                              frontend_root=Path(tmp.name).resolve() / "frontend",
                              container="gavin-prod", image="local/gavin2api:0.2.29-lingqu.2-123456789",
                              image_id="sha256:" + "b" * 64,
                              url=["http://127.0.0.1:8080", "https://api.example.com", "https://cdn.example.com"])
        self.args.root.mkdir()
        self.args.frontend_root.mkdir()
        self.cid = "a" * 64
        self.info = {"id": self.cid, "running": True, "started": "yesterday", "restarts": 0,
                     "name": "/gavin-prod", "networks": {"main": {"Aliases": ["gavin2api"]}},
                     "mounts": [{"Destination": "/app/releases", "Type": "bind", "RW": False,
                                 "Source": str(self.args.root)},
                                {"Destination": "/opt/gavin2api/frontend", "Type": "bind", "RW": False,
                                 "Source": str(self.args.frontend_root)}]}
        self.worker_bytes = b"candidate worker"
        self.target = hashlib.sha256(self.worker_bytes).hexdigest()
        self.current = {"pending": False, "recovering": False, "retiring": False,
                        "active": "embedded", "serving": "embedded",
                        "metadata": {"version": "0.2.29-lingqu.2", "commit": "123456789", "abi": 1, "schema": "c"*64},
                        "worker": {"listening": True, "pilot_ready": True, "draining": False, "quiesced": False}}
        self.actions, self.requests = [], []
        self.image_id = self.args.image_id
        self.runtime = b"runtime hashes"
        self.other = self.fail_check = self.lost_confirm = self.lost_begin = False
        self.fstate = {"active": {"version": "ui-1", "manifest": "d"*64}}
        self.mock(release.time, "sleep")
        self.docker = self.mock(subprocess, "run", side_effect=self.run_command)
        self.get = self.mock(release.frontend, "get", side_effect=self.request)
        self.verify = self.mock(release.frontend, "verify")
        self.mock(release.frontend, "read_state", return_value=self.fstate)

    def mock(self, module, name, **kwargs):
        mocked = patch.object(module, name, **kwargs)
        self.addCleanup(mocked.stop)
        return mocked.start()

    def request(self, url, path, limit, **kwargs):
        self.requests.append((self.current["serving"], url, path))
        if path == "health":
            bad = self.fail_check and url == self.args.url[-1] and self.current["pending"]
            return {"X-Gavin-Release": "stale" if bad else self.current["serving"]}, b'{"status":"ok"}'
        self.assertEqual(path, "v1/models")
        self.assertEqual(kwargs["status"], 401)
        return {}, b'{"code":"API_KEY_REQUIRED"}'

    def run_command(self, cmd, **kwargs):
        self.assertEqual(cmd[0], "docker")
        self.assertNotIn("shell", kwargs)
        self.assertEqual(kwargs["stderr"], subprocess.DEVNULL)
        args = cmd[1:]
        if args[:2] == ["container", "inspect"]:
            answer = json.dumps(self.info).encode()
        elif args[:2] == ["container", "ls"]:
            answer = (self.cid + ("\n" + "e"*64 if self.other else "")).encode()
        elif args[:2] == ["image", "inspect"]:
            answer = self.image_id.encode()
        elif args[:3] == ["exec", self.cid, "/bin/sh"]:
            answer = b"runtime hashes"
        elif args[0] == "run":
            self.assertIn("--read-only", args)
            self.assertIn("--rm", args)
            self.assertIn("--pull=never", args)
            self.assertEqual(args[args.index("--network")+1], "none")
            self.assertIn(self.args.image_id, args)
            if "/bin/cat" in args:
                self.assertEqual(args[-1], "/app/sub2api")
                kwargs["stdout"].write(self.worker_bytes)
            answer = self.runtime
        else:
            self.assertEqual(args[:3], ["exec", self.cid, "/app/gavin-release"])
            action, *extra = args[3:]
            if action != "status":
                self.actions.append(action)
            if action in ("begin", "rollback"):
                if action == "begin":
                    self.assertEqual(extra, [self.target, "0.2.29-lingqu.2", "123456789"])
                self.current.update(pending=True, serving=self.target if action == "begin" else self.current["previous"])
                if self.lost_begin:
                    raise subprocess.TimeoutExpired(cmd, 20)
            elif action == "abort":
                self.current.update(pending=False, serving=self.current["active"])
            elif action == "confirm":
                self.assertEqual(extra, [self.current["serving"]])
                self.current.update(pending=False, active=extra[0], previous=self.current["active"], retiring=True)
                if self.lost_confirm:
                    raise subprocess.TimeoutExpired(cmd, 20)
            else:
                self.assertEqual(action, "status")
            answer = json.dumps(self.current).encode()
        return subprocess.CompletedProcess(cmd, 0, stdout=answer)

    def test_verified_handoff_and_manual_rollback(self):
        release.validate(self.args)
        result = release.release(self.args)
        self.assertEqual(self.actions, ["begin", "confirm"])
        self.assertEqual(result["active"], self.target)
        binary = self.args.root / self.target
        self.assertEqual(binary.read_bytes(), self.worker_bytes)
        if os.name != "nt":
            self.assertEqual(binary.stat().st_mode & 0o777, 0o555)
        self.assertEqual(self.verify.call_count, 2)
        for url in self.args.url:
            for path in ("health", "v1/models"):
                self.assertEqual(self.requests.count((self.target, url, path)), 3)
        self.current["retiring"] = False
        self.args.command = "rollback"
        self.assertEqual(release.release(self.args)["active"], "embedded")
        self.assertEqual(self.actions, ["begin", "confirm", "rollback", "confirm"])

    def test_long_stream_after_commit_is_not_reported_complete(self):
        result = release.release(self.args)
        self.assertFalse(result["ok"])
        self.assertEqual(result["state"], "committed_draining")
        self.assertEqual(self.actions, ["begin", "confirm"])

    def test_post_commit_drain_completes(self):
        def finish_drain(_):
            if self.current["retiring"]:
                self.current["retiring"] = False
        release.time.sleep.side_effect = finish_drain
        result = release.release(self.args)
        self.assertTrue(result["ok"])
        self.assertEqual(result["state"], "complete")

    def test_stale_public_health_aborts_and_checks_recovery(self):
        self.fail_check = True
        with self.assertRaisesRegex(release.Failure, "previous release verified"):
            release.release(self.args)
        self.assertEqual(self.actions, ["begin", "abort"])
        self.assertEqual(self.requests.count(("embedded", self.args.url[-1], "health")), 4)

    def test_lost_begin_aborts_candidate(self):
        self.lost_begin = True
        with self.assertRaisesRegex(release.Failure, "previous release verified"):
            release.release(self.args)
        self.assertEqual(self.actions, ["begin", "abort"])

    def test_lost_confirm_checks_durable_status(self):
        self.lost_confirm = True
        self.assertEqual(release.release(self.args)["active"], self.target)
        self.assertEqual(self.actions, ["begin", "confirm"])

    def test_preflight_rejects_wrong_runtime_and_mounts(self):
        for obj, field, invalid in [(self, "runtime", b"changed"), (self, "other", True), (self, "image_id", "different"),
                                    (self.info["mounts"][0], "RW", True), (self.info["mounts"][1], "Type", "volume"),
                                    (self.current, "pending", True), (self.current, "retiring", True),
                                    (self.current["worker"], "pilot_ready", False), (self.current["worker"], "draining", True),
                                    (self.fstate, "active", release.frontend.EMBEDDED)]:
            with self.subTest(field=field):
                context = patch.dict(obj, {field: invalid}) if isinstance(obj, dict) else patch.object(obj, field, invalid)
                with context, self.assertRaises(release.Failure):
                    release.release(self.args)
                self.assertEqual(self.actions, [])

    def test_unsafe_input_rejected(self):
        for key, value in [("url", ["http://127.0.0.1:8080"]), ("url", [*self.args.url, "https://user@host/"]),
                           ("image", "other:latest"), ("image_id", "abc"), ("container", "--help"),
                           ("root", self.args.frontend_root)]:
            with self.subTest(key=key), patch.object(self.args, key, value), self.assertRaises(release.Failure):
                release.validate(self.args)

    def test_tampered_existing_worker_not_overwritten(self):
        dest = self.args.root / self.target
        dest.write_bytes(b"tampered")
        with self.assertRaises(release.Failure):
            release.release(self.args)
        self.assertEqual(dest.read_bytes(), b"tampered")
        self.assertEqual(self.actions, [])

    def test_manager_retry_only_if_not_admitted(self):
        busy = subprocess.CompletedProcess([], 1, stdout=b"manager busy\n")
        lost = subprocess.CompletedProcess([], 1, stdout=b"untrusted output")
        self.docker.side_effect = [busy, lost]
        with self.assertRaisesRegex(release.Failure, "^docker or release manager command failed$"):
            release.command(self.cid, "rollback")
        self.assertEqual(self.docker.call_count, 2)

    def test_restarted_container_aborts(self):
        def restart_if_trial(*args, **kwargs):
            if self.current["pending"]:
                self.info["restarts"] = 1
        self.verify.side_effect = restart_if_trial
        with self.assertRaisesRegex(release.Failure, "recovery not yet verified"):
            release.release(self.args)
        self.assertEqual(self.actions, ["begin", "abort"])

    def test_frontend_lock_excludes_parallel_release(self):
        with release.frontend.exclusive(self.args.frontend_root):
            with self.assertRaises(OSError):
                with release.frontend.exclusive(self.args.frontend_root):
                    self.fail("frontend release lock did not exclude another publisher")


class TestHttp(unittest.TestCase):
    def test_expected_401_is_checked(self):
        url = "https://api.example.com"
        with patch.object(release.frontend, "build_opener") as fake:
            fake.return_value.open.side_effect = HTTPError(url, 401, "expected", {}, BytesIO(b'{"code":"API_KEY_REQUIRED"}'))
            _, data = release.frontend.get(url, "v1/models", 1000, status=401)
            self.assertEqual(json.loads(data)["code"], "API_KEY_REQUIRED")
            fake.return_value.open.side_effect = HTTPError(url, 502, "bad", {}, BytesIO())
            with self.assertRaises(HTTPError):
                release.frontend.get(url, "v1/models", 1000, status=401)


if __name__ == "__main__":
    unittest.main()
