"""Rasterization adapted from auto-pelican. See LICENSE.auto-pelican."""

import io
import math

import resvg_py
from PIL import Image, ImageChops, ImageDraw, ImageFont

from .animation import AnimatedSVG


def render_png(svg: str, size: int) -> Image.Image:
    # Bound *both* dimensions before allocating an image, even for portrait SVG.
    png = resvg_py.svg_to_bytes(
        svg_string=svg, background="white", width=size, height=size, skip_system_fonts=True
    )
    with Image.open(io.BytesIO(png)) as image:
        return image.convert("RGB")


def png_bytes(image: Image.Image) -> bytes:
    buffer = io.BytesIO()
    image.save(buffer, format="PNG")
    return buffer.getvalue()


def render_scene(svg: str) -> tuple[Image.Image, Image.Image, bool]:
    animated = AnimatedSVG(svg)
    times = animated.sample_times(6)
    # Compare the pictures themselves before adding the timestamp labels.
    frames = [render_png(animated.bake(t), 512) for t in times]
    if all(all(lo == hi for lo, hi in frame.getextrema()) for frame in frames):
        raise ValueError("empty render")
    motion = any(image.size != frames[0].size or ImageChops.difference(
        frames[0], image
    ).getbbox() for image in frames[1:])
    first = render_png(animated.bake(0), 1024)
    return first, contact_sheet(frames, times), motion


def contact_sheet(frames: list[Image.Image], times: list[float], columns: int = 3) -> Image.Image:
    """把采样帧拼成网格，每帧上方标注序号与时间。"""
    width, height = frames[0].size
    font = ImageFont.load_default(size=max(14, width // 24))
    label, gap = font.size + 12, 10
    rows = math.ceil(len(frames) / columns)
    sheet = Image.new("RGB", (columns * (width + gap) + gap, rows * (height + label + gap) + gap), "#3a3a3a")
    draw = ImageDraw.Draw(sheet)
    for i, (image, t) in enumerate(zip(frames, times)):
        x = gap + i % columns * (width + gap)
        y = gap + i // columns * (height + label + gap)
        draw.text((x + 4, y + 5), f"Frame {i + 1}   t = {t:.2f}s", fill="white", font=font)
        sheet.paste(image, (x, y + label))
    return sheet
