"""Draws files/chart.png, the line chart this task hands the Agent.

A 2400 by 1400 chart of 3 lines over 12 months, named in a legend alone, with
the number of each point printed beside it in 13-pixel print. The Web line
comes within 9 of the Store line in July and passes it in August, so the
answer needs the legend, the lines and the small numbers read together.
Run it again only to change the chart: uv run --no-project --with pillow python make.py
"""
import os

from PIL import Image, ImageDraw, ImageFont

HERE = os.path.dirname(os.path.abspath(__file__))
MONTHS = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"]
SERIES = [
    ("Store", (196, 78, 82), [420, 410, 400, 395, 380, 372, 360, 355, 340, 338, 330, 325]),
    ("Web", (76, 114, 176), [210, 230, 250, 275, 300, 330, 351, 372, 390, 402, 410, 430]),
    ("Phone", (85, 168, 104), [150, 162, 158, 149, 171, 166, 180, 174, 169, 190, 185, 178]),
]
W, H = 2400, 1400
LEFT, RIGHT, TOP, BOTTOM, MOST = 180, 2300, 160, 1240, 500

img = Image.new("RGB", (W, H), (255, 255, 255))
d = ImageDraw.Draw(img)
axis = ImageFont.load_default(size=26)
d.text((LEFT, 50), "Orders by channel, 2026", font=ImageFont.load_default(size=48), fill=(30, 30, 30))


def place(i, value):
    """The pixel of a value in month i."""
    return LEFT + 80 + i * (RIGHT - LEFT - 160) // 11, BOTTOM - value * (BOTTOM - TOP) // MOST


for tick in range(0, MOST + 1, 100):
    y = place(0, tick)[1]
    d.line((LEFT, y, RIGHT, y), fill=(228, 228, 228), width=2)
    d.text((LEFT - 70, y - 14), str(tick), font=axis, fill=(90, 90, 90))
for i, month in enumerate(MONTHS):
    d.text((place(i, 0)[0] - 22, BOTTOM + 24), month, font=axis, fill=(90, 90, 90))
small = ImageFont.load_default(size=13)
for name, color, values in SERIES:
    points = [place(i, v) for i, v in enumerate(values)]
    d.line(points, fill=color, width=5)
    for i, ((x, y), v) in enumerate(zip(points, values)):
        d.ellipse((x - 8, y - 8, x + 8, y + 8), fill=color)
        # Where the Store and Web lines meet, the lower one's number goes under its point, so the two stay apart.
        other = {"Store": SERIES[1][2], "Web": SERIES[0][2]}.get(name)
        under = other is not None and v < other[i]
        d.text((x - 10, y + 14 if under else y - 30), str(v), font=small, fill=(50, 50, 50))
for i, (name, color, _) in enumerate(SERIES):
    y = 40 + i * 40
    d.rectangle((1980, y, 2020, y + 20), fill=color)
    d.text((2036, y - 5), name, font=axis, fill=(40, 40, 40))
os.makedirs(os.path.join(HERE, "files"), exist_ok=True)
img.save(os.path.join(HERE, "files", "chart.png"), optimize=True)
