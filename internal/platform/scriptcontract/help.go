package scriptcontract

// LimitsNote is the help command's account of what bounds a run beside the
// numbers its limits list: how a draft differs from a platform run, what a
// tool a run calls keeps, how a refusal and an upstream's 429 are waited on,
// what a failed run's cause and retryable say, and the memory budget.
const LimitsNote = "A draft run is bounded more tightly than a platform run; the run_ limits are the ones a " +
	"saved script meets on this deployment. A tool a run calls keeps its own ceiling as well: " +
	"a trino_export or api_export inside a run is bounded by that tool's timeout. " +
	"statement_max_timeout_seconds is trino_query's and trino_execute's; a statement on an application " +
	"database runs at most its connection's statement_timeout_seconds (appdb_statement_limits), which " +
	"timeout_seconds only lowers: a call asking for more runs under it and answers timeout_capped_by. " +
	"A tool result over tool_result_max_bytes of JSON fails its call naming both sizes, and the run may " +
	"go on to ask for a smaller page. " +
	"The platform never runs a failed run again on its own. A rate-limit refusal of a " +
	"call is not a script error: the host waits the refusal's interval within the run's " +
	"deadline and issues the call again, and the wait is written to the run's log; an " +
	"upstream's 429 (upstream_retryable) is waited on the same way, at most 3 times. " +
	"A failed run carries cause (script, upstream, transient, memory, worker_lost, platform, " +
	"state_conflict, refused) and retryable, which is true only when running it again is expected " +
	"to succeed. run_max_memory_bytes is the memory one run may hold " +
	"(scripts.worker.max_run_memory; 0 is no budget), measured at every host call over the " +
	"values the script can still reach. A page of rows costs far more once decoded than on the " +
	"wire: a 9 MB page of JSON rows allocates about 14 times its size while it is decoded and " +
	"holds about 4.5 times it afterwards, so page the work and export each page with " +
	"platform.export(..., append=True). A run over the budget fails with " +
	"cause memory and is not retried; run_draft and a run's metrics report " +
	"peak_memory_bytes."

// Overlap is the help command's account of a script's runs overlapping and
// of the exclusive setting that stops them.
const Overlap = "A script's runs may overlap unless it is set to run one at a time: a run_script run can " +
	"execute beside a scheduled one, and two run_script runs beside each other. Then the state check at " +
	"save time is the only guard, and it acts after the fact: the later run's side effects stand and it " +
	"fails with state_conflict, so its cursor is not saved and the next run repeats its work. Set " +
	"exclusive=\"refuse\" with update for a script whose runs must not overlap: while any run of it is pending " +
	"or running, a scheduled fire is recorded as skipped_overlap naming that run, and run_script and a " +
	"portal run are refused naming it, with nothing queued. Set exclusive=\"queue\" to have such a run " +
	"wait instead: it stays pending until no other run of the script is running. A schedule never overlaps itself either way."

// LookedAt is the help command's account of a failed run somebody looked at
// (#3170).
const LookedAt = "A failed run can be marked as looked at: mark_looked_at with its run_id and a note of what you found, by " +
	"the script's owner or an administrator. The run stays failed and shows looked_at, looked_by and looked_note in " +
	"get_run and runs and on its page, where everyone who can open the run reads the note, so never put a password or " +
	"key in it. The script stops counting as failing, and its next failed run is a new failure."

// EndpointCall is the help command's account of handler_call (#3171).
const EndpointCall = "handler_call sends one request to an endpoint as you (endpoint, environment, method, path, query, body) " +
	"and returns its status, headers and body, or the type, size and SHA-256 of one that is not text (binary_body=true " +
	"returns it as body_base64). It is not a draft: what the handler writes is kept. The endpoint checks " +
	"you as it checks anyone: callers, rate limits, bot check. An endpoint of an application runs for the application's " +
	"owner and administrators, in the environment named, and one with auth_mode application is refused, since its " +
	"callers are the application's own users."
