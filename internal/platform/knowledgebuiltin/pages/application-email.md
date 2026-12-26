# Email to the customers of an application or a site

An application or a site built on the platform is a product of its own. Mail to
its customers goes out under that product's name and domain, through an email
service the product has an account with. The platform reaches the service as an
`api` connection, and a script calls it with
`platform.call("api_invoke_endpoint", ...)`.

`notify` and `platform.notify` are for the people who use the platform and the
people who run what is built on it. They send from the platform's own address,
and reach people who sign in here or channels an administrator made.

```mermaid
flowchart LR
  O["an order, a form<br/>submission, an issue<br/>of the newsletter"] --> S["a script"]
  S -- "platform.call<br/>api_invoke_endpoint" --> E["the application's<br/>email service"] --> C["customers, subscribers,<br/>people who filled in a form"]
  S -- "platform.notify" --> N["people and channels<br/>of the platform"] --> T["the team,<br/>the site's owner"]
```

## Which one sends it

| Message | Sent with |
|---|---|
| Tell a site's owner that someone filled in the contact form | `platform.notify`: running the site is part of the work here |
| Tell the team that a job failed or a report is ready | `platform.notify` |
| Send a customer an order confirmation, or say that an order shipped | the application's email service connection |
| Email the person who filled in a form a confirmation | the application's email service connection |
| Send a newsletter to subscribers | the application's email service connection |

One event often needs both. A new contact form submission tells the sales team
with `platform.notify` and confirms to the sender through the connection.

`notify` with a customer's address in `people` is refused: they are nobody in
this platform's user directory. An email channel does not reach them either. It
mails the fixed list an administrator entered, and ignores `data`.

## The connection

An administrator adds the email service once, as
mcp:knowledge_page:platform-adding-a-connection#an-email-service-for-an-application
shows: the base URL, the key as a stored secret, and the sending domain set up
at the provider. The scripts below name it `mail-provider`. Use the path and the
body fields your provider documents; `/v1/send` with `to`, `subject` and `text`
stands for them here.

A script never holds the key. The platform adds it as the request is sent, so it
is in no argument, recording, log or audit row.

## An order confirmation

An order's row becomes an event, and a script mails the buyer once for each
event. The script with its test is in
mcp:knowledge_page:platform-applications#4-the-confirmation-as-an-event. To keep
a record of every mail and send again what a provider that was down did not
take, use the table and the schedule in
mcp:knowledge_page:platform-public-applications#7-transactional-email-from-the-outbox.

## A confirmation to the person who filled in a form

A form stores each accepted submission as an event of the source
`form-<endpoint>`. A script with a webhook handler for that source mails the
sender:

```python
PROVIDER = "mail-provider"
SEND_PATH = "/v1/send"
SUBJECT = "We have your request"
TEXT = "Thank you for writing to us. We answer within two working days. If you did not send a request, ignore this message."

def confirm(event):
    """Mails a fixed confirmation to the address a submission gives, once for each event."""
    res = platform.call("api_invoke_endpoint", {
        "connection": PROVIDER,
        "method": "POST",
        "path": SEND_PATH,
        "headers": {"Idempotency-Key": event["id"]},
        "body": {"to": event["payload"]["values"]["email"], "subject": SUBJECT, "text": TEXT},
        "purpose": "Confirms a contact form submission.",
    })
    if res["status"] < 200 or res["status"] > 299:
        fail("the email service answered " + str(res["status"]))
    return res["status"]

def main():
    """Confirms the submission this run's event carries."""
    platform.result({"status": confirm(run.event)})

def test_a_submission_is_confirmed_in_fixed_words():
    """The mail goes to the address given, repeats nothing typed, and carries the event's id each time."""
    event = {"id": "evt-1", "payload": {"values": {"email": "ann@example.com", "message": "Visit my shop"}}}
    testing.answer("api_invoke_endpoint", {"connection": PROVIDER, "path": SEND_PATH}, {"status": 202, "body": {}}, times = 2)
    confirm(event)
    confirm(event)
    sends = [c for c in testing.outputs().calls if c.tool == "api_invoke_endpoint"]
    assert.eq([c.args["body"] for c in sends], [{"to": "ann@example.com", "subject": SUBJECT, "text": TEXT}] * 2)
    assert.eq([c.args["headers"]["Idempotency-Key"] for c in sends], ["evt-1", "evt-1"])

def test_a_refused_mail_fails_the_run():
    """A provider that refuses the mail fails the run, which tells the script's owner."""
    testing.answer("api_invoke_endpoint", {"connection": PROVIDER}, {"status": 422, "body": {}})
    event = {"id": "evt-2", "payload": {"values": {"email": "ann@example.com"}}}
    assert.contains(assert.fails(lambda: confirm(event)), "422")
```

Anyone can type someone else's address into an open form, so the form must not
become a way to send mail to strangers:

- **Fixed wording.** The mail repeats nothing from the submission: no name, no
  message, no link. A sender who can choose the words can send spam under your
  domain.
- **A bot check and a limit for each visitor's address.** Bind the form with
  `manage_script handler_set kind=endpoint`, `auth_mode: "bot_check"`,
  `bot_check` naming a check from Admin > Settings > Bot protection,
  `checked_methods: ["POST"]`, and a low `ip_rate_limit`, such as 5 a minute.
  An administrator approves the first version with it: they read its code and
  send its number as `version`.
- **One mail for each event.** The event's id is the `Idempotency-Key`, so a
  provider that honors the header drops a second send of the same one.

Add the handler with `manage_script handler_set kind=webhook
event_source=form-<endpoint>`. The platform does not run a failed run again on
its own.

## A newsletter

Keep the subscribers in the application's database, each with the time they
confirmed the address, and send only to those. A scheduled script reads them a
page at a time and calls the connection, or hands the list to the provider's own
campaign API, which also handles unsubscribing and bounces. Every issue needs an
unsubscribe link that works without signing in.

## What is recorded

An audit row holds a call's arguments, so each recipient's address and the mail's
text are kept in the audit log for its retention period
(`audit.retention_days`). Say so in the product's privacy notice, and keep the
text to what the mail must say.
