// Package scriptcontract is the dialect contract a managed script's author
// is handed: what Starlark offers, what the platform adds, and the rules a
// saved script is held to. manage_script command=help returns it and the
// built-in authoring knowledge page embeds it.
package scriptcontract

import "github.com/txn2/mcp-data-platform/pkg/script"

// Dialect is the help command's body: what a script is, what is
// predeclared, and what a Python instinct will reach for and not find.
// It is exported for the built-in knowledge pages (#1390): the authoring page
// derives its dialect section from this constant, so the two cannot drift.
const Dialect = `Managed scripts are written in Starlark: Python-shaped syntax, deliberately smaller.

THE SHAPE OF A SCRIPT, AND WHAT A SAVE CHECKS
  A script's work is in def main():, which the platform calls after the
  script loads. main takes no parameters; read them from run.params. The top
  level only declares: functions, constants written as literals (a string, a
  number, a list or dict of them), and docstrings. A statement that does work
  at the top level (a call, a loop, a read of run.params) is refused on save.
  Every save stores the source in one canonical format, so what get returns
  is what runs: keyword arguments as key = value, double-quoted strings, and
  the items of a multi-line list or dict one per line. Findings' line
  numbers refer to it; validate verbose=true returns it as formatted_source.
  A save is refused while any of these holds, each finding naming its rule,
  its line and the fix:
    entry-point / top-level-work   main with parameters, or work at the top
                                   level (a source with no main() is a
                                   library; see LIBRARIES)
    library-effect                 a library that names platform or run
    cyclomatic-complexity          a function with more than 10 paths
    cognitive-complexity           a function scoring more than 15
    function-length                more than 40 statements in a function
    nesting-depth                  blocks nested more than 4 deep
    unused-variable / -parameter   a local or parameter nothing reads (name
                                   it with a leading _ when that is intended)
    shadowed-name                  a name that hides platform, json, xml,
                                   date, hash, re, run, sum, fail, testing
                                   or assert
    missing-docstring              a function whose body does not open with a
                                   """one-sentence docstring""" in plain words;
                                   the flow diagram shows it on the box
    sql-built-from-values          SQL passed to platform.query,
                                   platform.execute, or a platform.call to
                                   trino_query or trino_execute, built with +,
                                   % or .format() from values: read with
                                   platform.query and write with
                                   platform.execute, using :name and params=
    call-in-loop                   platform.query, platform.execute,
                                   platform.call or
                                   platform.export once per element of a
                                   collection; a loop over range() that
                                   fetches one page per pass is not counted
    save-state-without-read        platform.save_state with no read of
                                   run.state
    save-state-before-fail         a WARNING, never a refusal: fail() is
                                   reached after platform.save_state, whose
                                   state a failed run discards; record
                                   progress with platform.checkpoint
    test-called                    the script calls one of its test_*
                                   functions, which only the test runner does
    invalid-format-string          a literal format string % or .format()
                                   would refuse when the run reaches it
    invalid-pattern                a literal re pattern RE2 cannot compile
    test-module-outside-test       testing or assert used where a run can
                                   reach it; a run fails where it is used
    constant-assertion             an assertion comparing only values written
                                   into the test, which holds whatever the
                                   script does
  A script saved before these rules keeps running as it is, and its next
  version is held to every rule, like any other script's.

WHAT IS AVAILABLE
  platform.query(sql, connection=..., params={}, on_error="raise",
                 retry=True, timeout_seconds=None)  Run read-only SQL. Returns
      {"columns": [...], "rows": [...], "row_count": n}; rows are dicts keyed by
      column name, in the SELECT's column order, so rows exported as they
      came keep the query's columns where it put them. A statement that
      modifies state is refused; send it through platform.execute.
      Use :name placeholders and pass the values in params; the platform
      quotes them by type. Never build SQL by string concatenation.
      A table a register= made binds by its record: FROM :t with
      params={"t": out["table"]}, rendered as the quoted table name.
      A date binds as a quoted string, so compare it against a DATE column as
      "DATE :day", which renders the standard date literal DATE '2026-08-12'.
      A query whose result is truncated by the row cap FAILS rather than
      returning a partial answer: aggregate in SQL, or narrow the query.
      A SQL DECIMAL column arrives in the rows as a STRING, not a number, so
      pass it through float() before arithmetic:
      sum([float(r["total"]) for r in rows]).
      A query Trino itself fails for a temporary reason (see A FAILED CALL)
      is issued again by the host, at most 3 times; retry=False turns that
      off.
      timeout_seconds is how long the statement may run: 120 when omitted,
      at most help's statement_max_timeout_seconds (a value above it is
      refused, never cut), and never past the time left in the run. A
      statement Trino stops at its timeout is canceled and fails the run as
      the script's: make it do less, split it, or give it longer. get_run
      reports the slowest statement and its share_of_limit.
      On an application database it only lowers the connection's ceiling
      (help: appdb_statement_limits); asking for more runs under it and
      answers timeout_capped_by, in seconds.
      A tool result over help's tool_result_max_bytes fails its call with
      code result_too_large; ask again for a smaller page.
  platform.execute(sql, connection=..., params={}, on_error="raise",
                   timeout_seconds=None)
      Run a statement that
      changes state -- INSERT, UPDATE, DELETE, CREATE, DROP -- through
      trino_execute, and return its answer as platform.call would. Values
      bind exactly as in platform.query: :name placeholders quoted by type, a
      list as IN :name or IN (:name), and a table a register= made by its
      record, so free text reaches a table as
        out = platform.export("tickets", rows, format = "jsonl",
                              destination = "resources", key = "tickets.jsonl",
                              register = {"connection": "scratch"})
        platform.execute("INSERT INTO lake.support.tickets SELECT * FROM :src",
                         connection = "scratch", params = {"src": out["table"]})
      It is a trino_execute call: a draft refuses it unless run with
      allow_writes. timeout_seconds is platform.query's, and a
      platform.call to trino_query or trino_execute is held to the same
      ceiling.
  platform.transaction, platform.batch, platform.query_iter,
  platform.copy_in, copy_out, maintain: an application database; see
      mcp:knowledge_page:platform-application-databases (copy_in
      resource=, a CSV).
  platform.export(name, rows, format="csv", destination="portal", key=None,
                  register=None, references=None, tags=None, metadata=None,
                  append=False, scope=None, scope_id=None, index=None)
      Declare an output. rows is a list of dicts serialized in the declared
      format, or a string body written verbatim so a script can compose a
      document: an HTML or JSX dashboard, a prose report, a markdown page, a
      chart. Formats: csv, json, jsonl, parquet, xlsx, markdown, text, html,
      jsx, vegalite, dot. csv, json, jsonl and parquet require rows, so a data
      feed stays well-formed by construction; html, jsx, vegalite and dot take
      only a string body; markdown and text accept either; xlsx takes a dict
      of sheets.
      xlsx writes an Excel workbook from {"sheets": [{"name": "Summary",
      "columns": [...], "rows": [...], "column_types": {"net": "currency"},
      "freeze": "A2", "widths": {"name": 30}, "title": "..."}, ...]}. Rows are
      dicts (projected onto columns) or lists (positional); columns defaults
      to the rows' keys in the order written. column_types are string,
      integer, decimal, currency, date, datetime and percent; a column with
      none is written as its values are. currency takes the exact decimal
      text ("1234.50") or integer cents (123450), never a float, and shows
      as 1,234.50; date takes "YYYY-MM-DD" and datetime
      "YYYY-MM-DDTHH:MM:SS"; percent takes the fraction (0.125 is 12.50%).
      The header row is bold, freeze names the first cell that scrolls, and
      title adds a row above the header. A sheet name is 1 to 31 characters
      without []:*?/\ and unique ignoring case; a control character in any
      text, a number with more than 15 significant digits, or a workbook
      over the output limit fails the export, naming the sheet, row and
      column. The record carries "sheets", each sheet's name and data rows.
      csv is RFC 4180 and writes every value as it is: a value starting with
      "=", "+", "-" or "@" is not prefixed, a quote is doubled, and a
      backslash is an ordinary character. A table registered over a CSV
      cannot carry a line break inside a value (registration refuses the
      file unless repair is set, and repair joins the value's lines with
      spaces) and reads a null back as an empty string.
      jsonl writes one JSON object per row, keys in column order: line
      breaks, backslashes, quotes and nulls all survive the table, and a
      registered table types each column from its values (all integers
      BIGINT, any fraction DOUBLE, all booleans BOOLEAN, anything else
      VARCHAR). A list or dict value is written as its JSON text, a string,
      which json_parse reads back in SQL. A string that is not valid UTF-8
      fails the export rather than being altered.
      parquet writes a typed, compressed Parquet file with each column's type
      inferred from its values by the same rules, a dict as a row and a list
      as an array: a registered table reads every value back as its type
      with no CAST. A dict, a list and a scalar are three shapes, and a key
      holding any two of them across rows fails the export, naming it.
      register={"connection": "...", "table_name": "...", "follow": True}
      makes the written file a table in the same call: it is manage_table
      register over the file the export wrote, by the reference the write
      reported, on the connection you name. table_name defaults to a slug of
      the file's name and is prefixed with your persona; follow defaults to
      True, so the next run's export moves the table onto its new version.
      It needs format "jsonl", "parquet" or "csv" and the "portal" or "resources"
      destination, is refused before anything is written otherwise, and the
      record the call returns carries "table" with the query_table to select
      from, "columns", and "column_types" as [{"name": ..., "type": ...}],
      the same entries manage_table reports.
      A registration that fails fails the run, naming the output. Pass
      register by name, as destination and key are. Bind the record into
      platform.execute to INSERT ... SELECT from the registered table.
      tags=["report:sales"] adds tags to a portal output's asset, and
      metadata={"region": "west"} (a small dict, 4 KiB as JSON) is stored on
      the version it writes beside run_id, script, script_version and
      requested_by, which the platform records itself. The asset listing
      filters on both (tag=, metadata.<key>=), and so does
      GET /api/v1/portal/scripts/runs/outputs.
      references=["mcp://global/brand/logo.svg", "mcp:asset:<id>"] declares
      what a portal document names, so the page renders the file: write the
      reference itself in the markup (<img src="mcp://global/brand/logo.svg">)
      and list it here. It is manage_asset update on the asset the export
      wrote, so only something the script's author can read may be declared,
      and declaring it lets everyone the asset is shared with load it,
      including anyone holding a public link. An empty list removes the
      asset's references; leaving the argument out leaves them alone. It
      takes a string body in a document format written to
      "portal", and is refused before anything is written otherwise. A
      refusal fails the run, naming the output. Whether or not you pass it,
      the record carries "undeclared_references": every mcp:// URI and
      mcp:asset: reference the body names that references did not list,
      each served exactly as written and resolving to nothing, and the run
      log names them too.
      Compose the whole document in the script when each run is its own kept
      document, when its structure varies with the data, or when nobody will
      edit it: each run overwrites the current version, and a layout edit
      made in the portal with it. Where only the numbers move, publish it
      once and refresh its data region with platform.publish_data.
      name is the output's identity across runs: the same name from the same
      script is one portal asset, and every run adds a version of it.
      destination says where the output goes. The default, "portal", is that
      versioned asset. "resources" writes the managed-resource library
      instead, at the path given as key: a file with a stable id and mcp://
      URI, a version history, and tables registered over it that follow its
      content, for a data file other things read. A destination the
      deployment configures for a bucket delivers the same bytes to an
      external system. Exporting one result to several places is one call
      each, sharing the name.
      key is the object key beneath a bucket destination's configured prefix
      ("2026/08/sales.csv"); it defaults to the output name plus the format's
      extension, and the portal takes none.
      For "resources" the key is REQUIRED and is the file's path in the library
      ("datasets/orders.csv"), folder and filename: the same key next run
      records the next version of that file, and the record carries its
      resource_id, reference, uri and version. The file lands in the library of
      the person the run acts for; name is its display name there.
      scope and scope_id file a "resources" output in another library, as
      manage_resource's do: scope="persona" with scope_id the persona's name,
      scope="project" with scope_id the project's id (manage_project get
      returns both as resources_folder), scope="global" for the platform's library, scope="user" with scope_id
      another person's address. The run writes only where the person it acts
      for may: a project's folder needs a Lead or Member of the project, a
      persona's library its persona admin or a platform administrator, the
      global library a platform administrator. A save
      naming a library its author may not write is refused, naming the
      library, and a run whose author has since lost that authority fails
      naming it, writing nothing. key is the path inside that library, so the
      same key and scope next run record the next version of the same file,
      and the record carries scope and scope_id: where the file is.
      index decides how search indexes a "resources" output: "full" (its
      name, description, folder and a prefix of its contents), "metadata"
      (name, description, folder, filename and tags, nothing read), or
      "none" (not in search one by one: still listed, fetched, versioned and
      referenced, and the folder it is filed in is found by search as one
      entry). A script writing hundreds of data files says index="none" once;
      one writing poster art people search by name says "metadata". Omitted,
      the deployment's rules decide, and a later run keeps the file's policy.
      A rule can cap what a script asks for. Refused for any other
      destination.
      destination, key, scope and scope_id must be passed BY NAME, and scope
      and scope_id written out as strings. Only name, rows and format may be
      positional, because where a script writes has to be readable from its
      source.
      append=True adds rows to an output the run builds across calls, so a
      paged API or a large query becomes one file and one registered table
      without holding every page: each page is serialized when it arrives,
      and the script keeps only what the next page needs. The first call to a
      name and destination starts the output and fixes its key, scope,
      register=, tags= and metadata=; every later call passes append=True and
      adds rows, and one naming another key or scope is refused.
      It takes csv or jsonl (a CSV keeps its first page's header, and a later
      page with a column the header lacks fails the call). The call returns
      the rows and bytes the output holds so far, with appending True; the
      output is written once, when the script finishes, and a run that fails
      part-way writes none of it. The run lists it among its outputs where
      the first page was written, as testing.outputs() does.
      In a draft run this writes nothing, wherever it was addressed, and
      reports the shape and size a real run would write, and for "resources"
      the scope it would land in. A register= argument then reports the table
      it would make, with preview True and no query_table. A draft started with
      allow_writes writes the output for real and makes the table, as a
      platform run would, except that a draft of a script not yet saved
      cannot write to "portal", which is the saved script's own asset.
  platform.publish_data(name, data)
      Refresh the data region of an existing dashboard without touching its
      markup. name is the same output identity platform.export uses, and must
      already be an html, jsx, or markdown document of this script's; data is
      a dict or list, serialized as JSON and spliced into the interior of the
      ONE element matching ` + script.DataRegionSelector + ` — conventionally
      <script type="application/json" id="data">...</script>, whose content
      the dashboard's own code reads and renders (a markdown document carries
      the island as a raw-HTML block). The write is a new version of the
      asset, so every refresh is a self-contained as-of snapshot; a document
      without the marked region fails the run rather than being written
      anywhere else. Publish the presentation once with
      platform.export(name, body, format="html") (or "jsx" or "markdown"); its
      layout is then edited in the asset, with no script change.
      In a draft run this writes nothing and reports the payload size it
      would splice.
  platform.call(tool, args={}, on_error="raise", retry=True)  Call any
      platform tool by name and get its structured result: an external API
      with api_invoke_endpoint, an object with s3_object, a memory, the
      catalog, the stored file a dashboard reads with manage_resource.
      Its replace_content keeps the file's id, mcp:// URI and filename, so
      every asset referencing the file serves the new bytes.
      A table registered over that resource, or over an output this script
      exports, follows the version you write unless it was registered with
      follow=false: the write moves the table before it returns, its result
      says what happened to each table over the file in "table_changes", and
      the run log carries the same lines. A pinned table is reported as
      behind; nothing here moves it. To read the tables themselves, fetch the
      reference: its "tables" name the connection, the table and its columns.
      A run acts on what its author owns: it authenticates as script:<name>
      and carries the author's address, so it can refresh or patch a
      dashboard the author owns. An asset merely SHARED with them is not
      inherited.
      A script may call every tool ITS AUTHOR may call: the persona filter
      authorizes each call as it is made, with the roles you held when you
      saved the version, and refuses in its own words. There is no separate
      script allowlist.
      Prefer the helpers where they apply; SQL goes through platform.query
      and platform.execute, which bind values, and a platform.call to
      trino_query or trino_execute with SQL built from values is refused on
      save. platform.query pushes the row cap down into the
      query and FAILS a truncated result, which a raw trino_query call
      leaves you to notice, and platform.export keeps one asset per output
      name, a new version each run. A trino_export, api_export or
      graphql_export called here with a name does the same: the first run
      creates the script's asset for that name and every later run writes its
      next version, listed on the run's outputs marked with the tool. Pass
      resource= to keep a managed file instead; any other write made by tool
      call is in the audit log only.
      The result byte cap applies to every call.
      An api_invoke_endpoint or api_export answer carrying
      upstream_retryable -- a 429, or a 503 to a GET or HEAD -- is issued
      again by the host after the interval the upstream named in
      retry_after_seconds (1s, 2s, then 4s when it named none), at most 3
      times and never past the run's deadline, each wait written to the run
      log. The script then has the upstream's last answer as data: its
      status (upstream_status, or status for api_invoke_endpoint), its
      headers, and for an api_export into a resource resource_unchanged, so
      a script can record a throttled day and carry on. An upstream that
      times out or cannot be reached fails the call, and the run is recorded
      with cause upstream and retryable true.
      A tool that answers with plain text rather than a structured object
      arrives as {"text": "..."}; decode it yourself if it is JSON.
      args is a dict of the tool's own arguments, passed through unchanged:
      platform.call("trino_execute", {"connection": "warehouse",
                                      "sql": "INSERT INTO t VALUES (1)"}).
      Name the tool with a string literal, and write the args dict out in
      the call: validate reads both, and reports a computed one as a gap in
      the tools or the connections the script reaches.
      No run may call run_script; manage_script run_draft or a command that
      changes a script; manage_site but to read or publish; or
      manage_application and manage_approval but to read. A save refuses it.
      To start another script, write a row to an outbox table that a webhook
      source reads, and give it a webhook handler.
  platform.save_state(state)  Replace the script's state: one JSON object the
      platform keeps for the script and hands the next run as run.state. It is a
      dict of JSON values bounded at 64 KiB, such as
      {"synced_through": "2026-08-28T06:00:00Z"}: a cursor or a summary. A
      script that wants to keep a table keeps a resource.
      The write happens when the run SUCCEEDS, in the same write that marks it
      so, and only if nothing else wrote state after this run read it. A
      failed run leaves the state where it was, so a watermark never moves
      past work that did not happen. The last of several calls counts. If
      another run of the same script wrote in between, this run fails at its
      write naming that run; its outputs stand.
      An incremental job reads run.state.get("synced_through"), pulls from
      it, exports, and saves the new mark. After downtime the next fire reads
      where the last successful run stopped and needs no backfill.
      In a draft run this writes nothing and reports the state a platform run
      would have saved; a draft that FAILED reports it as state_discarded.
  platform.checkpoint(state)  Record progress that is kept however the run
      ends. Same object, 64 KiB limit and revision check as save_state, but
      the platform commits the last checkpoint when the run FAILS or is
      halted at its deadline too. On a successful run a save_state replaces
      it, and a run that succeeds with no save_state commits it. Use it in an
      incremental job that makes durable progress partway through -- rows
      merged, files written -- so one late failure or the time limit does
      not throw away the watermark for the work that landed:
        for page in pages:
            merge(page)
            platform.checkpoint({"synced_through": page["end"]})
      get_run reports state_checkpoint: true when the state a run saved is
      its checkpoint, and a failing automation's notice carries the
      checkpoint it got through.
  platform.remaining_ms()  The milliseconds this run has before its
      deadline, the run_timeout it is halted at: stop and checkpoint before
      it instead of adding up duration_ms, which leaves out exports,
      registrations, retry waits and the interpreter's own time.
      Each value is recorded with the run, so a test replays it exactly, and
      testing.set_run(remaining_ms=) sets it in a test.
  platform.env(name, default=None)  The application variable name for the
      run's environment (its own value, else the default), else default.
      {{secret:<name>}} in it is filled only when sent through a connection
      the secret allows. platform.environment() names the environment
      (None outside an application). A draft reads the first environment's.
  platform.sleep(seconds)  Wait, at most 60 seconds per call (a number,
      fractions allowed), to poll something slow with short calls. A wait
      past the run's deadline is refused before it starts, so check
      platform.remaining_ms() first and bound the loop by range().
      A test and a replay do not wait: the call returns at once and is not
      recorded.
  platform.result(value)  Hand one JSON value back to whoever ran the script:
      run_script, get_run and the portal's run route return it as "result".
      Use it for a small answer; anything larger is an output
      (platform.export). Set it
      once; a second call, a value that cannot be JSON, or one over the cap
      (limits.run_result_bytes) fails the run. A value other than None that
      main() returns sets it too, unless already set (the log then says so).
  platform.progress(message, done=None, total=None)  Report how far the run
      has got, e.g. platform.progress("entities", done=120, total=500). The
      latest report is shown on the running run within a few seconds, beside
      the log printed so far; call it as often as you like.
  platform.notify(channel, title, body="", link=<this run's page>, data=None,
          key="", repeat_after="", attachments=None, target="",
          reply_to="", people=None)  Tell people who use this platform or
      run what is built on it, such as a site's owner. Mail an application's
      own customers with api_invoke_endpoint through its email service's
      connection: the knowledge page platform-application-email.
      channel is one an administrator configured: Slack, Mattermost, an
      incoming webhook or an email list.
      platform.call("notify", {"action": "list"}) lists the channels this
      script reaches: a chat or webhook channel when the run's persona reaches
      its api connection, an email channel always. body is markdown; a webhook
      receives it as text. link defaults to this run's page; link=None sends
      none. data is a dict or list (at most 64 KiB) a json-format webhook
      delivers verbatim; other channels ignore it. key names a repeating
      alert: a repeat inside the channel's repeat window is counted and not
      posted, and the next post says how many were held back. repeat_after
      (e.g. "6h") lengthens that window for this key. attachments is up to 5
      asset ids, resource references or dicts naming asset_id or resource_id:
      files in email, Slack and Mattermost, links in a webhook. A channel
      refuses posts past its hourly cap. target is, for Slack or Mattermost,
      one of the chat channels its bot is in (the list action's targets).
      reply_to is, for an email channel, where a Reply goes, such as
      reply_to=values["email"]: one plain address with no name, else the
      channel's own Reply-To is used and the result's detail says why. A test
      reads it as testing.outputs().notifies[0]["reply_to"]. Delivery is
      queued: the call returns when the message is accepted.
      people sends to people in place of a channel: one email address or name,
      or a list of at most 50. An entry that is not one person of the user
      directory fails the call, and nobody is told. Each gets it in their
      Inbox, and by email as they chose, from the script's owner, whose
      persona needs Message people turned on. No link is added unless link
      is given; data, target and reply_to are for channels. The result's
      recipients lists who was told. A call past the owner's
      people_per_hour (the list action) fails.
  platform.publish(channel, name, message="", key="", repeat_after="",
          access="", expires_in="", target="", people=None)  Post a
      portal asset to a channel: the asset's name, its content (a CSV as a
      table of its first rows) and a link to it, with its preview image when
      it has one. name is the name platform.export saved the asset under, in
      this run or an earlier one (this script's own outputs only), or an
      asset's id. message is a line above it; key, repeat_after and target are
      as for notify. access is who the link opens for: "signed_in" (the
      default) any signed-in user; "public" anyone until expires_in (e.g.
      "168h", required); "existing" only people who already have access.
      signed_in and public need the script's owner to own the asset and their
      persona to allow sharing.
      people is as for notify. access is then "share" (the default), which
      gives each person view access when the owner could share the asset, or
      "existing", which gives none. Someone who still cannot open it is told
      nothing and is in the result's not_sent with the reason.
      In a draft run both are refused unless the draft was started with
      allow_writes, like every other call that persists.
  platform.mint_token(claims, ttl, secret, endpoints=None, single_use=False)
      Mint a signed token and return it as a string: claims is a dict carried
      in it, ttl the seconds it lives (at most 30 days), and secret the name
      of a stored secret whose allow_connections lists "script_token" and, when
      it names personas, the run's persona. The script never sees the
      secret's value. In an endpoint request the token is bound to that
      endpoint, or to the endpoint names endpoints lists; anywhere else, to
      the script. single_use=True lets it verify once, on any replica.
  platform.verify_token(token, secret)  Check a token minted with the same
      secret: {"ok": True, "claims": {...}, "expires_at": "...",
      "single_use": ...} when it holds, or {"ok": False, "reason": ...,
      "message": ...} when it does not, the reason one of "expired",
      "tampered", "other_endpoint", "used" or "malformed", so the script
      answers a refusal itself. A single-use token is marked used by the
      verify that accepts it.
  platform.decrypt(form, payload)  A stored form submission's values,
      sensitive fields decrypted (see FORMS).
  platform.secret_put, secret_delete, secret_exists  An application's own
      secrets: see platform-application-secrets.
  platform.read_resource(ref, version=None)  A managed resource (mcp://... or
      mcp:resource:<id>) read as the run, up to 8 MiB: .text (a string, for
      json.decode; a file that is not UTF-8 fails the run), .bytes (type
      bytes), .sha256, .content_type, .size, .filename, .uri. The S3 tools
      refuse the platform's own buckets.
  platform.scan(content) / platform.scan(resource="mcp:resource:<id>")  Checks
      a file for malware: {"verdict": "clean", "infected" or "error",
      "signature": "", "message": ""}. With no file scanner set, or no answer
      from it, the verdict is "error": take only "clean" as clean. A resource
      may be past read_resource's 8 MiB, up to the scanner's own limit.
  platform.require_approved(ref, approvers=[...])  The file's version, once
      somebody approved it; until then the run waits. See file_approvals.
  print(...)  Goes to the run log (capped; anything larger is an export).
  run.run_id, run.fire_time, run.params["name"], run.state  The
      frozen run record. run.state is the script's state as it stood when the
      run was created, {} with none saved; read it with
      run.state.get("key", default). run.event and run.data are what an event
      run and a data event run were started for, or None.
      A parameter is typed string, int, float, bool, date, enum or connection.
      run.params holds every declared one: an omitted optional parameter is
      its default, else 0 (int), 0.0 (float), False (bool), [] (list) or ""
      (any other type).
      Declare connection, not string, for a connection the caller chooses:
      they are offered the ones this script may reach, and any other name is
      refused where it is entered.
  json.encode / json.decode / json.indent / json.encode_indent  encode_indent
      is encode followed by indent, taking prefix= and indent= keywords.
  xml.decode(s)  Parses an XML or SOAP document into its root element. An
      element has .tag (local name), .ns (namespace URI, "" when none),
      .attrs, .text (its own character data, trimmed) and .children (child
      elements in document order). json.encode renders an element as those
      five fields.
  xml.find(node, path) / xml.findall(node, path)  Child steps a/b/c, a
      descendant step //c, the wildcard *, [@name='value'] and a 1-based
      [n]. Names match on their local part, so an upstream's namespace
      prefix does not matter. find returns None when nothing matches; a path
      outside this subset fails the run.
  xml.encode(tree)  Writes an element, or a dict of the same five fields,
      back to a document.
  date.of, date.parse, date.format, date.add_days, date.add_months,
      date.diff_days, date.start_of_month, date.weekday  All dates are
      YYYY-MM-DD strings. date.format uses YYYY, MM and DD tokens.
  date.in_zone(t, "Europe/Berlin")  An instant in an IANA time zone:
      {"date": "2026-04-01", "time": "00:30:00", "offset": "+02:00",
      "instant": "2026-04-01T00:30:00+02:00"}. date.of(t, zone=...) is its
      date there, in UTC with no zone, and date.format(t, layout, zone=...)
      also takes HH, MI, SS and OFFSET. t has an offset or Z, or is a database
      timestamp, read as UTC. date.of(run.fire_time, zone=<the schedule's
      timezone>) is the day the run fired there.
  hash.md5(s), hash.sha1(s), hash.sha256(s), hash.sha512(s)  The lowercase
      hex digest of a string's (or bytes') bytes. hash.hmac_sha1(key, s),
      hash.hmac_sha256(key, s), hash.hmac_sha512(key, s) are the hex HMAC,
      for checking a webhook signature or signing a payload. hash.crc32(s)
      and hash.fnv64(s) are ints for cheap bucketing. One call hashes a
      megabyte; hash(x) is still Starlark's own hash of a value.
  base64.encode(data, urlsafe=False, pad=True)  Bytes or a string as base64
      text. base64.decode(text) is the bytes of either alphabet, padded or
      not. A file sent on: f = platform.read_resource(ref), then
      manage_resource create with content_base64 = base64.encode(f.bytes).
      An API takes the reference itself: api_invoke_endpoint with body_ref, or
      {"content_ref": ref} as a multipart part.
  re.search(p, s), re.match(p, s), re.fullmatch(p, s)  A match or None.
      A match has .group(n or name), .groups(), .groupdict(), .start(n),
      .end(n), .span(n) and .string; offsets are byte offsets, as slicing
      uses. re.findall(p, s) and re.finditer(p, s) list every match (findall
      as Python shapes it). re.sub(p, repl, s, count=0) takes \1, \g<name>
      or a function of the match; re.split(p, s, maxsplit=0) keeps captured
      groups. re.compile(p) returns a pattern with the same methods;
      re.escape(s) quotes a literal. Flags are inline -- (?i), (?m), (?s) --
      or flags=re.I / re.IGNORECASE, re.M / re.MULTILINE, re.S / re.DOTALL.
      re is RE2: matching is linear in the input, and there are no
      backreferences in a pattern and no lookaround ((?=, (?<=); rewrite a
      ported pattern that uses them. A pattern is compiled once per run.
  sum(iterable, start=0)  Adds numbers left to right. Starlark's own universe
      has no sum, so the platform predeclares it; a non-number is refused by
      its position.
  The Starlark built-ins: len, range, sorted, min, max, enumerate, zip,
      str, int, float, dict, list, set, any, all, fail, and the string, list and
      dict methods (including "{}".format(x) and "%d" % x).
  "..." % x  printf formatting as Python has it: the conversions s r d i o x X
      e E f F g G c and %%, the flags - 0 + space #, a width, a .precision,
      * for either, and %(key)s with a dict. "%02X" % 10 is "0A", "%5.2f" %
      3.14159 is " 3.14", "%-4s|" % "a" is "a   |".
  "...".format(...)  Python's format spec: {:02X}, {:>10}, {:.2f}, {:,},
      {:*^9}, {:+.1%}, {name!r:>8}. A field with no spec is str() of the value.
  fail(msg, retryable=True)  fail as Starlark has it, plus retryable=: True
      records the failure as temporary (cause transient, retryable), for a
      condition outside the script, such as a feed not published yet.

A FAILED CALL
  A tool that classifies its failure says so in its error: trino_query and
  trino_execute do, from what Trino reported. A run ended by a failure the
  tool reports as temporary -- Trino or the database behind it unreachable,
  a timeout, a connection refused or reset, INSUFFICIENT_RESOURCES, a source
  that answered with a SQLSTATE 08 connection error -- is recorded with
  cause upstream and retryable true: the next run is expected to pass. A failure of the statement itself
  (USER_ERROR, a missing table, a constraint violation such as SQLSTATE
  23505) stays the script's. Either way the run's error says which class it
  was.
  A read (platform.query, or platform.call of a tool that writes nothing)
  that Trino itself fails for a temporary reason is issued again by the host
  after 1s, 2s, then 4s, at most 3 times and never past the run's deadline,
  each wait written to the run log; retry=False turns that off for one call.
  A read that never reached Trino (a timeout, a refused connection) is not:
  the Trino client has already retried the connection. A statement
  (platform.execute, or a platform.call that may write) is never issued again
  by the host.
  on_error="return" on platform.query, platform.execute or platform.call
  hands a failed call back as {"error": {...}} instead of ending the run:
  code, category (upstream_unavailable, client_input, internal), retryable,
  message, and from Trino trino {error_type, error_name, error_code,
  sql_state} or transport {kind, http_status, detail}, or for a statement
  stopped at its timeout statement_timeout {elapsed_ms, limit_ms,
  limit_source, cancel_requested, cancel_confirmed} and query_id (category
  client_input, retryable false). Only "error" is in it,
  so reading a result field without checking fails at that read:
    res = platform.execute(MERGE_SQL, connection = "warehouse", params = p,
                           on_error = "return")
    if "error" in res:
        e = res["error"]
        if e["retryable"]:
            fail("warehouse unreachable; the next run retries", retryable = True)
        fail("MERGE failed: %s" % e["message"])
  The run's deadline and its memory budget end the run however it asked.

WHAT IS NOT, AND WHAT TO WRITE INSTEAD
  import              There is no module system. json, xml, date, hash and
                      re are here.
  try / except        Errors fail the run by design, so the failure is recorded
                      rather than swallowed. Check first, or call fail("why").
                      A failed call can be handed back as data instead:
                      on_error="return" (see A FAILED CALL).
                      A failure raised straight after an upstream answered
                      the last call with a 5xx or 429 is recorded as the
                      upstream's (cause upstream, retryable).
                      A rate-limit refusal of a call is not an error the script
                      sees: the host waits the refusal's interval, within the
                      run's deadline, and issues the call again.
  while               Unbounded loops are off so a script's cost is readable
                      from its source. Loop over a list, or do it in SQL.
  recursion           Off, for the same reason. Flatten it into a loop.
  f"..."              Use "{}".format(x) or "%s" % x.
  class               Use dicts for structured values and functions for behavior.
  datetime / now()    There is no clock. Reading one would make the run
                      unreproducible; the fire time is pinned on run.fire_time.
  random              There is no randomness, for the same reason.
  open / requests     There is no filesystem and no direct network. The platform
                      is the only outside world a script has: reach an external
                      API through a configured connection with
                      platform.call("api_invoke_endpoint", {...}).
  credentials         Never in the source. Name a connection; the platform holds
                      its credentials and authorizes the call. A credential the
                      request itself must carry (a password typed into a login
                      form, a key in a body field) is a stored secret: write
                      "{{secret:<name>}}" where it goes in an
                      api_invoke_endpoint body, query_params, path_params or
                      headers; it is filled in as the request is sent and
                      redacted from the response, so the run never holds it.
  a reserved word     These cannot name a function, a parameter, a variable or
  as a name           an attribute: and, as, async, await, break, class,
                      continue, def, del, elif, else, except, finally, for,
                      from, global, if, import, in, is, lambda, load, nonlocal,
                      not, or, pass, raise, return, try, while, with, yield.
                      def load(...) does not parse: name the step load_rows.

ENDPOINTS
  An endpoint is a script bound to an HTTP route, /endpoints/{name}/...,
  that answers each request by calling its handle(req), inline, under the
  same identity and the same persona filter a run has. An administrator
  adds one or more with handler_set kind=endpoint; handler_get reads one
  and its failed requests. A bound script defines handle(req), taking the
  request as its one parameter, and a save of one without it is refused:
      def handle(req):
          """Looks one order up."""
          rows = platform.query(
              "SELECT status FROM orders WHERE id = :id",
              params = {"id": req["params"]["id"]},
          )
          if not rows["rows"]:
              return {"status": 404, "json": {"error": "no such order"}}
          return {"json": rows["rows"][0]}
  req is a frozen dict: "method", "path", "params" (the path template's
  values), "query" and "form" (each name's first value), "headers" (names
  lower-cased, the caller's credentials left out), "body" (bytes), "json"
  (the body parsed when it is JSON, else None) and "caller" ({"user_id",
  "email", "auth_type"} of an authenticated endpoint's caller, the email of
  a service key being its contact unless that is a person's; None on a
  public or bot_check one). handle returns {"status": 200, "headers": {...}} with one
  of "json" (any value) or "body" (a string or bytes); status is 200 to
  599, and Set-Cookie, Content-Length and the Access-Control-* headers are
  the platform's. A handler past its timeout is answered 504, past its
  memory 503, a failure or a return that is not a response 500, and each
  is kept for the owner; a request body past the binding's limit is 413
  before the script runs. platform.export and platform.publish_data fail
  in a handler: a request answers with what handle returns. A token one
  request mints (platform.mint_token) is bound to the endpoint, so a page
  can carry it to a later request that verifies it. A draft runs
  main(), so draft a handler with a main() that calls it with a request
  you build, platform.result(handle({"method": "GET", "params": {"id":
  "42"}, "caller": None})); its recording answers the calls handle makes
  in a test_* that replays it, calls main() or handle, and asserts on what
  came back.

FORMS
  A bound script defining form_spec(req) and form_submit(req, values), in
  place of handle(req), is a form. A GET calls form_spec(req) and answers
  {"spec", "form_token", "token_field", "honeypot_field"}: the checked spec
  signed into form_token, which a submission (urlencoded or JSON alike)
  carries back. Before form_submit runs, the platform answers 422 {"errors":
  {field: message}} for an undeclared field, a missing required one, a
  wrong type, a value past its limits or a changed hidden field, and 400 for
  a missing, altered, foreign or day-old token, a filled honeypot field, or
  a submission sooner than min_fill_seconds (at least 2) after the GET.
  The spec's title is the form's heading and the name it goes by elsewhere
  (at most 200 characters), and introduction what stands under it. Give each
  form both, and each field a label: without a title people see the end of
  the form's address.
  form_submit gets every declared field (number as int or float, checkbox
  as bool, multiple choice as a list, empty as "") and returns None to
  accept with the spec's confirmation and redirect, {"errors": {...}} to
  refuse, or {"confirmation": ..., "redirect": ...}:
      def form_spec(req):
          """Asks for an email, carrying a token the submission returns."""
          c = req["query"].get("customer_id", "")
          return {
              "fields": [
                  {"name": "email", "type": "email", "required": True},
                  {"name": "ticket", "type": "hidden"},
              ],
              "prefill": {"ticket": platform.mint_token({"c": c}, 3600, secret = "form-key")},
              "confirmation": "Thanks.",
          }
      def form_submit(req, values):
          """Accepts a submission carrying a ticket this form issued."""
          if not platform.verify_token(values["ticket"], secret = "form-key")["ok"]:
              return {"errors": {"ticket": "start the form again"}}
          return None
  Types: text, long_text, email, number, date (YYYY-MM-DD), single_choice,
  multiple_choice, checkbox, hidden. A field has name, type, label,
  required, max_length (text 1000, long text 10000 by default), min and max,
  help, choices ({"value", "label"}) and sensitive; form_token and website
  (the honeypot) are the platform's. A form answers GET and POST; on a
  bot_check endpoint set checked_methods to ["POST"].
  Binding a form makes its webhook source (handler_set connection, default
  the only scratch connection; decrypt_personas), and each accepted
  submission is stored as a row of webhook_form_<endpoint> before it is
  answered (503 when it cannot be). A "sensitive": True field is stored
  encrypted; platform.decrypt(form, row["payload"]) reads it
  for a persona in decrypt_personas, audited. An HTML or JSX asset embeds a
  form by declaring mcp:form:<endpoint> and framing it, <iframe
  src="mcp:form:contact"></iframe>; the form is handed the page's query.

LIBRARIES
  A library defines no main(), handle(), form_spec(), declared route(),
  decide(call) or transform(call, result): code other scripts load, so the
  pagination, date windows and table shaping many scripts share are written
  once. Create it with manage_script create like any script; with none of
  those functions it is saved as a library. It is held to the same gates (format, lint,
  tests, coverage) and its tests call its functions directly:
      def last_week(day):
          """The seven days before day, as {"from": ..., "to": ...}."""
          ...
      def test_last_week():
          """A Monday's week."""
          assert.eq(last_week("2026-09-28")["from"], "2026-09-21")
  A library names neither platform nor run: it shapes data, and the script
  that loads it makes the calls, so validate on that script still reports
  everything it reaches. Pass a library function what it needs.
  A script loads one version of a library at its top level:
      load("lib:date-windows@2", "last_week", "month_of")
  The version is required, so a new version of the library changes no script
  until that script names it. A library may load
  another library the same way; a load of a library or version that does not
  exist, and a load cycle, are refused on save. validate reports library: true
  for a library and the libraries a script loads with their versions; a run,
  a draft and a test all run the version named.
  A library's name is unique across the platform, and anyone may load any
  library. A library is never run or scheduled itself, and it cannot be
  deleted while a script's current source loads it. A script never becomes a
  library; a library defining one of those functions becomes a script unless
  a script loads it.
  A script loads a managed resource's text the same way, which keeps a page
  script, a SQL file, an HTML template or a GraphQL document a file of its
  own instead of escaped into one Starlark string:
      load("res:global/flows/sync/page.js", PAGE_JS = "text")
  The module is res: and the file's mcp:// address after the scheme
  (res:user/<you>/..., res:persona/<name>/..., res:global/...); it binds the
  file's text, and NAME = "text" is the only binding it takes. A save reads
  each such file under your access and pins the version it read: every run
  of that version reads that version, whatever the file holds now. Edit the
  file with manage_resource, then save the script again to pin the new
  version. run_draft, and a test naming no recording, read the file as it is
  now; a recording keeps the version each load read, and a test replaying it
  reads that text. validate reports the files a script loads as resources.
  The pinned version is kept however often the file is replaced, and
  manage_resource delete refuses a file a script's running version loads
  unless given force. A library loads no file.

WHAT DETERMINISTIC MEANS HERE
  Same script version + same parameters + same state read + same underlying
  data produce the same output: the SCRIPT contributes no variation of its
  own. The state a run read is recorded on the run beside its parameters.

THE LOOP
  run_draft -> write a test that replays the draft -> test -> create, then
  patch -> validate -> run_draft -> test -> save. validate
  parses and reports the capabilities, the tools platform.call names, the
  connections, and the destinations the script's OUTPUTS go to, naming one
  this deployment does not declare; run_draft
  executes it under your own identity with nothing persisted unless you pass
  allow_writes. A draft in an application runs in its first environment
  (the answer's "environment"). run_draft also runs unsaved source: send the name it will
  have, the params it declares and the args to bind; it runs as that script
  with empty state, saving nothing. util fetch_url (POST /util/fetch) is a
  read. An administrator can mark a POST that only reads under "Operations
  that only read" on its connection, and a draft then makes it as it does a
  GET.
  A draft stops after 60 seconds, or at help's draft_max_seconds, your
  limit; more runs at it and timeout_note says so. Over 60 runs in the
  background: run_draft answers its run_id, get_run reads it, cancel_run
  stops it; at most 2 at once.
  validate, test and run_draft act on the source you send, else your pending
  change, else the saved version (what run_script and a schedule execute);
  source_used says which. They take patch's edits too, made to your pending
  change or the saved source and kept as your pending change, so a round sends
  only what it changes. run_draft shows the first 2 KB of each text export's
  body (8 KB in all); truncated says there is more.
  create, update, validate, test and run_draft take source_ref
  (mcp:resource:<id>) for source: file a draft once with manage_resource,
  edit it by manage_asset patch, then pass source_ref. A refusal lists
  every gate that refused. A refused create, patch or update is your
  pending change, kept for you alone: command=patch name=<name> edits it, so
  send only the fix, with change_summary and user_agreed once the person
  agrees; the agreement covers the source that call saves. get reads it and
  discard_pending=true drops it.
  A refusal leaves the formatted source out unless
  verbose=true; a diff shows a line over 400 characters by its changed span.
  An automation never releases: a script changes rows, or a file in a folder
  a site mounts (manage_resource replace_content), and a person releases.
  A draft reads the script's live state and reports what it would have saved;
  command=state reads, replaces or clears the state itself, which is how a
  wrong watermark is corrected.

TESTS, AND WHAT A SAVE RUNS
  Every run_draft and every run records each host call it made and the answer
  it was given, with the parameters, state and fire time it started from.
  run_draft returns the recording's id as "recording". A script carries its
  tests beside main(), versioned with it: a top-level def whose name starts
  with test_, with a docstring, taking no parameters.
    def test_weekly():
        """Last week's run exports one row per region."""
        testing.replay("dpx_0123abcd")
        main()
        out = testing.outputs()
        assert.eq([r["region"] for r in out.exports[0].rows], ["east", "west"])
        assert.eq(out.state, {"through": "2026-09-20"})
  testing.replay("<recording>") names the recording, once, as a string
  literal; every host call the test makes is answered from it and nothing
  reaches an upstream. A call it holds no answer for fails the test naming
  the call, and a refusal it holds fails it naming the recorded run.
  testing.answer(tool, args, answer) declares the answer a call gets, alone
  or on top of a recording. tool is a tool, an appdb call, or a member's whole
  name, as platform.secret_put, platform.secret_exists and
  platform.secret_delete; a name nothing calls is refused. A call to tool whose arguments include every key
  and value in args is answered with answer (a dict, as the tool answers), or
  with error= fails instead: the failure's text, or the error a tool
  classifies its failure with, such as error={"category":
  "upstream_unavailable", "retryable": True, "message": "...", "trino":
  {"error_type": "EXTERNAL", "sql_state": "08001"}}, which reaches the
  script's on_error="return" branch as the tool's would. Declared answers are
  matched in order, before the recording, and each answers one call, or n with
  times=n. testing.answers(tool, args, [a1, a2, ...]) answers successive
  matching calls in order, one each, as a polled job does. A
  function main() never reaches may use testing and assert, so tests share
  declared answers; each test still names its own recording.
  A declared answer is how a test reaches a write no draft performed (a draft
  without allow_writes stops at the write, and its recording holds every call
  before it), a failure path, or a branch no recording takes:
    def main():
        """Files the day's extract and reports the resource it became."""
        rows = platform.query(connection = "warehouse", sql = "select region, n from daily")["rows"]
        content = "region,n\n" + "".join(["%s,%d\n" % (r["region"], r["n"]) for r in rows])
        made = platform.call("manage_resource", {"action": "create", "filename": "daily.csv",
                                                 "content_type": "text/csv", "content": content})
        platform.result({"resource": made["resource_id"], "rows": len(rows)})

    def test_files_the_extract():
        """The recorded draft's rows are filed as one resource."""
        testing.replay("dpx_0123abcd")
        made = testing.sample("manage_resource", "create")
        made["resource_id"] = "r1"
        testing.answer("manage_resource", {"action": "create", "filename": "daily.csv"}, made)
        main()
        out = testing.outputs()
        assert.eq(out.calls[1].args["content"], "region,n\neast,1\nwest,2\n")
        assert.eq(out.result, {"resource": "r1", "rows": 2})
  A declared answer is held to what the tool always answers, where the tool
  declares that (manage_resource, manage_table, manage_asset, save_asset and
  trino_execute do): an answer lacking a field the tool always returns, a
  field of another type, or a nested key the tool never returns fails the
  test naming every such field. testing.sample(tool, action) is a valid
  answer with every field empty (as above). Where the tool declares nothing,
  notes says the answer was not checked.
  testing.set_run(state=,
  params=, remaining_ms=, variables=, environment=) sets what run.state,
  run.params, platform.remaining_ms(), platform.env() and
  platform.environment() read for the rest of the test, to reach a branch
  taken only with saved state, out of time, or in one environment or
  with one variable. params binds as a run's values do, against what the script
  declares (send params with unsaved source); a required one left out stays
  missing. variables is the whole set of strings; environment a name.
  A read made more often than recorded gets its last recorded answer
  again, named in notes; a write never does. A
  published name the test writes no output under is noted. A test naming no
  recording answers only what it declares, and
  its exports are previewed. testing.outputs() is what the execution produced so
  far, written nowhere: exports (each with name, format, destination, key,
  scope, scope_id, columns, rows, row_count, body), publishes (name, data), notifies (each
  notify call's arguments), calls (every tool call: tool, args, error, and
  declared, true when a declared answer answered it), state (what save_state
  staged, or None; None too when the execution failed under
  assert.fails), state_discarded (that
  discarded save_state, or None), checkpoint (the last platform.checkpoint,
  which is kept either way, or None), result (platform.result, or None) and
  log. testing.steps() is the steps the test has spent. A row reads as
  a dict (row["region"], row.get("n"), items, keys, values) but is its own
  type: compare rows with assert.eq, which compares their contents, not ==.
  assert.eq(got, want), assert.ne(got, other), assert.true(cond),
  assert.contains(container, item) and assert.lt(got, bound), each with
  msg="", fail the test at their line saying what they got; assert.fails(fn, *args) calls
  fn and returns the message it failed with, failing the test if it did not.
  Neither module exists in a run.
  command=test reports ok, whether a save would accept the tests, with
  save_refusal when it would not, each test's result, the failing assertion and its
  line, and coverage: the statements the tests reached, and the lines of the
  ones they did not (the branches inside one expression are not counted). command=recording with run_id reads a recording; recordings are
  read by the script's owner and administrators, and swept with runs at
  scripts.run_retention_days unless a test in the script's latest version
  names them.
  A save runs the tests. A script is saved only with at least one test, every
  test passing, and at least 80% of its statements reached. A test is
  refused when it makes no assertion, and when it still passes after the
  query rows it replays or declares are altered (the last row dropped, the
  first row's values changed): its assertions must read what the script made
  of the data; a test that the run fails, assert.fails(main), is not altered,
  nor one whose execution produced no output at all. The tests together must
  also read every output their executions produced: each column of each
  export's rows (reading row["region"], or handing a row or the rows to an
  assertion; reading .columns or .row_count does not read a column), the
  staged state, each notification, each published region and
  platform.result. One test may read what another produced. A save naming
  one no test reads is refused, as output "weekly" column "region" is never
  asserted on; command=test lists them as "unread".
  A new version of a script that has run also replays the script's recent
  recorded runs through both versions and compares what they produced (rows,
  columns and their types, the state saved, notifications, platform.result,
  and any host call the recordings do not hold), and what each reaches
  (tools, connections, destinations, host bindings). A difference is a
  change in what the automation does: the save is refused, naming each
  difference, until it carries change_summary, what the automation will now
  do differently in plain words for the person it runs for, and
  user_agreed=true, once that person has agreed. Both are kept on the
  version. A refactor that changes no output saves without them.

EDITING THE SOURCE
  patch takes "edits", an ordered list. Each edit names the text it acts on and
  carries the text it writes, under the key its op reads:
    {"op": "replace",       "find": "<exact text>", "replace": "<new text>"}
    {"op": "insert_before", "find": "<exact text>", "text": "<new text>"}
    {"op": "insert_after",  "find": "<exact text>", "text": "<new text>"}
    {"op": "append",  "text": "<new text>"}
    {"op": "prepend", "text": "<new text>"}
  op defaults to replace. "pattern" anchors on a Go RE2 regex instead of
  "find", and "occurrence" ("first", "last", "all", or a 1-based index) acts on
  a repeated anchor. An edit that omits the key its op reads, or carries a key
  this list does not name, is REFUSED: deleting the anchor is "replace": ""
  written out. An anchor matching nothing, or ambiguously, refuses the whole
  call and writes nothing. dry_run returns the diff and what a save would say
  (ok, save_refusal, tests, differences), saving and keeping nothing;
  base_version refuses a patch made to a version the script has moved past.
  Across scripts, names=[...] makes the same edits to up to 20, and
  scripts=[{"name", "edits"}] gives each its own: all are saved or none is.
  locate takes names, or application=<name>.

WHO OWNS IT AND WHO WROTE IT
  get reports owner_email, the person the script is filed under now; an
  administrator can move it to somebody else. command=versions reports the
  history newest first: the version number, its author, the roles that author
  held at that save (the authority a run of that version presents), the
  status, when it was written, and the script's name then. It carries no
  source; read an earlier version's code with command=diff.

READING ANOTHER PERSON'S SCRIPT
  A script is how a resource or an asset was produced, so its definition is
  readable by everyone with get, get_content, outline, stats, locate, diff and
  versions: by its name, adding owner_email when several people have one, or
  as mcp:script:<id>. A change to it names owner_email. Running it,
  scheduling it, changing it, and reading its runs and its state stay with its
  owner and administrators (a run grant lets someone else run it from the
  portal); a version's author roles are shown to the owner and administrators
  only.`
