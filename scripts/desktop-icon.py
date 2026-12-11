#!/usr/bin/env python3
"""Generates Gotato's Option A (5x5 Grid G) brand SVGs, macOS Icon Composer
bundle (apps/desktop/assets/AppIcon.icon), and .icns (apps/desktop/assets/AppIcon.icns).

Design grammar follows Calm's flat dual-appearance icon architecture:
- 824x824 design tile mapped onto 1024x1024 macOS canvas (SCALE = 1024 / 824)
- 5x5 cell grid (CELL=112, PITCH=128, ORIGIN=100, RADIUS=26):
  11 structural ring cells forming an open G, anchor at (2, 3), cursor at (2, 2).
- Small optical geometry (16px and 32px in .icns) merges outer ring gaps so
  the G stays crisp instead of blurring into a solid square.

Run from the repository root: python3 scripts/desktop-icon.py
"""

from __future__ import annotations

from enum import Enum
import json
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile

ROOT = Path(__file__).resolve().parent.parent
ASSETS_DIR = ROOT / "assets"
DESKTOP_ASSETS_DIR = ROOT / "apps" / "desktop" / "assets"

TILE = 824
CANVAS = 1024
SCALE = CANVAS / TILE
TILE_RX = 185

CELL = 112
RADIUS = 26
PITCH = 128
ORIGIN = 100

RING_CELLS = [
    (0, 1),
    (0, 2),
    (0, 3),
    (1, 0),
    (2, 0),
    (3, 0),
    (4, 1),
    (4, 2),
    (4, 3),
    (3, 4),
    (2, 4),
]
ANCHOR_CELLS = [(2, 3)]
CURSOR_CELL = (2, 2)

# Optical <=32px geometry matching apps/desktop/prototype/explorations/app-logo.html.
SMALL_RING_BOXES = [
    (228, 100, 368, 112, 44),
    (100, 228, 112, 368, 44),
    (228, 612, 368, 112, 44),
    (612, 356, 112, 240, 44),
]
SMALL_ANCHOR_BOXES = [(476, 356, 148, 112, 30)]
SMALL_CURSOR_BOX = (340, 356, 112, 112, 30)

LIGHT = {
    "top": "#f8fafc",
    "bottom": "#e2e7ee",
    "ring": "#b4c0ce",
    "anchor": "#4b6889",
    "cursor": "#2e8fc0",
    "glow": "#6cc0e6",
    "edge": "#000000",
    "edge_opacity": "0.08",
    "wordmark": "#1a1a1b",
}

DARK = {
    "top": "#262a30",
    "bottom": "#16191d",
    "ring": "#4b5a6b",
    "anchor": "#96b4d9",
    "cursor": "#d4eef9",
    "edge": "#ffffff",
    "edge_opacity": "0.08",
    "wordmark": "#ededed",
}


class OpticalScale(Enum):
    """Geometry detail level matching icon size buckets."""

    FULL = "full"
    SMALL = "small"


def cell_box(row: int, col: int) -> tuple[float, float, float, float, float]:
    """Returns (x, y, width, height, rx) for a cell on the 824x824 design tile."""
    return (ORIGIN + col * PITCH, ORIGIN + row * PITCH, CELL, CELL, RADIUS)


def srgb(hex_color: str) -> str:
    """Formats a 6-digit hex color as an Apple Icon Composer sRGB string."""
    r, g, b = (int(hex_color[i : i + 2], 16) / 255 for i in (1, 3, 5))
    return f"srgb:{r:.5f},{g:.5f},{b:.5f},1.00000"


def rect_tag(
    box: tuple[float, float, float, float, float], fill: str, scale: float = 1.0
) -> str:
    """Formats an SVG <rect> tag for a geometry tuple scaled onto target coordinates."""
    x, y, w, h, rx = (v * scale for v in box)
    return f'<rect x="{x:.2f}" y="{y:.2f}" width="{w:.2f}" height="{h:.2f}" rx="{rx:.2f}" fill="{fill}"/>'


