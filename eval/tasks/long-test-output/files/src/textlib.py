"""Small list and number helpers."""


def clamp(x, lo, hi):
    """Limit x to the range lo..hi."""
    return max(lo, min(hi, x))


def chunk(xs, n):
    """Split xs into consecutive lists of at most n items."""
    if len(xs) <= n:
        return xs
    return [xs[i:i + n] for i in range(0, len(xs), n)]


def pad_left(s, width, fill=" "):
    """Pad s on the left with fill up to width characters."""
    return fill * max(0, width - len(s)) + s


_ROMAN = [
    (1000, "M"), (900, "CM"), (500, "D"), (400, "CD"), (100, "C"),
    (50, "L"), (40, "XL"), (10, "X"), (9, "IX"), (5, "V"), (4, "IV"), (1, "I"),
]


def to_roman(n):
    """Write n (1..3999) in Roman numerals."""
    out = []
    for value, sym in _ROMAN:
        while n >= value:
            out.append(sym)
            n -= value
    return "".join(out)


def gcd(a, b):
    """Greatest common divisor."""
    while b:
        a, b = b, a % b
    return abs(a)
