"""Fill in what the site's page takes from elsewhere.

The page itself is written by hand. Its four large figures come from the
dataset, and the code of its quick start from the README, so a reader of either
copies code that was tried once.
"""

import html
import re


def filled(page, readme, data):
    """Return the page with its figures and its quick start put in."""
    for name, value in _figures(data).items():
        page, found = re.subn(
            rf'(<span data-figure="{name}">)[^<]*', rf"\g<1>{value}", page
        )
        if found != 1:
            raise SystemExit(f"the page shows the figure {name} {found} times")
    return _with_quick_start(page, readme)


def _figures(data):
    runtime = data["runtime"]
    own = next(item for item in data["desktop"]["items"] if item["id"] == "gotato")
    return {
        "desktop": f"{own['footprint_mb']:.0f}",
        "twelve": f"{runtime['daemon']['twelve_sessions']['peak_rss_mb']:.1f}",
        "start": f"{runtime['cold_start']['median_ms']:.2f}",
        "deps": str(runtime["models"]["external_deps"]),
    }


def _with_quick_start(page, readme):
    start = readme.split("\n## Quick start\n")[1].split("\n## ")[0]
    code = re.findall(r"^```\w+\n(.*?)\n```$", start, re.DOTALL | re.MULTILINE)
    head, rest = page.split('<section id="quick-start"')
    own, tail = rest.split("</section>", 1)
    blocks = iter(code)
    shown = own.count("<pre><code>")
    if shown != len(code):
        raise SystemExit(f"the quick start has {len(code)} blocks, the site {shown}")
    own = re.sub(
        r"<pre><code>.*?</code></pre>",
        lambda _: f"<pre><code>{html.escape(next(blocks), quote=False)}</code></pre>",
        own,
        flags=re.DOTALL,
    )
    return f'{head}<section id="quick-start"{own}</section>{tail}'