def icon_tile_markup(
    mode: dict[str, str],
    *,
    optical: OpticalScale = OpticalScale.FULL,
    edge_width: float = 4.0,
) -> str:
    """Renders the 824x824 tile interior markup (reusable across standalone SVGs & lockups)."""
    is_small = optical is OpticalScale.SMALL
    ring_boxes = (
        SMALL_RING_BOXES if is_small else [cell_box(r, c) for r, c in RING_CELLS]
    )
    anchor_boxes = (
        SMALL_ANCHOR_BOXES if is_small else [cell_box(r, c) for r, c in ANCHOR_CELLS]
    )
    cursor_box = SMALL_CURSOR_BOX if is_small else cell_box(*CURSOR_CELL)

    defs: list[str] = [
        '<linearGradient id="tileBg" x1="0" y1="0" x2="0" y2="1">'
        f'<stop offset="0" stop-color="{mode["top"]}"/>'
        f'<stop offset="1" stop-color="{mode["bottom"]}"/>'
        "</linearGradient>"
    ]
    glow_circle = ""
    if "glow" in mode:
        cx = cursor_box[0] + cursor_box[2] / 2
        cy = cursor_box[1] + cursor_box[3] / 2
        defs.append(
            '<radialGradient id="cursorGlow">'
            f'<stop offset="0" stop-color="{mode["glow"]}" stop-opacity="0.45"/>'
            f'<stop offset="0.55" stop-color="{mode["glow"]}" stop-opacity="0.18"/>'
            f'<stop offset="1" stop-color="{mode["glow"]}" stop-opacity="0"/>'
            "</radialGradient>"
        )
        glow_circle = (
            f'<circle cx="{cx:.2f}" cy="{cy:.2f}" r="120" fill="url(#cursorGlow)"/>'
        )

    ring_svg = "".join(rect_tag(b, mode["ring"]) for b in ring_boxes)
    anchor_svg = "".join(rect_tag(b, mode["anchor"]) for b in anchor_boxes)
    cursor_svg = rect_tag(cursor_box, mode["cursor"])
    half_edge = edge_width / 2

    return (
        f"<defs>{''.join(defs)}</defs>"
        f'<rect width="{TILE}" height="{TILE}" rx="{TILE_RX}" fill="url(#tileBg)"/>'
        f'<rect x="{half_edge:.2f}" y="{half_edge:.2f}" width="{TILE - edge_width:.2f}" '
        f'height="{TILE - edge_width:.2f}" rx="{TILE_RX - half_edge:.2f}" fill="none" '
        f'stroke="{mode["edge"]}" stroke-opacity="{mode["edge_opacity"]}" stroke-width="{edge_width:.1f}"/>'
        f"{glow_circle}{ring_svg}{anchor_svg}{cursor_svg}"
    )


def write_brand_svgs() -> list[Path]:
    """Writes standalone icon, monochrome mark, and horizontal README lockup SVGs under assets/."""
    ASSETS_DIR.mkdir(parents=True, exist_ok=True)
    written: list[Path] = []

    for filename, mode in (("gotato-icon.svg", LIGHT), ("gotato-icon-dark.svg", DARK)):
        svg = (
            f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 {TILE} {TILE}">'
            f"{icon_tile_markup(mode)}"
            "</svg>\n"
        )
        dest = ASSETS_DIR / filename
        dest.write_text(svg)
        written.append(dest)

    mark_boxes = [cell_box(r, c) for r, c in RING_CELLS + ANCHOR_CELLS + [CURSOR_CELL]]
    mark_svg = (
        '<svg xmlns="http://www.w3.org/2000/svg" viewBox="88 88 648 648">'
        + "".join(rect_tag(b, "currentColor") for b in mark_boxes)
        + "</svg>\n"
    )
    mark_dest = ASSETS_DIR / "gotato-mark.svg"
    mark_dest.write_text(mark_svg)
    written.append(mark_dest)

    font_stack = (
        "-apple-system, BlinkMacSystemFont, 'Segoe UI', Helvetica, Arial, sans-serif"
    )
    tile_scale = 64.0 / TILE
    for filename, mode in (("gotato-logo.svg", LIGHT), ("gotato-logo-dark.svg", DARK)):
        tile_inner = icon_tile_markup(mode, edge_width=8.0)
        svg = (
            '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 236 76" width="236" height="76">'
            f'<g transform="translate(6 6) scale({tile_scale:.6f})">{tile_inner}</g>'
            f'<text x="86" y="51" font-family="{font_stack}" font-size="40" '
            f'font-weight="600" letter-spacing="-1.2" fill="{mode["wordmark"]}">gotato</text>'
            "</svg>\n"
        )
        dest = ASSETS_DIR / filename
        dest.write_text(svg)
        written.append(dest)
    return written


def _layer_svg(boxes: list[tuple[float, float, float, float, float]]) -> str:
    body = "".join(rect_tag(b, "#000000", scale=SCALE) for b in boxes)
    return f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 {CANVAS} {CANVAS}">{body}</svg>\n'


