#!/usr/bin/env python3
"""Makes the guide screenshots in landing/shots/ from the VM screenshots.

    python3 -I landing/shots/make-shots.py /path/to/daal-vm-shots

The sources are the clean-VM runs of the real Windows installer (build
09815cc, Windows 11, VM user "daal"; files w4-*, and the online
SmartScreen run of M5, w5-*) and of the app's tray (w2-*). Each image is cropped, reduced to a small palette and saved as
lossless WebP: dialogs are flat, so this keeps text sharp at a few KB.
Needs Pillow with WebP. The page reads width and height from shots.ts;
build.mjs checks they match these files.
"""
import sys
from pathlib import Path

from PIL import Image

# out name: (source file, crop box or None, palette colours)
SHOTS = {
    'win-smartscreen-online-1': ('w5-smartscreen-online-1-crop.png', None, 32),
    'win-smartscreen-online-2': ('w5-smartscreen-online-2-crop.png', None, 32),
    'win-smartscreen-offline': ('w4-smartscreen-offline-crop.png', None, 32),
    'win-finish-en': ('w4-en-06-finish-crop.png', None, 48),
    'win-finish-fa': ('w4-fa-05-finish-crop.png', None, 48),
    'win-tray-en': ('w2-07-tray-menu-en.png', (1036, 604, 1280, 800), 48),
    'win-tray-fa': ('w2-11-tray-menu-fa.png', (1036, 604, 1280, 800), 48),
    'win-uninstall-en': ('w4-en-09-uninstaller-crop.png', None, 32),
    'win-uninstall-fa': ('w4-fa-06-uninstall-confirm-crop.png', None, 32),
}


def main(src: Path, out: Path) -> None:
    for name, (file, box, colours) in SHOTS.items():
        im = Image.open(src / file).convert('RGB')
        if box:
            im = im.crop(box)
        q = im.quantize(colours, method=Image.Quantize.MEDIANCUT, dither=Image.Dither.NONE)
        dest = out / f'{name}.webp'
        q.convert('RGB').save(dest, 'WEBP', lossless=True, quality=100, method=6)
        print(f'{dest.name}: {im.size[0]}x{im.size[1]}, {dest.stat().st_size} bytes')


if __name__ == '__main__':
    if len(sys.argv) != 2:
        sys.exit('usage: make-shots.py <daal-vm-shots dir>')
    main(Path(sys.argv[1]), Path(__file__).resolve().parent)
