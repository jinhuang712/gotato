"""Customer accounts."""

import re

EMAIL = re.compile(r"^[^@\s]+@[^@\s]+\.[a-z]{2,}$")


class User:
    """A customer, by email address and region."""

    def __init__(self, email, region):
        if not EMAIL.match(email):
            raise ValueError(f"not an email address: {email}")
        self.email, self.region = email, region
