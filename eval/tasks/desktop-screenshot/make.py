"""Draws files/Screenshot 2026-12-12 at 14.32.08.png, the screenshot of a desktop this task hands the Agent.

A Retina desktop of 2880 by 1800 pixels, named as macOS names a screenshot,
spaces and all: a menu bar, an editor that shows a gateway's settings with its
port 8080, a terminal where one test of three fails because port 9090 is in
use, and a Dock. The text is 24 pixels high, as 12 points are on a Retina
screen, so a model that sees the whole desktop scaled down reads it small. It
is drawn with the fonts of macOS, not taken with screencapture.
Run it again only to change the screenshot: uv run --no-project --with pillow python make.py
"""
import os

from PIL import Image, ImageDraw, ImageFont

HERE = os.path.dirname(os.path.abspath(__file__))
SANS = "/System/Library/Fonts/SFNS.ttf"
MONO = "/System/Library/Fonts/Menlo.ttc"
W, H = 2880, 1800
MONO_24 = ImageFont.truetype(MONO, 24)

EDITOR = ["# gateway.yaml", "listen:", "  host: 127.0.0.1", "  port: 8080", "upstreams:", "  - name: billing",
          "    url: http://10.0.4.12:7001", "  - name: search", "    url: http://10.0.4.19:7002", "timeouts:",
          "  read: 15s", "  write: 15s", "drain: 30s"]
TERMINAL = ["$ go test ./gateway/...", "=== RUN   TestGatewayStarts", "--- PASS: TestGatewayStarts (0.02s)",
            "=== RUN   TestGatewayRestart",
            "    restart_test.go:41: listen tcp 127.0.0.1:9090: bind: address already in use",
            "--- FAIL: TestGatewayRestart (0.31s)", "=== RUN   TestGatewayDrains", "--- PASS: TestGatewayDrains (0.12s)",
            "FAIL", "FAIL    example.com/gateway    0.512s", "$ "]


def window(d, box, title, lines, colors):
    """A window with its title bar, its three buttons and its lines of text, in its background and ink colors."""
    background, ink = colors
    x0, y0, x1, y1 = box
    d.rounded_rectangle((x0 + 6, y0 + 10, x1 + 6, y1 + 14), 22, fill=(0, 0, 0, 70))
    d.rounded_rectangle(box, 20, fill=background)
    d.rounded_rectangle((x0, y0, x1, y0 + 64), 20, fill=(236, 236, 236))
    d.rectangle((x0, y0 + 44, x1, y0 + 64), fill=(236, 236, 236))
    for i, color in enumerate(((255, 95, 87), (254, 188, 46), (40, 200, 64))):
        d.ellipse((x0 + 28 + i * 40, y0 + 20, x0 + 52 + i * 40, y0 + 44), fill=color)
    title_font = ImageFont.truetype(SANS, 26)
    d.text(((x0 + x1) // 2, y0 + 32), title, font=title_font, fill=(80, 80, 80), anchor="mm")
    for i, line in enumerate(lines):
        d.text((x0 + 36, y0 + 100 + i * 40), line, font=MONO_24, fill=ink)


desk = Image.new("RGB", (W, H))
d = ImageDraw.Draw(desk, "RGBA")
for y in range(H):  # A wallpaper of dusk blue to violet.
    t = y / H
    d.line((0, y, W, y), fill=(int(38 + 70 * t), int(62 + 20 * t), int(120 + 40 * t)))
d.rectangle((0, 0, W, 48), fill=(250, 250, 250, 210))
menu = ImageFont.truetype(SANS, 26)
d.text((60, 24), "Terminal", font=ImageFont.truetype(SANS, 26, index=0), fill=(20, 20, 20), anchor="lm")
for i, name in enumerate(("Shell", "Edit", "View", "Window", "Help")):
    d.text((210 + i * 110, 24), name, font=menu, fill=(20, 20, 20), anchor="lm")
d.text((W - 40, 24), "Sat Dec 12  14:32", font=menu, fill=(20, 20, 20), anchor="rm")
window(d, (120, 150, 1240, 1000), "gateway.yaml", EDITOR, ((255, 255, 255), (40, 40, 40)))
window(d, (1000, 560, 2700, 1260), "gateway — zsh — 120×30", TERMINAL, ((30, 30, 30), (225, 225, 225)))
d.rounded_rectangle((W // 2 - 520, H - 150, W // 2 + 520, H - 24), 36, fill=(255, 255, 255, 90))
dock = [(52, 120, 245), (240, 240, 240), (60, 60, 60), (255, 149, 0), (88, 86, 214), (52, 199, 89), (255, 59, 48), (142, 142, 147)]
for i, color in enumerate(dock):
    x = W // 2 - 480 + i * 124
    d.rounded_rectangle((x, H - 136, x + 100, H - 36), 24, fill=color)
os.makedirs(os.path.join(HERE, "files"), exist_ok=True)
desk.save(os.path.join(HERE, "files", "Screenshot 2026-12-12 at 14.32.08.png"))
