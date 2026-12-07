"""Draws files/invoice.jpg, the photo of a page this task hands the Agent.

An invoice of 2600 by 3500 pixels lies 2 degrees askew on a dark desk, under
uneven light and with the grain of a camera, and the file is stored sideways,
4000 by 3000 pixels, with the EXIF orientation that turns it upright, as a
phone held upright stores a photo. The answer needs the photo turned, and
print read through the grain. It is drawn, not taken with a camera.
Run it again only to change the photo: uv run --no-project --with pillow python make.py
"""
import os
import random

from PIL import Image, ImageChops, ImageDraw, ImageFilter, ImageFont

HERE = os.path.dirname(os.path.abspath(__file__))
NUMBER, TOTAL = "INV-48213", "1,284.60"
ITEMS = [("Copper pipe 22 mm, 3 m", "6", "312.00"), ("Elbow fitting 22 mm", "24", "86.40"), ("Ball valve 3/4 in", "8", "219.20"),
         ("Pipe insulation, 10 m", "5", "147.50"), ("Solder wire, 250 g", "4", "63.60"), ("Delivery", "1", "45.00"),
         ("Labor, 2 fitters", "5 h", "410.90")]

page = Image.new("RGB", (2600, 3500), (247, 244, 236))
d = ImageDraw.Draw(page)
d.text((180, 200), "NORTHWIND SUPPLY", font=ImageFont.load_default(size=150), fill=(28, 28, 28))
d.text((180, 420), "12 Harbor Road, Dock 4", font=ImageFont.load_default(size=56), fill=(70, 70, 70))
d.text((180, 640), "Invoice no. " + NUMBER, font=ImageFont.load_default(size=60), fill=(30, 30, 30))
d.text((1500, 640), "Date 2026-11-18", font=ImageFont.load_default(size=60), fill=(30, 30, 30))
line = ImageFont.load_default(size=56)
d.line((180, 860, 2420, 860), fill=(120, 120, 120), width=4)
for i, (what, count, amount) in enumerate(ITEMS):
    y = 920 + i * 150
    d.text((180, y), what, font=line, fill=(50, 50, 50))
    d.text((1560, y), count, font=line, fill=(50, 50, 50))
    d.text((2060, y), amount, font=line, fill=(50, 50, 50))
d.line((180, 2020, 2420, 2020), fill=(120, 120, 120), width=4)
d.text((180, 2090), "Total due", font=ImageFont.load_default(size=70), fill=(28, 28, 28))
d.text((2000, 2090), TOTAL, font=ImageFont.load_default(size=70), fill=(28, 28, 28))
d.text((180, 3200), "Payable within 30 days. Thank you.", font=ImageFont.load_default(size=48), fill=(90, 90, 90))

desk = Image.new("RGB", (3000, 4000), (44, 38, 33))
turned = page.rotate(2, expand=True, resample=Image.Resampling.BICUBIC, fillcolor=(44, 38, 33))
desk.paste(turned, ((3000 - turned.width) // 2, (4000 - turned.height) // 2))
# Uneven light: darker toward the bottom-right corner.
shade = Image.linear_gradient("L").resize((8000, 8000)).rotate(-35, resample=Image.Resampling.BICUBIC)
shade = shade.crop((2500, 2000, 5500, 6000)).point(lambda v: 255 - v // 3)
desk = ImageChops.multiply(desk, Image.merge("RGB", (shade, shade, shade)))
# The grain of a camera, the same on every run.
grain = Image.frombytes("L", (3000, 4000), random.Random(7).randbytes(3000 * 4000))
desk = Image.blend(desk, Image.merge("RGB", (grain, grain, grain)), 0.08).filter(ImageFilter.GaussianBlur(1.2))
# Stored sideways, with the orientation that turns it upright: 6 is a quarter turn clockwise.
exif = Image.Exif()
exif[0x0112] = 6
os.makedirs(os.path.join(HERE, "files"), exist_ok=True)
desk.rotate(90, expand=True).save(os.path.join(HERE, "files", "invoice.jpg"), quality=85, exif=exif)
