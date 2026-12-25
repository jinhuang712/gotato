# /// script
# dependencies = ["pillow==12.0.0"]
# ///
"""Takes the picture of Gotato Desktop that the README and the site show.

The app draws its own window offscreen, in both appearances, with the sample
conversation of its tests, so no window opens. The picture gets the round
corners and the thin edge that macOS gives a window, and stands in assets/ and
in site/assets/, since the site serves its own folder alone.
Run it from the repository root with: uv run scripts/desktop-shot.py
"""

import os
import pathlib
import subprocess
import tempfile

from PIL import Image, ImageDraw

WIDTH = 2272  # twice the widest the site shows it
CORNER = 24
EDGE = 2
FINE = 4  # the edge is drawn this much larger, and then made smaller
SHOTS = {
    "window.webp": ("overview-light.png", (0, 0, 0, 46)),
    "window-dark.webp": ("overview-dark.png", (255, 255, 255, 62)),
}


def draw_windows(folder):
    """Let the window's own test draw it into folder."""
    command = ["go", "test", "-count=1", "-run", "^TestSnapshotOverview$", "./window"]
    env = os.environ | {"GOTATO_SNAPSHOT_DIR": folder}
    subprocess.run(command, cwd="apps/desktop", env=env, check=True)


def framed(shot, edge):
    """Round the corners of a window and draw its edge."""
    high = round(shot.height * WIDTH / shot.width)
    shot = shot.convert("RGBA").resize((WIDTH, high), Image.Resampling.LANCZOS)
    size = (WIDTH * FINE, high * FINE)
    whole, corner = (0, 0, size[0] - 1, size[1] - 1), CORNER * FINE
    mask = Image.new("L", size)
    ImageDraw.Draw(mask).rounded_rectangle(whole, corner, fill=255)
    line = Image.new("RGBA", size)
    ImageDraw.Draw(line).rounded_rectangle(
        whole, corner, outline=edge, width=EDGE * FINE
    )
    shot.alpha_composite(line.resize(shot.size, Image.Resampling.LANCZOS))
    shot.putalpha(mask.resize(shot.size, Image.Resampling.LANCZOS))
    return shot


def main():
    """Draw both appearances and save each where it is shown."""
    with tempfile.TemporaryDirectory() as folder:
        draw_windows(folder)
        for name, (source, edge) in SHOTS.items():
            picture = framed(Image.open(pathlib.Path(folder, source)), edge)
            for place in ("assets", "site/assets"):
                picture.save(pathlib.Path(place, name), lossless=True)


if __name__ == "__main__":
    main()
