"""Draws files/sheet.png, the screenshot of a wide sheet this task hands the Agent.

A 9000 by 1720 sheet: 24 rows of cities and 36 columns of months, a number of
4 digits in each cell, in 18-pixel print. A cell lies up to 8,600 pixels from
the name of its row, and the sheet takes more parts than view sends in one
call, so the answer needs a place found in two directions. check.sh holds the
two cells the task asks for, Lisbon in 2026-09 and Osaka in 2024-02.
Run it again only to change the sheet: uv run --no-project --with pillow python make.py
"""
import os
import random

from PIL import Image, ImageDraw, ImageFont

HERE = os.path.dirname(os.path.abspath(__file__))
CITIES = ["Accra", "Bergen", "Cusco", "Dakar", "Erbil", "Fargo", "Galway", "Hanoi", "Izmir", "Jaipur", "Kyoto", "Lisbon",
          "Malmo", "Nantes", "Osaka", "Porto", "Quito", "Riga", "Split", "Turin", "Udine", "Varna", "Wuhan", "Zagreb"]
MONTHS = ["%d-%02d" % (year, month) for year in (2024, 2025, 2026) for month in range(1, 13)]
LEFT, TOP, NAME, CELL, ROW = 30, 40, 300, 240, 64
W, H = LEFT * 2 + NAME + CELL * len(MONTHS), 1720

rng = random.Random(23)
font = ImageFont.load_default(size=18)
img = Image.new("RGB", (W, H), (255, 255, 255))
d = ImageDraw.Draw(img)
d.rectangle((LEFT, TOP, W - LEFT, TOP + ROW), fill=(238, 240, 243))
d.text((LEFT + 16, TOP + 22), "Units shipped", font=font, fill=(40, 40, 40))
for c, month in enumerate(MONTHS):
    d.text((LEFT + NAME + c * CELL + 16, TOP + 22), month, font=font, fill=(40, 40, 40))
for r, city in enumerate(CITIES):
    y = TOP + ROW * (r + 1)
    d.text((LEFT + 16, y + 22), city, font=font, fill=(30, 30, 30))
    for c, month in enumerate(MONTHS):
        d.text((LEFT + NAME + c * CELL + 16, y + 22), str(rng.randint(1000, 9999)), font=font, fill=(60, 60, 60))
for r in range(len(CITIES) + 2):
    d.line((LEFT, TOP + ROW * r, W - LEFT, TOP + ROW * r), fill=(214, 218, 224), width=1)
for x in [LEFT, LEFT + NAME] + [LEFT + NAME + CELL * (c + 1) for c in range(len(MONTHS))]:
    d.line((x, TOP, x, TOP + ROW * (len(CITIES) + 1)), fill=(214, 218, 224), width=1)
os.makedirs(os.path.join(HERE, "files"), exist_ok=True)
img.save(os.path.join(HERE, "files", "sheet.png"), optimize=True)
