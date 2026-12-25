// Tool-call handlers on a connection (#2436, #2634, #2635): the policies that
// decide whether a call runs, the transforms that change what it returns, in
// order, and the watches that run a script after it. Every route here is an
// administrator's; the server refuses anyone else.

/** CallHandlerKind is a tool-call handler's kind (#2436, #2634, #2635). */
export type CallHandlerKind = "policy" | "transform" | "watch";

/** ScriptParam is one value that an automation asks for. */
export interface ScriptParam {
  name: string;
  type: string;
  description?: string;
  required: boolean;
  default?: unknown;
  values?: string[];
  // A list's element type and length bounds, and the form metadata (#1844):
  // label is the field's name on a form (description is its help text),
  // order and group arrange the form, min/max/pattern constrain the value,
  // and ui is an opaque hint for an embedding application.
  items?: string;
  min_items?: number;
  max_items?: number;
  label?: string;
  order?: number;
  group?: string;
  min?: unknown;
  max?: unknown;
  pattern?: string;
  // bind takes the value from the caller ("caller.<claim>") rather than the
  // form (#1846); a form offers no field for it.
  bind?: string;
  ui?: Record<string, unknown>;
}

/** CallCondition limits a handler to calls whose argument equals a value. */
export interface CallCondition {
  in: "path" | "body" | "query";
  name: string;
  equals: string;
}

/** HandlerFailure is a policy or transform run that failed, kept 7 days. */
export interface HandlerFailure {
  id: string;
  handler_id: string;
  version: number;
  user: string;
  call: Record<string, unknown>;
  prints: string;
  error: string;
  outcome: string;
  duration_ms: number;
  at: string;
}

/** HandlerStats is a handler's last day on a connection's calls. */
export interface HandlerStats {
  matched: number;
  denied: number;
  held: number;
  errors: number;
  queued: number;
  p50_ms: number;
  p99_ms: number;
}

/** CallHandlerDetail is a tool-call handler as the platform describes it. */
export interface CallHandlerDetail extends Record<string, unknown> {
  handler: string;
  kind: CallHandlerKind;
  type: CallHandlerKind;
  /** name is the script's name. */
  name: string;
  enabled: boolean;
  script_id: string;
  connection: string;
  operations?: string[] | null;
  personas?: string[] | null;
  users?: string[] | null;
  conditions: CallCondition[];
  args?: Record<string, unknown> | null;
  timeout_ms: number;
  on_failure: string;
  items_path: string;
  writes?: Record<string, boolean> | null;
  protected?: string[] | null;
  order: number;
  /** plan is a policy that holds a whole automation run to one approval
   * (#2438), and plan_margin how far, in percent, one that has to run again
   * may go over what was approved. */
  plan?: boolean;
  plan_margin?: number;
  contract: string;
  /** What a change of it is based on. */
  version?: string;
  created_by?: string;
  running_version?: number;
  approved_by?: string;
  waiting_version?: number;
  recent_failures?: HandlerFailure[];
  stats?: HandlerStats;
}
