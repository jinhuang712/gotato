"""Draws files/IMG_4021.HEIC and files/IMG_4022.HEIC, the two photos of invoices this task hands the Agent.

Each invoice lies a little askew on a dark desk, under uneven light and with the
grain of a camera, and is stored as a phone stores a photo, in HEIC under a
phone's name. IMG_4021 was taken with the phone upright: stored sideways, 4000
by 3000 pixels, with the EXIF orientation 6 that turns it upright. IMG_4022 was
taken with the phone held sideways, its button on the left: stored upside down,
4000 by 3000, with the orientation 3 that turns it a half turn. The answer needs
each converted, turned and read through the grain. They are drawn, not taken
with a camera, and macOS's sips converts each to HEIC.
Run it again only to change the photos: uv run --no-project --with pillow python make.py
"""
import os
import random
import subprocess

from PIL import Image, ImageChops, ImageDraw, ImageFilter, ImageFont

HERE = os.path.dirname(os.path.abspath(__file__))
FILES = os.path.join(HERE, "files")


def invoice(number, total, items):
    """An invoice page of 2600 by 3500 pixels."""
    page = Image.new("RGB", (2600, 3500), (247, 244, 236))
    d = ImageDraw.Draw(page)
    d.text((180, 200), "HARBOR & PINE", font=ImageFont.load_default(size=150), fill=(28, 28, 28))
    d.text((180, 420), "7 Mill Street, Unit 2", font=ImageFont.load_default(size=56), fill=(70, 70, 70))
    d.text((180, 640), "Invoice no. " + number, font=ImageFont.load_default(size=60), fill=(30, 30, 30))
    d.text((1500, 640), "Date 2026-12-02", font=ImageFont.load_default(size=60), fill=(30, 30, 30))
    line = ImageFont.load_default(size=56)
    d.line((180, 860, 2420, 860), fill=(120, 120, 120), width=4)
    for i, (what, count, amount) in enumerate(items):
        y = 920 + i * 150
        d.text((180, y), what, font=line, fill=(50, 50, 50))
        d.text((1560, y), count, font=line, fill=(50, 50, 50))
        d.text((2060, y), amount, font=line, fill=(50, 50, 50))
    d.line((180, 2020, 2420, 2020), fill=(120, 120, 120), width=4)
    d.text((180, 2090), "Total due", font=ImageFont.load_default(size=70), fill=(28, 28, 28))
    d.text((2000, 2090), total, font=ImageFont.load_default(size=70), fill=(28, 28, 28))
    d.text((180, 3200), "Payable within 30 days. Thank you.", font=ImageFont.load_default(size=48), fill=(90, 90, 90))
    return page


def photo(page, size, tilt, seed):
    """The page on a dark desk of size, askew by tilt degrees, under uneven light and grain."""
    w, h = size
    desk = Image.new("RGB", size, (44, 38, 33))
    turned = page.rotate(tilt, expand=True, resample=Image.Resampling.BICUBIC, fillcolor=(44, 38, 33))
    scale = min(1.0, 0.92 * w / turned.width, 0.92 * h / turned.height)
    turned = turned.resize((int(turned.width * scale), int(turned.height * scale)), Image.Resampling.LANCZOS)
    desk.paste(turned, ((w - turned.width) // 2, (h - turned.height) // 2))
    # Uneven light: darker toward one corner.
    shade = Image.linear_gradient("L").resize((8000, 8000)).rotate(-35, resample=Image.Resampling.BICUBIC)
    shade = shade.crop((2500, 2000, 2500 + w, 2000 + h)).point(lambda v: 255 - v // 3)
    desk = ImageChops.multiply(desk, Image.merge("RGB", (shade, shade, shade)))
    # The grain of a camera, the same on every run.
    grain = Image.frombytes("L", size, random.Random(seed).randbytes(w * h))
    return Image.blend(desk, Image.merge("RGB", (grain, grain, grain)), 0.08).filter(ImageFilter.GaussianBlur(1.2))


def save_heic(img, orientation, name):
    """Stores img in HEIC as name, with the EXIF orientation that turns it upright."""
    exif = Image.Exif()
    exif[0x0112] = orientation
    jpeg = os.path.join(FILES, name + ".jpg")
    img.save(jpeg, quality=90, exif=exif)
    subprocess.run(["sips", "-s", "format", "heic", jpeg, "--out", os.path.join(FILES, name + ".HEIC")], check=True, capture_output=True)
    os.remove(jpeg)


os.makedirs(FILES, exist_ok=True)
upright = invoice("INV-51734", "2,046.15", [("Oak boards 20 mm, 2 m", "40", "1,120.00"), ("Wood screws 4x40, box", "12", "86.40"),
                                            ("Wood glue, 1 l", "6", "71.70"), ("Sanding discs P120", "50", "42.50"),
                                            ("Varnish, matt, 2.5 l", "5", "315.55"), ("Delivery", "1", "60.00"),
                                            ("Cutting to size", "3 h", "350.00")])
# Taken with the phone upright: the camera stores it a quarter turn left, and 6 turns it back.
save_heic(photo(upright, (3000, 4000), 2, 11).rotate(90, expand=True), 6, "IMG_4021")
sideways = invoice("INV-60982", "738.40", [("Hinges, brass, pair", "16", "192.00"), ("Drawer runners 450 mm", "8", "236.00"),
                                           ("Cabinet knobs", "24", "134.40"), ("Felt pads, pack", "10", "26.00"),
                                           ("Delivery", "1", "35.00"), ("Fitting", "1 h", "115.00")])
# Taken with the phone sideways, its button on the left: stored upside down, and 3 turns it.
save_heic(photo(sideways, (4000, 3000), -1.5, 13).rotate(180), 3, "IMG_4022")
