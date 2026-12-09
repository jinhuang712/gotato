"""Reads the Agent's last text as one JSON object and compares it with answers.json.

It passes when every answer is right. A case number is read leniently: the
digits of the value, so "No. 4821" is 4821; and a thing by its name anywhere in
the value, in any case, so "A Stone Lamp." is stone lamp. Its report, which the
run keeps beside the trial, is each key that is not right, with what was said,
and a last line "score: <right>/<of>", which the run reads as the trial's
score.
"""
import json
import os
import re
import sys

HERE = os.path.dirname(os.path.abspath(__file__))


def said(text):
    """The last JSON object in text, or an empty one."""
    start, end = text.find("{"), text.rfind("}")
    if start < 0 or end < start:
        return {}
    try:
        value = json.loads(text[start:end + 1])
    except ValueError:
        return {}
    return value if isinstance(value, dict) else {}


def right(want, said_value):
    """Whether said_value answers want: the same digits for a number, and for a thing its name within."""
    text = str(said_value if said_value is not None else "")
    if want.isdigit():
        return re.sub(r"\D", "", text) == want
    return want.lower() in text.lower()


def wrong(answers, given):
    """The keys of answers that given does not answer rightly, each with what it said."""
    return {key: given.get(key) for key, want in answers.items() if not right(want, given.get(key))}


def main():
    """Writes the report and returns the exit code: 0 when every answer is right."""
    with open(os.path.join(HERE, "answers.json")) as f:
        answers = json.load(f)
    with open(os.environ["EVAL_FINAL"]) as f:
        missed = wrong(answers, said(f.read()))
    lines = [f"{key}: said {value!r}, is {answers[key]}" for key, value in missed.items()]
    lines.append(f"score: {len(answers) - len(missed)}/{len(answers)}")
    sys.stdout.write("\n".join(lines) + "\n")
    return 1 if missed else 0


if __name__ == "__main__":
    sys.exit(main())
