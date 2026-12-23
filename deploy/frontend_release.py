#!/usr/bin/env python3
"""Build verified frontend packages and atomically select them on the deployment host."""
import argparse
import contextlib
import hashlib
from html.parser import HTMLParser
import json
import os
from pathlib import Path
import re
import secrets
import signal
import stat
import sys
import tempfile
import time
from urllib.parse import urlsplit
from urllib.error import HTTPError
from urllib.request import build_opener, HTTPRedirectHandler, ProxyHandler, Request
import zipfile

ABI = 1
EMBEDDED = {"version": "embedded", "manifest": ""}
ID = re.compile(r"[A-Za-z0-9][A-Za-z0-9._-]{0,95}")
HASH = re.compile(r"[a-f0-9]{64}")
NAME = re.compile(r"[A-Za-z0-9_-][A-Za-z0-9._-]*")
ASSET = re.compile(r"(?:[a-zA-Z0-9_-]+/)*assets/[A-Za-z0-9_./-]+-[a-zA-Z0-9_-]{8}\.[a-zA-Z0-9]+")
STATIC = set("html js mjs wasm css json webmanifest ico svg png jpg jpeg webp avif gif mp4 webm mp3 wav woff2 woff ttf otf txt xml".split())
MAX_BYTES = 1024 ** 3


def check(condition, reason):
    if not condition:
        raise ValueError(reason)


def digest(data):
    return hashlib.sha256(data).hexdigest()


def encode(obj):
    return (json.dumps(obj, sort_keys=True, separators=(",", ":")) + "\n").encode()


def file_hash(path):
    h = hashlib.sha256()
    with path.open("rb") as f:
        for block in iter(lambda: f.read(1024 ** 2), b""):
            h.update(block)
    return h.hexdigest()


def safe_name(name):
    check(isinstance(name, str) and len(name) <= 512 and all(
        NAME.fullmatch(part) and not part.endswith(".") for part in name.split("/")
    ) and Path(name).suffix.lower()[1:] in STATIC, "invalid public asset path")


def checked_ref(ref):
    check(isinstance(ref, dict) and set(ref) == {"version", "manifest"} and (
        ref == EMBEDDED or (ID.fullmatch(ref["version"]) and ref["version"] != "embedded" and HASH.fullmatch(ref["manifest"]))
    ), "invalid release reference")
    return ref


def safe_child(root, relative):
    node = root
    for part in relative.split("/"):
        check(NAME.fullmatch(part), "invalid path")
        node = node / part
        check(not node.is_symlink(), "symlink inside release tree")
    return node


class Entrypoints(HTMLParser):
    def __init__(self):
        super().__init__()
        self.urls = set()
        self.module = False
        self.app = False

    def handle_starttag(self, tag, attrs):
        a = dict(attrs)
        self.app |= a.get("id") == "app"
        if tag == "script" and a.get("src"):
            self.module |= a.get("type") == "module"
            url = a["src"]
        elif tag == "link" and a.get("rel") in ("stylesheet", "modulepreload"):
            url = a.get("href")
        else:
            return
        check(url and url.startswith("/") and ASSET.fullmatch(url[1:]), "unexpected entry URL")
        safe_name(url[1:])
        self.urls.add(url[1:])


def entries(data):
    check(len(data) <= 2 << 20 and b"</head>" in data, "invalid index.html")
    parsed = Entrypoints()
    parsed.feed(data.decode("utf-8"))
    check(parsed.app and parsed.module and parsed.urls, "missing app or module in index.html")
    return parsed.urls


def manifest(raw, ref):
    check(len(raw) <= 4 << 20 and digest(raw) == ref["manifest"], "invalid manifest digest")
    m = json.loads(raw)
    check(m["abi"] == ABI and m["version"] == ref["version"] and
          isinstance(m["files"], dict) and "index.html" in m["files"] and len(m["files"]) <= 20000,
          "unsupported ABI, version or file count")
    for name, sha in m["files"].items():
        safe_name(name)
        check(HASH.fullmatch(sha), "invalid asset hash")
    return m["files"]


def pack(args):
    check(ID.fullmatch(args.version) and args.version != "embedded", "invalid version")
    dist = args.dist.resolve(strict=True)
    out = args.out.resolve()
    check(dist.is_dir() and dist not in out.parents and not args.out.is_symlink(), "invalid output path")
    files = {}
    size = 0
    # Refuse secrets, sources, special files and hidden paths. Encode the bytes we hash.
    with tempfile.TemporaryDirectory(dir=out.parent) as tmp:
        archive = Path(tmp) / "bundle.zip"
        with zipfile.ZipFile(archive, "x", compression=zipfile.ZIP_DEFLATED, compresslevel=3) as z:
            for f in sorted(dist.rglob("*")):
                check(not f.is_symlink(), "symlink in build output")
                if f.is_dir():
                    continue
                name = f.relative_to(dist).as_posix()
                safe_name(name)
                size += f.stat().st_size
                check(f.is_file() and size <= MAX_BYTES, "non-file or bundle too large")
                data = f.read_bytes()
                files[name] = digest(data)
                z.writestr("public/" + name, data)
            raw = encode({"abi": ABI, "version": args.version, "files": files})
            manifest(raw, {"version": args.version, "manifest": digest(raw)})
            check(entries((dist / "index.html").read_bytes()) <= files.keys(), "missing entry file")
            z.writestr("manifest.json", raw)
        os.replace(archive, out)
    print(file_hash(out))


