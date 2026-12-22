"""Writes the six contracts of this task into files/contracts and their answers into expected.json.

A contract is a folder. agreement.md holds plain clauses with five terms among
them. Two amendments change some of the terms: by a fraction, by a reference to
another clause, for a time that has passed, or by taking an earlier change back.
minutes.md holds 24 monthly meetings, where complaints are raised, settled and
raised again. The answers follow from reading a contract to its end, no two
contracts depend on each other, and all six together are about 240 KB. Run it
from anywhere: python3 make.py
"""
import json
import random
import textwrap
from pathlib import Path

HERE = Path(__file__).resolve().parent
WIDTH = 100
TERMS = ("notice_days", "liability_cap_eur", "increase_cap_percent", "renewal_months", "payment_days")
MEETINGS = 24
ITEMS_PER_MEETING = 6
COMPLAINTS_PER_CONTRACT = 8
WISHES_PER_CONTRACT = 2
DECEMBER = 12
FIRST_MEETING = (2024, 11)
MONTHS = ("January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December")

# Clauses every contract draws from. {work} is what the Supplier does, {place}
# where, {people} who does it; {a}, {b} and {c} are numbers that answer nothing.
CLAUSES = {
    "The work": [
        "The Supplier carries out {work} at {place} with care and in the manner the parties described in the schedule of work, which forms part of this agreement and is read together with it.",
        "The Customer may ask for a change to the schedule of work. The Supplier answers within {a} working days and says what the change would mean for the price and for the time the work takes.",
        "A change to the schedule counts once both parties have signed it. Until then the Supplier goes on with the work as it was described before.",
        "The Supplier keeps a daily record of the work and shows it to the Customer on request. The record names the {people} who were present and anything that kept them from their work.",
        "Work that falls outside the schedule is priced beforehand. The Customer does not owe anything for extra work that it did not order in writing, even when the work was useful to it.",
        "The Supplier may not hand over the whole of the work to someone else. It may use a subcontractor for a part of it when it has told the Customer the name {b} days before that subcontractor starts.",
        "The Supplier answers for what a subcontractor does as if it had done it itself, and sees to it that a subcontractor accepts the duties of this agreement that touch its part.",
        "When the Customer finds that a part of the work was not done, or was done badly, it says so within {c} days, and the Supplier puts it right at its own cost at the first occasion.",
    ],
    "People and access": [
        "The Customer gives the {people} access to {place} at the hours the parties agreed. A delay that comes from a locked door or a missing pass is not a delay of the Supplier.",
        "The Supplier chooses {people} who are trained for the work and who may lawfully do it. It gives the Customer a list of their names and keeps the list up to date.",
        "The Customer may ask for a person to be replaced when it has a fair reason, which it states. The Supplier replaces that person within {a} working days.",
        "Everyone who works at {place} follows the house rules, wears a visible badge, and leaves when an alarm sounds. The Customer explains the house rules on the first day.",
        "The Supplier pays its {people} on time and at no less than the rates that the law and any collective agreement ask for. It shows proof of this once a year if the Customer asks.",
        "Neither party tries to hire the staff of the other while this agreement runs and for {c} months after it ends, unless the person answered an open advertisement.",
        "Keys, passes and codes stay the property of the Customer. The Supplier reports a lost key within {b} hours and pays for the change of the lock.",
    ],
    "Material and equipment": [
        "The Supplier brings the equipment it needs and keeps it in a safe state. Equipment that is left at {place} overnight stays there at the risk of the Supplier.",
        "The Customer provides water, power and a room that can be locked, at no charge, as far as the work needs them. The Supplier does not use them for anything else.",
        "Material that the Supplier uses meets the standards that apply to it on the day of use. A data sheet for each product is kept where the {people} can read it.",
        "The Supplier inspects its equipment every {a} months and keeps the reports for {b} years. A machine that fails an inspection is not used until it has been repaired.",
        "Waste that comes from the work is taken away by the Supplier, sorted as the rules of the place ask, and not left in the containers of the Customer.",
    ],
    "Quality": [
        "The parties meet every {a} weeks to talk about the work. The Supplier writes a short note of each meeting and sends it to the Customer within {b} days.",
        "Once in each quarter the parties walk through {place} together and mark the state of the work on a list of {c} points. The list is signed by both.",
        "When fewer than nine in ten points on the list are in order, the Supplier writes a plan that says what it will do and by when, and the parties repeat the walk after {b} days.",
        "A complaint is answered within {a} working days. The answer says what happened, what was done about it, and what will keep it from happening again.",
        "The Customer may have the work examined by someone from outside. It announces this {c} days ahead, and pays for the examination unless it shows a serious failing.",
    ],
    "Price and invoices": [
        "The prices are in the price list, which forms part of this agreement. They are without tax, and they include travel, equipment, material and the planning of the work.",
        "The Supplier sends one invoice each month for the work of the month before. The invoice names the order, the period and the hours, and is sent to the address the Customer gave.",
        "An invoice that lacks one of these is sent back within {a} days, and counts as received only once the Supplier has sent a complete one.",
        "The Customer may hold back the part of an invoice that it disputes. It says why within {b} days and pays the rest as if there were no dispute.",
        "When a payment is late the Supplier may ask for interest at the rate the law sets. It sends a reminder first and gives the Customer {a} more days.",
    ],
    "Information and secrecy": [
        "Each party keeps to itself what it learns about the other through this agreement, unless it is public, the law asks for it, or the other party has agreed that it may be shared.",
        "This duty goes on for {c} years after the agreement ends. Papers and files that hold such information are given back or destroyed within {b} days of a request.",
        "The Supplier handles personal data only for the purpose of this agreement and only as the Customer asks, and tells the Customer within {a} hours when such data may have been lost or seen by others.",
        "Neither party uses the name or the mark of the other in advertising without written permission, which may be taken back at any time with {b} days for the change.",
        "The Supplier may keep one copy of its records for as long as the law asks it to keep them. The duty of secrecy covers that copy too.",
    ],
    "Insurance and damage": [
        "The Supplier holds insurance for damage it may cause to people and to things, with a recognized insurer, and shows a certificate at the start of each year.",
        "The Supplier reports damage to the Customer on the day it finds it, and at the latest {a} days after it happened. The report says where, when and how the damage came about.",
        "Each party takes reasonable steps to keep damage small. A party that lets damage grow when it could have stopped it bears the part that grew.",
        "A party is not liable for a failure that comes from an event outside its control, such as a flood, a strike in another trade or an order of an authority, for as long as that event lasts.",
        "When such an event lasts longer than {b} days, the parties talk about how the work can go on, and the Customer may have the work done by someone else in the meantime.",
    ],
    "General": [
        "Changes to this agreement are made in writing and signed by both parties. A message by e-mail is enough for a change of contact, and is not enough for anything else.",
        "When a part of this agreement turns out to be void, the rest stays in force, and the parties put in its place a rule that comes closest to what they meant.",
        "A party that does not use a right for some time does not lose it. Nor does one that has let a failing pass once have to let it pass again.",
        "The parties try to settle a dispute by talking first. If that has not worked after {a} weeks, either may go to the court at the place where the Customer has its seat.",
        "Letters go to the address at the head of this agreement. A party that moves tells the other {b} days before it does.",
        "The headings are there to help the reader and carry no meaning of their own. The schedule, the price list and the amendments are parts of this agreement.",
    ],
}

