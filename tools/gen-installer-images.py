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
  --check   write nothing; exit 1 if the file on disk is not what would be
            drawn: not 164x314 24-bit, not edged in teal, or a pixel off by
            more than TOLERANCE in a channel. The tolerance is there because
            the host's Pillow is not pinned and another version may resample
            the eagle's edge slightly differently (written with Pillow
            12.1.1). Exit 2 if Pillow is missing.

Pillow only. Output is deterministic for one Pillow version (a BMP has no
time stamps).
"""

import argparse
import io
import sys
from pathlib import Path

try:
    import PIL
    from PIL import Image, ImageChops
except ImportError:
    print("gen-installer-images: needs Pillow (python3-pil), which is not installed", file=sys.stderr)
    sys.exit(2)

ROOT = Path(__file__).resolve().parent.parent
SRC = ROOT / "client-shared/branding/daal-app-icon-1024.png"
OUT = ROOT / "client-shell/tauri/packaging/windows/nsis/sidebar.bmp"
TEAL = (0x0D, 0x2E, 0x35)
W, H = 164, 314
EAGLE_W = 112  # the mark's width on the sidebar
TOLERANCE = 8  # --check: the most a channel of one pixel may differ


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


def check(want: bytes) -> str:
    """Why the file on disk is not what draw() gives, or "" when it is."""
    if not OUT.exists():
        return "missing"
    got = OUT.read_bytes()
    if got == want:
        return ""
    img = Image.open(io.BytesIO(got))
    if img.format != "BMP" or img.mode != "RGB" or img.size != (W, H):
        return f"{img.format} {img.mode} {img.size[0]}x{img.size[1]}, want BMP RGB {W}x{H}"
    edge = [(x, y) for x in range(W) for y in (0, H - 1)] + [(x, y) for x in (0, W - 1) for y in range(H)]
    if any(img.getpixel(p) != TEAL for p in edge):
        return "its edge is not the teal"
    worst = max(hi for _, hi in ImageChops.difference(img, Image.open(io.BytesIO(want))).getextrema())
    if worst > TOLERANCE:
        return f"a pixel differs by {worst}, more than {TOLERANCE}"
    return ""


def main() -> int:
    ap = argparse.ArgumentParser(description=__doc__.split("\n")[0])
    ap.add_argument("--check", action="store_true")
    args = ap.parse_args()
    data = draw()
    if args.check:
        rel = OUT.relative_to(ROOT)
        why = check(data)
        if why:
            print(f"gen-installer-images: {rel} is stale ({why}; Pillow {PIL.__version__}):"
                  " run tools/gen-installer-images.py", file=sys.stderr)
            return 1
        print(f"gen-installer-images: {rel} up to date")
        return 0
    OUT.write_bytes(data)
    print(f"gen-installer-images: wrote {OUT.relative_to(ROOT)} ({len(data)} bytes)")
    return 0


if __name__ == "__main__":
    sys.exit(main())
