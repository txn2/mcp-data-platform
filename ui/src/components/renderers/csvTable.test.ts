import { describe, expect, it } from "vitest";
import { extraOf } from "@/lib/fileRows";
import { csvLines, csvTable, headerLine, titleNote } from "./csvTable";

const read = (text: string) => csvLines(text, ",");

describe("the table of a CSV file", () => {
  it("finds the header under titles of one value each", () => {
    const lines = read("Weekly sales\nWeek of December 14\nStore,Sales\n101,5\n");
    expect(headerLine(lines)).toBe(3);
    const table = csvTable(lines, 3);
    expect(table.columns).toEqual(["Store", "Sales"]);
    expect(table.rows).toEqual([{ Store: "101", Sales: "5" }]);
    expect(titleNote(table.titles, 3)).toBe("The first 2 rows are titles: “Weekly sales” and “Week of December 14”. The column names are in row 3.");
  });

  it("takes the first line of a file with one column", () => {
    expect(headerLine(read("Store\n101\n102\n"))).toBe(1);
  });

  it("names the columns by letter when no line does, and keeps every line", () => {
    const table = csvTable(read("1,2\n3,4,5\n"), null);
    expect(table.columns).toEqual(["Column A", "Column B", "Column C"]);
    expect(table.rows).toHaveLength(2);
    expect(table.uneven).toBe("");
  });

  it("keeps a missing value apart from an empty one, and the values past the last column", () => {
    const table = csvTable(read("a,b\n1\n2,\n3,4,5\n"), 1);
    expect("b" in table.rows[0]!).toBe(false);
    expect(table.rows[1]).toEqual({ a: "2", b: "" });
    expect(extraOf(table.rows[2]!)).toEqual(["5"]);
    expect(table.uneven).toBe("Row 1 has too few values and row 3 has one too many. The extra value is shown when you open the row.");
  });

  it("tells apart columns of one name, and names an empty one by its letter", () => {
    expect(csvTable(read("Total,,Total\n1,2,3\n"), 1).columns).toEqual(["Total", "Column B", "Total (C)"]);
  });

  it("keeps a code that starts with a zero", () => {
    expect(csvTable(read("Region\n007\n"), 1).rows[0]).toEqual({ Region: "007" });
  });
});
