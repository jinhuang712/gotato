#!/usr/bin/env python3
"""Unit tests of scripts/desktop-logos.py, with no network."""

import importlib.util
import pathlib
import tempfile
import unittest

_SPEC = importlib.util.spec_from_file_location(
    "desktop_logos", pathlib.Path(__file__).with_name("desktop-logos.py")
)
assert _SPEC is not None and _SPEC.loader is not None
logos = importlib.util.module_from_spec(_SPEC)
_SPEC.loader.exec_module(logos)

BASE = "https://example.test/logos"
DEFAULT = b'<svg xmlns="http://www.w3.org/2000/svg"><path d="M0 0"/></svg>'
MARK = b'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 4 4"><path d="M0 0h4v4z" fill="#000"/></svg>'
OTHER = b'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 4 4"><circle r="2" fill="currentColor"/></svg>'
COLORED = b'<svg xmlns="http://www.w3.org/2000/svg"><path d="M0 0" fill="#000"/><path d="M1 1" fill="#ff6600"/></svg>'


def fake_fetcher(pages):
    """Return a fetcher that serves pages by URL, and None for the rest."""
    return lambda url: pages.get(url)


class RejectionTest(unittest.TestCase):
    """Tests of which fetched SVGs are refused."""

    def test_rejects(self):
        """Refuse the fallback, oversized, embedded, foreign and broken SVGs."""
        cases = {
            "default logo": DEFAULT + b"\n",
            "too large": b"<svg>" + b" " * logos.MAX_BYTES + b"</svg>",
            "embedded data or external reference": b'<svg><image href="data:image/png;base64,AA"/></svg>',
            "unsupported <image>": b'<svg xmlns="http://www.w3.org/2000/svg"><image href="a.png"/></svg>',
            "unsupported <foreignObject>": b'<svg xmlns="http://www.w3.org/2000/svg"><foreignObject/></svg>',
            "invalid XML": b"<svg><path></svg>",
            "not an SVG": b"<html/>",
            "empty": b"",
        }
        for want, data in cases.items():
            self.assertEqual(logos.rejection(data, DEFAULT), want)

    def test_keeps(self):
        """Keep an ordinary logo."""
        self.assertIsNone(logos.rejection(MARK, DEFAULT))


class NormalizeTest(unittest.TestCase):
    """Tests of the painting of black in currentColor."""

    def test_black_becomes_current(self):
        """Paint black currentColor and give the root a fill."""
        out = logos.normalize(MARK)
        self.assertIn('fill="currentColor"/>', out)
        self.assertTrue(out.startswith('<svg fill="currentColor" '))
        self.assertNotIn("#000", out)

    def test_keeps_fill_none(self):
        """Leave fill="none" of a stroked icon alone."""
        data = b'<svg xmlns="http://www.w3.org/2000/svg" fill="none" stroke="black"><path d="M0 0"/></svg>'
        out = logos.normalize(data)
        self.assertIn('fill="none"', out)
        self.assertIn('stroke="currentColor"', out)
        self.assertNotIn('fill="currentColor"', out)

    def test_style_black(self):
        """Paint black in a style attribute currentColor."""
        data = b'<svg xmlns="http://www.w3.org/2000/svg"><path style="fill:#000000;stroke:none"/></svg>'
        self.assertIn("fill:currentColor", logos.normalize(data))

    def test_colored_untouched(self):
        """Leave a logo with a color other than gray as it is."""
        self.assertEqual(logos.normalize(COLORED), COLORED.decode() + "\n")

    def test_mask_untouched(self):
        """Leave a logo with a mask as it is, since black in a mask hides."""
        data = b'<svg xmlns="http://www.w3.org/2000/svg"><mask id="m"><rect fill="black"/></mask></svg>'
        self.assertEqual(logos.normalize(data), data.decode() + "\n")


class DuplicateTest(unittest.TestCase):
    """Tests of the dropping of variants equal to their prefix."""

    def test_longest_prefix(self):
        """Drop a variant equal to its longest kept prefix, and keep a distinct one."""
        kept = {
            "alibaba": "a",
            "alibaba-cn": "a",
            "alibaba-coding-plan-cn": "a",
            "alibaba-coding": "b",
            "zai": "a",
        }
        self.assertEqual(logos.prefix_duplicates(kept), {"alibaba-cn"})

    def test_against_longest_only(self):
        """Compare a variant with its longest kept prefix, not a shorter one."""
        kept = {"x": "a", "x-y": "b", "x-y-z": "b", "x-q": "a"}
        self.assertEqual(logos.prefix_duplicates(kept), {"x-y-z", "x-q"})


class SyncTest(unittest.TestCase):
    """Tests of the whole run against a fake fetcher."""

    def test_writes_and_cleans(self):
        """Write the kept logos and remove a stale one."""
        pages = {
            BASE + "/default.svg": DEFAULT,
            BASE + "/alpha.svg": MARK,
            BASE + "/alpha-cn.svg": MARK,
            BASE + "/beta.svg": OTHER,
            BASE + "/gamma.svg": DEFAULT,
        }
        with tempfile.TemporaryDirectory() as tmp:
            out = pathlib.Path(tmp)
            (out / "stale.svg").write_text("<svg/>")
            count, total = logos.sync_logos(
                ["alpha", "alpha-cn", "beta", "gamma", "delta"],
                out,
                fake_fetcher(pages),
                BASE,
            )
            files = sorted(p.name for p in out.glob("*.svg"))
            self.assertEqual(files, ["alpha.svg", "beta.svg"])
            self.assertEqual(count, 2)
            self.assertEqual(total, sum(p.stat().st_size for p in out.glob("*.svg")))
            self.assertTrue((out / "alpha.svg").read_text().endswith("</svg>\n"))

    def test_no_default(self):
        """Fail when the fallback logo cannot be fetched."""
        with tempfile.TemporaryDirectory() as tmp, self.assertRaises(RuntimeError):
            logos.sync_logos(["alpha"], pathlib.Path(tmp), fake_fetcher({}), BASE)


if __name__ == "__main__":
    unittest.main()
