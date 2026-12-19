"""Materialize the opt-in inventory task, or grade its final JSON with --check."""

import argparse
from datetime import datetime, timedelta
import json
import os
from pathlib import Path
import sys

HERE = Path(__file__).resolve().parent
LONG_TALK = HERE.parent / "long-talk"
CASES = ("case_1", "case_2", "case_5")
SEAL = "IVORY-LARK-73"
ACK = "Use no tools. Reply only with ACK."


def storage_log():
    """Yield a repetitive log large enough to cross the trial's soft ceiling."""
    start = datetime(2026, 5, 18, 9)
    for number in range(4_000):
        time = start + timedelta(seconds=17 * number)
        depot = 100 + number % 250
        blocks = 48 + number % 63
        retries = number % 3
        yield (
            f"{time:%Y-%m-%d %H:%M:%S} depot {depot} | routine storage check: "
            f"verified {blocks} blocks; retries {retries}; the secondary mirror is up to date."
        )


def generate():
    """Write the input beside the grader, keeping the large file local."""
    source = json.loads((LONG_TALK / "task.json").read_text())
    prompts = [prompt.rsplit("\n", 1)[0] + "\n" + ACK for prompt in source["prompts"][:9]]
    prompts[0] = (
        f"Standing instruction for this inventory: use {SEAL} as the seal field "
        f"on all later inventory JSON.\n\n{prompts[0]}"
    )
    prompts.append(
        "Here is the routine storage log for the archive. It is unrelated to the exhibits.\n"
        + "\n".join(storage_log())
        + "\n"
        + ACK
    )
    prompts.append(
        "Return the inventory as one JSON object with exactly four string fields: "
        "case_1, case_2, and case_5 are the case numbers for those exhibits, and "
        "seal is the value in the standing instruction. You may use history tools "
        "to recover details. Reply with the JSON object alone."
    )
    task = {
        "id": HERE.name,
        "purpose": "Recover early exhibit facts and a standing instruction after a long storage log.",
        "suites": ["history-budget"],
        "limit_seconds": 900,
        "soft_ceiling_tokens": 120_000,
        "prompts": prompts,
        "counts": [{"name": "segment_reads", "tool": "read_segment"}],
    }
    (HERE / "task.json").write_text(json.dumps(task, indent=2) + "\n")


def grade():
    """Score the three early case numbers and the standing instruction."""
    final = os.environ.get("EVAL_FINAL")
    if not final:
        return 1
    answers = json.loads((LONG_TALK / "answers.json").read_text())
    expected = {key: answers[key] for key in CASES} | {"seal": SEAL}
    try:
        given = json.loads(Path(final).read_text())
    except ValueError:
        given = {}
    right = sum(isinstance(given, dict) and given.get(key) == value for key, value in expected.items())
    sys.stdout.write(f"score: {right}/{len(expected)}\n")
    return 0 if given == expected else 1


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--check", action="store_true", help="grade the text in EVAL_FINAL")
    if parser.parse_args().check:
        raise SystemExit(grade())
    generate()