def _glow_svg() -> str:
    cx = (ORIGIN + CURSOR_CELL[1] * PITCH + CELL / 2) * SCALE
    cy = (ORIGIN + CURSOR_CELL[0] * PITCH + CELL / 2) * SCALE
    return (
        f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 {CANVAS} {CANVAS}">'
        '<defs><radialGradient id="g">'
        f'<stop offset="0" stop-color="{LIGHT["glow"]}" stop-opacity="0.45"/>'
        f'<stop offset="0.55" stop-color="{LIGHT["glow"]}" stop-opacity="0.18"/>'
        f'<stop offset="1" stop-color="{LIGHT["glow"]}" stop-opacity="0"/>'
        "</radialGradient></defs>"
        f'<circle cx="{cx:.2f}" cy="{cy:.2f}" r="{120 * SCALE:.2f}" fill="url(#g)"/>'
        "</svg>\n"
    )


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
    glow_layer = {
        "name": "Glow",
        "image-name": "glow.svg",
        "glass": False,
        "hidden-specializations": [
            {"value": False},
            {"appearance": "dark", "value": True},
        ],
    }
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
                    glow_layer,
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
    (assets / "glow.svg").write_text(_glow_svg())
    (icon_dir / "icon.json").write_text(
        json.dumps(_icon_composer_manifest(), indent=2) + "\n"
    )
    return icon_dir


def macos_canvas_svg(optical: OpticalScale) -> str:
    """Renders the 1024x1024 macOS app icon SVG with standard squircle margin and subtle drop shadow."""
    edge = 16.0 if optical is OpticalScale.SMALL else 4.0
    inner = icon_tile_markup(LIGHT, optical=optical, edge_width=edge)
    return (
        f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 {CANVAS} {CANVAS}" width="{CANVAS}" height="{CANVAS}">'
        '<defs><filter id="drop" x="-10%" y="-10%" width="120%" height="125%">'
        '<feDropShadow dx="0" dy="10" stdDeviation="12" flood-color="#000000" flood-opacity="0.22"/>'
        "</filter></defs>"
        f'<g transform="translate(100 100)" filter="url(#drop)">{inner}</g>'
        "</svg>\n"
    )


def build_icns() -> Path:
    """Renders multi-size macOS iconset PNGs via rsvg-convert and packs AppIcon.icns."""
    rsvg = shutil.which("rsvg-convert")
    iconutil = shutil.which("iconutil")
    if not rsvg or not iconutil:
        raise RuntimeError(
            "rsvg-convert and iconutil are required to build AppIcon.icns"
        )

    DESKTOP_ASSETS_DIR.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory() as tmp:
        tmp_dir = Path(tmp)
        full_svg = tmp_dir / "full.svg"
        small_svg = tmp_dir / "small.svg"
        full_svg.write_text(macos_canvas_svg(OpticalScale.FULL))
        small_svg.write_text(macos_canvas_svg(OpticalScale.SMALL))

        iconset = tmp_dir / "AppIcon.iconset"
        iconset.mkdir()
        entries = [
            ("icon_16x16.png", 16, True),
            ("icon_16x16@2x.png", 32, True),
            ("icon_32x32.png", 32, True),
            ("icon_32x32@2x.png", 64, False),
            ("icon_128x128.png", 128, False),
            ("icon_128x128@2x.png", 256, False),
            ("icon_256x256.png", 256, False),
            ("icon_256x256@2x.png", 512, False),
            ("icon_512x512.png", 512, False),
            ("icon_512x512@2x.png", 1024, False),
        ]
        for filename, px, is_small in entries:
            src = small_svg if is_small else full_svg
            subprocess.run(
                [
                    rsvg,
                    "-w",
                    str(px),
                    "-h",
                    str(px),
                    str(src),
                    "-o",
                    str(iconset / filename),
                ],
                check=True,
            )

        out_icns = DESKTOP_ASSETS_DIR / "AppIcon.icns"
        subprocess.run(
            [iconutil, "-c", "icns", str(iconset), "-o", str(out_icns)], check=True
        )
        return out_icns


def main() -> None:
    """Regenerates all Option A brand SVGs, Icon Composer bundle, and macOS .icns."""
    written = [*write_brand_svgs(), write_icon_composer_bundle(), build_icns()]
    sys.stdout.write("".join(f"wrote {path}\n" for path in written))


if __name__ == "__main__":
    main()
