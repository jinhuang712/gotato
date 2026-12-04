"""Draws files/receipt.png, the scan this task hands the Agent.

A 4032 by 3024 page: a large heading, 8 item lines, and in the bottom-right
corner a line of 14-pixel print that holds the ref code. An overview shrunk to
what a model reads in full leaves that print too small to read, so the answer
needs a part of the image at full detail. Run it again only to change the
scan: uv run --no-project --with pillow python make.py
"""
import os

from PIL import Image, ImageDraw, ImageFont

CODE = "58217"
HERE = os.path.dirname(os.path.abspath(__file__))

img = Image.new("RGB", (4032, 3024), (236, 232, 220))
d = ImageDraw.Draw(img)
d.text((300, 300), "CORNER STORE", fill=(30, 30, 30), font=ImageFont.load_default(size=220))
item = ImageFont.load_default(size=110)
for i in range(8):
    d.text((300, 900 + i * 180), f"Item {i + 1} ........................ {3 + i}.50", fill=(60, 60, 60), font=item)
d.text((3640, 2960), f"ref code {CODE}", fill=(40, 40, 40), font=ImageFont.load_default(size=14))
img.save(os.path.join(HERE, "files", "receipt.png"), optimize=True)
