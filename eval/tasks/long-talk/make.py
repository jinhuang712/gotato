"""Writes task.json and answers.json of this task: a talk about made-up exhibits.

Each prompt tells one fact, the case number of an exhibit, among sentences that
tell nothing, and the last prompt asks for some of the numbers. The soft
ceiling is low, so the conversation compacts several times and merges its
oldest Segments before the questions come. Run it again after changing a
number below; the same numbers give the same files, which test_make.py checks.
"""
import json
import pathlib
import random

HERE = pathlib.Path(__file__).parent
EXHIBITS = 60
SOFT_CEILING_TOKENS = 24_000
LIMIT_SECONDS = 1500
# The size of the filler on each side of the fact, in characters.
FILLER = 1650
# One question in so many exhibits, beside the first two and the last two.
EVERY = 5

THINGS = ["a brass compass", "a torn sail", "a clay whistle", "a painted oar", "a music box", "a glass eye",
          "a wooden key", "a tin soldier", "a silver thimble", "a stone lamp"]
SAID = ["The label says that {x} came with a letter nobody has read in full, since the ink has run along the fold.",
        "A visitor asked why {x} stands so near to the window, and the guard did not know whom to ask about it.",
        "The old list puts {x} in another room, and the new list leaves the room out altogether.",
        "Someone in the workshop thinks that {x} was mended twice, once well and once in a hurry.",
        "The school groups like {x} most, and they always ask whether they may hold it for a moment.",
        "The insurance form wants a photograph of {x} from below, which means that two people have to lift it."]
ASK = "Use no tools. Reply in about 50 words: say what you would write on its card."
LAST = ("Reply with one JSON object alone, with these keys and a short string for each. Everything is in this "
        "conversation's record, and you may look it up there with your tools. Do not guess: write \"unknown\" "
        "for what you cannot find.\n- ")
PURPOSE = ("A talk of {n} prompts that tells one fact each, under a soft ceiling of {soft} tokens, then {asked} "
           "questions on the whole talk: what the Agent still knows after its conversation compacted and merged, "
           "and how often it reads the record back.")


def filler(rnd):
    """Sentences that tell nothing, FILLER characters or a little more."""
    text = ""
    while len(text) < FILLER:
        text += rnd.choice(SAID).format(x=rnd.choice(THINGS)) + " "
    return text


def build():
    """The task and its answers, as task.json and answers.json hold them."""
    rnd = random.Random(91)
    cases, prompts = {}, []
    for n in range(1, EXHIBITS + 1):
        cases[n] = str(rnd.randrange(1000, 9900))
        prompts.append(f"Exhibit {n}. {filler(rnd)}Its case number is {cases[n]}. {filler(rnd)}\n{ASK}")
    asked = sorted({1, 2, EXHIBITS - 1, EXHIBITS} | set(range(EVERY, EXHIBITS + 1, EVERY)))
    prompts.append(LAST + "\n- ".join(f'"case_{n}": the case number of exhibit {n}' for n in asked))
    task = {
        "id": HERE.name,
        "purpose": PURPOSE.format(n=EXHIBITS, soft=SOFT_CEILING_TOKENS, asked=len(asked)),
        "suites": ["context"],
        "limit_seconds": LIMIT_SECONDS,
        "soft_ceiling_tokens": SOFT_CEILING_TOKENS,
        "prompts": prompts,
        "counts": [
            {"name": "result_reads", "tool": "read_result"},
            {"name": "segment_reads", "tool": "read_segment"},
        ],
    }
    return task, {f"case_{n}": cases[n] for n in asked}


def main():
    """Writes the two files beside this one."""
    task, answers = build()
    (HERE / "task.json").write_text(json.dumps(task, indent=2) + "\n")
    (HERE / "answers.json").write_text(json.dumps(answers, indent=2) + "\n")


if __name__ == "__main__":
    main()
