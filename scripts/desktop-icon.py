#!/usr/bin/env python3
"""Draw the grid G, README lockups, share card, app icon and Dock frames.

Run python3 scripts/desktop-icon.py on macOS with rsvg-convert and iconutil.
Coordinates are (row, column) on the 824-unit face of a 1024-unit icon.
"""

from __future__ import annotations

import argparse
import json
import math
import shutil
import subprocess
import tempfile
from html import escape
from pathlib import Path

from brand import slogans

ROOT = Path(__file__).resolve().parent.parent
ASSETS_DIR = ROOT / "assets"
SHARE_CARD = ROOT / "site" / "assets" / "social.png"
DESKTOP = ROOT / "apps" / "desktop"
DESKTOP_ASSETS_DIR = DESKTOP / "assets"
DOCK = DESKTOP / "cmd" / "gotato-desktop" / "dock"

TILE, CANVAS = 824, 1024
SCALE = CANVAS / TILE
CELL, RADIUS, PITCH, ORIGIN = 112, 28, 128, 100
# From the end of the crossbar, counterclockwise. Place 1 is the opening.
RIM = [
    (2, 4),
    (1, 4),
    (0, 3),
    (0, 2),
    (0, 1),
    (1, 0),
    (2, 0),
    (3, 0),
    (4, 1),
    (4, 2),
    (4, 3),
    (3, 4),
]
RING_CELLS = RIM[2:-1]
ANCHOR_CELLS = [(2, 3), RIM[0], RIM[-1]]
CURSOR_CELL = (2, 2)
BLUE = "#00add8"
TRAIL = (1, 0.55, 0.30, 0.12)
LIGHT = dict(
    top="#ffffff",
    bottom="#ededed",
    ring="#535353",
    anchor="#232323",
    cursor=BLUE,
    edge="#000000",
    edge_opacity=".085",
    wordmark="#1a1a1b",
)
DARK = dict(
    top="#323232",
    bottom="#202020",
    ring="#dadada",
    anchor="#fcfcfc",
    cursor=BLUE,
    edge="#ffffff",
    edge_opacity=".125",
    wordmark="#f4f4f4",
)


def cell_box(row: int, col: int) -> tuple[float, float, float, float, float]:
    """Returns (x, y, width, height, rx) for a cell on the 824x824 design tile."""
    return (ORIGIN + col * PITCH, ORIGIN + row * PITCH, CELL, CELL, RADIUS)


def srgb(hex_color: str) -> str:
    """Formats a 6-digit hex color as an Apple Icon Composer sRGB string."""
    r, g, b = (int(hex_color[i : i + 2], 16) / 255 for i in (1, 3, 5))
    return f"srgb:{r:.5f},{g:.5f},{b:.5f},1.00000"


def rect_tag(
    box: tuple[float, float, float, float, float],
    fill: str,
    scale: float = 1.0,
    *,
    attrs: str = "",
) -> str:
    """Formats an SVG <rect> tag for a geometry tuple scaled onto target coordinates."""
    x, y, w, h, rx = (v * scale for v in box)
    return f'<rect{attrs} x="{x:.2f}" y="{y:.2f}" width="{w:.2f}" height="{h:.2f}" rx="{rx:.2f}" fill="{fill}"/>'


def _layer_svg(boxes: list[tuple[float, float, float, float, float]]) -> str:
    body = "".join(rect_tag(b, "#000000", scale=SCALE) for b in boxes)
    return f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 {CANVAS} {CANVAS}">{body}</svg>\n'


def _color_layer(name: str, image: str, light_hex: str, dark_hex: str) -> dict:
    return {
        "name": name,
        "image-name": image,
        "glass": False,
        "fill-specializations": [
            {"value": {"solid": srgb(light_hex)}},
            {"appearance": "dark", "value": {"solid": srgb(dark_hex)}},
        ],
    }


