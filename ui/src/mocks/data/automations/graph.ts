import type { CodePlace, FlowGraph, FlowStep, StepWords } from "@/api/automations/flow";

// The steps of the mock automations, read from their code as the server reads
// it: the calls of the platform, what decides, what is repeated, where it stops.

interface Line {
  no: number;
  deep: number;
  text: string;
}
interface Fn {
  name: string;
  signature: string;
  caption: string;
  line: number;
  end: number;
  body: Line[];
}
interface Call {
  role: string;
  kind: string;
  title: string;
  subtitle?: string;
  words: StepWords;
}
interface At {
  box?: string;
  stack: string[];
  /** Where a run goes that leaves the loop. */
  exits?: Open[];
}
/** An edge that waits for the next place. */
interface Open {
  from: string;
  label?: string;
}

const deepOf = (text: string) => /^ */.exec(text)![0].length;
const argOf = (text: string, name: string) => new RegExp(`"?${name}"?\\s*[=:]\\s*"([^"]*)"`).exec(text)?.[1] ?? "";

/** What each call of the platform is, and how a person would say it. */
function callOf(name: string, text: string, sql: (text: string) => string): Call | null {
  const on = argOf(text, "connection");
  const words = (said: string, place = on, connection = on): StepWords => ({ name: said, on: place, ...(connection && { connection }) });
  switch (name) {
    case "query": {
      const table = /FROM (\w+)/.exec(sql(text))?.[1] ?? "data";
      return { role: "reads", kind: "query", title: `Query ${on}`, subtitle: table, words: words(`Reads ${table}`) };
    }
    case "execute": {
      const table = /INTO (\w+)/.exec(sql(text))?.[1] ?? "data";
      return { role: "writes", kind: "write", title: `Write ${on}`, subtitle: `insert into ${table}`, words: words(`Adds rows to ${table}`) };
    }
    case "call":
      return { role: "reads", kind: "api", title: `API ${on}`, subtitle: `GET ${argOf(text, "path")}`, words: words(`Reads from ${on}`) };
    case "export":
      return { role: "output", kind: "export", title: `Export ${argOf(text, "format")} to portal`, subtitle: argOf(text, "name"), words: words(`Saves the file ${argOf(text, "name")}`, `${argOf(text, "format")} in Assets`, "") };
    case "notify":
      return { role: "writes", kind: "notify", title: `Notify ${argOf(text, "channel")}`, words: words(`Sends a message to ${argOf(text, "channel")}`, "", "") };
    case "save_state":
      return { role: "output", kind: "save_state", title: "Save state", words: words("Saves values for the next run", "Memory of this automation", "") };
    case "result":
      return { role: "output", kind: "result", title: "Run result", words: words("Returns the result", "Whoever started the run", "") };
    default:
      return null;
  }
}

function linesOf(source: string): Line[] {
  return source.split("\n").map((text, i) => ({ no: i + 1, deep: deepOf(text), text: text.trim() }));
}

function functionsOf(lines: Line[]): Map<string, Fn> {
  const found = new Map<string, Fn>();
  lines.forEach((l, i) => {
    const m = /^def ((\w+)\(.*\)):/.exec(l.text);
    if (!m) return;
    const stop = lines.findIndex((x, k) => k > i && x.text !== "" && x.deep <= l.deep);
    const body = lines.slice(i + 1, stop < 0 ? undefined : stop).filter((x) => x.text);
    found.set(m[2]!, { name: m[2]!, signature: m[1]!, caption: /"""(.*?)"""/.exec(body[0]?.text ?? "")?.[1] ?? "", line: l.no, end: body[body.length - 1]?.no ?? l.no, body });
  });
  return found;
}

/** The lines that belong to the one at `i`. */
const under = (lines: Line[], i: number) => {
  const stop = lines.findIndex((l, k) => k > i && l.deep <= lines[i]!.deep);
  return lines.slice(i + 1, stop < 0 ? undefined : stop);
};

