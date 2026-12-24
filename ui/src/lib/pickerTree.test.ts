import { describe, expect, it } from "vitest";

import { foundIn, openAtFirst, pathText, type TreeChoice } from "./pickerTree";

const items: TreeChoice[] = [
  { id: "a", title: "Storefront", in: "" },
  { id: "b", title: "Customer Portal", in: "a" },
  { id: "c", title: "Short links", in: "b" },
];

describe("choices that stand under others", () => {
  it("says where one stands", () => {
    expect(pathText(items, "c")).toBe("Storefront / Customer Portal");
    expect(pathText(items, "a")).toBe("");
  });

  it("finds one by its own name and by the names above it", () => {
    expect(foundIn(items, "links").shown.map((x) => x.id)).toEqual(["c"]);
    expect(foundIn(items, "store links").shown.map((x) => x.id)).toEqual(["c"]);
    expect(foundIn(items, "robots")).toEqual({ shown: [], total: 0 });
  });

  it("shows 50 and counts the rest", () => {
    const many = Array.from({ length: 60 }, (_x, i) => ({ id: `${i}`, title: `Store ${i}`, in: "" }));
    const { shown, total } = foundIn(many, "store");
    expect([shown.length, total]).toEqual([50, 60]);
  });

  it("opens a long list only as far as what is chosen", () => {
    const long = [...items, ...Array.from({ length: 20 }, (_x, i) => ({ id: `n${i}`, title: `N ${i}`, in: "" }))];
    expect([...openAtFirst(long, new Set(["c"]))].join()).toBe("a,b");
    expect(openAtFirst(items, new Set()).size).toBe(3);
  });
});
