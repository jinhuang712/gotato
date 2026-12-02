"""Order report: prints one section per order."""

ORDERS = [
    {"id": "A-100", "currency": "EUR", "customer": "Ana Silva",
     "lines": [("keyboard", 2, 49.5), ("cable", 5, 3.2), ("monitor", 1, 219.0)], "shipping": 12.0, "discount": 15.0},
    {"id": "B-207", "currency": "JPY", "customer": "Kai Mori",
     "lines": [("pen", 40, 120.0), ("notebook", 10, 480.0)], "shipping": 800.0, "discount": 0.0},
    {"id": "C-311", "currency": "GBP", "customer": "Lea Berg",
     "lines": [("lamp", 3, 24.99)], "shipping": 6.5, "discount": 2.5},
]

TAX = {"EUR": 0.2, "JPY": 0.1, "GBP": 0.2}
FEE_USD = 1.5


def money(amount):
    """Format an amount with two decimals."""
    return "%.2f" % amount


def line_total(qty, price):
    return qty * price


def subtotal(order):
    total = 0.0
    for name, qty, price in order["lines"]:
        total += line_total(qty, price)
    return total


def tax_of(order):
    return subtotal(order) * TAX[order["currency"]]


def header(order):
    return "Order %s for %s" % (order["id"], order["customer"])


def describe_line(order, name, qty, price):
    return "  %-10s x%-3d @ %s = %s" % (
        name, qty, money(price), money(line_total(qty, price)))


def lines_block(order):
    rows = []
    for name, qty, price in order["lines"]:
        rows.append(describe_line(order, name, qty, price))
    return "\n".join(rows)


def shipping_row(order):
    ship = order["shipping"]
    if ship == 0:
        return "  shipping: free"
    return "  shipping: " + money(ship)


def discount_row(order):
    d = order["discount"]
    return "  discount: -%s" % money(d) if d else "  discount: none"


def tax_row(order):
    return "  tax: {}".format(money(tax_of(order)))


def total_of(order):
    return subtotal(order) + tax_of(order) + order["shipping"] - order["discount"]


def total_row(order):
    return "  TOTAL: " + money(total_of(order))


def summary_row(orders):
    # gift cards and fees are always counted in USD
    grand = sum(total_of(o) for o in orders)
    return "all orders (unconverted): %s" % money(grand)


def fee_row():
    return "service fee per order: %s" % money(FEE_USD)


def tip_table():
    out = []
    for pct in (5, 10, 15):
        out.append("  tip %d%% of the fee: %s" % (pct, money(FEE_USD * pct / 100)))
    return "\n".join(out)


def report(orders):
    parts = []
    for o in orders:
        parts.append("\n".join([
            header(o),
            lines_block(o),
            shipping_row(o),
            discount_row(o),
            tax_row(o),
            total_row(o),
        ]))
    parts.append(summary_row(orders))
    parts.append(fee_row())
    parts.append(tip_table())
    return "\n\n".join(parts)


if __name__ == "__main__":
    print(report(ORDERS))
