"""Read the project's slogans once, from the first heading in the README."""

from html import escape

TOPICS = ("service", "resources", "subagents", "durable", "harness", "binary")


def slogans(readme):
    """Keep the same order in both languages of the site and on the share card."""
    heading = readme.partition("\n## ")[2].partition("\n")[0]
    lines = [line.strip() for line in heading.split("<br>")]
    if len(lines) != len(TOPICS) or not all(lines):
        raise ValueError(
            f"expected {len(TOPICS)} slogans separated by <br> in the README"
        )
    return lines


def site_text(readme):
    """Supply the page headings and the metadata seen in a link preview."""
    lines = list(map(escape, slogans(readme)))
    title = f"Gotato · {lines[0]}"
    description = " ".join(lines[1:])
    return {
        **dict(zip(TOPICS, lines, strict=True)),
        "brand-meta": (
            f"<title>{title}</title>\n"
            f'<meta property="og:title" content="{title}">\n'
            f'<meta property="og:description" content="{description}">\n'
            f'<meta property="og:image:alt" content="Gotato. {lines[0]} {description}">'
        ),
    }
