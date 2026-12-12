"""The emails the shop sends."""


def order_confirmation(user, display_total):
    """The confirmation email of an order, as text."""
    return f"To: {user.email}\nSubject: Your order\n\nThank you. Your total is {display_total}.\n"
