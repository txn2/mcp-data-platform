import { describe, expect, it } from "vitest";

import { argsOf } from "../args";
import { tableOf, textsOf, toBlob, toCsv, wholeText } from "./answerFile";
import { readValues } from "./check";
import { draftsOf, valuesOf } from "./draft";
import { putAt } from "./SqlField";
import { labelOf, sayValues } from "./words";

const ARGS = argsOf({
  type: "object",
  required: ["order", "lines"],
  properties: {
    order: { type: "string" },
    lines: { type: "array", items: { type: "object", required: ["item"], properties: { item: { type: "string" }, count: { type: "integer", minimum: 1, maximum: 9 } } } },
    size: { type: "string", enum: ["S", "M"] },
    level: { type: "integer", enum: [1, 2] },
    price: { type: "number", minimum: 0 },
    gift: { type: "boolean" },
    codes: { type: "array", items: { type: "integer" } },
    to: { type: "object", properties: { city: { type: "string" } } },
    free: {},
    grid: { type: "array", items: { type: "array" } },
  },
});

const ALL = { order: "A1", lines: [{ item: "x", count: 2 }], size: "M", level: 2, price: 1.5, gift: false, codes: [1, 2], to: { city: "Oslo" }, free: { a: 1 }, grid: [[1]] };

describe("the form", () => {
  it("gives back the values it was filled with", () => {
    expect(valuesOf(ARGS, draftsOf(ARGS, ALL))).toEqual(ALL);
  });

  it("sends nothing that was not filled in", () => {
    expect(valuesOf(ARGS, draftsOf(ARGS, {}))).toEqual({});
    expect(valuesOf(ARGS, { ...draftsOf(ARGS, {}), order: "  ", to: { city: "" }, lines: [{ item: "" }] })).toEqual({});
  });

  it("opens one entry of a list that is needed", () => {
    expect(draftsOf(ARGS, {}).lines).toEqual([{}]);
  });
});

describe("values written as JSON", () => {
  const wrong = (value: unknown, whole = true) => readValues(ARGS, typeof value === "string" ? value : JSON.stringify(value), { whole }).problem;
  const with_ = (more: object) => wrong({ ...ALL, ...more });

  it("takes what fits", () => {
    expect(wrong(ALL)).toBe("");
    expect(wrong({}, false)).toBe("");
  });

  it.each([
    ["{", "This is not valid JSON. Look for a missing comma or quotation mark."],
    ["[]", "Write the values as one object, in { }."],
    [{}, "“order” is needed."],
    [{ ...ALL, colour: 1 }, "“colour” is not an argument of this tool."],
  ])("refuses %j", (value, says) => {
    expect(wrong(value)).toBe(says);
  });

  it("names the place and what belongs there", () => {
    expect(with_({ order: 1 })).toBe("“order” has to be text, in quotation marks.");
    expect(with_({ lines: [] })).toBe("“lines” needs at least one entry.");
    expect(with_({ lines: {} })).toBe("“lines” has to be a list, in [ ].");
    expect(with_({ lines: [{ item: "x", count: 10 }] })).toBe("“lines[0].count” has to be a whole number from 1 to 9.");
    expect(with_({ lines: [{ count: 1 }] })).toBe("“lines[0].item” is needed.");
    expect(with_({ size: "L" })).toBe("“size” can be S, M.");
    expect(with_({ price: -1 })).toBe("“price” has to be a number, at least 0.");
    expect(with_({ price: "1" })).toBe("“price” has to be a number, without quotation marks.");
    expect(with_({ gift: "yes" })).toBe("“gift” has to be true or false.");
    expect(with_({ to: "Oslo" })).toBe("“to” has to be an object, in { }.");
  });
});

describe("the answer", () => {
  const structured = { columns: [{ name: "store", type: "varchar" }, { name: "note", type: "varchar" }], rows: [{ store: "Oslo", note: '=1+1, "x"' }, { store: null, note: { a: 1 } }] };
  const answer = { outcome: "worked" as const, took_ms: 1, cut: false, structured, content: [{ type: "text" as const, text: "2 rows" }] };

  it("is a table for a query, and a file a spreadsheet reads as text", () => {
    const table = tableOf(answer)!;
    expect(table).toEqual({ columns: ["store", "note"], rows: [["Oslo", '=1+1, "x"'], [null, { a: 1 }]] });
    expect(toCsv(table)).toBe('store,note\r\nOslo,"\'=1+1, ""x"""\r\n,"{""a"":1}"');
  });

  it("reads rows that are lists too, and is no table without columns", () => {
    expect(tableOf({ ...answer, structured: { columns: ["a"], rows: [[1]] } })).toEqual({ columns: ["a"], rows: [[1]] });
    expect(tableOf({ ...answer, structured: { a: 1 } })).toBeNull();
  });

  it("leaves out the text that repeats the values", () => {
    expect(textsOf(answer)).toEqual([]);
    expect(wholeText({ ...answer, structured: undefined })).toBe("2 rows");
  });

  it("turns the bytes of a file back into a file", async () => {
    const blob = toBlob({ type: "file", data: btoa("a,b"), mime: "text/csv" });
    expect([blob.type, blob.size]).toEqual(["text/csv", 3]);
  });
});

it("says names and values in words", () => {
  expect([labelOf("timeout_seconds"), labelOf("accountId"), labelOf("sql")]).toEqual(["Timeout seconds", "Account ID", "SQL"]);
  expect(sayValues({ sql: "SELECT\n  1", dry_run: true, to: { a: 1 } })).toBe('SELECT 1, Dry run: yes, To: {"a":1}');
  expect(sayValues({})).toBe("No values");
});

it("puts a word where the cursor is, with a space on each side", () => {
  expect(putAt("SELECT FROM t", 6, 6, "store")).toEqual({ text: "SELECT store FROM t", at: 12 });
  expect(putAt("SELECT a,", 9, 9, "b")).toEqual({ text: "SELECT a,b", at: 10 });
});
