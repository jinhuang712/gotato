#!/usr/bin/env python3
"""Fetch the monochrome logos of the catalog's providers for Gotato Desktop.

Reads the provider IDs of models/catalog/snapshot.json.gz, fetches each
provider's logo from https://models.dev/logos, keeps the ones MyGo can
draw, paints their black in currentColor so a logo takes the color of the
text around it in the light and the dark theme, drops a regional or plan
variant whose logo is the same as its shorter prefix, and writes the rest
to apps/desktop/window/logos/<id>.svg. Prints one summary line.

Usage: scripts/desktop-logos.py [--catalog PATH] [--out DIR] [--base-url URL]
"""

import argparse
import concurrent.futures
import gzip
import json
import pathlib
import re
import sys
import urllib.error
import urllib.request
import xml.etree.ElementTree as ET

ROOT = pathlib.Path(__file__).resolve().parent.parent
MAX_BYTES = 16384
WORKERS = 12
TIMEOUT_SECONDS = 10
HTTP_OK = 200
# [WORKAROUND] models.dev answers 403 to Python's default User-Agent.
USER_AGENT = "gotato-desktop-logos"

# Elements MyGo does not draw, or that a logo has no business holding.
UNSAFE_TAGS = frozenset(
    {"image", "foreignObject", "script", "text", "pattern", "filter", "video", "iframe"}
)
UNSAFE_TEXT = re.compile(
    r"data:image|<!ENTITY|xlink:href\s*=\s*[\"']https?:", re.IGNORECASE
)

BLACK = re.compile(
    r"^(#000|#000000|#000000ff|black|rgb\(\s*0\s*,\s*0\s*,\s*0\s*\))$", re.IGNORECASE
)
NEUTRAL = frozenset(
    {"none", "currentcolor", "inherit", "transparent", "white", "black", "gray", "grey"}
)
HEX = re.compile(r"^#([0-9a-f]{3}|[0-9a-f]{4}|[0-9a-f]{6}|[0-9a-f]{8})$", re.IGNORECASE)
RGB = re.compile(
    r"^rgba?\(\s*(\d+)\s*,\s*(\d+)\s*,\s*(\d+)\s*(,[^)]*)?\)$", re.IGNORECASE
)
URL_PAINT = re.compile(r"^url\(", re.IGNORECASE)
ATTR_PAINT = re.compile(r'\b(fill|stroke|stop-color|color)\s*=\s*"([^"]*)"')
STYLE_PAINT = re.compile(r"\b(fill|stroke|stop-color|color)\s*:\s*([^;\"'}]+)")


def local(tag):
    """Return the name of an XML tag without its namespace."""
    return tag.rsplit("}", 1)[-1]


def provider_ids(catalog):
    """Return the sorted provider IDs of a gzipped catalog snapshot."""
    with gzip.open(catalog, "rt", encoding="utf-8") as f:
        data = json.load(f)
    return sorted(data["providers"].keys())


def fetch(url):
    """Fetch a URL, retrying once on a transient error; return bytes or None."""
    for attempt in range(2):
        try:
            req = urllib.request.Request(url, headers={"User-Agent": USER_AGENT})
            with urllib.request.urlopen(req, timeout=TIMEOUT_SECONDS) as resp:
                if resp.status != HTTP_OK:
                    return None
                return resp.read(MAX_BYTES + 1)
        except urllib.error.HTTPError:
            return None
        except (urllib.error.URLError, TimeoutError):
            if attempt == 1:
                return None
    return None


def gray(value):
    """Report whether a color value is a shade of gray or no color at all."""
    v = value.strip().lower()
    if v in NEUTRAL or v == "":
        return True
    m = HEX.match(v)
    if m:
        digits = m.group(1)
        if len(digits) in (3, 4):
            digits = "".join(c * 2 for c in digits[:3])
        r, g, b = digits[0:2], digits[2:4], digits[4:6]
        return r == g == b
    m = RGB.match(v)
    if m:
        return m.group(1) == m.group(2) == m.group(3)
    return False


def colors(text):
    """Return every paint value an SVG's attributes and style rules name."""
    found = [v for _, v in ATTR_PAINT.findall(text)]
    found += [v for _, v in STYLE_PAINT.findall(text)]
    return found


def monochrome(text):
    """Report whether an SVG paints with gray and no gradient or pattern only."""
    return all(gray(c) and not URL_PAINT.match(c.strip()) for c in colors(text))