# Each contract: the words that fill the clauses, the clause that states each
# term and the section it stands in, the amendments in order, and the answers.
CONTRACTS = {
    "cleaning": {
        "title": "Agreement for the cleaning of offices",
        "work": "the cleaning of the offices", "place": "the office building", "people": "cleaners",
        "terms": [
            ("General", "This agreement began on 1 June 2023 for two years. When neither party ends it, it goes on for a further year each time."),
            ("General", "A party that does not want the agreement to go on says so in writing no later than ninety days before the running term is over."),
            ("Insurance and damage", "What the Supplier owes the Customer for damage in any one year is limited to two hundred and fifty thousand euros, except where it acted on purpose."),
            ("Price and invoices", "The Supplier may raise its prices once a year, on 1 January, by the rise in wages in its trade and never by more than four percent."),
            ("Price and invoices", "The Customer pays a complete invoice within thirty days of receiving it."),
        ],
        "amendments": [
            ("14 February 2025", [
                "The time by which a party must say that it does not want the agreement to go on is shortened by a third.",
                "The limit on what the Supplier owes for damage in one year is doubled.",
                "The walk through the building takes place every second month in place of once in each quarter.",
            ]),
            ("20 January 2026", [
                "Point 2 of Amendment 1 is withdrawn, and is treated as if it had never been agreed.",
                "Invoices that the Customer receives on or after 1 March 2026 are paid within forty-five days.",
                "The Supplier uses products without perfume on the third floor.",
            ]),
        ],
        "answers": (60, 250_000, 4, 12, 45),
    },
    "freight": {
        "title": "Agreement for the carriage of goods",
        "work": "the carriage of goods between the warehouses", "place": "the loading docks", "people": "drivers",
        "terms": [
            ("The work", "The agreement started on 1 October 2022 and runs for three years. After that it continues for periods of twenty-four months, one after another, until a party ends it."),
            ("The work", "To end it at the close of a period, a party writes to the other at least one hundred and twenty days before that day."),
            ("Insurance and damage", "For all loss and damage within a calendar year taken together, the Supplier is liable up to four hundred thousand euros."),
            ("Price and invoices", "On 1 April of each year the rates follow the price index for road transport. A rise above six percent is not passed on."),
            ("Price and invoices", "Payment is due sixty days after the invoice has arrived."),
        ],
        "amendments": [
            ("3 September 2024", [
                "Each period by which the agreement continues lasts half as long as first agreed.",
                "The most by which the rates may rise in a year is lowered by two and a half percentage points.",
                "Goods on pallets are counted at the dock and no longer at the gate.",
            ]),
            ("28 November 2025", [
                "For invoices that arrive in December 2025, January 2026 and February 2026, payment is due after thirty days. This point ends by itself after that.",
                "A party that wants to end the agreement writes to the other thirty days earlier than it had to before.",
                "The Supplier may use the northern dock on Saturdays.",
            ]),
        ],
        "answers": (150, 400_000, 3.5, 12, 60),
    },
    "payroll": {
        "title": "Agreement for the running of payroll",
        "work": "the monthly payroll and the keeping of its archive", "place": "the offices of the Customer", "people": "payroll clerks",
        "terms": [
            ("Quality", "This agreement took effect on 1 January 2024 for one year and renews itself for successive terms of twelve months."),
            ("Quality", "Either party can prevent a renewal by a letter that reaches the other sixty days or more before the term runs out. This holds for the payroll and for the archive alike."),
            ("Insurance and damage", "The Supplier makes good the damage that an error of its own causes, up to one million euros a year in all."),
            ("Price and invoices", "The fee per payslip can go up at each renewal, by three percent at the most."),
            ("Price and invoices", "Fees are payable fourteen days after the Customer has the invoice."),
        ],
        "amendments": [
            ("12 May 2025", [
                "For the archive alone, a letter that prevents a renewal must arrive one hundred and eighty days before the term runs out. The payroll is not touched by this point.",
                "If the Supplier obtains the certificate for information security by 30 September 2025, the most it has to make good in a year falls to seven hundred and fifty thousand euros from that day.",
                "Payslips are sent in electronic form unless an employee asks for paper.",
            ]),
            ("9 December 2025", [
                "The parties note that the Supplier obtained the certificate on 17 November 2025. Point 2 of Amendment 1 has therefore not taken effect and will not.",
                "From the renewal of 1 January 2026 on, the fee per payslip goes up by two percent at the most.",
                "Beginning with the same renewal, a term lasts eighteen months in place of twelve.",
            ]),
        ],
        "answers": (60, 1_000_000, 2, 18, 14),
    },
    "hosting": {
        "title": "Agreement for the hosting of servers",
        "work": "the hosting and the upkeep of the servers", "place": "the data center", "people": "technicians",
        "terms": [
            ("General", "The first term runs from 1 July 2021 to 30 June 2024. The agreement is then extended, each time by thirty-six months."),
            ("General", "An extension does not take place if one party tells the other in writing, thirty days before it would begin or earlier, that it does not want it."),
            ("Insurance and damage", "Whatever the ground, the Supplier does not have to pay more than two million euros for the damage of one contract year."),
            ("Price and invoices", "The Supplier may adjust the monthly fee each July. An adjustment upwards stays within five percent of the fee before it."),
            ("Price and invoices", "The Customer has thirty days from receipt to pay an invoice."),
        ],
        "amendments": [
            ("2 December 2024", [
                "A party that does not want an extension has to say so three times as long before it would begin as was first agreed.",
                "The Customer has twenty-one days to pay.",
                "Backups are kept in a second building at least forty kilometers away.",
            ]),
            ("16 February 2026", [
                "The most the Supplier has to pay for the damage of one contract year is reduced by a quarter.",
                "The days that the Customer has to pay an invoice are counted from the day it arrives by e-mail. Their number stays as Amendment 1 has it.",
                "For adjustments from July 2027 on, eight percent takes the place of the figure in the agreement.",
            ]),
        ],
        "answers": (90, 1_500_000, 5, 36, 21),
    },
    "catering": {
        "title": "Agreement for the running of the canteen",
        "work": "the running of the canteen", "place": "the canteen and its kitchen", "people": "cooks and servers",
        "terms": [
            ("Quality", "The agreement holds from 1 September 2024 for one year, and after that for half a year at a time, for as long as no party has ended it."),
            ("Quality", "Who wants to end it with the running term gives the other party word in writing forty-five days ahead."),
            ("Material and equipment", "If the Supplier wants to cook in another kitchen, even for a short time, it tells the Customer seventy-five days before."),
            ("Insurance and damage", "The Supplier's liability for the whole of a year goes no further than one hundred thousand euros."),
            ("Price and invoices", "Menu prices may rise once in twelve months, by no more than two and a half percent."),
            ("Price and invoices", "The Customer settles each invoice within ten days."),
        ],
        "amendments": [
            ("25 August 2025", [
                "Who wants to end the agreement gives word as long ahead as the Supplier must when it wants to cook in another kitchen.",
                "A dish without meat is offered every day.",
                "The canteen opens a quarter of an hour earlier on Mondays.",
            ]),
            ("11 March 2026", [
                "The Supplier's liability for the whole of a year is raised to three times the amount first agreed.",
                "From its next prolongation on, the agreement goes on for a quarter of a year at a time.",
                "Guests of the Customer pay the same prices as its staff.",
            ]),
        ],
        "answers": (75, 300_000, 2.5, 3, 10),
    },
    "guarding": {
        "title": "Agreement for the guarding of the site",
        "work": "the guarding of the site by day and by night", "place": "the site and its gates", "people": "guards",
        "terms": [
            ("People and access", "This agreement was made for the time from 1 May 2023 to 30 April 2025. It is prolonged by twelve months at a time when no party objects."),
            ("People and access", "An objection is made in writing, and reaches the other party not later than one hundred and eighty days before the prolongation."),
            ("Insurance and damage", "The Supplier compensates damage up to a sum of eight hundred thousand euros for all events of a year."),
            ("Price and invoices", "Hourly rates may be raised every May, and the raise is limited to four and a half percent."),
            ("Price and invoices", "Invoices are paid within forty days of their receipt."),
        ],
        "amendments": [
            ("7 January 2025", [
                "An objection to a prolongation reaches the other party not later than ninety days before it.",
                "A prolongation lasts twenty-four months.",
                "The guards walk their round at the northern fence twice a night.",
            ]),
            ("30 October 2025", [
                "This amendment takes the place of the whole of Amendment 1. Where it is silent, the agreement applies again as it was first signed.",
                "A prolongation lasts eighteen months.",
                "Ten days are added to the time in which invoices are paid.",
            ]),
        ],
        "answers": (180, 800_000, 4.5, 18, 50),
    },
}

