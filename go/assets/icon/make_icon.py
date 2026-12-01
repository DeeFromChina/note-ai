#!/usr/bin/env python3
"""Generate the Note AI macOS app icon (.icns).

Design mirrors the in-app brand mark: a rounded blue tile with a white "N".
Run: python3 make_icon.py
"""

import os
import shutil
import subprocess
import tempfile

from PIL import Image, ImageDraw, ImageFilter, ImageFont

CANVAS = 1024
TILE_INSET = 100
WINDOWS_INSET = 48

COLOR_TOP = (91, 118, 255)
COLOR_BOTTOM = (61, 91, 240)
FONT_PATH = "/System/Library/Fonts/Supplemental/Arial Bold.ttf"

OUT_DIR = os.path.dirname(os.path.abspath(__file__))
ASSETS_DIR = os.path.dirname(OUT_DIR)
ICNS_PATH = os.path.join(ASSETS_DIR, "NoteAI.icns")
ICO_PATH = os.path.join(ASSETS_DIR, "NoteAI.ico")
PNG_PATH = os.path.join(ASSETS_DIR, "NoteAI-1024.png")


def gradient(size):
    strip = Image.new("RGB", (1, size))
    for y in range(size):
        t = y / (size - 1)
        strip.putpixel((0, y), tuple(
            int(COLOR_TOP[i] + (COLOR_BOTTOM[i] - COLOR_TOP[i]) * t) for i in range(3)
        ))
    return strip.resize((size, size), Image.BICUBIC)


def rounded_mask(size, radius):
    mask = Image.new("L", (size, size), 0)
    ImageDraw.Draw(mask).rounded_rectangle((0, 0, size - 1, size - 1), radius, fill=255)
    return mask


def draw_letter(tile_size):
    image = Image.new("RGBA", (tile_size, tile_size), (0, 0, 0, 0))
    draw = ImageDraw.Draw(image)

    target_height = int(tile_size * 0.56)
    size = target_height
    while size > 10:
        font = ImageFont.truetype(FONT_PATH, size)
        box = font.getbbox("N")
        if box[3] - box[1] <= target_height:
            break
        size -= 2

    text_w = box[2] - box[0]
    text_h = box[3] - box[1]
    x = (tile_size - text_w) / 2 - box[0]
    y = (tile_size - text_h) / 2 - box[1]

    draw.text((x, y), "N", font=font, fill=(255, 255, 255, 255))
    return image


def build_master(inset=TILE_INSET):
    canvas = Image.new("RGBA", (CANVAS, CANVAS), (0, 0, 0, 0))
    size = CANVAS - inset * 2
    radius = int(size * 0.225)

    shadow = Image.new("RGBA", (CANVAS, CANVAS), (0, 0, 0, 0))
    shadow_draw = ImageDraw.Draw(shadow)
    shadow_draw.rounded_rectangle(
        (inset, inset + 8, inset + size, inset + size + 8),
        radius, fill=(31, 34, 41, 90)
    )
    shadow = shadow.filter(ImageFilter.GaussianBlur(26))
    canvas.alpha_composite(shadow)

    tile = gradient(size).convert("RGBA")
    tile.putalpha(rounded_mask(size, radius))

    letter = draw_letter(size)
    tile.alpha_composite(letter)

    highlight = Image.new("RGBA", (size, size), (0, 0, 0, 0))
    hl_draw = ImageDraw.Draw(highlight)
    hl_draw.rounded_rectangle(
        (0, 0, size - 1, size - 1),
        radius, outline=(255, 255, 255, 40), width=3
    )
    tile.alpha_composite(highlight)

    canvas.alpha_composite(tile, (inset, inset))
    return canvas


def build_iconset(master):
    iconset_dir = tempfile.mkdtemp(prefix="noteai-icon-") + ".iconset"
    os.makedirs(iconset_dir)
    entries = [
        ("icon_16x16.png", 16),
        ("icon_16x16@2x.png", 32),
        ("icon_32x32.png", 32),
        ("icon_32x32@2x.png", 64),
        ("icon_128x128.png", 128),
        ("icon_128x128@2x.png", 256),
        ("icon_256x256.png", 256),
        ("icon_256x256@2x.png", 512),
        ("icon_512x512.png", 512),
        ("icon_512x512@2x.png", 1024),
    ]
    for name, px in entries:
        master.resize((px, px), Image.LANCZOS).save(os.path.join(iconset_dir, name))
    return iconset_dir


def main():
    master = build_master()
    master.save(PNG_PATH)
    iconset_dir = build_iconset(master)
    try:
        subprocess.run(
            ["iconutil", "-c", "icns", iconset_dir, "-o", ICNS_PATH],
            check=True,
        )
    finally:
        shutil.rmtree(iconset_dir, ignore_errors=True)

    windows_master = build_master(WINDOWS_INSET)
    windows_master.resize((256, 256), Image.LANCZOS).save(
        ICO_PATH,
        sizes=[(16, 16), (24, 24), (32, 32), (48, 48), (64, 64), (128, 128), (256, 256)],
    )

    print(f"generated {ICNS_PATH}")
    print(f"generated {ICO_PATH}")
    print(f"generated {PNG_PATH}")


if __name__ == "__main__":
    main()