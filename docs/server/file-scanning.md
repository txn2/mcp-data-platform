---
title: File Scanning
description: Check files for viruses with ClamAV, from a script, a form's file field or a message's attachment.
---

# File Scanning

The platform can ask a [ClamAV](https://www.clamav.net/) server whether a file
is infected (#3032): a script with `platform.scan`, a form before it takes an
uploaded file, and a message before it sends an attachment. The platform ships
no scanner. A deployment runs `clamd` and an administrator gives its address.

## Set the scanner

In the portal, **Admin > Settings > File scanner** takes the address, the
timeout and the largest file, and shows whether the scanner answers:

| Shown | Meaning |
|---|---|
| **Answering** | `clamd` answered a `PING` when the page was read |
| **Unreachable** | it did not, with the reason; forms with scanning on are refusing files |
| **Not set** | there is no address, and nothing is scanned |

**Check again** asks the scanner again. A save applies to the next scan on
every replica, with no restart.

The configuration file sets the same three until an administrator saves them:

```yaml
file_scan:
  address: "clamd:3310"   # host:port clamd listens on; empty scans nothing
  timeout: 15s            # one scan, connecting included; 1s to 60s
  max_bytes: 26214400     # largest file sent to the scanner; at most 100 MiB
```

The address is a host and a port. A script, a form and a message cannot name
another one: only an administrator decides where files are sent.

### Running clamd

Run `clamd` on the deployment's own network, with `TCPSocket 3310` in its
configuration. The connection is plain TCP with no sign-in, so let only the
platform reach the port, with a network policy or the like. `freshclam` keeps
its virus signatures current; with the full set `clamd` needs about 3 GiB of
memory.

Three limits in `clamd.conf` decide what it reads:

- `StreamMaxLength` (100M by default, 25M in some packaged configurations) must be at least `max_bytes`. A file over
  it is answered with an error, which is never read as clean.
- `MaxFileSize` and `MaxScanSize` are how much of a file is examined. `clamd`
  answers that a file past them is clean unless `AlertExceedsMax yes` is set.
- `AlertEncrypted yes` reports an archive or document that is encrypted.
  Without it, `clamd` answers that one it cannot open is clean.

## What an answer means

| Verdict | When |
|---|---|
| `clean` | the scanner answered that it found nothing |
| `infected` | the scanner named a signature the file matches |
| `error` | anything else: no scanner set, one that does not answer within the timeout, a file over the limit, an answer that is not a verdict |

A file is `clean` only when the scanner said so.

## In a script

```python
def handle(req):
    result = platform.scan(req["body"])
    if result["verdict"] != "clean":
        return {"status": 422, "json": {"error": "the file was not accepted"}}
```

`platform.scan(content)` takes a file's bytes or text.
`platform.scan(resource="mcp:resource:<id>")` takes a managed resource, read as
the script's run reads it. Both return:

```python
{"verdict": "infected", "signature": "Eicar-Test-Signature", "message": ""}
```

`signature` is empty unless the file is infected, and `message` says why a
verdict is `error`. A scan never fails the script. Compare the verdict with
`"clean"`, so that a scanner which is down refuses a file instead of letting it
through.

In a script's test, `testing.answer("platform.scan", {}, {"verdict":
"infected", "signature": "Bad.File"})` gives the answer, and no scanner is
asked. A run's recording holds the size and
sha256 of the file scanned, or the resource's reference, and never its
content.

## On a form

A `file` field with `"scan": True` has every file sent in it scanned before
`form_submit` runs:

```python
{"name": "photo", "label": "Photo", "type": "file", "accept": ["image/*"], "scan": True}
```

A file the scanner does not find clean refuses the submission (422) with a
message on that field, such as `"menu.pdf" was not accepted: the virus scan found
it infected`. A scanner that does not answer refuses it too, and the message
asks the submitter to try again later. `form_submit` does not run and no file
is stored. The refusal is in the form's history with the field, the verdict and
the signature's name. See [File fields](../scripts/endpoints.md#file-fields).

## On a message's attachment

`"scan": true` on an entry of `attachments` scans that file when the message is
sent and again when it is delivered:

```python
platform.notify("ops", "Signed contract", attachments=[
    {"resource_id": "mcp:resource:<id>", "scan": True},
])
```

An infected file refuses the message. At delivery, a scanner that does not
answer is tried again as any failed delivery is, and the message is not sent
without its attachment.

## With no scanner set

`platform.scan` answers `error` with "no file scanner is set". A form field or
an attachment with `scan` on takes the file unscanned, and the platform logs a
warning each time.

## What is kept

The file goes to the scanner and nowhere else. Log lines, errors, audit rows
and recordings hold the verdict, the signature's name and the file's size, and
never its content. `file_scans_total` counts scans by what asked and how they
ended, and `file.scan` times them; see
[Observability](observability.md).