def _bg_gradient(mode: dict[str, str]) -> dict:
    return {
        "linear-gradient": [srgb(mode["top"]), srgb(mode["bottom"])],
        "orientation": {"start": {"x": 0.5, "y": 0.0}, "stop": {"x": 0.5, "y": 1.0}},
    }


def _icon_composer_manifest() -> dict:
    return {
        "fill-specializations": [
            {"value": _bg_gradient(LIGHT)},
            {"appearance": "dark", "value": _bg_gradient(DARK)},
        ],
        "groups": [
            {
                "name": "Mark",
                "layers": [
                    _color_layer(
                        "Cursor", "cursor.svg", LIGHT["cursor"], DARK["cursor"]
                    ),
                    _color_layer(
                        "Anchor", "anchor.svg", LIGHT["anchor"], DARK["anchor"]
                    ),
                    _color_layer("Ring", "ring.svg", LIGHT["ring"], DARK["ring"]),
                ],
                "lighting": "combined",
                "specular": False,
                "shadow": {"kind": "none", "opacity": 0},
                "translucency": {"enabled": False, "value": 0},
            }
        ],
        "supported-platforms": {"squares": "shared"},
    }


def write_icon_composer_bundle() -> Path:
    """Writes apps/desktop/assets/AppIcon.icon with Light and Dark layers."""
    icon_dir = DESKTOP_ASSETS_DIR / "AppIcon.icon"
    assets = icon_dir / "Assets"
    assets.mkdir(parents=True, exist_ok=True)

    (assets / "ring.svg").write_text(
        _layer_svg([cell_box(r, c) for r, c in RING_CELLS])
    )
    (assets / "anchor.svg").write_text(
        _layer_svg([cell_box(r, c) for r, c in ANCHOR_CELLS])
    )
    (assets / "cursor.svg").write_text(_layer_svg([cell_box(*CURSOR_CELL)]))
    (icon_dir / "icon.json").write_text(
        json.dumps(_icon_composer_manifest(), indent=2) + "\n"
    )
    return icon_dir


def mix(a: str, b: str, strength: float) -> str:
    """Blend two sRGB colors by the fraction of b."""
    parts = (
        round(int(a[i : i + 2], 16) * (1 - strength) + int(b[i : i + 2], 16) * strength)
        for i in (1, 3, 5)
    )
    return "#" + "".join(f"{v:02x}" for v in parts)


def cells(mode: dict[str, str], head: int | None = None) -> dict[tuple[int, int], str]:
    """At rest the center is blue. In the Dock the opening leads the cursor."""
    if head is None:
        return {
            **dict.fromkeys(RING_CELLS, mode["ring"]),
            **dict.fromkeys(ANCHOR_CELLS, mode["anchor"]),
            CURSOR_CELL: BLUE,
        }
    frame = dict.fromkeys([CURSOR_CELL, ANCHOR_CELLS[0]], mode["anchor"])
    ground = "#f6f6f6" if mode == LIGHT else "#262626"
    for index, pos in enumerate(RIM):
        distance = (head - index) % len(RIM)
        if distance == len(RIM) - 1:
            continue
        ink = mode["anchor" if pos in ANCHOR_CELLS else "ring"]
        strength = TRAIL[distance] if distance < len(TRAIL) else 0
        frame[pos] = mix(mix(ground, ink, 0.6), BLUE, strength)
    return frame


