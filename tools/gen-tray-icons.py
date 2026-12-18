#!/usr/bin/env python3
"""Draw the desktop tray icons (desktop packaging spec D19).

Output: client-shell/tauri/src-tauri/icons/tray-{on,off}-{16,20,24,32,48}.png

The bare eagle is a mid-tone olive and blue-grey, faint on a dark taskbar
and on Windows 11's light one alike, so the tray uses the app icon's own
form: the eagle on a tile (D19, critic).

  on   the canonical teal tile (#0D2E35, the Android launcher icon,
       client-shared/branding/daal-app-icon-1024.png) with the eagle in
       its own colours, a thin lighter rim so the tile's edge shows on a
       black or dark-grey bar;
  off  the same shape as a mid-grey tile with the eagle in light greys:
       no colour, no gold, and still plain on a light and a dark bar.

The eagle is cropped to its bounds and fills about 84 % of the tile (the
launcher icon's 60 % is too small at 16 px). Each size is drawn at 8x and
scaled down, so 16 px stays sharp. 8-bit RGBA, no metadata (Tauri reads
nothing else, and the files stay stable across runs).

Run from the repo root:  python3 tools/gen-tray-icons.py [--preview FILE]
tools/gen-assets.sh runs it. --preview also writes a sheet of every size
on light and dark Windows and Linux bars, scaled up, for a look.
"""
import os
import sys

from PIL import Image, ImageDraw

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
EAGLE = os.path.join(ROOT, "client-shared/branding/sources/daal-eagle-transparent.png")
OUT = os.path.join(ROOT, "client-shell/tauri/src-tauri/icons")
SIZES = (16, 20, 24, 32, 48)
SUPER = 8

TEAL = (13, 46, 53)  # #0D2E35, the launcher tile (make-android-icon-source.py)
TEAL_RIM = (64, 104, 118)
GREY = (104, 110, 116)
GREY_RIM = (150, 155, 160)
# The eagle's two colours (wing blue-grey, head gold) as light greys for "off".
OFF_WING = (206, 210, 213)
OFF_HEAD = (245, 245, 245)

MARK = 0.84  # the eagle's longer side, as a share of the tile
RADIUS = 0.22  # corner radius, as a share of the tile
RIM = 1.0 / 16  # rim width, as a share of the tile (one pixel at 16)

# Bars the icons sit on: Windows 11 light taskbar and flyout, Windows 11
# and 10 dark, GNOME's top bar (dark), a light Linux panel.
BARS = {
    "win11-light": (238, 238, 238),
    "win11-flyout-light": (249, 249, 249),
    "win11-dark": (32, 32, 32),
    "win10-dark": (16, 16, 16),
    "gnome-bar": (0, 0, 0),
    "linux-light": (246, 245, 244),
}


def eagle_mark():
    im = Image.open(EAGLE).convert("RGBA")
    return im.crop(im.getbbox())


def grey_eagle(mark):
    """The eagle's wing and head as two light greys (by hue: gold is the head)."""
    out = Image.new("RGBA", mark.size)
    src = mark.load()
    dst = out.load()
    for y in range(mark.size[1]):
        for x in range(mark.size[0]):
            r, g, b, a = src[x, y]
            if a == 0:
                continue
            gold = r > b + 40
            dst[x, y] = (OFF_HEAD if gold else OFF_WING) + (a,)
    return out


def tile(size, fill, rim, mark):
    big = size * SUPER
    canvas = Image.new("RGBA", (big, big), (0, 0, 0, 0))
    d = ImageDraw.Draw(canvas)
    r = round(big * RADIUS)
    w = max(SUPER, round(big * RIM))
    d.rounded_rectangle((0, 0, big - 1, big - 1), radius=r, fill=rim + (255,))
    d.rounded_rectangle((w, w, big - 1 - w, big - 1 - w), radius=max(0, r - w), fill=fill + (255,))
    target = round(big * MARK)
    mw, mh = mark.size
    nw, nh = (target, round(mh * target / mw)) if mw >= mh else (round(mw * target / mh), target)
    m = mark.resize((nw, nh), Image.LANCZOS)
    canvas.alpha_composite(m, ((big - nw) // 2, (big - nh) // 2))
    return canvas.resize((size, size), Image.LANCZOS)


def save(im, path):
    im = im.convert("RGBA")
    im.save(path, format="PNG", optimize=True)


def preview(icons, path):
    scale = 6
    pad = 6
    col_w = max(SIZES) * scale + pad
    rows = []
    for _, bg in BARS.items():
        row = Image.new("RGB", (pad + 2 * len(SIZES) * col_w, max(SIZES) * scale + 2 * pad), bg)
        x = pad
        for state in ("on", "off"):
            for s in SIZES:
                im = icons[(state, s)].resize((s * scale, s * scale), Image.NEAREST)
                row.paste(im, (x, pad + (max(SIZES) - s) * scale // 2), im)
                x += col_w
        rows.append(row)
    sheet = Image.new("RGB", (rows[0].width, sum(r.height for r in rows)))
    y = 0
    for r in rows:
        sheet.paste(r, (0, y))
        y += r.height
    sheet.save(path)


def main(argv):
    mark = eagle_mark()
    off_mark = grey_eagle(mark)
    icons = {}
    for s in SIZES:
        icons[("on", s)] = tile(s, TEAL, TEAL_RIM, mark)
        icons[("off", s)] = tile(s, GREY, GREY_RIM, off_mark)
    os.makedirs(OUT, exist_ok=True)
    for (state, s), im in icons.items():
        save(im, os.path.join(OUT, "tray-%s-%d.png" % (state, s)))
    print("wrote %d tray icons to %s" % (len(icons), OUT))
    if len(argv) == 2 and argv[0] == "--preview":
        preview(icons, argv[1])
        print("preview: %s" % argv[1])


if __name__ == "__main__":
    main(sys.argv[1:])