def installed(root, ref):
    checked_ref(ref)
    if ref == EMBEDDED:
        return {}, set()
    base = "releases/" + ref["version"]
    files = manifest(safe_child(root, base + "/manifest.json").read_bytes(), ref)
    for name, expected in files.items():
        f = safe_child(root, base + "/public/" + name)
        check(f.is_file() and file_hash(f) == expected, "installed asset mismatch: " + name)
        if ASSET.fullmatch(name):
            shared = safe_child(root, "immutable/" + name)
            check(shared.is_file() and (f.samefile(shared) or file_hash(shared) == expected),
                  "missing or damaged historical asset")
    required = entries((root / base / "public/index.html").read_bytes())
    check(required <= files.keys(), "missing installed entry file")
    return files, required


def write_file(path, data):
    path.parent.mkdir(mode=0o755, exist_ok=True, parents=True)
    with path.open("xb") as f:
        f.write(data)
        f.flush()
        os.fsync(f.fileno())
    path.chmod(0o644)


def sync_directory(root):
    if os.name != "nt":
        fd = os.open(root, os.O_RDONLY | os.O_DIRECTORY)
        try:
            os.fsync(fd)
        finally:
            os.close(fd)


def install(root, args):
    check(HASH.fullmatch(args.sha256) and args.bundle.is_file() and args.bundle.stat().st_size <= MAX_BYTES + (8 << 20)
          and file_hash(args.bundle) == args.sha256, "bundle SHA-256 mismatch")
    releases = safe_child(root, "releases")
    releases.mkdir(mode=0o755, exist_ok=True)
    with zipfile.ZipFile(args.bundle) as z, tempfile.TemporaryDirectory(dir=releases) as tmp:
        listing = z.infolist()
        check(len(listing) <= 20001 and len(set(z.namelist())) == len(listing)
              and sum(i.file_size for i in listing) <= MAX_BYTES + (4 << 20), "invalid archive size or duplicate entries")
        for item in listing:
            check(not item.is_dir() and stat.S_IFMT(item.external_attr >> 16) in (0, stat.S_IFREG)
                  and item.orig_filename == item.filename, "invalid archive entry")
        check(z.getinfo("manifest.json").file_size <= 4 << 20, "manifest too large")
        raw = z.read("manifest.json")
        ref = checked_ref({"version": json.loads(raw)["version"], "manifest": digest(raw)})
        files = manifest(raw, ref)
        check(set(z.namelist()) == {"manifest.json"} | {"public/" + n for n in files}, "manifest does not match archive")
        dest = safe_child(releases, ref["version"])
        if not dest.exists():
            staging = Path(tmp) / "release"
            write_file(staging / "manifest.json", raw)
            for name, expected in files.items():
                data = z.read("public/" + name)
                check(digest(data) == expected, "zip entry digest mismatch")
                write_file(staging / "public" / name, data)
            check(entries((staging / "public/index.html").read_bytes()) <= files.keys(), "incomplete entry points")
            for name, expected in files.items():
                if not ASSET.fullmatch(name):
                    continue
                shared = safe_child(root, "immutable/" + name)
                shared.parent.mkdir(mode=0o755, parents=True, exist_ok=True)
                if shared.exists():
                    check(shared.is_file() and file_hash(shared) == expected, "immutable asset conflict: " + name)
                else:
                    os.link(staging / "public" / name, shared)
            staging.rename(dest)
            sync_directory(releases)
    installed(root, ref)
    return ref