const DRAWS = /platform\.(query|execute|call|export|notify|save_state|result)\(|\bfail\(|^break$|^return\b/;

class Reader {
  nodes: FlowStep[] = [];
  places: CodePlace[] = [];
  links: { from: string; to: string; label?: string }[] = [];
  boxes: NonNullable<NonNullable<FlowGraph["structure"]>["boxes"]> = [];
  words: Record<string, StepWords> = {};
  private readonly fns: Map<string, Fn>;
  private readonly lines: Line[];

  constructor(source: string) {
    this.lines = linesOf(source);
    this.fns = functionsOf(this.lines);
  }

  private draws(lines: Line[]): boolean {
    return lines.some((l) => DRAWS.test(l.text) || [...this.fns.values()].some((f) => new RegExp(`\\b${f.name}\\(`).test(l.text) && this.draws(f.body.filter((b) => !/^return/.test(b.text)))));
  }

  private place(kind: string, open: Open[], at: At, more: Partial<CodePlace> = {}): string {
    const id = `s:${this.places.length + 1}`;
    this.places.push({ id, kind, line: 0, box: at.box, ...more });
    this.links.push(...open.map((o) => ({ from: o.from, to: id, label: o.label })));
    return id;
  }

  private box(kind: string, label: string, line: number, at: At, caption?: string): string {
    const id = `b:${this.boxes.length + 1}`;
    this.boxes.push({ id, kind, label, caption, line, parent: at.box });
    return id;
  }

  private sql = (text: string) => {
    const name = /\((\w+),/.exec(text)?.[1];
    return (name && this.lines.find((l) => l.text.startsWith(`${name} = `))?.text) || text;
  };

  /** The comment above a line. */
  private said({ no }: Line): string | undefined {
    const above = this.lines[no - 2]?.text ?? "";
    return above.startsWith("# ") ? above.slice(2) : undefined;
  }

  private step(name: string, line: Line, open: Open[], at: At): Open[] {
    const call = callOf(name, line.text, this.sql);
    if (!call) return open;
    const { words, ...rest } = call;
    const id = `op:${this.nodes.length + 1}`;
    this.nodes.push({ id, ...rest, detail: [], line: line.no, end_line: line.no, wrapper: at.stack[at.stack.length - 1] });
    this.words[id] = words;
    return [{ from: this.place("step", open, at, { step: id, label: `platform.${name}`, caption: this.said(line), line: line.no }) }];
  }

  private one(line: Line, open: Open[], at: At): Open[] {
    const stop = /\bfail\("(.*)"\)/.exec(line.text);
    if (stop) {
      this.place("stop", open, at, { label: stop[1], caption: stop[1], line: line.no });
      return [];
    }
    if (line.text === "break") {
      at.exits?.push(...open);
      return [];
    }
    const platform = /platform\.(\w+)\(/.exec(line.text);
    if (platform) return this.step(platform[1]!, line, open, at);
    const fn = [...this.fns.values()].find((f) => !at.stack.includes(f.name) && new RegExp(`\\b${f.name}\\(`).test(line.text) && this.draws(f.body.filter((b) => !/^return/.test(b.text))));
    if (!fn) return open;
    return this.walk(fn.body, open, { box: this.box("function", fn.signature, fn.line, at, fn.caption), stack: [...at.stack, fn.name] });
  }

  walk(lines: Line[], start: Open[], at: At): Open[] {
    let open = start;
    for (let i = 0; i < lines.length; i++) {
      const line = lines[i]!;
      const inner = under(lines, i);
      const loop = /^(for .*):$/.exec(line.text);
      const asks = /^if (.*):$/.exec(line.text);
      if (loop) {
        const exits: Open[] = [];
        if (this.draws(inner)) open = [...this.walk(inner, open, { ...at, box: this.box("loop", loop[1]!, line.no, at, this.said(line)), exits }), ...exits];
      } else if (asks) {
        const other = lines[i + 1 + inner.length];
        const no = other?.text === "else:" ? under(lines, i + 1 + inner.length) : [];
        if (this.draws([...inner, ...no])) {
          const from = this.place("if", open, at, { label: asks[1], caption: this.said(line), line: line.no });
          open = [...this.walk(inner, [{ from, label: "yes" }], at), ...this.walk(no, [{ from, label: "no" }], at)];
        }
        i += no.length > 0 ? no.length + 1 : 0;
      } else {
        open = this.one(line, open, at);
        continue;
      }
      i += inner.length;
    }
    return open;
  }

  read(): FlowGraph {
    const state = this.lines.find((l) => /run\.state\b/.test(l.text));
    if (state) {
      this.nodes.push({ id: "op:0", role: "input", kind: "state", title: "Last run's state", detail: [], line: state.no, end_line: state.no });
      this.words["op:0"] = { name: "Reads what the last run saved", on: "Memory of this automation" };
    }
    const entries = ["main", "form_spec", "form_submit"].flatMap((name) => this.fns.get(name) ?? []);
    entries.forEach((fn) => {
      const start = this.place("start", [], { stack: [] }, { label: fn.signature });
      this.place("end", this.walk(fn.body, [{ from: start }], { stack: [fn.name] }), { stack: [] });
    });
    const reads = this.nodes.filter((n) => n.role === "reads");
    return {
      ok: true,
      findings: [],
      nodes: this.nodes,
      edges: this.nodes.filter((n) => n.role !== "reads" && n.role !== "input" && reads.length > 0).map((n) => ({ from: reads.filter((r) => r.line < n.line).pop()?.id ?? reads[0]!.id, to: n.id, kind: "data", via: n.kind === "export" && this.fns.has("net") ? ["net"] : [] })),
      params: [...new Set(this.lines.flatMap((l) => [...l.text.matchAll(/run\.params(?:\.get\(|\[)"(\w+)"/g)].map((m) => m[1]!)))].map((name) => ({ name, line: this.lines.find((l) => l.text.includes(`"${name}"`))?.no, reaches: reads.slice(0, 1).map((r) => r.id), decides: false })),
      lines: this.lines.length,
      truncated: false,
      structure: { nodes: this.places, edges: this.links, boxes: this.boxes, functions: [...this.fns.values()].map((f) => ({ name: f.name, line: f.line, end_line: f.end })), truncated: false },
    };
  }
}

const WHILE = /^\s+while /;

export interface MockGraph extends FlowGraph {
  step_names: Record<string, StepWords>;
}

export function graphOf(source: string): MockGraph {
  const wrong = source.split("\n").findIndex((l) => WHILE.test(l));
  if (wrong >= 0) return { ok: false, nodes: [], edges: [], findings: [{ line: wrong + 1, message: "“while” is not allowed.", hint: "Use “for” with a limit.", severity: "error" }], step_names: {} };
  const reader = new Reader(source);
  return { ...reader.read(), step_names: reader.words };
}

const PLAIN = /^(?!.*test_)def (\w+)\((.*)\):/gm;

/** What a library offers, and the line that loads it. */
export function libraryOf(source: string, name: string, version: number): NonNullable<FlowGraph["library"]> {
  const lines = source.split("\n");
  const functions = [...source.matchAll(PLAIN)].map((m) => {
    const line = lines.findIndex((l) => l.startsWith(`def ${m[1]}(`)) + 1;
    return { name: m[1]!, params: m[2]!, doc: /"""(.*?)"""/.exec(lines[line] ?? "")?.[1], line };
  });
  return { functions, load: `load("lib:${name}@${version}", ${functions.map((f) => `"${f.name}"`).join(", ")})` };
}

const same = (a: FlowStep, b: FlowStep) => a.kind === b.kind && a.title === b.title && (a.subtitle ?? "") === (b.subtitle ?? "");

/** The steps of `next`, marked with what is different from `was`. */
export function comparedGraph(was: MockGraph, next: MockGraph, before: string, after: string): MockGraph {
  const text = (source: string, n: FlowStep) => source.split("\n")[n.line - 1]?.trim();
  const words = { ...next.step_names };
  const nodes = next.nodes.map((n) => {
    const old = was.nodes.find((o) => same(o, n));
    if (!old) return { ...n, change: "added" };
    return text(before, old) === text(after, n) ? n : { ...n, change: "changed", was: { title: old.title, subtitle: old.subtitle, purpose: old.purpose, detail: [] } };
  });
  const gone = was.nodes.filter((o) => !next.nodes.some((n) => same(o, n))).map((o) => ({ ...o, id: `was:${o.id}`, change: "removed" }));
  gone.forEach((o) => { words[o.id] = was.step_names[o.id.slice(4)]!; });
  return { ...next, nodes: [...nodes, ...gone], step_names: words };
}
