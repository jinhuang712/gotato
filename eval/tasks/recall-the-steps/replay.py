"""Inspect local recall-the-steps trial folders without printing conversation text.

Count distinct package filenames in each merge's source Recaps and output,
and in the rendered Segments of the first request for the final question.
A mention alone does not show that the Recap identifies the file as edited.
"""

import json
import re
import sys
from pathlib import Path

from check import EDITED, named

HERE = Path(__file__).parent
PACKAGE = {p.name for p in (HERE / "files" / "shop").glob("*.py")}


def names(text):
    """Find exact basenames from the package, ignoring unrelated test files."""
    return PACKAGE.intersection(re.findall(r"(?<![\w.-])\w+\.py\b", text))


def counts(files):
    """Keep the names of edited files separate from the rest of the inventory."""
    return {"expected": len(files & EDITED), "other": len(files - EDITED)}


def origins(segment):
    """A repeated merge lists every original number, including earlier merges' inputs."""
    return [s["number"] for s in segment.get("merged", [])] or [segment["number"]]


def merge(active, segment):
    """Replace the active prefix. A second merge takes the first merge's output once."""
    want = origins(segment)
    sources = [s for s in active if origins(s)[0] in want]
    if [n for s in sources for n in origins(s)] != want or active[:len(sources)] != sources:
        raise ValueError("incomplete merge history")
    active[:len(sources)] = [segment]
    step = {
        "segment": segment["number"],
        "sources": [s["number"] for s in sources],
        "output": counts(names(segment["recap"])),
    }
    # A missing Recap contributes a digest instead, which is not in the event.
    if all(s.get("recap") for s in sources):
        step["source_recaps"] = counts(names("\n".join(s["recap"] for s in sources)))
    return step


def analyze(events, final):
    """Stop at the first request of the last Run, before any tool can help it."""
    active, merges = [], []
    runs = [e for e in events if e["kind"] == "run_started"]
    ends = [e for e in events if e["kind"] == "run_ended"]
    if not runs or len(runs) != len(ends) or any(e["status"] != "completed" for e in ends):
        raise ValueError("no completed final question")
    for event in events:
        if event["kind"] == "segment_closed":
            segment = event["segment"]
            if segment.get("merged"):
                merges.append(merge(active, segment))
            else:
                active.append(segment)
        elif event["kind"] == "context_built" and event["run_id"] == runs[-1]["run_id"]:
            numbers = [int(p["name"]) for p in event["parts"] if p["kind"] == "segment"]
            visible = [s for s in active if s["number"] in numbers]
            if [s["number"] for s in visible] != numbers:
                raise ValueError("missing Segment in the request")
            break
    else:
        raise ValueError("missing final request")

    return {
        **rendered_names(visible),
        "merges": merges,
        "tool_calls": ends[-1]["tool_calls"],
        "answer": counts(named(final)),
    }


def rendered_names(visible):
    """Count file mentions by the origin of each rendered part."""
    sources = {kind: set() for kind in ("facts", "index", "recap", "notice", "remaining")}
    for segment in visible:
        for message in segment["messages"]:
            for part in message["parts"]:
                meta = part.get("metadata", {})
                tag = meta.get("gotato.tag")
                text = part.get("text", "")
                source = "remaining"
                if tag == "segment" and meta.get("gotato.segment_facts") == "true":
                    source = "facts"
                elif tag == "segment" and meta.get("gotato.segment_topic"):
                    source = "index"
                elif tag == "recap":
                    source = "recap"
                elif tag == "system" and text.startswith("<system:segment_closed>"):
                    source = "notice"
                sources[source].update(names(text))
    return {source: counts(files) for source, files in sources.items()}


def replay(folder):
    """Read one complete trial from its local, unstripped event log."""
    with (folder / "events.jsonl").open() as stream:
        events = [json.loads(line) for line in stream]
    prompts = json.loads((HERE / "task.json").read_text())["prompts"]
    if sum(e["kind"] == "run_started" for e in events) != len(prompts):
        raise ValueError("expected a complete recall-the-steps trial")
    return analyze(events, (folder / "final.txt").read_text())


if __name__ == "__main__":
    if len(sys.argv) == 1:
        sys.exit("usage: replay.py TRIAL_DIR [TRIAL_DIR ...]")
    for argument in sys.argv[1:]:
        json.dump(replay(Path(argument)), sys.stdout)
        sys.stdout.write("\n")
