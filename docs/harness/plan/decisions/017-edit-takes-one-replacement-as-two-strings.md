# 017. `edit` takes one replacement as two strings

Decided: 2026-12-03

---

## The problem

`edit` took one replacement as two strings, `old_text` and `new_text`, or several as a list, `edits`. A model wrote a list of one replacement as a text that began like a list and broke off, with `new_text` beside it, and the runtime refused the call for its shape. On 2026-12-03 three rounds of runs with `claude-haiku-5-5` tried each form alone as a variant, on the 3 tasks of the suite `edit` and on the task of 8 prompts. The arguments were well-formed JSON each time, which points to the model and not to the harness.

---

## The choice

`edit` takes one replacement as two strings, `old_text` and `new_text`, and `replace_all` replaces every place `old_text` is found. Several changes are several calls. An insertion, a deletion and a move name a few unchanged lines in both strings, which the model did in 54 insertions of the runs with 2 that did not apply. Text added at the end of a file is `write` with `append`: a long file written in parts, or a file whose last lines are found more than once, then needs no lines of the old end. The result of an edit that replaced more than half the lines of a file says so and names `write`, and the result of a `write` over a file that kept more than half its lines says so and names `edit`: the model learns which tool sends less, and chooses.

---

## Not chosen

- **The list, beside the two strings or alone.** It was refused in 7 of 22, 10 of 26 and 14 of 32 calls on the two short tasks, with an example in the description or without.
- **An append in `edit`, by an empty `old_text` or a field of its own.** An empty string that means the end of the file is a rule the model must remember, and a wrong one adds text in silence; a field gives `edit` two forms again.
- **Search and replace blocks in one string of plain text.** No call was refused, but 19 of 179 calls applied nothing, against 4 of 392 with the two strings: the model put 2 fixes in one call, wrote the second wrong, and the call applied neither. The format needs a parser of its own, and it saved calls but no cost.

---

## Consequences

A change at 9 places takes 9 calls and 5 requests, where the blocks took 1 and 3, and the cost stays within the same spread. One model was read, so a second model may move the numbers, and a form can come back as a variant of `gotato-eval`. Before the notes, no run that changed half a file used `write`, and each sent about 11 KB where the new file is 6 KB; whether the note moves the model to `write` is not yet verified.
