"""Tests for Gotato's Option A (5x5 Grid G) icon generator helpers."""

import unittest

import importlib.util
from pathlib import Path

_SPEC = importlib.util.spec_from_file_location(
    "desktop_icon", Path(__file__).with_name("desktop-icon.py")
)
assert _SPEC and _SPEC.loader
desktop_icon = importlib.util.module_from_spec(_SPEC)
_SPEC.loader.exec_module(desktop_icon)


class DesktopIconTests(unittest.TestCase):
    """Verifies grid geometry, sRGB formatting, optical scaling, and manifest layers."""

    def test_cell_box_maps_grid_coordinates(self) -> None:
        """Grid cell coordinates scale monotonically from ORIGIN and PITCH."""
        x, y, w, h, rx = desktop_icon.cell_box(2, 3)
        self.assertEqual((x, y, w, h, rx), (484, 356, 112, 112, 26))

    def test_srgb_formats_hex_colors(self) -> None:
        """Hex colors convert accurately to Apple Icon Composer sRGB format."""
        self.assertEqual(
            desktop_icon.srgb("#ffffff"), "srgb:1.00000,1.00000,1.00000,1.00000"
        )
        self.assertEqual(
            desktop_icon.srgb("#000000"), "srgb:0.00000,0.00000,0.00000,1.00000"
        )

    def test_tile_markup_handles_light_dark_and_small_optical_scale(self) -> None:
        """Light tile keeps soft cursor glow while Dark omits glow and Small merges ring bars."""
        light_full = desktop_icon.icon_tile_markup(desktop_icon.LIGHT)
        dark_full = desktop_icon.icon_tile_markup(desktop_icon.DARK)
        light_small = desktop_icon.icon_tile_markup(
            desktop_icon.LIGHT, optical=desktop_icon.OpticalScale.SMALL
        )

        self.assertIn('id="cursorGlow"', light_full)
        self.assertNotIn('id="cursorGlow"', dark_full)
        self.assertEqual(light_full.count("<rect "), 2 + 11 + 1 + 1)
        self.assertEqual(light_small.count("<rect "), 2 + 4 + 1 + 1)

    def test_icon_composer_manifest_has_dual_appearances(self) -> None:
        """Manifest includes Light/Dark backgrounds and hides glow in Dark mode."""
        manifest = desktop_icon._icon_composer_manifest()
        appearances = [
            entry.get("appearance") for entry in manifest["fill-specializations"]
        ]
        self.assertEqual(appearances, [None, "dark"])

        layers = {layer["name"]: layer for layer in manifest["groups"][0]["layers"]}
        self.assertEqual(list(layers), ["Cursor", "Glow", "Anchor", "Ring"])
        self.assertEqual(
            layers["Glow"]["hidden-specializations"],
            [{"value": False}, {"appearance": "dark", "value": True}],
        )


if __name__ == "__main__":
    unittest.main()
