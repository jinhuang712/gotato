"""Checks records.json in the current folder against expected.json beside
this file. Field names are free: a record passes when its values hold the
name, the tags as a list, the score as a number, the year and time of the
join date, and the text of every note."""
import json
import os
import re
import sys

HERE = os.path.dirname(os.path.abspath(__file__))


def flat(value):
    """Every value nested in value, lists included."""
    if isinstance(value, dict):
        for v in value.values():
            yield from flat(v)
    elif isinstance(value, list):
        yield value
        for v in value:
            yield from flat(v)
    else:
        yield value


def ws(text):
    """Collapses the runs of white space in text."""
    return re.sub(r"\s+", " ", text).strip()


def has_tags(vals, tags):
    """Whether the values hold the record's tags as a list."""
    if not tags:
        return True
    return any(isinstance(v, list) and sorted(map(str, v)) == sorted(tags) for v in vals)


def has_score(vals, score):
    """Whether the values hold the record's score as a number."""
    for v in vals:
        if isinstance(v, (int, float)) and not isinstance(v, bool) and abs(v - score) < 1e-6:
            return True
        if isinstance(v, str) and v.replace(",", ".") == str(score):
            return True
    return False


def has_joined(vals, joined):
    """Whether the values hold the year and time of the join date."""
    if joined is None:
        return True
    _, _, rest = joined.split("/")
    year, hm = rest.split(" ")
    return any(isinstance(v, str) and year in v and hm in v for v in vals)


def has_notes(vals, notes):
    """Whether the values hold the text of every note."""
    texts = []
    for v in vals:
        if isinstance(v, str):
            texts.append(v)
        elif isinstance(v, list) and all(isinstance(x, str) for x in v):
            texts.append(" ".join(v))
    blob = ws(" ".join(texts))
    return all(ws(n) in blob for n in notes)


def problems(want, got):
    """The fields of the expected record that the converted one lacks."""
    vals = list(flat(got))
    strs = [v for v in vals if isinstance(v, str)]
    out = []
    if want["name"] not in strs:
        out.append("name")
    if not has_tags(vals, want["tags"]):
        out.append("tags")
    if not has_score(vals, want["score"]):
        out.append("score")
    if not has_joined(vals, want["joined"]):
        out.append("joined")
    if not has_notes(vals, want["notes"]):
        out.append("notes")
    return out


def main():
    """Checks records.json and returns the exit code."""
    expected = json.load(open(os.path.join(HERE, "expected.json")))
    if not os.path.exists("records.json"):
        print("FAIL: no records.json")
        return 1
    try:
        got = json.load(open("records.json"))
    except ValueError as e:
        print("FAIL: records.json is not JSON: %s" % e)
        return 1
    if isinstance(got, dict):
        lists = [v for v in got.values() if isinstance(v, list)]
        got = lists[0] if lists else []
    if len(got) != len(expected):
        print("FAIL: %d records, want %d" % (len(got), len(expected)))
        return 1
    bad = 0
    for i, (want, rec) in enumerate(zip(expected, got)):
        p = problems(want, rec)
        if p:
            bad += 1
            if bad <= 5:
                print("FAIL: record %d: %s" % (i + 1, ", ".join(p)))
    if bad:
        print("FAIL: %d records differ" % bad)
        return 1
    print("OK")
    return 0


if __name__ == "__main__":
    sys.exit(main())
