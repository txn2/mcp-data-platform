# internal/platform/callrecord/

Moved here verbatim from the root CLAUDE.md (#2957); it loads when a file in this directory is read.

## Configuration: Call Catalog

Nothing here turns the catalog on: it is written from the audit pipeline and
exists wherever audit does. What a deployment chooses is how long a call that
came to nothing is kept, and whose calls are worth keeping at all. A record an
asset or a capture cites, one that was promoted or declined, and one another
session re-ran are evidence and are never swept, whatever their age.

```yaml
calls:
  retention_days: 90   # how long an UNUSED call record is kept (default 90)
  exclude_personas:    # personas whose calls are machinery: audited, not cataloged
    - ingest-service
```

An automated system driving ingestion through the same tools people use writes
a record per fetch that nobody will re-run, and every one of them is embedded
(#1614). Naming its persona stops the record being written, and sweeps the ones
written before it was named, evidence clauses intact, and withholds the
`mcp:call:<id>` reference such a call would otherwise be told to cite. The audit
row, its retention and the API gateway's metrics are untouched, so what an
automated system did stays fully visible. Persona is the discriminator because
it is the layer an operator already assigns per API key. Empty catalogs every
call.

The same rule is a setting on the persona itself (#1980): `service_account: true`
in a file persona, the `persona_definitions.service_account` column for a
database one, and the "Service account" checkbox in the portal persona editor.
`calls.exclude_personas` stays as its file-config form and both apply. The
exclusion reads the live persona registry (`callrecord.ServiceAccounts`) on
every call and sweep, never a startup snapshot, and saving a persona marked
through the admin API asks the catalog for a sweep at once
(`PostgresStore.RequestSweep`). The sweep deletes in batches of 5,000, each its
own statement, and deletes the removed records' `index_jobs` units of kind
`calls` in the same statement. The admin Indexing page lists the Top callers
(`GET /api/v1/admin/calls/top-callers`, counts cached five minutes) so an
operator can see one automated caller holding most of the catalog.

A managed script run's calls are not cataloged either, and that one takes no
knob (#1624). The scheduler is the automated system, a run is by construction
the re-run, and a run presents its author's persona, so `exclude_personas`
cannot name it: the rule is keyed on the audit event's `source` being `script`.
The calls are audited in full, the run is handed no `mcp:call:<id>` reference,
and the sweep's third arm (`user_id LIKE 'script:%'`) clears the rows written
before this existed. A person's call in the same persona is cataloged as
before.
