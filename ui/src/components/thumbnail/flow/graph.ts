// What the tile worker sends of an automation's flow (#1906, #1909): the steps
// read out of its source, and the order they run in.

// FlowRole is what a step does, which the diagram colors it by.
export type FlowRole = "input" | "reads" | "writes" | "output";

// FlowNode is one step, or the run.state input.
export interface FlowNode {
  id: string;
  role: FlowRole;
  kind: string;
  // title is the action and where it goes; subtitle the operation, name or
  // path; purpose the sentence the author wrote on the call.
  title: string;
  subtitle?: string;
  purpose?: string;
  // detail is the tables, paths or keys the step touches.
  detail: string[];
  // computed is true when what the step reaches is only known at run time; the
  // computed part is written as {its source} in the text.
  computed: boolean;
  // group is the id of the function box the step is drawn in.
  group?: string;
  line: number;
  end_line: number;
  // site is the line a folded wrapper, named in wrapper, is called from.
  site?: number;
  wrapper?: string;
  loops: string[];
  // call_site is the position of every call on the stack that makes this
  // step's call, outermost first, "line:col": what a run records on the
  // step's calls (#1907).
  call_site?: string[];
}

// FlowEdge is a value passed from one step to another ("data"), or this run
// saving state for the next ("state").
export interface FlowEdge {
  from: string;
  to: string;
  via: string[];
  kind: "data" | "state";
}

// FlowGroup is a function box.
export interface FlowGroup {
  id: string;
  label: string;
  caption?: string;
  parent?: string;
  def_line: number;
  called_from: number[];
}

// FlowParam is a run parameter with the steps its value reaches.
export interface FlowParam {
  name: string;
  line: number;
  reaches: string[];
  // decides is true when a condition reads the value, so it decides which
  // steps run.
  decides: boolean;
}

// ScriptFlow is one version's graph. ok is false when the source does not
// parse.
export interface ScriptFlow {
  script_id: string;
  version: number;
  ok: boolean;
  nodes: FlowNode[];
  edges: FlowEdge[];
  groups: FlowGroup[];
  params: FlowParam[];
  lines: number;
  truncated: boolean;
  // structure is the script drawn in the order it runs (#1972): the
  // Structure view.
  structure: FlowStructure;
}

// StructKind is what a Structure node is.
export type StructKind = "start" | "end" | "stop" | "return" | "if" | "step";

// StructNode is one node of the Structure view (#1972). A step names the
// value graph's card for the same call; an if carries its condition and a
// stop its fail() message as label.
export interface StructNode {
  id: string;
  kind: StructKind;
  label?: string;
  step?: string;
  box?: string;
  line: number;
  call_site?: string[];
}

// StructEdge is "runs next"; label is yes or no on an if's arms.
export interface StructEdge {
  from: string;
  to: string;
  label?: "yes" | "no";
}

// StructBox is a loop or a helper function around the nodes it runs.
export interface StructBox {
  id: string;
  kind: "loop" | "function";
  label: string;
  caption?: string;
  parent?: string;
  line: number;
  call_site?: string[];
}

// FuncSpan is one def and the lines it covers.
export interface FuncSpan {
  name: string;
  line: number;
  end_line: number;
}

export interface FlowStructure {
  nodes: StructNode[];
  edges: StructEdge[];
  boxes: StructBox[];
  functions: FuncSpan[];
  truncated: boolean;
}
