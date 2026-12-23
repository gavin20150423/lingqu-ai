"""Internal-only endpoint. One bounded render process at a time."""

import http.server
import subprocess
import sys
import threading

INPUT_LIMIT = 2 << 20
OUTPUT_LIMIT = 8 << 20
RENDER_SLOT = threading.BoundedSemaphore(1)


class Handler(http.server.BaseHTTPRequestHandler):
    timeout = 5

    def log_message(self, *_):
        # Do not persist the supplied URL, headers, or markup.
        pass

    def reply(self, status, body=b"{}"):
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.send_header("Cache-Control", "no-store")
        self.end_headers()
        self.wfile.write(body)

    def do_GET(self):
        if self.path == "/health":
            return self.reply(200, b'{"ok":true}')
        self.reply(404)

    def do_POST(self):
        if self.path != "/render":
            return self.reply(404)
        if self.headers.get_content_type() != "image/svg+xml":
            return self.reply(415)
        lengths = self.headers.get_all("Content-Length", [])
        if ("Transfer-Encoding" in self.headers or len(lengths) != 1
                or len(lengths[0]) > 12 or not lengths[0].isascii() or not lengths[0].isdecimal()):
            return self.reply(400)
        length = int(lengths[0])
        if length > INPUT_LIMIT:
            return self.reply(413)
        if not RENDER_SLOT.acquire(blocking=False):
            return self.reply(503)
        try:
            svg = self.rfile.read(length)
            if not svg or len(svg) != length:
                return self.reply(400)
            result = subprocess.run(
                [sys.executable, "worker.py"], input=svg, timeout=12,
                stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, check=False,
            )
        except subprocess.TimeoutExpired:
            return self.reply(504)
        finally:
            RENDER_SLOT.release()
        if result.returncode < 0:
            return self.reply(504)
        if result.returncode or not result.stdout or len(result.stdout) > OUTPUT_LIMIT:
            return self.reply(422)
        self.reply(200, result.stdout)


if __name__ == "__main__":
    http.server.ThreadingHTTPServer(("0.0.0.0", 8081), Handler).serve_forever()
