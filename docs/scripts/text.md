# Formatting, Patterns and Hashes in a Managed Script

A managed script's globals are `platform`, `json`, `xml`, `date`, `hash`,
`base64`, `re`, `run` and `sum`. This page covers the text work a pipeline does on
every record: formatting a value with `%` and `str.format`, matching it with
`re`, fingerprinting it with `hash`, and reading a time in a time zone with
`date`. The rest of the dialect is
`manage_script command=help`.

## Formatting with `%` and `.format`

Both take what Python takes. Starlark's own `%` accepts a bare conversion
only and its `str.format` accepts no format spec, so the platform runs a
script's `%` and `.format` through its own implementation of Python's rules.

`"..." % values` takes the conversions `s r d i o x X e E f F g G c` and
`%%`, the flags `-` (left-justify), `0` (zero-pad), `+`, space and `#`
(`0x`, `0o`, a kept decimal point), a width, a `.precision`, `*` in place of
either, and `%(key)s` with a dict on the right.

| Expression | Result |
| --- | --- |
| `"%02X" % 10` | `0A` |
| `"%%%02X" % 32` | `%20` |
| `"%02d-%02d" % (3, 7)` | `03-07` |
| `"%5.2f" % 3.14159` | ` 3.14` |
| `"%-4s\|" % "a"` | `a   \|` |
| `"%(n)03d" % {"n": 7}` | `007` |

`"...".format(...)` takes Python's format spec,
`[[fill]align][sign][#][0][width][,|_][.precision][type]`, with the types
`s d n b o x X c e E f F g G %`, and the conversions `!s` and `!r`.

| Expression | Result |
| --- | --- |
| `"{:02X}".format(10)` | `0A` |
| `"{:>10}".format("a")` | `         a` |
| `"{:.2f}".format(3.14159)` | `3.14` |
| `"{:,}".format(1234567)` | `1,234,567` |
| `"{:*^9}".format("ab")` | `***ab****` |
| `"{:.1%}".format(0.125)` | `12.5%` |

A field with no spec, `"{}"`, is `str()` of the value, as before. A value
written with `%r` or `!r` is Starlark's repr, so a string is quoted with
double quotes. Nested fields (`{:{width}}`) and attribute or element access
in a field (`{a.b}`, `{a[0]}`) are not supported.

A format string written as a literal, or as a module constant, is checked
when the script is saved: one `%` or `.format` would refuse is reported by
`validate` as `invalid-format-string`, with its line, instead of failing the
first run that reaches it.

## Matching with `re`

`re` follows Python's module: the same function names, arguments and
results. It runs on Go's `regexp`, which is RE2.

| Call | Returns |
| --- | --- |
| `re.search(p, s)` | the first match anywhere, or `None` |
| `re.match(p, s)` | a match at the start of `s`, or `None` |
| `re.fullmatch(p, s)` | a match of the whole of `s`, or `None` |
| `re.findall(p, s)` | every match: the text with no group, group 1's text with one, a tuple of the groups with more |
| `re.finditer(p, s)` | every match, as a list of match values |
| `re.sub(p, repl, s, count=0)` | `s` with matches replaced; `repl` uses `\1`, `\g<1>`, `\g<name>`, or is a function of the match |
| `re.split(p, s, maxsplit=0)` | the text between matches, with the captured groups between them |
| `re.compile(p, flags=0)` | a pattern with the same methods, and `.pattern`, `.flags`, `.groups` |
| `re.escape(s)` | `s` with every metacharacter quoted |

A match has `.group()` (the whole match), `.group(n)` or `.group("name")`
(`None` for a group that took no part), `.groups()`, `.groupdict()`,
`.start(n)`, `.end(n)`, `.span(n)` and `.string`. Offsets are byte offsets,
the same offsets Starlark's slicing uses, so `s[m.start(1):m.end(1)]` is
`m.group(1)`.

```python
def main():
    """Reads a page's title and its Open Graph type."""
    page = platform.call("api_invoke_endpoint", {"connection": "site", "method": "GET", "path": "/"})["body"]
    title = re.search(r"(?is)<title[^>]*>(.*?)</title>", page)
    kind = re.search(r'(?i)<meta\s+property="og:type"\s+content="([^"]*)"', page)
    print(title.group(1).strip() if title else "", kind.group(1) if kind else "")
```

Flags are inline, `(?i)`, `(?m)`, `(?s)`, or passed as `flags=re.I`
(`re.IGNORECASE`), `re.M` (`re.MULTILINE`) and `re.S` (`re.DOTALL`).

RE2 matches in time linear in the input and never backtracks, so a pattern
run over a page fetched from the internet cannot spend a run's deadline on
one match. It has no backreferences in a pattern (`(a)\1`) and no lookaround
(`(?=`, `(?!`, `(?<=`, `(?<!`). A pattern ported from Python or Java that
uses them has to be rewritten: a lookahead usually becomes a capture group
around the part to keep. A literal pattern RE2 cannot compile is reported by
`validate` as `invalid-pattern` when the script is saved.

A pattern is compiled once per run, however many times a loop uses it. A
match costs one interpreter step per KiB of input it scans, so a run's step
budget still bounds how much text it searches.

## Hashing with `hash`

| Call | Returns |
| --- | --- |
| `hash.md5(s)`, `hash.sha1(s)`, `hash.sha256(s)`, `hash.sha512(s)` | the lowercase hex digest of the string's (or bytes') bytes |
| `hash.hmac_sha1(key, s)`, `hash.hmac_sha256(key, s)`, `hash.hmac_sha512(key, s)` | the lowercase hex HMAC of `s` under `key` |
| `hash.crc32(s)`, `hash.fnv64(s)` | a non-negative int, for bucketing |

