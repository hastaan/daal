#!/usr/bin/env python3
"""tools/gen-installer-images.py: the Windows installer's sidebar image.

The NSIS installer's Welcome and Finish pages show a 164x314 bitmap down
one side (MUI_WELCOMEFINISHPAGE_BITMAP; tauri.windows.conf.json
bundle.windows.nsis.sidebarImage). Without one, NSIS shows its own blue
picture. This draws Daal's instead: the eagle of the canonical app icon,
client-shared/branding/daal-app-icon-1024.png, on the icon's teal (#0D2E35),
into client-shell/tauri/packaging/windows/nsis/sidebar.bmp (24-bit BMP,
the format NSIS loads).

  default   write the image
  --check   write nothing; exit 1 if the file on disk differs from what
            would be drawn

Pillow only. Output is deterministic (a BMP has no time stamps).
"""

import argparse
import io
import sys
from pathlib import Path

from PIL import Image, ImageChops

ROOT = Path(__file__).resolve().parent.parent
SRC = ROOT / "client-shared/branding/daal-app-icon-1024.png"
OUT = ROOT / "client-shell/tauri/packaging/windows/nsis/sidebar.bmp"
TEAL = (0x0D, 0x2E, 0x35)
W, H = 164, 314
EAGLE_W = 112  # the mark's width on the sidebar


def draw() -> bytes:
    src = Image.open(SRC).convert("RGB")
    if src.size != (1024, 1024):
        sys.exit(f"gen-installer-images: {SRC} is {src.size}, want 1024x1024")
    if src.getpixel((0, 0)) != TEAL:
        sys.exit(f"gen-installer-images: {SRC} is not on the teal tile {TEAL}")
    # The eagle: every pixel that differs from the tile, with a margin so
    # the resampling blends into the same teal.
    diff = ImageChops.difference(src, Image.new("RGB", src.size, TEAL)).convert("L")
    left, top, right, bottom = diff.point(lambda v: 255 if v > 40 else 0).getbbox()
    m = 16
    box = (max(left - m, 0), max(top - m, 0), min(right + m, 1024), min(bottom + m, 1024))
    eagle = src.crop(box)
    scale = EAGLE_W / (right - left)
    eagle = eagle.resize((round(eagle.width * scale), round(eagle.height * scale)), Image.LANCZOS)
    out = Image.new("RGB", (W, H), TEAL)
    # Centred across; a little above the middle, where the page's title is.
    x = (W - eagle.width) // 2
    y = (H - eagle.height) // 2 - 24
    out.paste(eagle, (x, y))
    b = io.BytesIO()
    out.save(b, "BMP")
    return b.getvalue()


def main() -> int:
    ap = argparse.ArgumentParser(description=__doc__.split("\n")[0])
    ap.add_argument("--check", action="store_true")
    args = ap.parse_args()
    data = draw()
    if args.check:
        if not OUT.exists() or OUT.read_bytes() != data:
            print(f"gen-installer-images: {OUT.relative_to(ROOT)} is not what the script draws", file=sys.stderr)
            return 1
        print(f"gen-installer-images: {OUT.relative_to(ROOT)} up to date")
        return 0
    OUT.write_bytes(data)
    print(f"gen-installer-images: wrote {OUT.relative_to(ROOT)} ({len(data)} bytes)")
    return 0


if __name__ == "__main__":
    sys.exit(main())
