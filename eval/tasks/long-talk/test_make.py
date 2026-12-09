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
        """Each case number asked for stands in the prompt of its exhibit, and the last prompt names its key."""
        task, answers = make.build()
        self.assertEqual(len(task["prompts"]), make.EXHIBITS + 1)
        for key, number in answers.items():
            exhibit = int(key.split("_")[1])
            self.assertIn(f"Its case number is {number}.", task["prompts"][exhibit - 1])
            self.assertIn(f'"{key}"', task["prompts"][-1])


class TheCheckReadsAnAnswer(unittest.TestCase):
    """What the check takes as right."""

    def test_digits_count_and_a_guess_does_not(self):
        """A number among words is right; another number, "unknown" and a missing key are not."""
        answers = {"case_1": "4821", "case_2": "1000", "case_3": "2000", "case_4": "3000"}
        given = check.said('Here it is: {"case_1": "No. 4821", "case_2": "1001", "case_3": "unknown"} as asked.')
        self.assertEqual(check.wrong(answers, given), {"case_2": "1001", "case_3": "unknown", "case_4": None})
        self.assertEqual(check.said("no object here"), {})
        self.assertEqual(check.said("[1, 2] {broken}"), {})


if __name__ == "__main__":
    unittest.main()
