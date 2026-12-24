import { describe, expect, it } from "vitest";
import { columnKind, findRows, listed, nextOrder, numberIn, placesOfWords, putInOrder, rowText, shownText, unevenRows, type Row } from "./fileRows";

const rows = (name: string, ...values: unknown[]): Row[] => values.map((v) => ({ [name]: v }));
const AMOUNT = { numeric: true, grouped: true };

describe("what a column holds", () => {
  it("writes an amount with commas and a year, an identifier or a code without", () => {
    expect(columnKind("Sales", rows("Sales", "41200", "912"))).toEqual(AMOUNT);
    expect(columnKind("opened", rows("opened", "1999", "2024"))).toEqual({ numeric: true, grouped: false });
    expect(columnKind("store_id", rows("store_id", "10452"))).toEqual({ numeric: true, grouped: false });
    expect(columnKind("storeId", rows("storeId", 10452))).toEqual({ numeric: true, grouped: false });
  });

  it("leaves a code that starts with a zero as it is", () => {
    expect(numberIn("007")).toBeNull();
    expect(columnKind("Region", rows("Region", "007", "12"))).toEqual({ numeric: false, grouped: false });
  });

  it("ignores empty values, and is not numeric when there is nothing else", () => {
    expect(columnKind("Sales", rows("Sales", "", null, "5")).numeric).toBe(true);
    expect(columnKind("Sales", rows("Sales", "", null)).numeric).toBe(false);
  });

  it("reads an amount as a workbook writes it", () => {
    expect([numberIn("$1,200.00"), numberIn("(45)"), numberIn("12%"), numberIn("Store 4")]).toEqual([1200, -45, 12, null]);
  });
});

describe("how a value is written", () => {
  it("keeps the digits after the point", () => {
    expect(shownText("41200.50", AMOUNT)).toBe("41,200.50");
    expect(shownText(-1234567, AMOUNT)).toBe("-1,234,567");
    expect(shownText(12345678901234567890n, AMOUNT)).toBe("12,345,678,901,234,567,890");
    expect(shownText("$1,200.00", AMOUNT)).toBe("$1,200.00");
  });
});

describe("finding rows", () => {
  const data = [{ Store: "Store 105", Sales: "45108" }, { Store: "Store 106", Sales: "46085" }];
  const kinds = [{ numeric: false, grouped: false }, AMOUNT];
  const find = (q: string) => findRows(data, q, (r) => rowText(r, ["Store", "Sales"], kinds)).length;

  it("needs every word, in any column and any order", () => {
    expect(find("store")).toBe(2);
    expect(find("45108 STORE")).toBe(1);
    expect(find("105 46085")).toBe(0);
    expect(find("  ")).toBe(2);
  });

  it("finds a number as it is stored and as it is shown", () => {
    expect(find("45108")).toBe(1);
    expect(find("45,108")).toBe(1);
  });

  it("marks each place once", () => {
    expect(placesOfWords("Store stores", "store stores")).toEqual([{ from: 0, to: 5 }, { from: 6, to: 12 }]);
  });
});

describe("the order of rows", () => {
  it("goes up, down, and back to the order of the file", () => {
    const up = nextOrder(null, "a");
    const down = nextOrder(up, "a");
    expect([up, down, nextOrder(down, "a")]).toEqual([{ column: "a", down: false }, { column: "a", down: true }, null]);
    expect(nextOrder(down, "b")).toEqual({ column: "b", down: false });
  });

  it("orders text that holds numbers by size, with empty values last both ways", () => {
    const data = rows("n", "9", "", "10", "-2");
    const read = (down: boolean) => putInOrder(data, { column: "n", down }, true, (r) => r).map((r) => r.n);
    expect(read(false)).toEqual(["-2", "9", "10", ""]);
    expect(read(true)).toEqual(["10", "9", "-2", ""]);
  });
});

describe("rows that do not have every value", () => {
  it("names them", () => {
    expect(unevenRows([5], [{ row: 9, extra: 1 }])).toBe("Row 5 has too few values and row 9 has one too many. The extra value is shown when you open the row.");
    expect(unevenRows([5, 7], [])).toBe("Rows 5 and 7 have too few values.");
    expect(unevenRows([], [{ row: 2, extra: 3 }])).toBe("Row 2 has too many values. The extra values are shown when you open the row.");
    expect(unevenRows([1, 2, 3, 4], [])).toBe("4 rows have too few values.");
    expect(unevenRows([], [])).toBe("");
    expect(listed(["a", "b", "c"])).toBe("a, b and c");
  });
});
