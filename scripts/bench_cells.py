"""Draw an amount in the cells of Gotato's logo.

One cell is 10 MB of memory, 10 ms of time or 10 Sessions, in every figure and at
every size, so a figure can be counted and two figures compare. Cells fill columns of five,
the height of the logo's grid, or of ten smaller ones, from the top down and then
to the right. An amount is shown to the nearest half cell.
"""

import math
from typing import NamedTuple

CELL = 10
HIGH = 5  # cells in a column
SIDE = 0.875  # of a pitch: 112 of 128 in the logo
CORNER = 0.25  # of a side: 28 of 112 in the logo


class Cells(NamedTuple):
    """The path of some cells, the stroke that rounds them, and their size."""

    path: str
    stroke: float
    width: float
    height: float
    columns: int


def cells(amount, pitch, in_column=HIGH):
    """Lay out an amount; a path is a square that its stroke rounds."""
    halves = max(1, round(amount / CELL * 2))
    count = math.ceil(halves / 2)
    side = pitch * SIDE
    corner = side * CORNER
    inner = side - 2 * corner
    squares = []
    for index in range(count):
        column, row = divmod(index, in_column)
        half = halves % 2 and index == count - 1
        tall = 0 if half else inner
        x, y = column * pitch + corner, row * pitch + corner
        squares.append(f"M{x:g} {y:g}h{inner:g}v{tall:g}h-{inner:g}z")
    columns = math.ceil(count / in_column)
    high = min(count, in_column) * pitch - pitch + side
    wide = columns * pitch - pitch + side
    return Cells("".join(squares), 2 * corner, wide, high, columns)
