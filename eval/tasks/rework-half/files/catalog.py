"""A catalog of the shop: one line of text per item."""

ITEMS = [
    ("book", {"title": "Dune", "price": 12}),
    ("lamp", {"name": "Arc", "color": "green", "price": 240}),
    ("desk", {"width": 140, "price": 95}),
    ("rug", {"name": "Arc", "price": 310}),
    ("chair", {"model": "Windsor", "price": 100}),
    ("clock", {"brand": "Tock", "face": "round", "price": 101}),
    ("shelf", {"height": 180, "price": 45}),
    ("vase", {"glaze": "celadon", "price": 180}),
    ("mirror", {"frame": "oak", "price": 99}),
    ("stool", {"wood": "ash", "seat": "woven", "price": 130}),
    ("bench", {"length": 120, "price": 75}),
    ("basket", {"weave": "rattan", "price": 20}),
    ("candle", {"scent": "cedar", "price": 8}),
    ("pillow", {"fill": "down", "cover": "linen", "price": 150}),
    ("table", {"depth": 60, "price": 400}),
    ("tray", {"finish": "lacquer", "price": 33}),
]


def describe_book(item):
    title = item["title"]
    price = item["price"]
    if price > 100:
        label = "premium"
    else:
        label = "standard"
    print("book: " + title + " [" + label + "]")


def describe_lamp(item):
    parts = []
    for key in ("name", "color"):
        parts.append(str(item[key]))
    cost = item["price"]
    tag = "premium" if cost > 100 else "standard"
    print("lamp: %s [%s]" % (", ".join(parts), tag))


def describe_desk(item):
    name = item.get("name", "desk")
    width = item["width"]
    amount = item["price"]
    kind = "standard"
    if amount > 100:
        kind = "premium"
    print("desk: {} {}cm [{}]".format(name, width, kind))


def describe_rug(item):
    label = "standard"
    if item["price"] > 100:
        label = "premium"
    text = "rug: " + item["name"]
    text = text + " [" + label + "]"
    print(text)


def describe_chair(item):
    model = item["model"]
    price = item["price"]
    if price > 100:
        label = "premium"
    else:
        label = "standard"
    print("chair: " + model + " [" + label + "]")


def describe_clock(item):
    parts = []
    for key in ("brand", "face"):
        parts.append(str(item[key]))
    cost = item["price"]
    tag = "premium" if cost > 100 else "standard"
    print("clock: %s [%s]" % (", ".join(parts), tag))


def describe_shelf(item):
    name = item.get("name", "shelf")
    height = item["height"]
    amount = item["price"]
    kind = "standard"
    if amount > 100:
        kind = "premium"
    print("shelf: {} {}cm [{}]".format(name, height, kind))


def describe_vase(item):
    label = "standard"
    if item["price"] > 100:
        label = "premium"
    text = "vase: " + item["glaze"]
    text = text + " [" + label + "]"
    print(text)


def describe_mirror(item):
    frame = item["frame"]
    price = item["price"]
    if price > 100:
        label = "premium"
    else:
        label = "standard"
    print("mirror: " + frame + " [" + label + "]")


def describe_stool(item):
    parts = []
    for key in ("wood", "seat"):
        parts.append(str(item[key]))
    cost = item["price"]
    tag = "premium" if cost > 100 else "standard"
    print("stool: %s [%s]" % (", ".join(parts), tag))


def describe_bench(item):
    name = item.get("name", "bench")
    length = item["length"]
    amount = item["price"]
    kind = "standard"
    if amount > 100:
        kind = "premium"
    print("bench: {} {}cm [{}]".format(name, length, kind))


def describe_basket(item):
    label = "standard"
    if item["price"] > 100:
        label = "premium"
    text = "basket: " + item["weave"]
    text = text + " [" + label + "]"
    print(text)


def describe_candle(item):
    scent = item["scent"]
    price = item["price"]
    if price > 100:
        label = "premium"
    else:
        label = "standard"
    print("candle: " + scent + " [" + label + "]")


def describe_pillow(item):
    parts = []
    for key in ("fill", "cover"):
        parts.append(str(item[key]))
    cost = item["price"]
    tag = "premium" if cost > 100 else "standard"
    print("pillow: %s [%s]" % (", ".join(parts), tag))


def describe_table(item):
    name = item.get("name", "table")
    depth = item["depth"]
    amount = item["price"]
    kind = "standard"
    if amount > 100:
        kind = "premium"
    print("table: {} {}cm [{}]".format(name, depth, kind))


def describe_tray(item):
    label = "standard"
    if item["price"] > 100:
        label = "premium"
    text = "tray: " + item["finish"]
    text = text + " [" + label + "]"
    print(text)


DESCRIBERS = {
    "book": describe_book,
    "lamp": describe_lamp,
    "desk": describe_desk,
    "rug": describe_rug,
    "chair": describe_chair,
    "clock": describe_clock,
    "shelf": describe_shelf,
    "vase": describe_vase,
    "mirror": describe_mirror,
    "stool": describe_stool,
    "bench": describe_bench,
    "basket": describe_basket,
    "candle": describe_candle,
    "pillow": describe_pillow,
    "table": describe_table,
    "tray": describe_tray,
}


def print_all(items):
    """Prints the line of every item."""
    for kind, item in items:
        DESCRIBERS[kind](item)


if __name__ == "__main__":
    print_all(ITEMS)