# What a meeting talks about beside the complaints. None of it answers anything.
ITEMS = [
    "The Supplier went through the work of the past month. Of {c} visits that were planned, {b} took place on the day itself and the rest within the same week. The Customer had no remarks about the order of the visits.",
    "Two of the {people} have left and two others have started. They were shown around {place} on their first morning, and their names were added to the list that the reception keeps.",
    "The parties looked at the plan for the weeks ahead. Around the holidays fewer {people} are at work, so that some of the work moves to the week after. The Customer will tell its staff.",
    "The Customer is going to paint a part of {place}. The work there pauses for {a} days, and the Supplier uses the time for tasks elsewhere that had been waiting.",
    "The Supplier asked whether the storage room could be used in the afternoon as well. The Customer sees no difficulty, as long as the door is locked and the light is switched off at the end.",
    "The list of the last walk was gone through point by point. {c} points were looked at, and {a} of them need some care. None of them is urgent, and they will be looked at again at the next walk.",
    "A new machine has been ordered and should arrive in {a} weeks. Until then the Supplier borrows one from another site, which does the same work and makes a little more noise.",
    "The Customer passed on a word of thanks from the second floor, where the {people} had helped to carry a table. The Supplier will let them know.",
    "The parties talked about the weather. The way from the gate was slippery on {a} mornings, and the caretaker has now put a box of sand beside the steps.",
    "The Supplier has brought the data sheets up to date. A folder with {b} sheets is kept in the storage room, and an electronic copy went to the Customer after the meeting.",
    "The training on safe lifting took place. {b} of the {people} took part, and the others follow in the spring. The trainer left a short leaflet, which hangs beside the lockers.",
    "The Customer asked how the hours are recorded. The Supplier showed the form that the {people} fill in at the end of a shift, and explained who checks it and when it goes to the office.",
    "A delivery stood in front of the side entrance for {a} hours. The driver had the wrong address. The reception now has a telephone number to call when this happens again.",
    "The fire drill is planned for next month. The {people} take part like everyone else and gather at the meeting point behind the building. The Customer sends the date a week ahead.",
    "The Supplier told of a change in its office. Questions about planning now go to a new colleague, who introduced herself and will come along to the next meeting.",
    "The numbers of the past quarter were compared with those of the year before. The hours are about the same, and the use of material went down by {a} percent. The parties are pleased with that.",
    "There was a question about the lights in the corridor, which go out after {a} minutes. The Customer will ask the technician whether the time can be set a little longer in the evening.",
    "The Supplier would like to try a different order of work on Wednesdays. The Customer agrees to a trial of {a} weeks and would like to hear how it went before anything is fixed.",
]

