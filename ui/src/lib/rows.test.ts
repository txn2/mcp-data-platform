import { describe, expect, it } from "vitest";

import { filled, hasText, isBlank, moveRow, newRow, problemsIn, setCell, type Cell, type Row, type RowColumn } from "./rows";
import { fillRow, nameAndValue, putLines, readLines, type Splitter } from "./rowsPaste";

const VARS: RowColumn[] = [
  { id: "n", label: "Name", required: true, fix: (v) => v.toUpperCase().replace(/[\s-]+/g, "_"), check: (v) => (/^[A-Z][A-Z0-9_]*$/.test(v) ? "" : "Use capitals.") },
  { id: "v", label: "Value" },
];
const ENVS: RowColumn[] = [VARS[0]!, { id: "v", label: "Everywhere" }, { id: "s", label: "Staging" }, { id: "p", label: "Live" }];
const ASKS: RowColumn[] = [
  { id: "n", label: "Question", required: true, max: 10 },
  { id: "t", label: "Answer is", type: "list", options: [{ value: "text", label: "Text" }, { value: "date", label: "A date" }] },
  { id: "q", label: "Required", type: "check" },
];
const rowsOf = (columns: RowColumn[], ...values: Cell[][]) => values.map((v) => newRow(columns, v));
const values = (columns: RowColumn[], rows: Row[]) => rows.map((r) => columns.map((c) => r.cells[c.id]).join("|"));

describe("a list a person writes", () => {
  it("starts a row with the first choice and nothing typed", () => {
    const row = newRow(ASKS);
    expect(row.cells).toEqual({ n: "", t: "text", q: false });
    expect(isBlank(ASKS, row)).toBe(true);
    expect(newRow(ASKS).id).not.toBe(row.id);
  });

  it("leaves out empty rows, and finds nothing wrong with them", () => {
    const rows = rowsOf(VARS, ["A", "1"], ["", " "], ["", "2"]);
    expect(filled(VARS, rows)).toHaveLength(2);
    expect(problemsIn(VARS, rows, "n")).toEqual([{}, {}, { n: "Type the name, or remove the row." }]);
  });

  it("marks both of two that are the same, each with the number of the other", () => {
    const found = problemsIn(VARS, rowsOf(VARS, ["A", "1"], ["B", ""], ["A", "2"], ["A", "3"]), "n");
    expect(found.map((f) => f["n"]?.slice(0, 5))).toEqual(["Row 3", undefined, "Row 1", "Row 1"]);
    expect(problemsIn(VARS, rowsOf(VARS, ["A", "1"], ["A", "2"]))).toEqual([{}, {}]);
  });

  it("says what is wrong with a value before that it is there twice", () => {
    const found = problemsIn(ASKS, rowsOf(ASKS, ["x".repeat(13)], ["X".repeat(13)]), "n");
    expect(found[0]).toEqual({ n: "Up to 10 characters. Take out 3." });
    expect(problemsIn(VARS, rowsOf(VARS, ["2nd"]), "n")).toEqual([{ n: "Use capitals." }]);
  });

  it("moves a row, changes a cell and finds text in any column", () => {
    const rows = rowsOf(VARS, ["A", "north"], ["B", "south"]);
    expect(values(VARS, moveRow(rows, rows[1]!.id, -1))).toEqual(["B|south", "A|north"]);
    expect(moveRow(rows, rows[1]!.id, 1)).toBe(rows);
    expect(values(VARS, setCell(rows, rows[0]!.id, "v", "x"))).toEqual(["A|x", "B|south"]);
    expect(rows.map((r) => hasText(VARS, r, " NORTH "))).toEqual([true, false]);
  });
});

const states = (columns: RowColumn[], rows: Row[], text: string, split?: Splitter) =>
  readLines(columns, rows, text, split).map((l) => `${l.state}: ${l.row ? values(columns, [l.row])[0] : l.why}`);

