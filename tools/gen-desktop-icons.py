#!/usr/bin/env python3
"""tools/gen-desktop-icons.py: the desktop app icons, teal (spec D18, M3.4).

The canonical desktop icon is the Android launcher icon,
client-shared/branding/daal-app-icon-1024.png (the eagle on the teal tile
#0D2E35). This script draws every desktop size from it, so a regeneration
can never turn the desktop icons white again:

  default   the Linux hicolor sizes the tracked set lacks, into
            client-shell/tauri/src-tauri/icons/linux/{16,24,48,64,256}x..png,
            and the scalable icon client-shell/tauri/packaging/linux/
            daal-desktop.svg (the flat eagle, client-shared/branding/
            generated/daal-flat/daal-flat.svg, placed on the teal tile where
            the PNG has it).
  --all     also the tracked set Tauri reads on every OS (32x32.png,
            128x128.png, 128x128@2x.png, 512x512.png, icon.png) and
            icon.ico (16, 20, 24, 32, 40, 48, 64, 256). tools/gen-assets.sh
            runs this.
  --check   write nothing; compare the files on disk with what would be
            drawn (PNG pixels within 8/255; the SVG text exactly) and exit 1
            on a difference.

Pillow only (ImageMagick is not on the build laptop). Output is
deterministic: no time chunks, fixed compression.
"""

import argparse
import io
import re
import sys
from pathlib import Path

from PIL import Image, ImageChops

ROOT = Path(__file__).resolve().parent.parent
SRC = ROOT / "client-shared/branding/daal-app-icon-1024.png"
FLAT_SVG = ROOT / "client-shared/branding/generated/daal-flat/daal-flat.svg"
ICONS = ROOT / "client-shell/tauri/src-tauri/icons"
LINUX = ICONS / "linux"
SVG_OUT = ROOT / "client-shell/tauri/packaging/linux/daal-desktop.svg"
TEAL = "#0D2E35"

LINUX_SIZES = [16, 24, 48, 64, 256]
TRACKED = {"32x32.png": 32, "128x128.png": 128, "128x128@2x.png": 256, "512x512.png": 512, "icon.png": 512}
ICO_SIZES = [16, 20, 24, 32, 40, 48, 64, 256]


def source() -> Image.Image:
    im = Image.open(SRC).convert("RGBA")
    if im.size != (1024, 1024):
        sys.exit(f"gen-desktop-icons: {SRC} is {im.size}, want 1024x1024")
    return im


def sized(src: Image.Image, px: int) -> Image.Image:
    return src.resize((px, px), Image.LANCZOS)


def png_bytes(im: Image.Image) -> bytes:
    b = io.BytesIO()
    im.save(b, "PNG", optimize=False, compress_level=9)
    return b.getvalue()


def eagle_bbox(im: Image.Image, bg: tuple) -> tuple:
    """The box of pixels that differ from the tile colour."""
    rgb = im.convert("RGB")
    diff = ImageChops.difference(rgb, Image.new("RGB", rgb.size, bg)).convert("L")
    return diff.point(lambda v: 255 if v > 40 else 0).getbbox()


def svg_text(src: Image.Image) -> str:
    """The flat eagle on the teal tile, in a 1024 box, placed and scaled
    so it covers the same box as the eagle in the 1024 PNG."""
    flat = FLAT_SVG.read_text()
    m = re.match(r'<svg[^>]*width="(\d+)"[^>]*height="(\d+)"[^>]*>(.*)</svg>\s*$', flat, re.S)
    if not m:
        sys.exit(f"gen-desktop-icons: {FLAT_SVG} is not the expected single <svg>")
    w, h, body = int(m.group(1)), int(m.group(2)), m.group(3)
    # Drop the empty full-canvas rect (fill none) and editor attributes.
    body = re.sub(r'<path fill="none" d="M0 0h\d+v\d+H0z"[^>]*/>', "", body)
    body = re.sub(r'\s(id|style)="[^"]*"', "", body)
    # Where the flat art's ink is, measured on a raster of the art: its
    # opaque box at 1024 px. Pillow cannot draw SVG, so the box comes from
    # the generated PNG of the same art (daal-flat-256.png), scaled.
    flat_png = Image.open(FLAT_SVG.with_name("daal-flat-256.png")).convert("RGBA")
    fb = flat_png.split()[-1].point(lambda v: 255 if v > 128 else 0).getbbox()
    k = w / flat_png.size[0]
    fx0, fy0, fx1, fy1 = fb[0] * k, fb[1] * k, fb[2] * k, fb[3] * k
    tb = eagle_bbox(src, (0x0D, 0x2E, 0x35))
    s = (tb[3] - tb[1]) / (fy1 - fy0)
    tx = tb[0] + ((tb[2] - tb[0]) - (fx1 - fx0) * s) / 2 - fx0 * s
    ty = tb[1] - fy0 * s
    return (
        '<svg xmlns="http://www.w3.org/2000/svg" width="1024" height="1024" viewBox="0 0 1024 1024">'
        f'<rect width="1024" height="1024" fill="{TEAL}"/>'
        f'<g transform="translate({tx:.2f} {ty:.2f}) scale({s:.6f})">{body}</g>'
        "</svg>\n"
    )


def ico_bytes(src: Image.Image) -> bytes:
    b = io.BytesIO()
    sized(src, 256).save(b, "ICO", sizes=[(s, s) for s in ICO_SIZES])
    return b.getvalue()


def main() -> int:
    ap = argparse.ArgumentParser(description=__doc__.split("\n\n")[0])
    ap.add_argument("--all", action="store_true")
    ap.add_argument("--check", action="store_true")
    a = ap.parse_args()
    src = source()

    pngs = {LINUX / f"{s}x{s}.png": s for s in LINUX_SIZES}
    if a.all:
        pngs.update({ICONS / n: s for n, s in TRACKED.items()})
    svg = svg_text(src)

    bad = 0
    for path, px in pngs.items():
        im = sized(src, px)
        if a.check:
            if not path.exists():
                print(f"missing: {path.relative_to(ROOT)}")
                bad += 1
                continue
            cur = Image.open(path).convert("RGBA")
            if cur.size != im.size:
                print(f"size differs: {path.relative_to(ROOT)} {cur.size}")
                bad += 1
                continue
            worst = max(hi for _, hi in ImageChops.difference(cur, im).getextrema())
            if worst > 8:
                print(f"differs by {worst}/255: {path.relative_to(ROOT)}")
                bad += 1
        else:
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_bytes(png_bytes(im))
    if a.check:
        if not SVG_OUT.exists() or SVG_OUT.read_text() != svg:
            print(f"differs: {SVG_OUT.relative_to(ROOT)}")
            bad += 1
    else:
        SVG_OUT.parent.mkdir(parents=True, exist_ok=True)
        SVG_OUT.write_text(svg)
        if a.all:
            (ICONS / "icon.ico").write_bytes(ico_bytes(src))
    if a.check:
        print("desktop icons: " + ("ok" if bad == 0 else f"{bad} differ"))
        return 1 if bad else 0
    print(f"desktop icons: {len(pngs)} PNG, the SVG" + (", icon.ico" if a.all else ""))
    return 0


if __name__ == "__main__":
    sys.exit(main())
