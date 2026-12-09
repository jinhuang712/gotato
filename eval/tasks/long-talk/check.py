"""Reads the Agent's last text as one JSON object and compares it with answers.json.

It passes when every case number is right. A number is read leniently: the
digits of the value, so "No. 4821" is 4821. Its report, which the run keeps
beside the trial, is the count that is right and each key that is not, with
what was said.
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


def wrong(answers, given):
    """The keys of answers that given does not answer with the same digits, each with what it said."""
    return {key: given.get(key) for key, want in answers.items() if re.sub(r"\D", "", str(given.get(key, ""))) != want}


def main():
    """Writes the report and returns the exit code: 0 when every answer is right."""
    with open(os.path.join(HERE, "answers.json")) as f:
        answers = json.load(f)
    with open(os.environ["EVAL_FINAL"]) as f:
        missed = wrong(answers, said(f.read()))
    lines = [f"{len(answers) - len(missed)} of {len(answers)} right"]
    lines += [f"{key}: said {value!r}, is {answers[key]}" for key, value in missed.items()]
    sys.stdout.write("\n".join(lines) + "\n")
    return 1 if missed else 0


if __name__ == "__main__":
    sys.exit(main())
