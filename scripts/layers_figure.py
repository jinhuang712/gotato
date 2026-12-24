"""Draw the six layers of Gotato, and which of them each use takes."""

from typing import NamedTuple

from bench_svg import (
    ACCENT,
    DETAIL,
    MARGIN,
    NAME,
    SOURCE,
    Box,
    Chart,
    Type,
)

TOP = 128
ROW = 58
HEIGHT = 48
WIDTH = 462
USE_X = 540  # the middle of the first use
USE_STEP = 72
USE_WIDTH = 20


class Layer(NamedTuple):
    """One layer: its name, its Go module or package, and what it adds."""

    name: str
    path: str
    adds: str


# From the top down. A layer imports only the ones below it.
LAYERS = (
    Layer("Desktop app", "apps/desktop", "A native window, drawn in Go"),
    Layer("Harness", "harness", "A Daemon, the gotato command, tools and rules"),
    Layer("Adapters", "adapters/http, adapters/mcp", "An HTTP and SSE API, MCP tools"),
    Layer("Runtime", "runtime", "Sessions kept in your store, on many instances"),
    Layer("Agent", "core", "One agent in memory: the loop, tools, Context"),
    Layer("Models", "models", "Four wire APIs over the standard library alone"),
)

# What a person builds, in two short lines, and the top layer it takes.
USES = (
    (("Model", "calls"), "Models"),
    (("One", "agent"), "Agent"),
    (("Go", "service"), "Adapters"),
    (("Command,", "server"), "Harness"),
    (("Desktop", "app"), "Desktop app"),
)


def layers_figure(palette):
    """Show the six layers, and how far up each use of Gotato reaches."""
    end = TOP + ROW * len(LAYERS)
    names = [layer.name for layer in LAYERS]
    takes = "; ".join(
        f"{' '.join(use)}: {', '.join(reversed(names[names.index(top) :]))}"
        for use, top in USES
    )
    c = Chart(palette, end + 22, "Take only the layers you need", takes)
    c.header("A layer imports only the ones below it, and tests keep it so")
    for index, layer in enumerate(LAYERS):
        y = TOP + index * ROW
        c.rect(Box(MARGIN, y, WIDTH, HEIGHT), c.p["fill"])
        c.text(MARGIN + 18, y + 30, layer.name, NAME)
        c.text(MARGIN + 136, y + 21, layer.adds, DETAIL)
        c.text(MARGIN + 136, y + 38, layer.path, SOURCE)
    for index, (use, top) in enumerate(USES):
        x = USE_X + index * USE_STEP
        for line, word in enumerate(use):
            face = Type(12.5, "ink", 600, "middle")
            c.text(x, TOP - 32 + line * 16, word, face)
        _reach(c, x, names.index(top))
    return c.render()


def _reach(c, x, top):
    """Draw a column over the layers a use takes, up from the lowest one."""
    for index in range(len(LAYERS)):
        y = TOP + index * ROW + HEIGHT / 2
        taken = index >= top
        box = Box(x - USE_WIDTH / 2, y - USE_WIDTH / 2, USE_WIDTH, USE_WIDTH)
        if taken and index > top:
            c.rect(Box(x - 2, y - ROW, 4, ROW), ACCENT, 0)
        c.rect(box, ACCENT if taken else c.p["fill"], USE_WIDTH / 4)