def rejection(data, fallback):
    """Return why an SVG cannot be kept, or None when it can."""
    if not data:
        return "empty"
    if len(data) > MAX_BYTES:
        return "too large"
    if data.strip() == fallback:
        return "default logo"
    text = data.decode("utf-8", errors="replace")
    if UNSAFE_TEXT.search(text):
        return "embedded data or external reference"
    try:
        root = ET.fromstring(data)
    except ET.ParseError:
        return "invalid XML"
    if local(root.tag) != "svg":
        return "not an SVG"
    for el in root.iter():
        if local(el.tag) in UNSAFE_TAGS:
            return f"unsupported <{local(el.tag)}>"
    return None


def paint_current(text):
    """Replace pure black paint in attributes and style rules with currentColor."""

    def attr(m):
        return (
            f'{m.group(1)}="currentColor"'
            if BLACK.match(m.group(2).strip())
            else m.group(0)
        )

    def style(m):
        return (
            f"{m.group(1)}:currentColor"
            if BLACK.match(m.group(2).strip())
            else m.group(0)
        )

    return STYLE_PAINT.sub(style, ATTR_PAINT.sub(attr, text))


def root_fill(text):
    """Give a root <svg> with no fill of its own fill="currentColor".

    SVG fills a shape black when nothing says otherwise; this makes the
    inherited default the color of the text around the logo instead.
    """
    m = re.search(r"<svg\b[^>]*>", text)
    if not m or re.search(r"\sfill\s*=", m.group(0)):
        return text
    tag = m.group(0)
    new = tag[:4] + ' fill="currentColor"' + tag[4:]
    return text[: m.start()] + new + text[m.end() :]


def normalize(data):
    """Return an SVG as text, its black painted currentColor when monochrome."""
    text = data.decode("utf-8").strip()
    # [IMPORTANT] black inside a <mask> hides; painting it currentColor would show it in the dark theme.
    if monochrome(text) and "<mask" not in text:
        text = root_fill(paint_current(text))
    return text + "\n"


def prefix_duplicates(kept):
    """Return the IDs whose logo equals that of their longest kept prefix."""
    dup = set()
    for pid in sorted(kept):
        parts = pid.split("-")
        for n in range(len(parts) - 1, 0, -1):
            prefix = "-".join(parts[:n])
            if prefix in kept:
                if kept[prefix] == kept[pid]:
                    dup.add(pid)
                break
    return dup


def collect(ids, fetcher, base_url, fallback):
    """Fetch every provider's logo and return the kept ones, normalized."""
    kept = {}
    with concurrent.futures.ThreadPoolExecutor(max_workers=WORKERS) as pool:
        futures = {pool.submit(fetcher, f"{base_url}/{pid}.svg"): pid for pid in ids}
        for fut in concurrent.futures.as_completed(futures):
            data = fut.result()
            if rejection(data, fallback) is None:
                kept[futures[fut]] = normalize(data)
    return kept


def write_logos(kept, out):
    """Write the kept logos to out, remove stale ones, and return total bytes."""
    out.mkdir(parents=True, exist_ok=True)
    for stale in out.glob("*.svg"):
        if stale.stem not in kept:
            stale.unlink()
    total = 0
    for pid, text in sorted(kept.items()):
        raw = text.encode("utf-8")
        (out / (f"{pid}.svg")).write_bytes(raw)
        total += len(raw)
    return total


def sync_logos(ids, out, fetcher, base_url):
    """Fetch, filter, normalize and write the logos; return (kept, total bytes)."""
    fallback = fetcher(f"{base_url}/default.svg")
    if not fallback:
        raise RuntimeError(f"cannot fetch {base_url}/default.svg")
    kept = collect(ids, fetcher, base_url, fallback.strip())
    for pid in prefix_duplicates(kept):
        del kept[pid]
    return len(kept), write_logos(kept, out)


def main(argv=None):
    """Run the command line."""
    ap = argparse.ArgumentParser(description=(__doc__ or "").splitlines()[0])
    ap.add_argument(
        "--catalog", type=pathlib.Path, default=ROOT / "models/catalog/snapshot.json.gz"
    )
    ap.add_argument(
        "--out", type=pathlib.Path, default=ROOT / "apps/desktop/window/logos"
    )
    ap.add_argument("--base-url", default="https://models.dev/logos")
    args = ap.parse_args(argv)
    ids = provider_ids(args.catalog)
    try:
        count, total = sync_logos(ids, args.out, fetch, args.base_url.rstrip("/"))
    except RuntimeError as err:
        sys.stderr.write(f"desktop-logos: {err}\n")
        return 1
    sys.stdout.write(
        f"kept {count} logos of {len(ids)} providers, {total} bytes ({total / 1024:.1f} KiB)\n"
    )
    return 0


if __name__ == "__main__":
    sys.exit(main())