def icon_tile_markup(mode: dict[str, str], head: int | None = None) -> str:
    """The same face goes inside the Dock, the fallback icon and the SVG."""
    face = (
        '<defs><linearGradient id="bg" x2="0" y2="1">'
        f'<stop stop-color="{mode["top"]}"/><stop offset="1" stop-color="{mode["bottom"]}"/>'
        "</linearGradient></defs>"
        '<rect x="2" y="2" width="820" height="820" rx="185" fill="url(#bg)" '
        f'stroke="{mode["edge"]}" stroke-opacity="{mode["edge_opacity"]}" stroke-width="4"/>'
    )
    if head is not None:
        row, col = RIM[head]
        face += (
            f'<defs><radialGradient id="glow"><stop stop-color="{BLUE}" stop-opacity=".37"/>'
            f'<stop offset=".53" stop-color="{BLUE}" stop-opacity=".115"/>'
            f'<stop offset="1" stop-color="{BLUE}" stop-opacity="0"/></radialGradient></defs>'
            f'<circle cx="{ORIGIN + CELL // 2 + col * PITCH}" cy="{ORIGIN + CELL // 2 + row * PITCH}" r="136" fill="url(#glow)"/>'
        )
    return face + "".join(
        rect_tag(cell_box(*pos), color) for pos, color in cells(mode, head).items()
    )


def arcs(mode: dict[str, str]) -> str:
    """Two opposite arcs travel around a fixed blue center, as in the sidebar."""
    gray, ink = ("#c7c7c7", "#1b1b1b") if mode == LIGHT else ("#535353", "#fcfcfc")
    # Sample the same two-lobed wave as the window. No script or external fonts.
    stops = "".join(
        f"{n * 100 / 24:.3f}%{{fill:{mix(gray, ink, ((1 + math.cos(math.tau * n / 24)) / 2) ** 1.65)}}}"
        for n in range(25)
    )
    animation = (
        "<style>@media (prefers-reduced-motion:no-preference){"
        f"@keyframes arc{{{stops}}}"
        ".arc{animation:arc 1.5s linear infinite}}</style>"
    )
    dots = []
    for index, pos in enumerate(RIM):
        if index == 1:
            continue
        color = mode["anchor" if pos in ANCHOR_CELLS else "ring"]
        delay = (index % 6 - 6) * 0.25
        attrs = f' class="arc" style="animation-delay:{delay}s"'
        dots.append(rect_tag(cell_box(*pos), color, attrs=attrs))
    dots += [
        rect_tag(cell_box(2, 3), mode["ring"]),
        rect_tag(cell_box(*CURSOR_CELL), BLUE),
    ]
    return animation + "".join(dots)


def logo(mode: dict[str, str], *, still: bool = False) -> str:
    """Put the mark and the word on a single baseline."""
    dots = (
        "".join(rect_tag(cell_box(*pos), color) for pos, color in cells(mode).items())
        if still
        else arcs(mode)
    )
    # From the round cap of the t to the foot of the o, including the stroke.
    letter_height = 28 + 16 + 9.5
    grid_scale = letter_height / (4 * PITCH + CELL)
    return (
        '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 333 92.5" width="360" height="100" role="img" aria-label="gotato">'
        + f'<g transform="translate(4.5 10.5) scale({grid_scale}) translate(-100 -100)">'
        + dots
        + "</g>"
        f'<g transform="translate(78.5 43.25)" fill="none" stroke="{mode["wordmark"]}" stroke-width="9.5" stroke-linecap="round" stroke-linejoin="round">'
        '<circle cx="16" cy="0" r="16"/><path d="M32-16V16C32 33 18 39 3 31"/>'
        '<circle cx="64" cy="0" r="16"/>'
        '<path d="M98-28V5Q98 18 110 15M90-15H109"/>'
        '<circle cx="137" cy="0" r="16"/><path d="M153-16V16"/>'
        '<path d="M173-28V5Q173 18 185 15M165-15H184"/>'
        '<circle cx="211" cy="0" r="16"/></g>'
        f'<circle cx="322.5" cy="57" r="7" fill="{BLUE}"/></svg>\n'
    )


