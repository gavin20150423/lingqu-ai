"""Decode untrusted SVG in a single disposable process with hard resource bounds."""

import base64
import json
import re
import resource
import sys
from xml.etree import ElementTree as ET

from defusedxml.ElementTree import fromstring

from pelican_eval.animation import local
from pelican_eval.svg import png_bytes, render_scene

SVG = "http://www.w3.org/2000/svg"
ET.register_namespace("", SVG)
ET.register_namespace("xlink", "http://www.w3.org/1999/xlink")
# No script, HTML, linked image, feImage, hyperlink, font or embedded document.
TAGS = set("""
svg g defs title desc metadata symbol use switch view path line circle ellipse rect polygon polyline
text textPath tspan style clipPath mask marker pattern linearGradient radialGradient stop
animate animateMotion animateTransform mpath set filter feBlend feColorMatrix feComponentTransfer
feComposite feConvolveMatrix feDiffuseLighting feDisplacementMap feDistantLight feDropShadow feFlood
feFuncA feFuncB feFuncG feFuncR feGaussianBlur feMerge feMergeNode feMorphology feOffset fePointLight
feSpecularLighting feSpotLight feTile feTurbulence
""".split())
LOCAL_URL = re.compile(r"""url\s*\(\s*(['"]?)#[\w.:-]+\1\s*\)""", re.I)
UNSAFE_CSS = re.compile(r"""\\|@(?!(-webkit-)?keyframes\b)|url\s*\(|(?:javascript|data|file|https?):""", re.I)


def check_css(value):
    value = re.sub(r"/\*.*?\*/", "", value, flags=re.S)
    if UNSAFE_CSS.search(LOCAL_URL.sub("", value)):
        raise ValueError("resource not supported")


def checked_svg(raw: bytes) -> str:
    # Strip processing instructions and XML comments during safe reserialization.
    root = fromstring(raw.decode("utf-8"), forbid_dtd=True)
    if local(root.tag) != "svg":
        raise ValueError("SVG required")
    stack = [(root, 0)]
    count = 0
    while stack:
        el, depth = stack.pop()
        count += 1
        if count > 12000 or depth > 96:
            raise ValueError("complexity limit")
        tag = local(el.tag)
        if tag not in TAGS or el.tag not in {tag, "{" + SVG + "}" + tag}:
            raise ValueError("unsupported element")
        if tag == "style":
            if len(el):
                raise ValueError("nested style")
            check_css(el.text or "")
        for attr, value in el.items():
            name = local(attr).lower()
            if name.startswith("on") or name in {"base", "src"}:
                raise ValueError("unsupported attribute")
            if name == "href" and not re.fullmatch(r"#[\w.:-]+", value):
                raise ValueError("local references only")
            if name == "attributename" and (
                not re.fullmatch(r"[a-zA-Z][a-zA-Z0-9_-]*", value)
                or value.lower().startswith("on")
                or value.lower() in {"href", "style", "src", "base", "xmlns"}
            ):
                raise ValueError("unsupported animation target")
            check_css(value)
        stack.extend((child, depth + 1) for child in el)
    if root.tag == "svg" and not any(el.tag.startswith("{") for el in root.iter()):
        root.set("xmlns", SVG)
    return ET.tostring(root, encoding="unicode")


def main():
    resource.setrlimit(resource.RLIMIT_CPU, (8, 9))
    resource.setrlimit(resource.RLIMIT_CORE, (0, 0))
    resource.setrlimit(resource.RLIMIT_AS, (384 << 20, 384 << 20))
    first, sheet, motion = render_scene(checked_svg(sys.stdin.buffer.read()))
    print(json.dumps({
        "first": base64.b64encode(png_bytes(first)).decode("ascii"),
        "frames": base64.b64encode(png_bytes(sheet)).decode("ascii"),
        "motion": motion,
    }, separators=(",", ":")))


if __name__ == "__main__":
    try:
        main()
    except Exception:
        # Never return malformed markup, local paths, or Rust/Python errors to the caller.
        sys.exit(1)
