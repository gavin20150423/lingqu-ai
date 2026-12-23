#!/usr/bin/env python3
"""Host-side, serialized worker handoff. Never stop or recreate an application container."""
import argparse
import json
import os
from pathlib import Path
import re
import signal
import subprocess
import sys
import tempfile
import time
from urllib.parse import urlsplit

import frontend_release as frontend


SHA = re.compile("[a-f0-9]{64}")
IMAGE = re.compile(r"local/gavin2api:([A-Za-z0-9][A-Za-z0-9_.-]*)-([a-f0-9]{7,40})")
CONTAINER = re.compile(r"[A-Za-z0-9][A-Za-z0-9_.-]*")
MANAGER = "/app/gavin-release"
STABLE = "gavin2api"
# Do not request environment variables, labels or other secrets from Docker.
IDENTITY = ('{"id":{{json .Id}},"name":{{json .Name}},"running":{{json .State.Running}},'
            '"started":{{json .State.StartedAt}},"restarts":{{json .RestartCount}},'
            '"mounts":{{json .Mounts}},"networks":{{json .NetworkSettings.Networks}}}')
# Compare the immutable runtime supplied by the Dockerfile. Never execute the
# candidate's application entrypoint or attach it to host networks or mounts.
RUNTIME = """set -eu
cd /app
test -s resources/model-pricing/model_prices_and_context_window.json
test -z "$(find resources -type l -print)"
find resources -type f -exec sha256sum '{}' +
sha256sum docker-entrypoint.sh gavin-release /lib/apk/db/installed /usr/local/bin/pg_dump /usr/local/bin/psql /usr/local/lib/libpq.so.5
"""


class Failure(Exception):
    """Only fixed, non-sensitive diagnostic strings may be printed."""


def require(condition, text):
    if not condition:
        raise Failure(text)


def docker(*args, output=subprocess.PIPE, timeout=30):
    for attempt in range(4):
        try:
            result = subprocess.run(["docker", *args], stdin=subprocess.DEVNULL, stdout=output,
                                    stderr=subprocess.DEVNULL, timeout=timeout, check=False)
        except (OSError, subprocess.TimeoutExpired):
            raise Failure("docker command unavailable or timed out") from None
        if result.returncode == 0:
            return result.stdout
        # The watchdog can briefly own the controller lock. This reply means
        # the action was never admitted. Never replay an ambiguous failure.
        if (args[0] != "exec" or args[2] != MANAGER or (result.stdout or b"").strip() != b"manager busy"
                or attempt == 3):
            raise Failure("docker or release manager command failed")
        time.sleep(0.25)


def inspect_container(name):
    return json.loads(docker("container", "inspect", "--format", IDENTITY, name))


def owns_alias(info):
    if info["name"].lstrip("/") == STABLE:
        return True
    return any(STABLE in (network.get(key) or []) for network in info["networks"].values()
               for key in ("Aliases", "DNSNames"))


def identity(args, expected=None):
    info = inspect_container(args.container)
    require(info["running"] and SHA.fullmatch(info["id"]) and owns_alias(info),
            "stable application container is not running or missing alias")
    stamp = (info["id"], info["started"], info["restarts"])
    require(expected is None or stamp == expected, "application container changed or restarted")
    for name, host in (("/app/releases", args.root), ("/opt/gavin2api/frontend", args.frontend_root)):
        mounts = [m for m in info["mounts"] if m["Destination"] == name or m["Destination"].startswith(name + "/")]
        require(len(mounts) == 1 and mounts[0]["Destination"] == name and mounts[0]["Type"] == "bind"
                and mounts[0]["RW"] is False and Path(mounts[0]["Source"]) == host,
                "release directories must be matching read-only bind mounts")
    running = docker("container", "ls", "--quiet", "--no-trunc").decode().split()
    require(info["id"] in running, "application container no longer running")
    for other in running:
        if other != info["id"]:
            require(not owns_alias(inspect_container(other)), "stable application alias is not unique")
    return stamp


def isolated(image_id, entry, *args, **kwargs):
    return docker("run", "--rm", "--network", "none", "--read-only", "--pull=never",
                  "--entrypoint", entry, image_id, *args, **kwargs)


