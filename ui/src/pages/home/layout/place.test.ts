import { describe, expect, it } from "vitest";

import { columnAtEnd, dragged, GAP, nudged, place, widthAt, type Placeable } from "./place";

const w = (id: string, column: number, width: 2 | 3 | 4 | 6): Placeable => ({ id, column, width });
const HOME = [w("a", 0, 4), w("b", 4, 2), w("c", 4, 2), w("d", 0, 4), w("e", 0, 3), w("f", 3, 3)];
const HEIGHTS: Record<string, number> = { a: 300, b: 380, c: 120, d: 200, e: 90, f: 40 };
const high = (id: string) => HEIGHTS[id]!;
const order = (items: Placeable[]) => items.map((it) => `${it.id}${it.column}`).join(" ");

/** The pairs of widgets that cover each other. */
function overlaps(items: Placeable[], width: number) {
  const { at } = place(items, width, high);
  const boxes = items.map((it) => ({ id: it.id, ...at[it.id]! }));
  return boxes.flatMap((p, i) => boxes.slice(i + 1).filter((q) => p.x < q.x + q.w - 0.01 && q.x < p.x + p.w - 0.01 && p.y < q.y + q.h && q.y < p.y + p.h).map((q) => p.id + q.id));
}

describe("place", () => {
  it.each([358, 640, 736, 999, 1000, 1308, 1760])("covers nothing and stays within %i pixels, in any order", (width) => {
    for (let turn = 0; turn < HOME.length; turn++) {
      const items = [...HOME.slice(turn), ...HOME.slice(0, turn)];
      expect(overlaps(items, width)).toEqual([]);
      for (const s of Object.values(place(items, width, high).at)) expect(s.x + s.w).toBeLessThanOrEqual(width + 0.01);
    }
  });

  it("puts each widget in its column, as high as the ones before it allow", () => {
    const { at, height } = place(HOME, 1308, high);
    expect(at.b!.y).toBe(0);
    expect(at.c!.y).toBe(380 + GAP);
    expect(at.d!.y).toBe(300 + GAP);
    expect(at.f!.y).toBe(Math.max(at.c!.y + 120, at.d!.y + 200) + GAP);
    expect(height).toBe(at.e!.y + 90);
  });

  it("has one column on a phone, in the order of the list", () => {
    const { at, columns } = place(HOME, 358, high);
    expect(columns).toBe(1);
    const tops = HOME.map((it) => at[it.id]!.y);
    expect(tops).toEqual([...tops].sort((a, b) => a - b));
    expect(place([], 358, high).height).toBe(0);
  });
});

describe("dragged", () => {
  it("puts a widget from the right column first at the top left", () => {
    expect(order(dragged(HOME, "c", { x: 4, y: 6 }, 1308, high))).toBe("c0 a0 b4 d0 e0 f3");
  });

  it("changes nothing while a widget is where it was", () => {
    const { x, y } = place(HOME, 1308, high).at.d!;
    expect(order(dragged(HOME, "d", { x: x + 3, y: y - 3 }, 1308, high))).toBe(order(HOME));
  });

  it("keeps a widget within the page, and its column where there is only one", () => {
    expect(dragged(HOME, "a", { x: 5000, y: 0 }, 1308, high)[0]!.column).toBe(2);
    expect(dragged(HOME, "b", { x: 200, y: 0 }, 358, high).find((it) => it.id === "b")!.column).toBe(4);
  });
});

describe("nudged", () => {
  it("moves by one column, and not past the edge", () => {
    expect(nudged(HOME, "e", "ArrowRight", 1308, high).find((it) => it.id === "e")!.column).toBe(1);
    expect(nudged(HOME, "b", "ArrowRight", 1308, high)).toBe(HOME);
    expect(nudged(HOME, "b", "ArrowLeft", 736, high)).toBe(HOME);
  });

  it("moves up and down to the next place that is another one", () => {
    const up = nudged(HOME, "c", "ArrowUp", 1308, high);
    expect(place(up, 1308, high).at.c!.y).toBe(0);
    expect(nudged(up, "c", "ArrowUp", 1308, high)).toBe(up);
    const down = nudged(HOME, "a", "ArrowDown", 1308, high);
    expect(place(down, 1308, high).at.a!.y).toBeGreaterThan(0);
  });
});

it("reads the width from where the edge is", () => {
  expect([300, 640, 700, 900, 1300].map((edge) => widthAt(edge, 1308))).toEqual([2, 3, 3, 4, 6]);
  expect([200, 600].map((edge) => widthAt(edge, 736))).toEqual([2, 4]);
});

it("adds a widget where the columns end first", () => {
  expect(columnAtEnd([w("a", 0, 4), w("b", 4, 2)], 2, 1308, high)).toBe(0);
  expect(columnAtEnd([w("b", 0, 4), w("a", 4, 2)], 2, 1308, high)).toBe(4);
  expect(columnAtEnd([], 6, 390, high)).toBe(0);
});
