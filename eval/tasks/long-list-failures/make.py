"""Draws files/page.png, the long screenshot this task hands the Agent.

A 1290 by 8000 page: a heading and 120 rows, each a row number, the code of a
check and OK or FAIL, in 15-pixel print; 5 rows say FAIL. Shrunk to what a
model reads in full, no row can be read, so the answer needs every part of the
page at full detail. check.sh holds the codes of the FAIL rows.
Run it again only to change the page: uv run --no-project --with pillow python make.py
"""
import os
import random

from PIL import Image, ImageDraw, ImageFont

HERE = os.path.dirname(os.path.abspath(__file__))
ALPHABET = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
W, H, ROWS = 1290, 8000, 120

rng = random.Random(11)
row = ImageFont.load_default(size=15)
img = Image.new("RGB", (W, H), (250, 250, 248))
d = ImageDraw.Draw(img)
d.text((60, 50), "Nightly checks", font=ImageFont.load_default(size=44), fill=(30, 30, 30))
fails = sorted(rng.sample(range(ROWS), 5))
step = (H - 260) // ROWS
for i in range(ROWS):
    y = 200 + i * step
    code = "".join(rng.choice(ALPHABET) for _ in range(4)) + "-" + "".join(rng.choice(ALPHABET) for _ in range(4))
    d.text((60, y), "%03d" % (i + 1), font=row, fill=(90, 90, 90))
    d.text((180, y), "check " + code, font=row, fill=(40, 40, 40))
    d.text((1100, y), "FAIL" if i in fails else "OK", font=row, fill=(40, 40, 40))
    d.line((60, y + 34, W - 60, y + 34), fill=(225, 225, 220), width=1)
os.makedirs(os.path.join(HERE, "files"), exist_ok=True)
img.save(os.path.join(HERE, "files", "page.png"), optimize=True)