describe("pasted lines", () => {
  const rows = rowsOf(VARS, ["STORE_REGION", "north"], ["OPEN_HOURS", "8"]);

  it("says what is new, what changes and what is left out", () => {
    expect(states(VARS, rows, 'STORE_REGION=south\nexport OPEN_HOURS="8"\n# a note\n\nstore type: flagship\nURL=https://a.example/?b=c\nnot a line\n2nd=x', nameAndValue)).toEqual([
      "change: STORE_REGION|south", "same: OPEN_HOURS|8", "new: STORE_TYPE|flagship", "new: URL|https://a.example/?b=c", "no: Not a name and a value", "no: Use capitals.",
    ]);
  });

  it("counts the last of two lines with one name", () => {
    expect(states(VARS, [], "a=1\nA=2", nameAndValue)).toEqual(["no: It comes again further down, and that one counts", "new: A|2"]);
  });

  it("takes one value on each line when there is nothing to split", () => {
    expect(states(ASKS, rowsOf(ASKS, ["Which?", "date", true]), "which?\nWho?")).toEqual(["same: which?|text|false", "new: Who?|text|false"]);
  });

  it("goes in, and comes out again without undoing what was done since", () => {
    const lines = readLines(VARS, rows, "STORE_REGION=south\nOPEN_HOURS=9\nNEW=1", nameAndValue);
    const put = putLines(rows, lines);
    expect(values(VARS, put.rows)).toEqual(["STORE_REGION|south", "OPEN_HOURS|9", "NEW|1"]);
    const since = setCell([...put.rows, newRow(VARS, ["LATER", "2"])], rows[0]!.id, "v", "west");
    expect(values(VARS, put.undo(since))).toEqual(["STORE_REGION|west", "OPEN_HOURS|8", "LATER|2"]);
  });
});

describe("cells from a spreadsheet", () => {
  const rows = rowsOf(ENVS, ["A", "1", "2", "3"]);

  it("reads them in the order of the table when there are no headings", () => {
    expect(states(ENVS, rows, "A\t1\t9\nB\t5", nameAndValue)).toEqual(["change: A|1|9|", "new: B|5||"]);
    expect(readLines(ENVS, rows, "A\t1\t9", nameAndValue)[0]!.given).toEqual(["v", "s"]);
  });

  it("follows the headings, in any order, and says what it left out", () => {
    const [head, line] = readLines(ENVS, rows, "Live\tName\tOwner\n7\tA\tme", nameAndValue);
    expect(head).toMatchObject({ state: "heading", why: "Headings. No column here is called Owner, so it is left out" });
    expect(line).toMatchObject({ state: "change", given: ["p"] });
  });

  it("knows the usual other words for a name and a value", () => {
    expect(states(ENVS, [], "Key\tDefault\nA\t1", nameAndValue)).toEqual(["heading: Headings. “Default” is read as Everywhere. “Key” is read as Name", "new: A|1||"]);
    expect(states(VARS, [], "Name\tValue\nA\t1", nameAndValue)).toEqual(["heading: Headings", "new: A|1"]);
  });

  it("does not take the first line for headings when it is data", () => {
    expect(states(VARS, [], "NAME_A\tvalue\nB\t1", nameAndValue)).toEqual(["new: NAME_A|value", "new: B|1"]);
  });

  it("refuses a line that has more cells than the table, and a sheet without names", () => {
    expect(states(VARS, [], "A\t1\t2", nameAndValue)).toEqual(["no: This line has 3 cells, and the table has 2 columns"]);
    expect(states(ENVS, [], "Staging\tLive\tOwner\tTeam\n1\t2\t3\t4", nameAndValue)[1]).toBe("no: The headings do not say which column is the name. Call it Name.");
  });

  it("fills one row from the cell they were pasted in", () => {
    const row = rows[0]!;
    expect(fillRow(ENVS, row, "s", 'x\t"y ""z"""\tw\t\n')).toEqual({ cells: { n: "A", v: "1", s: "x", p: 'y "z"' }, filled: 2, left: 1 });
    expect(fillRow(ENVS, row, "s", "x")).toBeNull();
    expect(fillRow(ASKS, newRow(ASKS), "n", "x\ty")).toBeNull();
  });
});
