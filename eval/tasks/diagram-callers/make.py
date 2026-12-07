"""Draws files/services.png, the diagram of services this task hands the Agent.

A 3200 by 2000 diagram: 12 boxes in 4 columns and 3 rows, and 14 arrows, each
with its protocol beside it in 14-pixel print. 3 arrows point at billing and 2
leave it, so the answer needs each arrow followed to its head and its small
label read, across the 2 parts view sends such an image in.
Run it again only to change the diagram: uv run --no-project --with pillow python make.py
"""
import math
import os

from PIL import Image, ImageDraw, ImageFont

HERE = os.path.dirname(os.path.abspath(__file__))
GRID = [["gateway", "auth", "catalog", "search"], ["cart", "billing", "ledger", "mailer"], ["orders", "reports", "shipping", "audit"]]
ARROWS = [("gateway", "auth", "HTTP"), ("gateway", "cart", "HTTP"), ("auth", "catalog", "gRPC"), ("catalog", "search", "gRPC"),
          ("cart", "billing", "gRPC"), ("orders", "billing", "queue"), ("reports", "billing", "HTTP"), ("billing", "ledger", "gRPC"),
          ("billing", "auth", "HTTP"), ("ledger", "mailer", "queue"), ("shipping", "ledger", "HTTP"), ("mailer", "audit", "queue"),
          ("orders", "reports", "HTTP"), ("shipping", "audit", "gRPC")]
W, H, BOX_W, BOX_H = 3200, 2000, 520, 200
CENTER = {name: (460 + c * 760, 380 + r * 620) for r, row in enumerate(GRID) for c, name in enumerate(row)}

img = Image.new("RGB", (W, H), (252, 252, 250))
d = ImageDraw.Draw(img)
d.text((200, 70), "Services and what each calls", font=ImageFont.load_default(size=56), fill=(30, 30, 30))


def edge(a, b):
    """The point where the line from the center a toward b leaves a's box."""
    dx, dy = b[0] - a[0], b[1] - a[1]
    scale = min(BOX_W / 2 / abs(dx) if dx else math.inf, BOX_H / 2 / abs(dy) if dy else math.inf)
    return a[0] + dx * scale, a[1] + dy * scale


small = ImageFont.load_default(size=14)
for source, target, protocol in ARROWS:
    start, end = edge(CENTER[source], CENTER[target]), edge(CENTER[target], CENTER[source])
    d.line((start, end), fill=(70, 70, 70), width=4)
    angle = math.atan2(end[1] - start[1], end[0] - start[0])
    head = [end] + [(end[0] - 30 * math.cos(angle + turn), end[1] - 30 * math.sin(angle + turn)) for turn in (0.4, -0.4)]
    d.polygon(head, fill=(70, 70, 70))
    mid = ((start[0] + end[0]) / 2, (start[1] + end[1]) / 2)
    at = (mid[0] + 14 * math.sin(angle) + 6, mid[1] - 14 * math.cos(angle) - 22)
    d.rectangle((at[0] - 4, at[1] - 2, at[0] + 44, at[1] + 18), fill=(252, 252, 250))
    d.text(at, protocol, font=small, fill=(40, 40, 40))
name_font = ImageFont.load_default(size=44)
for name, (x, y) in CENTER.items():
    d.rounded_rectangle((x - BOX_W // 2, y - BOX_H // 2, x + BOX_W // 2, y + BOX_H // 2), radius=18, fill=(232, 238, 247), outline=(70, 90, 130), width=4)
    d.text((x - d.textlength(name, font=name_font) / 2, y - 28), name, font=name_font, fill=(25, 35, 60))
os.makedirs(os.path.join(HERE, "files"), exist_ok=True)
img.save(os.path.join(HERE, "files", "services.png"), optimize=True)