# What the parties wished for and never signed: it changes no term.
WISHES = [
    "The Customer would like to have ninety days to pay an invoice. The Supplier said that it could not agree to that, and the parties left it there.",
    "The Supplier would like to raise its prices by nine percent this once. The Customer said no. The rule in the agreement stays as it is.",
    "The parties wondered whether a longer renewal of forty-eight months would suit both. They will come back to it when there is a reason to, and signed nothing.",
    "The Customer asked whether the Supplier would accept a liability of five million euros. The Supplier will not, since its insurer does not cover it.",
]

# What a complaint can be about.
SUBJECTS = [
    "the late start on Monday mornings", "the noise before seven", "the stain at the main entrance", "the two invoices for one week",
    "the van in the fire lane", "the side door that was left open overnight", "the tone of a supervisor towards the reception",
    "the broken lamp near the stairs", "the boxes in the corridor", "the monthly report that came too late",
    "the pass that was handed to the wrong person", "the smell in the lift", "the missing signs on the wet floor", "the unanswered telephone at weekends",
]
RAISED = [
    "The Customer complained about {x}. The Supplier will look into it.",
    "A complaint came in about {x}. The Supplier took note of it and will find out how this could happen.",
    "The Customer is not content with {x}, and wishes this to be recorded as a complaint.",
]
KEPT = [
    "On {x} the Supplier reported some progress. The Customer wants to see more before it lets the matter go.",
    "The Supplier has a plan for {x}. The parties will see next time whether it helps.",
]
SETTLED = [
    "The Customer is now content about {x}, and that complaint is closed.",
    "The parties agree that {x} has been dealt with.",
    "Nothing more was heard about {x}. The Customer regards the matter as done.",
]
BACK = [
    "The Customer brought up {x} once more. What had been done about it did not last, and the complaint stands again.",
    "There is trouble again with {x}, so the parties take up the complaint a second time.",
]


