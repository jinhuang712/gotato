"""Sends a mail to a customer, tried again when the server is busy."""
import smtplib

from shop import settings


def send(to, subject, body):
    for attempt in range(settings.EMAIL_RETRIES + 1):
        try:
            with smtplib.SMTP("localhost") as server:
                server.sendmail(settings.EMAIL_SENDER, [to], "Subject: " + subject + "\n\n" + body)
            return True
        except smtplib.SMTPServerDisconnected:
            continue
    return False
