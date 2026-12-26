import { describe, expect, it } from "vitest";

import { asCsv, asTabs } from "./csv";
import { changesData, notHere, putIn, sayLoss, splitSql, sqlProblem } from "./sql";

describe("splitSql", () => {
  it("keeps a semicolon in a text, a name, a remark or a body", () => {
    expect(splitSql("select 'a;b'; select \"c;d\"; -- e;f\nselect 1")).toEqual(["select 'a;b'", 'select "c;d"', "-- e;f\nselect 1"]);
    expect(splitSql("create function f() returns int as $x$ begin; return 1; end $x$ language plpgsql; select 2")).toHaveLength(2);
    expect(splitSql("select 'it''s; fine' /* ; */")).toHaveLength(1);
  });

  it("leaves out what is only a remark or empty", () => {
    expect(splitSql(" ;; -- nothing\n; /* and; nothing */ ")).toEqual([]);
  });
});

describe("changesData", () => {
  it.each([
    "delete from orders", "INSERT INTO a VALUES (1)", "with gone as (delete from a returning *) select * from gone", "explain analyze update a set b = 1",
    "select * into copy from orders", "create table a (b int)", "/* select */ truncate a", "call tidy()",
  ])("%s changes something", (query) => expect(changesData(query)).toBe(true));

  it.each([
    "select * from orders", "(select 1)", "with a as (select 1) select * from a", "explain delete from a", "show all", "select 'delete from a'",
    "-- delete from a\nselect 1", "table orders", "select (select max(id) from into_store)",
  ])("%s only reads", (query) => expect(changesData(query)).toBe(false));
});

describe("sayLoss", () => {
  it.each([
    ["delete from public.orders", "No WHERE: every row of orders is deleted."],
    ["update only customers c set name = 'where'", "No WHERE: every row of customers is changed."],
    ["with gone as (delete from a returning id) select * from b where id = 1", "No WHERE: every row of a is deleted."],
    ["truncate table a, public.b cascade", "Every row of a and b is deleted."],
    ["drop table if exists a, b, c", "The tables a, b and c are deleted with all their rows."],
    ["drop table a", "The table a is deleted with all its rows."],
    ["drop schema old cascade", "All tables in old are deleted."],
    ["alter table a drop column if exists b", "The column b is deleted with its values."],
  ])("%s", (query, says) => expect(sayLoss(query)).toBe(says));

  it.each(["delete from a where id = 1", "update a set b = 1 where c = 2", "insert into a values (1)", "select 1"])("%s takes nothing away at once", (query) => expect(sayLoss(query)).toBe(""));
});

describe("what is wrong with a text", () => {
  it("names what the portal does not run", () => {
    expect(notHere("begin")).toContain("Leave out BEGIN and COMMIT");
    expect(sqlProblem("select 1; copy a from stdin")).toContain("COPY cannot be used here");
    expect(sqlProblem("select 1")).toBe("");
  });

  it("limits the number of queries and the size", () => {
    expect(sqlProblem("select 1;".repeat(51))).toBe("These are 51 queries. At most 50 can run together.");
    expect(sqlProblem(`select '${"é".repeat(600_000)}'`)).toContain("more than 1 MB");
    expect(sqlProblem("-- only a remark")).toBe("Write a query.");
  });
});

it("puts a name where the cursor stood, with a space where words would run together", () => {
  expect(putIn("select from orders", "id", 7)).toBe("select id from orders");
  expect(putIn("select * from", "orders")).toBe("select * from orders");
  expect(putIn("select count(", "id")).toBe("select count(id");
  expect(putIn("", "orders")).toBe("orders");
});

describe("rows as a file", () => {
  const columns = [{ name: "name", type: "text" }, { name: "count", type: "int8" }];

  it("quotes what needs it, and keeps a spreadsheet from running a value", () => {
    const rows = [['a, "b"', 1], ["=HYPERLINK(1)", -5], [null, { a: 1 }], ["+1", "@x"]];
    expect(asCsv({ columns, rows })).toBe('name,count\r\n"a, ""b""",1\r\n\'=HYPERLINK(1),-5\r\n,"{""a"":1}"\r\n\'+1,\'@x');
  });

  it("copies with tabs, one row to a line", () => {
    expect(asTabs({ columns, rows: [["a\tb\nc", null]] })).toBe("name\tcount\na b c\t");
    expect(asTabs({ columns: null, rows: null })).toBe("");
  });
});
