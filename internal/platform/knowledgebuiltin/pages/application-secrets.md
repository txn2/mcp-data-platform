# Application secrets: keys your people enter, sent only where you say

An application often needs a credential it cannot know ahead of time: the API
key a person pastes into a "connect your GitHub account" form, a token for
their Stripe account, an authenticator seed. The application's script stores it
with `platform.secret_put`, and from then on writes `{{secret:...}}` in the
requests that need it. Nobody reads the value back: not the script, not the
application's owner, not an administrator.

```mermaid
flowchart LR
  F["form: paste your key"] --> S["script: platform.secret_put"]
  S --> V[("sealed with the platform key")]
  R["later run of the same application"] -- "{{secret:app/support/ticket-key}}" --> G["api connection the application declares"]
  V -. "filled at send time, only here" .-> G
```

## 1. The name

Every secret an application stores is named `app/<application>/<name>`. The
script may pass the short name (`ticket-key`) or the whole one
(`app/support/ticket-key`); a whole name with another application's prefix is
refused. A placeholder always writes the whole name:

```python
def main():
    entered = run.params["key"]
    receipt = platform.secret_put("ticket-key", entered, for_person = True)
    # {"name": "app/support/ticket-key", "set": True, "set_by": "...", "set_at": "...", "for_person": True}
    return platform.call("api_invoke_endpoint", {
        "connection": "zendesk-api",
        "method": "GET", "path": "/api/v2/tickets",
        "headers": {"Authorization": "Bearer {{secret:app/support/ticket-key}}"},
    })
```

`kind = "totp"` stores an authenticator seed instead, written
`{{totp:app/<application>/<name>}}` for the current one-time code.

## 2. Where it may be sent

The application declares the connections its secrets may be sent through, under
**Secrets** on its page. Until it declares one, `secret_put` is refused. A
script cannot widen the list, and a secret already stored is sent only through
the list as it stands at each request: taking a connection off stops every use
at once.

## 3. One person's secret, or the application's own

- `for_person = True` keeps it for the person the endpoint request came from.
  It is filled only in runs on that person's behalf; another person's run never
  reaches it.
- Without it, it is the application's own, filled in any of its runs.

A name is one or the other: a put of the other kind under the same name is
refused. When a run is for a person, a placeholder takes that person's secret
first and the application's own after.

## 4. Reading and removing

- `platform.secret_exists(name, for_person = False)` answers `exists`,
  `set_by` and `set_at`, never the value.
- `platform.secret_delete(name, for_person = False)` removes it; runs that use
  it fail until it is stored again.
- The owner and administrators see every stored secret under **Secrets** on
  the application's page: its name, whom it is for, who set it and when, and a
  Delete button. There is no way to show a value.

## 5. What never holds the value

The answer to `secret_put`, the run's recording (it keeps `[secret]` in place
of the value), a test's replay, the audit row (the name and who set it), and
whatever the rest of the run sends or answers: the value is replaced there by
its redaction. A draft that may not write is refused `secret_put` and
`secret_delete`.

## 6. Refusals and their fix

| Refusal | Fix |
| --- | --- |
| declares no connection its secrets may be sent through | Declare one under Secrets on the application's page |
| may not be sent through connection X | Add X to the declared connections, or use one already there |
| only that application's runs use it | Call it from a script of that application |
| is not stored for this run | Store it first, for this person or as the application's own |
| for_person ... this run is on nobody's behalf | Store it from an authenticated endpoint request, or without for_person |
| this script is not a part of an application | Add the script to the application |
