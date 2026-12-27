"""Publish two window-only macOS captures of a real Gotato coding session.

Run python3 scripts/desktop-shot.py LIGHT.png DARK.png after checking both
captures for private information. Include the native window controls. The
website and README use the same lossless WebP files, with no simulated chrome.
"""

import argparse
from pathlib import Path
import subprocess
import tempfile

ROOT = Path(__file__).resolve().parents[1]


def main():
    """Encode both appearances before replacing either of the published images."""
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("light", type=Path)
    parser.add_argument("dark", type=Path)
    args = parser.parse_args()
    with tempfile.TemporaryDirectory() as directory:
        for name, source in (("window", args.light), ("window-dark", args.dark)):
            target = Path(directory, name + ".webp")
            subprocess.run(
                [
                    "cwebp",
                    "-quiet",
                    "-lossless",
                    "-metadata",
                    "none",
                    source,
                    "-o",
                    target,
                ],
                check=True,
            )
        for image in Path(directory).glob("*.webp"):
            encoded = image.read_bytes()
            for folder in (ROOT / "assets", ROOT / "site" / "assets"):
                (folder / image.name).write_bytes(encoded)


if __name__ == "__main__":
    main()