def write_brand_svgs() -> list[Path]:
    """Write the icon, monochrome mark and animated and still README lockups."""
    ASSETS_DIR.mkdir(exist_ok=True)
    written = []
    for mode, suffix in ((LIGHT, ""), (DARK, "-dark")):
        icon = ASSETS_DIR / f"gotato-icon{suffix}.svg"
        icon.write_text(
            f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 {TILE} {TILE}">{icon_tile_markup(mode)}</svg>\n'
        )
        written.append(icon)
        # Embedded images may not inherit the reader's motion preference.
        for variant in ("", "-still"):
            hero = ASSETS_DIR / f"gotato-logo{suffix}{variant}.svg"
            hero.write_text(logo(mode, still=bool(variant)))
            written.append(hero)
    mark = ASSETS_DIR / "gotato-mark.svg"
    shapes = "".join(rect_tag(cell_box(*pos), "currentColor") for pos in cells(LIGHT))
    mark.write_text(
        f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="92 92 640 640">{shapes}</svg>\n'
    )
    return [*written, mark]


def macos_canvas_svg(mode: dict[str, str], head: int | None = None) -> str:
    """Inset both idle and running artwork by the macOS icon margin."""
    return (
        '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1024 1024">'
        '<defs><filter id="drop" x="-10%" y="-10%" width="120%" height="125%">'
        '<feDropShadow dx="0" dy="10" stdDeviation="12" flood-color="#000000" flood-opacity="0.22"/>'
        "</filter></defs>"
        f'<g transform="translate(100 100)" filter="url(#drop)">{icon_tile_markup(mode, head)}</g></svg>\n'
    )


def share_card() -> str:
    """Use the same headline and supporting lines as the project page."""
    lines = slogans((ROOT / "README.md").read_text(encoding="utf-8"))
    supporting = "".join(
        f'<text x="108" y="{346 + row * 52}">{escape(line)}</text>'
        for row, line in enumerate(lines[1:])
    )
    return (
        '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1200 630">'
        f'<rect width="1200" height="630" fill="{DARK["bottom"]}"/>'
        f'<g transform="translate(94 60) scale(1.46)">{logo(DARK, still=True)}</g>'
        f'<g font-family="Helvetica Neue" font-size="43" fill="{DARK["ring"]}">'
        f'<text x="104" y="282" font-size="78" font-weight="bold" '
        f'fill="{DARK["wordmark"]}">{escape(lines[0])}</text>'
        f"{supporting}</g></svg>"
    )


def render(source: str, width: int, target: Path) -> None:
    """Rasterize a picture at its intended width in pixels."""
    subprocess.run(
        ["rsvg-convert", "-w", str(width), "-o", str(target)],
        input=source,
        text=True,
        check=True,
    )


def build_icons() -> Path:
    """Pre-render Dock frames so an active Run never rasterizes artwork on the UI thread."""
    if not shutil.which("rsvg-convert") or not shutil.which("iconutil"):
        raise RuntimeError("rsvg-convert and iconutil are required")
    DOCK.mkdir(exist_ok=True)
    for name, mode in (("light", LIGHT), ("dark", DARK)):
        for head in range(len(RIM)):
            render(macos_canvas_svg(mode, head), 256, DOCK / f"{name}-{head:02}.png")
    with tempfile.TemporaryDirectory() as tmp:
        iconset = Path(tmp) / "AppIcon.iconset"
        iconset.mkdir()
        still = macos_canvas_svg(LIGHT)
        for size in [16, 32, 128, 256, 512]:
            for density, suffix in [(1, ""), (2, "@2x")]:
                render(
                    still, size * density, iconset / f"icon_{size}x{size}{suffix}.png"
                )
        icns = DESKTOP_ASSETS_DIR / "AppIcon.icns"
        subprocess.run(
            ["iconutil", "-c", "icns", str(iconset), "-o", str(icns)], check=True
        )
    return icns


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument(
        "--share-only", action="store_true", help="redraw only the site link preview"
    )
    if not parser.parse_args().share_only:
        write_brand_svgs()
        write_icon_composer_bundle()
        build_icons()
    render(share_card(), 1200, SHARE_CARD)