def complaints(draw, meetings):
    """The lines about complaints of each meeting, and how many complaints are open after the last."""
    lines = [[] for _ in range(meetings)]
    still_open = 0
    for subject in draw.sample(SUBJECTS, COMPLAINTS_PER_CONTRACT):
        fate = draw.choice(["settled", "settled", "open", "back", "settled again"])
        steps = {"settled": [RAISED, KEPT, SETTLED], "open": [RAISED, KEPT], "back": [RAISED, SETTLED, BACK], "settled again": [RAISED, SETTLED, BACK, SETTLED]}[fate]
        for at, step in zip(sorted(draw.sample(range(meetings), len(steps))), steps, strict=True):
            lines[at].append(draw.choice(step).format(x=subject))
        still_open += fate in ("open", "back")
    return lines, still_open


def minutes(name, contract):
    """The minutes of a contract's meetings, and how many complaints are open after the last."""
    draw = random.Random(name + " minutes")
    said, still_open = complaints(draw, MEETINGS)
    for at, wish in zip(draw.sample(range(MEETINGS), WISHES_PER_CONTRACT), draw.sample(WISHES, WISHES_PER_CONTRACT), strict=True):
        said[at].append(wish)
    out = [f"# Minutes of the monthly meetings: {contract['title'].lower()}", ""]
    year, month = FIRST_MEETING
    for number, lines in enumerate(said, 1):
        out += [f"## Meeting {number}, {draw.randint(3, 27)} {MONTHS[month - 1]} {year}", ""]
        items = [item.format(a=draw.randint(2, 9), b=draw.randint(11, 28), c=draw.randint(31, 58), people=contract["people"], place=contract["place"]) for item in draw.sample(ITEMS, ITEMS_PER_MEETING)]
        for line in lines:
            items.insert(draw.randint(0, len(items)), line)
        for part, item in enumerate(items, 1):
            out += [textwrap.fill(f"{part}. {item}", WIDTH, break_on_hyphens=False), ""]
        year, month = (year + 1, 1) if month == DECEMBER else (year, month + 1)
    return "\n".join(out).rstrip() + "\n", still_open


