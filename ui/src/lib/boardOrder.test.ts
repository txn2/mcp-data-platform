import { describe, expect, it } from "vitest";

import { countAt, inside, isThere, keyPlace, placeOf, put, stepsOf, type Placed } from "./boardOrder";

const CARDS: Placed[] = [
  { id: "a", in: "todo" }, { id: "x", in: "done" }, { id: "b", in: "todo" }, { id: "c", in: "todo" }, { id: "y", in: "done" },
];
const order = (items: Placed[], where: string) => inside(items, where).map((x) => x.id).join("");

describe("putting something somewhere else", () => {
  it.each([
    ["a", { in: "todo" }, "bca", "xy"],
    ["c", { in: "todo", before: "a" }, "cab", "xy"],
    ["a", { in: "done", before: "y" }, "bc", "xay"],
    ["a", { in: "done" }, "bc", "xya"],
    // The one it was to stand before has left the column since.
    ["a", { in: "done", before: "b" }, "bc", "xya"],
  ])("%s to %o", (id, to, todo, done) => {
    const after = put(CARDS, id, to);
    expect([order(after, "todo"), order(after, "done")]).toEqual([todo, done]);
    expect(after).toHaveLength(CARDS.length);
  });

  it("fills an empty column, and leaves a list alone that no longer has it", () => {
    expect(order(put(CARDS, "a", { in: "new" }), "new")).toBe("a");
    expect(put(CARDS, "gone", { in: "todo" })).toBe(CARDS);
  });

  it("goes back to where it was", () => {
    for (const { id } of CARDS) expect(put(put(CARDS, id, { in: "new" }), id, placeOf(CARDS, id)).map((x) => x.id).sort()).toEqual(["a", "b", "c", "x", "y"]);
    expect(order(put(put(CARDS, "a", { in: "done" }), "a", placeOf(CARDS, "a")), "todo")).toBe("abc");
  });

  it("knows when nothing would change", () => {
    expect(isThere(CARDS, "b", { in: "todo", before: "c" })).toBe(true);
    expect(isThere(CARDS, "b", { in: "todo", before: "b" })).toBe(true);
    expect(isThere(CARDS, "c", { in: "todo" })).toBe(true);
    expect(isThere(CARDS, "b", { in: "todo" })).toBe(false);
    expect(isThere(CARDS, "c", { in: "done" })).toBe(false);
  });
});

describe("the steps in a menu and with the keys", () => {
  const after = (id: string, step: keyof ReturnType<typeof stepsOf>) => order(put(CARDS, id, stepsOf(CARDS, id)[step]!), "todo");
  it("goes one up, one down, first and last", () => {
    expect([after("b", "up"), after("b", "down"), after("c", "top"), after("a", "end"), after("a", "down")]).toEqual(["bac", "acb", "cab", "bca", "bac"]);
  });
  it("leaves out what leads nowhere", () => {
    expect(Object.keys(stepsOf(CARDS, "a"))).toEqual(["down", "end"]);
    expect(Object.keys(stepsOf(CARDS, "c"))).toEqual(["top", "up"]);
  });
  it("goes to the next column at the same height, and nowhere past the last", () => {
    const columns = ["todo", "done"];
    expect(keyPlace(CARDS, columns, "b", "ArrowRight")).toEqual({ in: "done", before: "y" });
    expect(keyPlace(CARDS, columns, "c", "ArrowRight")).toEqual({ in: "done", before: undefined });
    expect(keyPlace(CARDS, columns, "x", "ArrowRight")).toBeUndefined();
    expect(keyPlace(CARDS, columns, "a", "ArrowLeft")).toBeUndefined();
    expect(keyPlace(CARDS, columns, "a", "ArrowUp")).toBeUndefined();
    expect(keyPlace(CARDS, columns, "a", "Enter")).toBeUndefined();
  });
  it("counts where it stands", () => expect(countAt(CARDS, "c")).toBe("3 of 3"));
});
