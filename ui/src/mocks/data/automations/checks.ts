import type { Checked, Refusal, TestResults, Tried } from "@/api/automations/code";
import { sourceOf } from "./code";
import type { MockAutomation } from "./store";

// What the mock server says of code: read from the text, so that a mistake that
// is typed is found. A comment "# mock: ..." brings in what cannot be typed.

export const asks = (source: string, word: string) => source.includes(`# mock: ${word}`);
const rowOf = (source: string, find: RegExp) => source.split("\n").findIndex((l) => find.test(l)) + 1;

const MOST = 256 * 1024;
const KINDS: [string, string][] = [
  ["The name “rwos” is not defined.", "Did you mean “rows”?"],
  ["“result” is set but never used.", "Delete it, or use it."],
  ["This function has no description.", "Write one sentence in three quotes below the “def” line."],
  ["The query is put together from values.", "Write :name in the query and give the value in params."],
];

export function testsIn(source: string) {
  const lines = source.split("\n");
  return lines.flatMap((l, i) => {
    const name = /^def (test_\w+)/.exec(l)?.[1];
    return name ? [{ name, line: i + 1, text: /"""(.*?)"""/.exec(lines[i + 1] ?? "")?.[1] }] : [];
  });
}

function mistakes(source: string): NonNullable<Refusal["items"]> {
  if (asks(source, "40 mistakes")) return Array.from({ length: 40 }, (_, i) => ({ line: 3 + i * 2, text: KINDS[i % 4]![0], hint: KINDS[i % 4]![1] }));
  const line = rowOf(source.replace(/ *#.*$/gm, ""), /^\s*(def|if|for) .*[^:,([{]\s*$/);
  return line ? [{ line, text: "A colon is missing at the end of this line.", hint: "Write “:” at the end of the line." }] : [];
}

export function refusalsFor(source: string): Refusal[] {
  if (!source.trim()) return [{ why: "no_code", title: "It cannot be saved: there is no code", text: "Write the code first, or discard your changes to get the saved code back." }];
  if (source.length > MOST) return [{ why: "too_long", title: "It cannot be saved: the code is too long", text: "The most is 256 KB. Move functions to a library." }];
  const found = mistakes(source);
  if (found.length > 0) return [{ why: "mistakes", title: `It cannot be saved: ${found.length} mistake${found.length > 1 ? "s" : ""}`, items: found }];
  const tests = testsIn(source);
  if (tests.length === 0) return [{ why: "no_tests", title: "It cannot be saved: there are no tests", text: "At least one test is needed. A test runs the code with the recorded answers of an earlier run and compares the result.\n1. Press “Try…”. The try is recorded.\n2. Copy the lines for a test from the result.\n3. Paste them at the end of the code and write what the result must be." }];
  const results = resultsOf(source, 0);
  const bad = results.tests?.filter((t) => !t.passed) ?? [];
  if (bad.length > 0) return [{ why: "tests_failed", title: `It cannot be saved: ${bad.length} of ${tests.length} tests failed`, text: "Correct the code. If the new result is right, correct the test.", items: bad.map((t) => ({ line: t.line, name: t.name, text: t.failure })) }];
  if (results.percent < results.needed) return [{ why: "too_little_tested", title: "It cannot be saved: too little is tested", text: "The tests reach 71% of the code. At least 80% is needed. No test reaches these lines:", items: results.untested?.map((u) => ({ line: u.from, to_line: u.to, text: u.code })) }];
  if (asks(source, "result not tested")) return [{ why: "result_not_tested", title: "It cannot be saved: a result is not tested", text: "No test looks at the column “store” of the file “weekly-sales”. Add a line to a test that compares a whole row:\nassert.eq(testing.outputs().exports[0].rows[0], {\"store\": \"North\", \"sales\": 48210})" }];
  return [];
}

const plain = (source: string) => source.split("\n").filter((l) => !/^\s*(#|$)/.test(l)).join("\n").replace(/^def test_[\s\S]*?(?=^def (?!test_)|(?![\s\S]))/gm, "");

/** What new code does differently: only for code that a run would notice. */
export const differencesFor = (a: MockAutomation, source: string): Checked["differences"] =>
  a.library || plain(source).trim() === plain(sourceOf(a)).trim()
    ? undefined
    : [
        { run: "dpx_1", kind: "write", subject: "weekly-sales.csv", detail: "writes 209 rows to “weekly-sales”, where the saved version wrote 212" },
        { run: "dpx_1", kind: "result", subject: "platform.result", detail: 'returns {"stores": 209} from platform.result, where the saved version returned {"stores": 212}' },
      ];

const named = (source: string, find: RegExp) => [...new Set([...source.matchAll(find)].map((m) => m[1]!))];

export function checkedOf(a: MockAutomation, source: string): Checked {
  const refusals = refusalsFor(source);
  return {
    ok: refusals.length === 0,
    refusals,
    library: a.library,
    differences: refusals.length === 0 ? differencesFor(a, source) : undefined,
    connections: named(source, /connection["=: ]+"?([a-z][\w-]*)"/g),
    destinations: /platform\.export/.test(source) ? ["Assets"] : [],
    libraries: [...source.matchAll(/load\("lib:([^@"]+)@(\d+)"/g)].map((m) => ({ name: m[1]!, version: Number(m[2]) })),
    tests: { passed: testsIn(source).length, failed: 0, coverage: { percent: 94 } },
  };
}

export function resultsOf(source: string, version: number, saved_at?: string): TestResults {
  const fails = asks(source, "test fails");
  const little = asks(source, "too little");
  const tests = testsIn(source).map((t, i) => ({ ...t, passed: !(fails && i === 0), ...(fails && i === 0 && { line: t.line + 2, failure: 'Expected {"store": "North", "sales": 48210}, but it was {"store": "North", "sales": 46920}. The first difference is in “sales”.' }) }));
  const failed = tests.filter((t) => !t.passed).length;
  const stop = rowOf(source, /^ {4,}fail\(/);
  const untested = stop > 0 ? [{ from: stop, to: stop, code: source.split("\n")[stop - 1]!.trim() }] : [];
  return { version, saved_at, kept: true, tests, passed: tests.length - failed, failed, percent: little ? 71 : untested.length ? 94 : 100, needed: 80, untested, untested_lines: untested.length };
}

const WORK = [["main", 180], ["net", 2968], ["pick", 1484], ["week_of", 46], ["save", 640], ["early", 12]] as const;

/** What a try did. Without writing it stops before the first statement that changes data. */
export function triedOf(source: string, writes: boolean): Tried {
  const stop = rowOf(source, /platform\.(execute|call)\(/);
  const common = {
    log: asks(source, "prints") ? "Stores in the report: 212\n".repeat(60) : undefined,
    metrics: { duration_ms: 1200, queries: /platform\.query/.test(source) ? 1 : 0, exports: 1, steps: 4678 },
    steps_by_function: WORK.filter(([name]) => new RegExp(`\\b${name}\\(`).test(source)).map(([name, steps]) => ({ function: name, line: 1, calls: 1, steps })),
    recording: "dpx_4c81e7aa",
  };
  if (asks(source, "run fails")) return { ...common, status: "failed", error: `automation.star:${rowOf(source, /run\.params|values/)}:9: the column “region” is not in the result of the query`, outputs: [] };
  if (stop > 0 && !writes) return { ...common, status: "failed", metrics: { ...common.metrics, duration_ms: 400 }, error: `automation.star:${stop}:5: a try does not write`, refused_write: { call: "platform.execute", tool: "trino_execute" }, outputs: [] };
  const name = /export\(name="([^"]+)"/.exec(source)?.[1];
  return {
    ...common,
    status: "succeeded",
    outputs: name ? [{ name, format: "csv", row_count: 212, bytes: 9626, written: writes }] : [],
    state: /save_state/.test(source) ? { since: "2026-12-24T07:00:00Z" } : undefined,
    ...(writes && stop > 0 && { writes: [{ call: "platform.execute", tool: "trino_execute", count: 212 }], writes_total: 212 }),
  };
}