def sections(name, contract):
    """The sections of a contract, each its clauses in a drawn order with the terms among them."""
    draw = random.Random(name)
    for section, pool in CLAUSES.items():
        clauses = [
            clause.format(a=draw.randint(2, 9), b=draw.randint(11, 28), c=draw.randint(31, 58), **{k: contract[k] for k in ("work", "place", "people")})
            for clause in draw.sample(pool, len(pool))
        ]
        # The terms keep their order, since a later one can lean on an earlier one.
        places = sorted(draw.randint(1, len(clauses)) for own, _ in contract["terms"] if own == section)
        own = [text for where, text in contract["terms"] if where == section]
        for shift, (at, text) in enumerate(zip(places, own, strict=True)):
            clauses.insert(at + shift, text)
        yield section, clauses


def agreement(name, contract):
    """The text of a contract as it was first signed."""
    out = [f"# {contract['title']}", "", "Between the Customer and the Supplier.", ""]
    for number, (section, clauses) in enumerate(sections(name, contract), 1):
        out += [f"## {number}. {section}", ""]
        for part, clause in enumerate(clauses, 1):
            out += [textwrap.fill(f"{number}.{part} {clause}", WIDTH, break_on_hyphens=False), ""]
    return "\n".join(out).rstrip() + "\n"


def amendment(number, date, points, contract):
    """The text of one amendment."""
    out = [f"# Amendment {number} to the {contract['title'].lower()}", "", f"Signed by both parties on {date}.", ""]
    for part, point in enumerate(points, 1):
        out += [textwrap.fill(f"{part}. {point}", WIDTH, break_on_hyphens=False), ""]
    return "\n".join(out).rstrip() + "\n"


def write(task, contracts):
    """Writes the folder of every contract and the answers into the folder of a task."""
    answers = {}
    for name, contract in contracts.items():
        folder = task / "files" / "contracts" / name
        folder.mkdir(parents=True, exist_ok=True)
        text, still_open = minutes(name, contract)
        (folder / "agreement.md").write_text(agreement(name, contract))
        (folder / "minutes.md").write_text(text)
        for number, (date, points) in enumerate(contract["amendments"], 1):
            (folder / f"amendment-{number}.md").write_text(amendment(number, date, points, contract))
        answers[name] = dict(zip(TERMS, contract["answers"], strict=True)) | {"open_complaints": still_open}
    (task / "expected.json").write_text(json.dumps(answers, indent=2) + "\n")


if __name__ == "__main__":
    write(HERE, CONTRACTS)
