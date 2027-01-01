---
title: File Scanning
description: Check files for viruses with ClamAV, from a script, a form's file field, a message's attachment or a file in a project's discussion.
---

# File Scanning

The platform can ask a [ClamAV](https://www.clamav.net/) server whether a file
is infected (#3032): a script with `platform.scan`, a form before it takes an
uploaded file, a message before it sends an attachment, and a project's
discussion before it keeps a file (#3595). The platform ships no scanner. A deployment runs `clamd` and an administrator gives its address.

## Set the scanner

In the portal, **Admin > Settings > Virus scanner** turns scanning on, takes the
address, the timeout and the largest file, and lists the forms and automations
that scan files. It shows whether the scanner responds:

| Shown | Meaning |
|---|---|
| **The scanner is working** | `clamd` answered a `PING` when the page was read |
| **The scanner does not respond** | it did not, with the reason; forms with scanning on are refusing files |
| **Files are not scanned** | scanning is off, and files are taken unchecked |

An address can be tested before it is saved, and **Check again** checks the
scanner again. A save applies to the next scan on
every replica, with no restart.

The configuration file sets the same three until an administrator saves them:

```yaml
file_scan:
  address: "clamd:3310"   # host:port clamd listens on; empty scans nothing
  timeout: 15s            # one scan, connecting included; 1s to 60s
  max_bytes: 26214400     # largest file sent to the scanner; at most 2 GiB (2147483648)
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
  answers that a file past them is clean unless `AlertExceedsMax yes` is set, so
  raise them with `max_bytes`, and set `AlertExceedsMax yes`.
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
`platform.scan(resource="mcp:resource:<id>")` takes a managed resource by its
reference or its `mcp://` address, if the script's run may read it. Both return:

```python
{"verdict": "infected", "signature": "Eicar-Test-Signature", "message": ""}
```

`signature` is empty unless the file is infected, and `message` says why a
verdict is `error`. A scan never fails the script. Compare the verdict with
`"clean"`, so that a scanner which is down refuses a file instead of letting it
through.

### Large files

A stored file of any size up to the largest file set in **Admin > Settings >
Virus scanner** can be scanned (#3197). It is streamed from object storage to the
scanner, 4 MiB at a time, so it costs the script's run and the platform no
memory for its size, and the 8 MiB a script can read of a file does not apply. One over
the setting is not sent, and `message` names its size and the setting:

```text
cad-export.zip is 812 MiB and this deployment scans files up to 500 MiB (Admin > Settings > Virus scanner)
```

A stored file is `clean` only when every byte of it was sent and it is still the
same file when the scanner answers. One that was replaced, moved or deleted
during the scan is `error`, and so is one whose reading or sending stopped
early. A resource the run may not read is `error` in the words of one that does
not exist.

A replica scans two stored files at a time and the rest wait, within the run's
own time limit. The timeout is for one scan, the sending included, and starts when
the file's turn does, so raise it with the largest file.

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

## On a file in a discussion

A file attached to a comment on a project's page, epic or work item, or to a
message of one of its topics, is always
scanned when a scanner is set, before it is kept: one uploaded for the comment,
and one copied into the discussion from another library. A file the scanner does
not find clean, or cannot answer for, is refused (422) with the reason beside
the file in the comment box, and nothing of it is stored. A new version of a file
in a discussion's folder is scanned the same way, uploaded in the portal or saved
by an agent, and one that is refused leaves the file as it was. A file the project's
library already had is attached as it is and is not scanned again. Any other
upload to Resources is not scanned.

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