`hash.md5("")` is `d41d8cd98f00b204e9800998ecf8427e`; `hash.sha256("abc")`
is `ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad`.

The digest is computed in Go, so one call hashes a megabyte page in a single
step. Before the module, the only way to hash was SQL through
`platform.query`, which fails for a value near 1 MB because the bound value
is written into a statement Trino caps at 1,000,000 characters.

`hash(x)` called directly is still Starlark's own hash of a value.

Every function on this page is deterministic and has no effect, so a run
that uses them replays from its recording with nothing recorded for them.

## Dates and times in a time zone

`date` works on `YYYY-MM-DD` text, and three of its functions take an instant to a
named time zone (#3227). A report for a shop in Berlin that groups orders by
their date in UTC counts one placed at `2026-03-31T22:30:00Z` in March; it was
placed on 1 April there.

| Call | Returns |
| --- | --- |
| `date.of(t)` | the date of the instant in UTC, `2026-03-31` |
| `date.of(t, zone="Europe/Berlin")` | its date in the zone, `2026-04-01` |
| `date.in_zone(t, "Europe/Berlin")` | a dict of `date` (`2026-04-01`), `time` (`00:30:00`), `offset` (`+02:00`) and `instant` (`2026-04-01T00:30:00+02:00`) |
| `date.format(t, "YYYY-MM-DD HH:MI", zone="Europe/Berlin")` | `2026-04-01 00:30` |

The value is an instant with its offset or `Z` (`2026-03-31T22:30:00Z`), or a
database timestamp with neither (`2026-03-31 22:30:00`), which is read as UTC.
Anything else is refused, naming the value; so is a plain date where a zone is
given, because a date has no time of day to convert. A zone is an IANA name, and
its clock changes are applied. An unknown one is refused, naming it.

`date.format` replaces `YYYY`, `MM` and `DD` in its layout, and for an instant
also `HH`, `MI` and `SS`, the time of day, and `OFFSET`, the zone's offset
(`+02:00`). Everything else in the layout is kept as it is. With no `zone` it
writes the instant in UTC.

The fire time of a run is an instant like any other. In a script scheduled with
the timezone `Europe/Berlin`, this is the day it ran there, the date the
schedule's `${fire_date}` is ([the other days a schedule's values can
hold](running.md#days-that-follow-the-run)):

```python
SHOP_ZONE = "Europe/Berlin"

def main():
    """Reports the shop's day this run belongs to."""
    today = date.of(run.fire_time, zone = SHOP_ZONE)
    platform.result({"day": date.add_days(today, -1), "ran_at": date.in_zone(run.fire_time, SHOP_ZONE)["time"]})
```

There is no `now()`, and the host's own time zone is never read: each function
depends only on its arguments, so a run gives the same answer in a draft, in a
test and on a schedule.

## Bytes as text with `base64`

`base64.encode(data, urlsafe=False, pad=True)` takes bytes or a string and returns
a string, and `base64.decode(text)` returns bytes, reading either alphabet, padded
or not (#2944). It is how a script sends a stored file on, as `manage_resource`'s
`content_base64` or a multipart file part:

```python
def main():
    """Files a copy of a stored photo."""
    photo = platform.read_resource("mcp:resource:<id>")
    platform.call("manage_resource", {
        "action": "create",
        "path": "press",
        "filename": "photo.png",
        "content_type": "image/png",
        "content_base64": base64.encode(photo.bytes),
    })
```

Invalid text fails the run without repeating it. Both cost steps and memory in
proportion to the data, and a library may use them.

A file sent to an API needs neither: `api_invoke_endpoint` takes the reference and
streams the file itself, whatever its size
([Sending a stored file](../server/api-gateway.md#sending-a-stored-file)):

```python
def main():
    """Sends a stored contract for signature."""
    sent = platform.call("api_invoke_endpoint", {
        "connection": "signing",
        "method": "POST",
        "path": "/envelopes",
        "headers": {"Content-Type": "multipart/form-data"},
        "body": {
            "subject": "Contract for 2026",
            "document": {"content_ref": "mcp:resource:<id>"},
        },
    })
    print(sent["files_sent"][0]["version"])
```

## A stored file's text and bytes

`platform.read_resource(ref)` answers a file whose fields are read by name
(`f.text`, not `f["text"]`):

| Field | Type | Holds |
| --- | --- | --- |
| `.text` | string | the content of a UTF-8 file, without a leading byte order mark (#3225) |
| `.bytes` | bytes | the content as it is stored, whatever its encoding |
| `.sha256` | string | the content's SHA-256, in hex |
| `.content_type` | string | the type it was filed with, such as `application/json` |
| `.size` | int | its size in bytes |
| `.filename`, `.uri` | string | its name, and its `mcp://` address |

`.text` is what `json.decode`, `xml.decode` and the string methods take:

```python
def main():
    """Reports the rate a stored settings file sets."""
    settings = json.decode(platform.read_resource("mcp:resource:<id>").text)
    platform.result({"rate": settings["rate"]})
```

`bytes` is a type of its own, which they do not take. Reading `.text` of a file
that is not UTF-8 (a photo, or a CSV saved in a Windows encoding) fails the run,
naming the file and its content type; `str(f.bytes)` would replace what it could
not read and say nothing. Reading only `.bytes` of such a file works.

`platform.read_resource(ref, version = 3)` reads an older version of the file
(#2439). A version the file no longer keeps fails the run, naming it. In a run
that asked [`platform.require_approved(ref)`](running.md#reading-only-an-approved-version),
a read with no `version` answers the version approved, not the newest.
