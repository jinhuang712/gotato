"""Check the copy shared by the READMEs, the landing page and the link preview."""

import re
import runpy
import unittest
import xml.etree.ElementTree as ET
from pathlib import Path

import brand

ROOT = Path(__file__).resolve().parent.parent


class BrandTests(unittest.TestCase):
    def test_the_same_lines_head_the_readme_page_and_share_card(self):
        readme = (ROOT / "README.md").read_text(encoding="utf-8")
        page = (ROOT / "site/index.html").read_text(encoding="utf-8")
        lines = brand.slogans(readme)
        hero = page.split('<div class="slogans"', 1)[1].split("</div>", 1)[0]
        headline = ET.fromstring("<div" + hero + "</div>")
        self.assertEqual([node.text for node in headline], lines)
        for link, line in zip(headline[1:], lines[1:], strict=True):
            target = link.attrib["href"].removeprefix("#")
            section = page.partition(f'id="{target}"')[2].partition("</section>")[0]
            self.assertIn(line, section)
        icon = runpy.run_path(str(ROOT / "scripts/desktop-icon.py"))
        card = ET.fromstring(icon["share_card"]())
        self.assertEqual([text.text for text in card.findall(".//{*}text")], lines)

    def test_product_guides_explain_their_slogans(self):
        readme = (ROOT / "README.md").read_text(encoding="utf-8")
        lines = dict(zip(brand.TOPICS, brand.slogans(readme), strict=True))
        guides = {
            "docs/runtime": ("service", "durable"),
            "docs/harness": ("harness", "resources", "subagents"),
            "apps/desktop": ("binary",),
        }
        self.assertCountEqual(
            (topic for topics in guides.values() for topic in topics), brand.TOPICS
        )
        for path, topics in guides.items():
            guide = (ROOT / path / "README.md").read_text(encoding="utf-8")
            for topic in topics:
                with self.subTest(path=path, topic=topic):
                    paragraph = rf"(?m)^\*\*{re.escape(lines[topic])}\*\* +\S"
                    self.assertRegex(guide, paragraph)
                    self.assertRegex(readme, paragraph)

    def test_a_missing_line_cannot_shift_the_other_headings(self):
        with self.assertRaises(ValueError):
            brand.slogans("\n## One.<br>Two.\n")


if __name__ == "__main__":
    unittest.main()
