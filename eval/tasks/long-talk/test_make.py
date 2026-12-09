"""Checks that task.json and answers.json are what make.py writes, and that the check reads an answer as it says.

Run it from the repository's root with: python3 -m unittest discover -s eval/tasks/long-talk
"""
import json
import pathlib
import sys
import unittest

HERE = pathlib.Path(__file__).parent
sys.path.insert(0, str(HERE))

import check  # noqa: E402
import make  # noqa: E402


class TheTaskIsWhatTheScriptWrites(unittest.TestCase):
    """The files of the task against the script that writes them."""

    def test_the_files_are_the_script_s(self):
        """A number changed in make.py without running it again fails here."""
        task, answers = make.build()
        self.assertEqual(json.loads((HERE / "task.json").read_text()), task)
        self.assertEqual(json.loads((HERE / "answers.json").read_text()), answers)

    def test_every_answer_is_told_once_and_asked_for(self):
        """Each answer stands once in the prompt of its exhibit, in a sentence that names it, and the last prompt names its key."""
        task, answers = make.build()
        self.assertEqual(len(task["prompts"]), make.EXHIBITS + 1)
        self.assertTrue(any(key.startswith("photo_") for key in answers))
        for key, want in answers.items():
            kind, exhibit = key.split("_")
            prompt = task["prompts"][int(exhibit) - 1]
            told = f"The case number of exhibit {exhibit} is {want}." if kind == "case" else f"photograph of a {want} from below"
            self.assertEqual(prompt.count(told), 1, key)
            self.assertIn(f'"{key}"', task["prompts"][-1])

    def test_every_prompt_tells_one_photograph(self):
        """The sentence asked about is told once in each prompt, so nothing marks the prompts that are asked about."""
        task, _ = make.build()
        for prompt in task["prompts"][:-1]:
            self.assertEqual(prompt.count("The insurance form wants a photograph of"), 1)


class TheCheckReadsAnAnswer(unittest.TestCase):
    """What the check takes as right."""

    def test_digits_count_and_a_guess_does_not(self):
        """A number among words and a thing by its name are right; another number or thing, "unknown" and a missing key are not."""
        answers = {"case_1": "4821", "case_2": "1000", "case_3": "2000", "case_4": "3000", "photo_5": "stone lamp", "photo_6": "glass eye"}
        given = check.said('Here it is: {"case_1": "No. 4821", "case_2": "1001", "case_3": "unknown", "photo_5": "A Stone Lamp.", "photo_6": "a tin soldier"} as asked.')
        self.assertEqual(check.wrong(answers, given), {"case_2": "1001", "case_3": "unknown", "case_4": None, "photo_6": "a tin soldier"})
        self.assertEqual(check.said("no object here"), {})
        self.assertEqual(check.said("[1, 2] {broken}"), {})


if __name__ == "__main__":
    unittest.main()