class NoRedirect(HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        raise ValueError("unexpected HTTP redirect")


def get(url, path, limit, *, status=200, deadline=None):
    split = urlsplit(url)
    check(split.scheme in ("http", "https") and split.hostname and not split.username and not split.password
          and not split.query and not split.fragment and split.path in ("", "/"), "expected base URL without credentials")
    req = Request(url.rstrip("/") + "/" + path + "?_frontend_check=" + secrets.token_hex(8),
                  headers={"Accept-Encoding": "identity", "Cache-Control": "no-cache"})
    timeout = 15 if deadline is None else min(15, deadline - time.monotonic())
    check(timeout > 0, "verification deadline exceeded")
    try:
        response = build_opener(ProxyHandler({}), NoRedirect()).open(req, timeout=timeout)
    except HTTPError as error:
        if error.code != status:
            error.close()
            raise
        response = error
    with response as res:
        check(res.getcode() == status and res.headers.get("Content-Encoding", "identity") == "identity", "unexpected status or encoding")
        data = res.read(limit + 1)
        check(len(data) <= limit, "oversized response")
        return res.headers, data


def verify(root, ref, urls, *, quiet=False, deadline=None):
    files, expected = installed(root, ref)
    for url in urls:
        headers, body = get(url, "", 2 << 20, deadline=deadline)
        check(headers.get("X-Gavin-Frontend-ABI") == str(ABI) and headers.get("X-Gavin-Frontend") == ref["version"]
              and headers.get("X-Gavin-Frontend-Root") == "mounted", "frontend ABI, mount or version mismatch")
        check(headers.get_content_type() == "text/html" and "no-store" in headers.get("Cache-Control", "")
              and b"window.__APP_CONFIG__=" in body and b"__CSP_NONCE_VALUE__" not in body, "missing dynamic HTML settings")
        urls_in_page = entries(body)
        check(not expected or expected == urls_in_page, "unexpected assets in live HTML")
        for name in sorted(urls_in_page):
            meta, data = get(url, name, 32 << 20, deadline=deadline)
            kind = meta.get_content_type()
            check((kind == "text/css" if name.endswith(".css") else "javascript" in kind) and data
                  and (not files or digest(data) == files[name]), "live entry mismatch: " + name)
    if not quiet:
        print("verified", ref["version"], "ABI", ABI, "endpoints", len(urls))


def read_state(root):
    pointer = root / "current.json"
    check(not pointer.is_symlink(), "unsafe state file")
    if not pointer.exists():
        return {"active": EMBEDDED, "previous": None}
    check(pointer.is_file() and pointer.stat().st_size <= 4096, "invalid pointer")
    state = json.loads(pointer.read_bytes())
    checked_ref(state["active"])
    if state["previous"] is not None:
        checked_ref(state["previous"])
    return state


def publish(root, state):
    with tempfile.TemporaryDirectory(dir=root) as tmp:
        pointer = Path(tmp) / "current.json"
        write_file(pointer, encode(state))
        os.replace(pointer, root / "current.json")
        sync_directory(root)


@contextlib.contextmanager
def exclusive(root):
    lockfile = root / ".publish.lock"
    check(not lockfile.is_symlink(), "unsafe lock")
    with lockfile.open("a+b") as f:
        if os.name == "nt":
            import msvcrt
            msvcrt.locking(f.fileno(), msvcrt.LK_NBLCK, 1)
        else:
            import fcntl
            fcntl.flock(f, fcntl.LOCK_EX | fcntl.LOCK_NB)
        yield


def switch(root, args):
    state = read_state(root)
    before = state["active"]
    if "pending" in state:
        # Interrupted after switching but before confirming. Restore the full
        # last approved pointer, including its original rollback target.
        prior = state["pending"]
        checked_ref(prior["active"])
        if prior["previous"] is not None:
            checked_ref(prior["previous"])
        publish(root, prior)
        verify(root, prior["active"], args.url)
        raise ValueError("interrupted publish recovered, retry operation")
    if args.command == "activate":
        verify(root, before, args.url)
        target = install(root, args)
    else:
        target = state["previous"]
        check(target is not None, "no rollback target")
        installed(root, target)
    if target == before:
        return
    new = {"active": target, "previous": before}
    try:
        expires = int(time.time()) + 300
        publish(root, dict(new, pending=state, expires=expires))
        verify(root, target, args.url)
        check(time.time() < expires, "verification deadline exceeded")
        publish(root, new)
    except BaseException:
        publish(root, state)
        try:
            verify(root, before, args.url)
        except Exception as error:
            raise RuntimeError("previous pointer restored, but verification failed, investigate immediately") from error
        raise


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(dest="command", required=True)
    create = commands.add_parser("pack")
    create.add_argument("--dist", required=True, type=Path)
    create.add_argument("--version", required=True)
    create.add_argument("--out", required=True, type=Path)
    for cmd in ("activate", "rollback", "verify"):
        sub = commands.add_parser(cmd)
        sub.add_argument("--root", required=True, type=Path)
        sub.add_argument("--url", required=True, action="append")
        if cmd == "activate":
            sub.add_argument("--bundle", required=True, type=Path)
            sub.add_argument("--sha256", required=True)
    args = parser.parse_args()
    if args.command == "pack":
        pack(args)
        return
    root = args.root.resolve(strict=True)
    check(root.is_dir() and root != root.parent and not args.root.is_symlink(), "unsafe release root")
    if args.command == "verify":
        state = read_state(root)
        check("pending" not in state, "interrupted frontend switch")
        verify(root, state["active"], args.url)
        return

    def interrupted(*_):
        raise InterruptedError("deployment interrupted")

    signal.signal(signal.SIGTERM, interrupted)
    if os.name != "nt":
        signal.signal(signal.SIGHUP, interrupted)
        os.umask(0o022)
    with exclusive(root):
        switch(root, args)


if __name__ == "__main__":
    try:
        main()
    except (Exception, KeyboardInterrupt) as error:
        print("frontend release failed:", error, file=sys.stderr)
        sys.exit(1)