def stage(args, cid):
    version, commit = IMAGE.fullmatch(args.image).groups()
    digest = docker("image", "inspect", "--format", "{{.Id}}", args.image).decode().strip()
    require(digest == args.image_id, "image ID mismatch")
    old = docker("exec", cid, "/bin/sh", "-c", RUNTIME)
    new = isolated(digest, "/bin/sh", "-c", RUNTIME)
    require(old.strip() and sorted(old.splitlines()) == sorted(new.splitlines()),
            "runtime or resources changed, separate image upgrade required")
    # Never overwrite a hash-named executable, even if someone tampered with it.
    with tempfile.TemporaryDirectory(dir=args.root) as tmp:
        worker = Path(tmp) / "worker"
        with worker.open("xb") as stream:
            isolated(digest, "/bin/cat", "/app/sub2api", output=stream, timeout=180)
            stream.flush()
            os.fsync(stream.fileno())
        require(worker.stat().st_size > 0, "empty worker")
        worker.chmod(0o555)
        target = frontend.file_hash(worker)
        binary = args.root / target
        try:
            os.link(worker, binary)
            frontend.sync_directory(args.root)
        except FileExistsError:
            require(not binary.is_symlink() and binary.is_file() and binary.stat().st_mode & 0o7777 == 0o555
                    and frontend.file_hash(binary) == target, "unsafe existing worker")
    return target, version, commit


def command(cid, action, *args):
    timeout = {"begin": 305, "rollback": 305, "abort": 150}.get(action, 20)
    return json.loads(docker("exec", cid, MANAGER, action, *args, timeout=timeout))


def check_status(s, trial=False, allow_drain=False):
    require(s["pending"] is trial and s["recovering"] is False and (allow_drain or s["retiring"] is False),
            "another release or recovery is in progress")
    require((s["active"] == "embedded" or SHA.fullmatch(s["active"])) and (trial or s["serving"] == s["active"]),
            "manager active and serving IDs disagree")
    w, meta = s["worker"], s["metadata"]
    require(w["listening"] is True and w["pilot_ready"] is True and w["draining"] is False
            and w["quiesced"] is False and w.get("pilot_suspended", False) is False, "worker not ready")
    require(meta["abi"] == 1 and SHA.fullmatch(meta["schema"]) and meta["version"] and meta["commit"],
            "invalid release metadata")


def selected_frontend(root):
    state = frontend.read_state(root)
    require("pending" not in state and state["active"] != frontend.EMBEDDED,
            "verified independent frontend required")
    return state["active"]


def probes(args, target, ref, rounds=3, deadline=None):
    require(selected_frontend(args.frontend_root) == ref, "frontend changed during backend release")
    frontend.verify(args.frontend_root, ref, args.url, quiet=True, deadline=deadline)
    for n in range(rounds):
        if n:
            time.sleep(1)
        for url in args.url:
            headers, body = frontend.get(url, "health", 4096, deadline=deadline)
            require(headers.get("X-Gavin-Release") == target and json.loads(body).get("status") == "ok",
                    "health or serving release mismatch")
            _, body = frontend.get(url, "v1/models", 65536, status=401, deadline=deadline)
            require(json.loads(body).get("code") == "API_KEY_REQUIRED", "unexpected unauthenticated gateway response")


def recover(args, stamp, before, target, ref):
    cid = stamp[0]
    # A failed/lost BEGIN response is ambiguous. Do not abort a different trial.
    # The manager also retries recovery if a live stream prevents ownership transfer.
    for attempt in range(6):
        if attempt:
            time.sleep(2)
        try:
            status = command(cid, "status")
            if status["active"] != before:
                return False
            if status["pending"]:
                if status["serving"] != target:
                    return False
                if not status["recovering"]:
                    command(cid, "abort")
                continue
            check_status(status, allow_drain=True)
            break
        except Exception:
            continue
    else:
        return False
    identity(args, stamp)
    probes(args, before, ref)
    return True


