"""Writes the twelve contracts of this task into files/contracts and their answers into expected.json.

They are the six of compare-contracts and six more, written by the make.py of
that task. All twelve together are about 470 KB, more than the window that
task.json states can hold beside the work on them. Run it from anywhere:
python3 make.py
"""
import importlib.util
from pathlib import Path

HERE = Path(__file__).resolve().parent

MORE = {
    "gardening": {
        "title": "Agreement for the care of the grounds",
        "work": "the care of the lawns and trees", "place": "the grounds", "people": "gardeners",
        "terms": [
            ("General", "This agreement runs from 1 March 2022 to 29 February 2024, and is renewed for two years at a time when no party has given notice."),
            ("General", "Notice against a renewal is given in writing one hundred days before the running term ends, or earlier."),
            ("Insurance and damage", "The Supplier's liability for damage is capped at three hundred thousand euros a year."),
            ("Price and invoices", "Once a year the Supplier may raise its prices, by no more than five percent."),
            ("Price and invoices", "Invoices are due twenty-eight days after receipt."),
        ],
        "amendments": [
            ("10 October 2024", [
                "Notice against a renewal is given eighty days before the running term ends, or earlier.",
                "The cap on the Supplier's liability is raised by one half.",
                "The hedges are cut twice a year in place of once.",
            ]),
            ("5 February 2026", [
                "Point 1 of Amendment 1 holds for the renewal of 1 March 2026 only. For every later renewal the time first agreed counts again.",
                "Until 28 February 2027 the Supplier may raise its prices by no more than three percent. After that the figure of the agreement applies again.",
                "The leaves are swept from the paths before eight in the morning.",
            ]),
        ],
        "answers": (100, 450_000, 3, 24, 28),
    },
    "lifts": {
        "title": "Agreement for the upkeep of the lifts",
        "work": "the upkeep of the lifts", "place": "the two towers", "people": "mechanics",
        "terms": [
            ("General", "The agreement began on 1 April 2023 for twelve months, and is continued for one year at a time until a party ends it."),
            ("General", "A party ends it at the close of the running term by writing to the other at least sixty days before."),
            ("Insurance and damage", "In any one year the Supplier answers for damage up to one million two hundred thousand euros."),
            ("Price and invoices", "The yearly fee may rise by up to three and a half percent when wages in the trade have risen."),
            ("Price and invoices", "An invoice is paid within twenty days of its arrival."),
        ],
        "amendments": [
            ("15 January 2025", [
                "An invoice is paid within as many days as a party has to write ahead to end the agreement.",
                "The amount up to which the Supplier answers for damage in a year is lowered by two hundred thousand euros.",
                "The lift to the roof is stopped at night.",
            ]),
            ("22 June 2026", [
                "To end the agreement, a party writes to the other at least seventy-five days before the close of the running term. The time in which an invoice is paid does not follow this change and stays as it was the day before.",
                "Beginning with the next time it is continued, the agreement is continued for nine months at a time.",
                "The mechanics announce themselves at the gate.",
            ]),
        ],
        "answers": (75, 1_000_000, 3.5, 9, 60),
    },
    "translation": {
        "title": "Agreement for the translation of documents",
        "work": "the translation of manuals and letters", "place": "the offices of the Customer", "people": "translators",
        "terms": [
            ("Quality", "The agreement applies from 1 January 2025 for a first term of six months. It is then renewed for six months each time."),
            ("Quality", "Whoever does not want a renewal says so in writing at least forty days before it."),
            ("Insurance and damage", "The damage that the Supplier has to make good in a year ends at one hundred and fifty thousand euros."),
            ("Price and invoices", "The price per line may be raised once a year, by not more than two percent."),
            ("Price and invoices", "The Customer pays within thirty-five days of receiving an invoice."),
        ],
        "amendments": [
            ("30 May 2025", [
                "Whoever does not want a renewal says so at least half as many days before it as first agreed.",
                "The renewals of 1 July 2025 and 1 January 2026 last six months each. Every renewal after them lasts twelve months.",
                "The translators keep a list of the words that the Customer prefers.",
            ]),
            ("18 September 2026", [
                "The damage that the Supplier has to make good in a year ends at twice the amount named in the agreement, and from 1 January 2028 on at four times that amount.",
                "The Customer pays an invoice five days sooner than it had to before.",
                "Letters of a single page are translated within two days.",
            ]),
        ],
        "answers": (20, 300_000, 2, 12, 30),
    },
    "laundry": {
        "title": "Agreement for the washing of work clothes",
        "work": "the washing and mending of work clothes", "place": "the changing rooms", "people": "laundry workers",
        "terms": [
            ("People and access", "This agreement was concluded on 1 August 2023 for one year. It goes on for fifteen months at a time if nobody ends it."),
            ("People and access", "To end it, a party sends a letter that arrives at least fifty days before the running term is over."),
            ("Insurance and damage", "For damage in the course of a year the Supplier pays at most ninety thousand euros."),
            ("Price and invoices", "A raise of the prices may not go beyond seven percent, and there is one raise a year at the most."),
            ("Price and invoices", "Invoices are to be paid within eighteen days."),
        ],
        "amendments": [
            ("2 April 2025", [
                "A raise of the prices may not go beyond four percent.",
                "For damage in the course of a year the Supplier pays at most one hundred and twenty thousand euros.",
                "Shirts come back folded and no longer on hangers.",
            ]),
            ("14 November 2025", [
                "Of Amendment 1 only the point about the prices stays in force. Its other points are canceled.",
                "The fifty days for the letter that ends the agreement become sixty-five.",
                "One week is added to the time in which invoices are to be paid.",
            ]),
        ],
        "answers": (65, 90_000, 4, 15, 25),
    },
    "printing": {
        "title": "Agreement for the printing of brochures",
        "work": "the printing of brochures and forms", "place": "the print shop", "people": "printers",
        "terms": [
            ("The work", "The agreement runs for two years from 1 February 2024, and is prolonged by six months each time unless a party has objected."),
            ("The work", "An objection is in time when it arrives fifty-six days before the prolongation or earlier."),
            ("Insurance and damage", "The Supplier's duty to pay for damage stops at five hundred thousand euros in a year."),
            ("Price and invoices", "The price list may go up every January, by three percent at the very most."),
            ("Price and invoices", "The Customer has fifty days to pay an invoice."),
        ],
        "amendments": [
            ("9 September 2025", [
                "The agreement is prolonged by ten months each time.",
                "To pay an invoice, the Customer has the same number of days as lie between the last day for an objection and the prolongation.",
                "The first copy of each brochure is sent to the Customer before the rest is printed.",
            ]),
            ("3 March 2026", [
                "The most by which the price list may go up is raised by one percentage point.",
                "In every year that begins on or after 1 February 2027, the Supplier's duty to pay for damage stops at six hundred thousand euros. Until then the sum of the agreement applies.",
                "Forms are printed on recycled paper.",
            ]),
        ],
        "answers": (56, 500_000, 4, 10, 56),
    },
    "waste": {
        "title": "Agreement for the removal of waste",
        "work": "the removal of waste and old paper", "place": "the yard", "people": "loaders",
        "terms": [
            ("General", "The agreement is in force from 1 January 2023 for three years, and then for one year after the other until a party ends it."),
            ("General", "A party may end it with the last day of a term when it has said so in writing at least one hundred and fifty days before."),
            ("Material and equipment", "A party that wants another size of container says so twenty days before the exchange."),
            ("Insurance and damage", "In each year the Supplier bears the damage up to seven hundred thousand euros."),
            ("Price and invoices", "The fee for a container may rise by at most six percent from one year to the next."),
            ("Price and invoices", "Invoices are payable twenty-four days after they arrive."),
        ],
        "amendments": [
            ("11 April 2024", [
                "The one hundred and fifty days for ending the agreement are reduced to one hundred and ten.",
                "In each year the Supplier bears the damage up to nine hundred thousand euros.",
                "Glass is collected apart from the rest.",
            ]),
            ("27 August 2026", [
                "The figure in point 1 of Amendment 1 was a mistake of writing. The parties had agreed on one hundred and thirty days, and that figure counts from the start.",
                "The fee for a container may rise by at most half the percentage first agreed.",
                "Invoices are payable six days later than before.",
            ]),
        ],
        "answers": (130, 900_000, 3, 12, 30),
    },
}


def sibling():
    """The make.py of compare-contracts, which knows how a contract is written."""
    spec = importlib.util.spec_from_file_location("contracts", HERE.parent / "compare-contracts" / "make.py")
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


if __name__ == "__main__":
    contracts = sibling()
    contracts.write(HERE, contracts.CONTRACTS | MORE)
