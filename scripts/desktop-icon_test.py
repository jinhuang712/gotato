"""Check the grid shared by the README, the app and its running Dock icon."""

import importlib.util
import unittest
import xml.etree.ElementTree as ET
from pathlib import Path

_SPEC = importlib.util.spec_from_file_location(
    "desktop_icon", Path(__file__).with_name("desktop-icon.py")
)
assert _SPEC and _SPEC.loader
art = importlib.util.module_from_spec(_SPEC)
_SPEC.loader.exec_module(art)


class DesktopIconTests(unittest.TestCase):
    def test_grid(self) -> None:
        self.assertEqual(art.cell_box(2, 3), (484, 356, 112, 112, 28))
        self.assertEqual(art.srgb("#ffffff"), "srgb:1.00000,1.00000,1.00000,1.00000")
        for mode in (art.LIGHT, art.DARK):
            cells = art.cells(mode)
            self.assertEqual(len(cells), 13)
            self.assertNotIn((1, 4), cells)
            self.assertEqual(cells[2, 2], "#00add8")
            self.assertEqual(
                {xy for xy, c in cells.items() if c == mode["anchor"]},
                {(2, 3), (2, 4), (3, 4)},
            )

    def test_dock(self) -> None:
        for mode in (art.LIGHT, art.DARK):
            for step, pos in enumerate(art.RIM):
                cells = art.cells(mode, step)
                self.assertEqual(len(cells), 13)
                self.assertEqual(cells[pos], "#00add8")
                self.assertNotIn(art.RIM[(step + 1) % 12], cells)
                self.assertEqual(cells[2, 2], mode["anchor"])
                self.assertEqual(cells[2, 3], mode["anchor"])
                ET.fromstring(art.macos_canvas_svg(mode, step))

    def test_hero(self) -> None:
        for mode in (art.LIGHT, art.DARK):
            logo = art.logo(mode)
            root = ET.fromstring(logo)
            self.assertEqual(len(root.findall(".//{*}rect")), 13)
            self.assertIn("prefers-reduced-motion", logo)
            self.assertIn("1.5s", logo)
            still = art.logo(mode, still=True)
            self.assertNotIn("animation", still)
            self.assertEqual(len(ET.fromstring(still).findall(".//{*}rect")), 13)

    def test_icon_composer_manifest_has_dual_appearances(self) -> None:
        manifest = art._icon_composer_manifest()
        self.assertEqual(
            [e.get("appearance") for e in manifest["fill-specializations"]],
            [None, "dark"],
        )
        layers = manifest["groups"][0]["layers"]
        self.assertEqual(
            [layer["name"] for layer in layers], ["Cursor", "Anchor", "Ring"]
        )
        for entry in layers[0]["fill-specializations"]:
            self.assertEqual(entry["value"]["solid"], art.srgb("#00add8"))


if __name__ == "__main__":
    unittest.main()