def release(args):
    stamp = identity(args)
    cid = stamp[0]
    state = command(cid, "status")
    check_status(state)
    before = state["active"]
    ref = selected_frontend(args.frontend_root)
    probes(args, before, ref, rounds=1)
    if args.command == "upgrade":
        target, version, commit = stage(args, cid)
        start = ("begin", target, version, commit)
    else:
        target = state.get("previous", "")
        require(target == "embedded" or SHA.fullmatch(target), "no valid rollback target")
        start = ("rollback",)
    require(target != before, "worker is already active")
    identity(args, stamp)
    current = command(cid, "status")
    check_status(current)
    require((current["active"], current.get("previous")) == (before, state.get("previous")),
            "active releases changed during preflight")
    try:
        require(command(cid, *start)["serving"] == target, "manager returned unexpected target")
        deadline = time.monotonic() + 160
        trial = command(cid, "status")
        check_status(trial, trial=True)
        meta = trial["metadata"]
        require(trial["active"] == before and trial["serving"] == target
                and meta["schema"] == state["metadata"]["schema"], "candidate or schema mismatch")
        if args.command == "upgrade":
            require((meta["version"], meta["commit"]) == (version, commit), "candidate version mismatch")
        probes(args, target, ref, deadline=deadline)
        identity(args, stamp)
        require(time.monotonic() < deadline, "candidate verification timed out")
        try:
            require(command(cid, "confirm", target)["serving"] == target, "confirmation mismatch")
        except Exception:
            # The durable commit may have succeeded even if the reply was lost.
            committed = command(cid, "status")
            check_status(committed, allow_drain=True)
            require(committed["active"] == target and committed.get("previous") == before, "confirmation lost")
    except BaseException as original:
        try:
            restored = recover(args, stamp, before, target, ref)
        except Exception:
            restored = False
        if restored:
            raise Failure("handoff failed, previous release verified") from original
        raise Failure("handoff failed, recovery not yet verified, check manager status immediately") from original
    # Confirmation is durable. Do not undo a valid commit because a previous
    # process is still finishing a stream, and do not announce a completed drain.
    for attempt in range(16):
        committed = command(cid, "status")
        check_status(committed, allow_drain=True)
        require(committed["active"] == target and committed.get("previous") == before,
                "committed identity changed, inspect release status immediately")
        if not committed["retiring"] or attempt == 15:
            break
        time.sleep(1)
    identity(args, stamp)
    complete = not committed["retiring"]
    return {"ok": complete, "state": "complete" if complete else "committed_draining",
            "active": target, "previous": before, "frontend": ref["version"],
            "origins": len(args.url), "rounds": 3}


def validate(args):
    require(CONTAINER.fullmatch(args.container), "invalid container name")
    if args.command == "upgrade":
        require(IMAGE.fullmatch(args.image) and re.fullmatch(r"sha256:[0-9a-f]{64}", args.image_id),
                "expected versioned local image and full image ID")
    for root in (args.root, args.frontend_root):
        require(root.is_absolute() and root.is_dir() and root != root.parent and root.resolve(strict=True) == root,
                "expected canonical absolute release directory")
    require(args.root != args.frontend_root and args.root not in args.frontend_root.parents
            and args.frontend_root not in args.root.parents, "release directories must be separate")
    local, public = False, False
    for url in args.url:
        p = urlsplit(url)
        loopback = p.hostname in ("127.0.0.1", "::1", "localhost")
        require(p.hostname and p.username is None and p.password is None and not p.query and not p.fragment
                and p.path in ("", "/") and (p.scheme == "https" or (loopback and p.scheme == "http")),
                "expected a loopback or HTTPS origin without credentials")
        local |= loopback
        public |= not loopback
    require(local and public, "both local and public checks required")


def main():
    parser = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    commands = parser.add_subparsers(dest="command", required=True)
    for action in ("upgrade", "rollback"):
        sub = commands.add_parser(action, allow_abbrev=False)
        sub.add_argument("--container", required=True)
        sub.add_argument("--root", required=True, type=Path)
        sub.add_argument("--frontend-root", required=True, type=Path)
        sub.add_argument("--url", required=True, action="append")
        if action == "upgrade":
            sub.add_argument("--image", required=True)
            sub.add_argument("--image-id", required=True)
    args = parser.parse_args()
    validate(args)

    def interrupted(*_):
        raise InterruptedError()

    signal.signal(signal.SIGTERM, interrupted)
    if os.name != "nt":
        signal.signal(signal.SIGHUP, interrupted)
    with frontend.exclusive(args.frontend_root):
        return release(args)


if __name__ == "__main__":
    try:
        result = main()
        print(json.dumps(result))
        if not result["ok"]:
            sys.exit(2)
    except (Exception, KeyboardInterrupt) as error:
        reason = str(error) if isinstance(error, Failure) else "release preflight, lock or verification failed"
        print(json.dumps({"ok": False, "error": reason}), file=sys.stderr)
        sys.exit(1)
