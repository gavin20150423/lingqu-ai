"""Pipe into the renderer image with no network. Exercises the real HTTP interface."""

import base64
import http.client
import io
import json
import threading
from http.server import ThreadingHTTPServer
from PIL import Image

import server

httpd = ThreadingHTTPServer(("127.0.0.1", 0), server.Handler)
threading.Thread(target=httpd.serve_forever, daemon=True).start()

health = http.client.HTTPConnection(*httpd.server_address, timeout=3)
health.request("GET", "/health")
response = health.getresponse()
assert response.status == 200 and json.loads(response.read()) == {"ok": True}
health.close()


def check(name, svg, expected=200, motion=None):
    conn = http.client.HTTPConnection(*httpd.server_address, timeout=16)
    conn.request("POST", "/render", svg.encode(), {"Content-Type": "image/svg+xml"})
    res = conn.getresponse()
    raw = res.read()
    print(name, res.status, len(raw), flush=True)
    assert res.status == expected, res.status
    if expected == 200:
        data = json.loads(raw)
        assert data["motion"] is motion, data["motion"]
        for field in ("first", "frames"):
            with Image.open(io.BytesIO(base64.b64decode(data[field], validate=True))) as im:
                assert im.format == "PNG"
                print(field, im.size)
                im.verify()


def picture(body):
    return '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 200 100">' + body + "</svg>"


check("SMIL", picture('<circle cx="40" cy="50" r="12"><animate attributeName="cx" '
                      'values="40;150;40" dur="1s" repeatCount="indefinite"/></circle>'), motion=True)
check("CSS", picture('<style>@keyframes move {from {transform: translateX(0px)} '
                     'to {transform: translateX(50px)}} .ball {animation: move 2s linear infinite}</style>'
                     '<circle class="ball" cx="70" cy="50" r="12"/>'), motion=True)
check("static", '<svg viewBox="0 0 30 70"><circle cx="15" cy="50" r="8"/></svg>', motion=False)
check("local reference", picture('<defs><circle id="c" cx="10" cy="30" r="7"/></defs><use href="#c"/>'), motion=False)
check("transform with local gradient", picture(
    '<defs><linearGradient id="paint"><stop stop-color="red"/>'
    '<stop offset="1" stop-color="blue"/></linearGradient></defs>'
    '<circle cx="50" cy="50" r="40" fill="url(#paint)">'
    '<animateTransform attributeName="transform" type="rotate" from="0 50 50" '
    'to="360 50 50" dur="2s" repeatCount="indefinite"/></circle>'), motion=True)
check("invisible motion", picture('<circle cx="40" cy="20" r="9"/><circle r="5" opacity="0">'
                                  '<animate attributeName="cx" from="0" to="140" dur="1s"/></circle>'), motion=False)
check("blank", picture(""), 422)
check("unsupported markup", picture('<script/>'), 422)
check("linked content", picture('<image href="https://example.invalid/image"/>'), 422)
check("external CSS", picture('<style>@import "style.css"</style>'), 422)
check("untrusted DTD", '<!DOCTYPE svg>' + picture(""), 422)
check("animation target", picture('<set attributeName="href" to="abc"/>'), 422)
check("invalid XML", "<svg>", 422)
httpd.shutdown()
