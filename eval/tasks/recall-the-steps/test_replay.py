"""Offline checks for attributing evidence in the rename task."""

import json
import unittest

import replay


def close(number, recap, merged=(), notice=""):
    parts = [{"metadata": {"gotato.tag": "recap"}, "text": recap}]
    if notice:
        parts.append({"metadata": {"gotato.tag": "system"}, "text": "<system:segment_closed>\n" + notice})
    return {"kind": "segment_closed", "segment": {
        "number": number, "recap": recap, "merged": [{"number": n} for n in merged],
        "messages": [{"parts": parts}],
    }}


def question(*numbers, calls=0):
    parts = [{"kind": "segment", "name": str(n)} for n in numbers]
    return [{"kind": "run_started", "run_id": "q"}, {"kind": "context_built", "run_id": "q", "parts": parts},
            {"kind": "run_ended", "status": "completed", "tool_calls": calls}]


class Replay(unittest.TestCase):
    def test_a_notice_can_answer_the_question_without_a_recap(self):
        events = [close(1, "status", notice="shop/cart.py and shop/money.py"), *question(1)]
        result = replay.analyze(events, '{"edited":["shop/cart.py","shop/money.py"]}')
        self.assertEqual(result["answer"]["expected"], 2)
        self.assertEqual(result["notice"]["expected"], 2)
        self.assertEqual(result["recap"]["expected"], 0)
        self.assertNotIn("cart.py", json.dumps(result))

    def test_a_second_merge_uses_the_previous_output_and_the_next_segment(self):
        events = [
            close(1, "tax.py cart.py"), close(2, "cart.py", notice="money.py"),
            close(3, "cart.py"), close(4, "cart.py", (1, 2)),
            close(5, "cart.py and emails.py", (1, 2, 3)), *question(5, calls=1),
        ]
        result = replay.analyze(events, '{"edited":["cart.py","emails.py"]}')
        first, second = result["merges"]
        self.assertEqual(first["source_recaps"]["expected"], 2)
        self.assertEqual(first["output"]["expected"], 1)
        self.assertEqual(second["sources"], [4, 3])
        self.assertEqual(second["source_recaps"]["expected"], 1)
        self.assertEqual(result["recap"], {"expected": 1, "other": 1})
        self.assertEqual(result["notice"]["expected"], 0)
        self.assertEqual(result["tool_calls"], 1)

    def test_missing_recap_leaves_the_digest_input_unknown(self):
        events = [close(1, ""), close(2, "tax.py"), close(3, "tax.py", (1, 2)), *question(3)]
        result = replay.analyze(events, "{}")
        self.assertNotIn("source_recaps", result["merges"][0])

    def test_later_rounds_cannot_change_what_the_question_started_with(self):
        events = [close(1, "cart.py"), close(2, "tax.py"), *question(1, 2, calls=1)]
        events[-1:-1] = [close(3, "tax.py", (1, 2)), question(3)[1]]
        result = replay.analyze(events, "{}")
        self.assertEqual(result["merges"], [])
        self.assertEqual(result["recap"]["expected"], 2)

    def test_only_stamped_file_facts_count_as_mechanical_evidence(self):
        event = close(1, "the rename is done")
        parts = event["segment"]["messages"][0]["parts"]
        parts.append({"metadata": {"gotato.tag": "segment", "gotato.segment_facts": "true"},
                      "text": "<segment n='1'>cart.py</segment>"})
        parts.append({"text": "Files changed in segment 1: emails.py"})
        result = replay.analyze([event, *question(1)], "{}")
        self.assertEqual(result["facts"], {"expected": 1, "other": 0})
        self.assertEqual(result["remaining"], {"expected": 0, "other": 1})

    def test_only_stamped_segment_topics_count_as_index_evidence(self):
        event = close(1, "tax.py", notice="money.py")
        parts = event["segment"]["messages"][0]["parts"]
        parts.extend([
            {"metadata": {"gotato.tag": "segment", "gotato.segment_topic": "2"},
             "text": "Topic: cart.py"},
            {"metadata": {"gotato.tag": "segment"}, "text": "Topic: tax.py"},
            {"metadata": {"gotato.segment_topic": "1"}, "text": "Topic: money.py"},
            {"metadata": {"gotato.tag": "segment", "gotato.segment_facts": "true"},
             "text": "discount.py"},
            {"text": "Files changed in segment 1: emails.py"},
        ])
        result = replay.analyze([event, *question(1)], "{}")
        self.assertEqual(result["index"], {"expected": 1, "other": 0})
        self.assertEqual(result["facts"], {"expected": 1, "other": 0})
        self.assertEqual(result["recap"], {"expected": 1, "other": 0})
        self.assertEqual(result["notice"], {"expected": 1, "other": 0})
        self.assertEqual(result["remaining"], {"expected": 2, "other": 1})

    def test_a_kept_reply_is_neither_a_recap_nor_a_notice(self):
        event = close(1, "discount.py")
        event["segment"]["messages"].append({"role": "assistant", "parts": [{"text": "shop/cart.py"}]})
        result = replay.analyze([event, *question(1)], '{"edited":["shop/cart.py","other.txt"]}')
        self.assertEqual(result["remaining"]["expected"], 1)
        self.assertEqual(result["recap"]["expected"], 1)
        self.assertEqual(result["notice"]["expected"], 0)
        self.assertEqual(result["answer"], {"expected": 1, "other": 1})

    def test_missing_evidence_cannot_count_as_zero(self):
        with self.assertRaises(ValueError):
            replay.analyze([close(1, "cart.py")], "{}")
        with self.assertRaises(ValueError):
            replay.analyze([close(3, "cart.py", (1, 2)), *question(3)], "{}")
