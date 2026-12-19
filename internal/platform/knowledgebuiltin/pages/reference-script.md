# The reference script

This is a whole automation written the way a saved one is: the idioms every
job needs, and the tests it is saved with. `manage_script get` returns it by
name (`example-weekly-revenue`), and it passes every check a save makes.

```python
{{REFERENCE_SCRIPT}}
```

## What each part is for

- **Constants and functions at the top level, the work in `main()`.** The
  platform calls `main()`; everything above it only declares. That is what
  lets a test call `window` and `summarize` on their own.
- **Every function opens with a one-sentence docstring** in plain words. The
  flow diagram labels its box with it.
- **Dates come from `run.fire_time`**, which is pinned when the run is
  created. Re-running a week months later computes the same window.
- **The watermark is read from `run.state` and written with
  `platform.save_state`.** A failed run does not move it, so the next run picks
  up where the last good one stopped.
- **SQL takes its values as `params`**, never by building the string.
- **A DECIMAL column arrives as a string**, so `summarize` converts it before
  adding.
- **`fail()` names why.** An empty week is refused with the window it looked
  at, which is what the run record and its notification say.
- **`platform.export` writes the output, `platform.notify` posts the week's
  total, `platform.result` hands back the answer** to whoever ran the script.

## How its tests are written

A save runs the tests, and a new script is saved only with at least one test,
every test passing, and at least 80% of its statements reached.

```mermaid
flowchart LR
    D["run_draft<br/>records every host call"] --> W["write test_*<br/>testing.replay(recording)"]
    W --> T["manage_script test<br/>results and coverage"]
    T -->|a test fails or a path is missed| D
    T -->|all pass, 80% reached| S["create or update<br/>the save runs the tests"]
```

1. Draft the script with `manage_script run_draft`. The draft records every
   host call it makes with the answer it got, and returns the recording's id
   as `recording`. A draft does not write: this one stops at
   `platform.notify`, and its recording holds the query before it. A
   recording keeps every value a call was given and answered with, so on a
   deployment with an encryption key it is stored sealed, bound to its run.
   The exceptions are an application database's copies: a `copy_in` is kept
   as its table, columns and row count, and a `copy_out` as its row and byte
   counts, so a test reads a copy's count and never its rows; a statement
   that gives a role a password, kept with the password as `'[REDACTED]'`;
   and a call on an API connection that does not keep call arguments, kept
   with its operation and its answer, which a test matches by its order.
2. Write a `test_*` function that names that id with
   `testing.replay("<id>")`, declares the answer the write gets with
   `testing.answer(tool, args, answer)`, calls `main()`, and asserts on
   `testing.outputs()`: the rows exported, the notification, the state saved,
   the result. Every host call is answered from the recording or the declared
   answer, so a test never reaches the warehouse and posts nothing.
3. For a path the first draft did not take, draft again with the inputs that
   take it and write a test for that recording, as `test_an_empty_week_fails`
   does for a week with no orders. A path that depends on saved state takes
   `testing.set_run(state = {...})` before `main()`, with the answers that
   path's calls get declared; a watch reads the call it follows from
   `testing.set_run(call = {...})`. `testing.set_run(params = {...})` takes the
   values a caller would send and fills in the rest as a run does, and
   `testing.set_run(variables = {...}, environment = "prod")` sets what
   `platform.env()` and `platform.environment()` read. A query the test
   makes again is answered with its last recorded answer, and the notes say
   so; a write is never answered twice.
4. Test pure functions directly, with rows written into the test, as
   `test_summarize_keeps_regions_with_orders` does. A script that writes an
   application database takes `testing.database("<connection>")` in its
   test, which answers its statements from a database built from the
   connection's migrations rather than from a recording
   (mcp:knowledge_page:platform-application-databases).
5. Run `manage_script test` until every test passes, the coverage it reports
   names no missed line you care about, and nothing is listed under `unread`;
   then save.

A test must assert on what the script produced. A test with no assertion is
refused, and so is one that still passes when the rows it replays or declares
are changed under it: its assertions are not reading the data. The tests
together must read every output they produce, every column of every export
included: `test_a_recorded_week` compares the whole exported rows rather than
counting them.

A declared answer is held to what the tool always answers. The notify tool
answers a send with `channel`, `kind`, `queued`, `delivered` and `detail`, so
`test_a_recorded_week` declares all five; leaving one out fails the test
naming it.

## Changing it later

A new version replays the script's recent runs through the old and the new
source and compares what they produced, and what each reaches. A refactor that
changes nothing saves as it is. A version that changes an exported column, the
state it saves, what it posts or which tools it reaches is refused until it
carries `change_summary`, what the automation will now do differently in plain
words, and `user_agreed=true` once the person it runs for has agreed.
`validate`, and `patch` with `dry_run=true`, show the same differences before
anything is saved. A patch carrying its edits, the summary and the agreement
saves in that one call when its tests pass.
