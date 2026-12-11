# pkg/toolkits/trino/

Moved here verbatim from the root CLAUDE.md (#2957); it loads when a file in this directory is read.

**`pkg/toolkits/trino/`**:   Trino toolkit

## Configuration: Progress, Client Logging, Icons & Elicitation

All four are enabled by default (`*bool` field, nil = enabled); set `enabled: false` to opt out. No block is needed to turn them on.

```yaml
progress:
  enabled: false        # opt out of Trino query progress notifications

client_logging:
  enabled: false        # opt out of server-to-client log messages

icons:
  enabled: false        # opt out of icon injection middleware

elicitation:
  enabled: false        # opt out of all elicitation (also disables the two below)
  cost_estimation:
    enabled: true       # opt IN: off by default (#2586)
    row_threshold: 1000000
  pii_consent:
    enabled: false      # opt out of PII-access consent prompts
```

Elicitation is user-facing: with no config at all, PII-consent prompts fire out of the box; the cost prompt is off unless `cost_estimation.enabled: true` (#2586), and when on it compares the rows a query is estimated to RETURN, capped by its row limit, with `row_threshold`. A prompt answered with no answer is `prompt_unanswered`, not `user_declined`, and the call that issued it is audited as `input_required`, never a success, and kept out of provenance and the call catalog. The prompts are the Trino toolkit's consent layer (`ConsentMiddleware`), placed in the `tools/call` chain after the error contract (`mwConsent`): a 2026-07-28 client gets them as input requests (`resultType: "input_required"`, stamped by MCPResultTypeMiddleware) and retries with its answers, an older client is asked in band, which only a stateful deployment can do (a stateless server sends no request to a client). Settings are per Trino connection; one added at run time with no `elicitation` block takes the default connection's (#2052).
