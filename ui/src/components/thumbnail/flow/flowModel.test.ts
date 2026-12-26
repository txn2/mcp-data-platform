import { describe, expect, it } from "vitest";
import {
  CARD_WIDTH,
  FONT_MONO,
  cardHeight,
  cardText,
  fitText,
  purposeShort,
  roundedPath,
  textWidth,
} from "./flowModel";
import { node, sampleGraph } from "./testGraph";

describe("flowModel: what a card says", () => {
  it("drops the script-name prefix authors put on a purpose", () => {
    expect(purposeShort("Daily load: look up each account.")).toBe("look up each account.");
    expect(purposeShort("No prefix here.")).toBe("No prefix here.");
    expect(purposeShort(undefined)).toBe("");
    const long = `${"x".repeat(60)}: the rest`;
    expect(purposeShort(long)).toBe(long);
  });

  it("puts the purpose, the operation, the tables and the chips on the card", () => {
    const g = sampleGraph();
    const api = cardText(g.nodes[2]!);
    expect(api.lines.map((l) => l.text)).toEqual(["look up each account.", "GET /v1/accounts"]);
    expect(api.lines[1]!.mono).toBe(true);
    expect(api.chips).toEqual(["fetch()", "↻ d in days"]);

    const q = cardText(node({ id: "q", detail: ["a", "b", "c", "d", "e"] }));
    expect(q.lines.map((l) => l.text)).toEqual(["a", "b", "c", "d"]);
    expect(q.chips).toEqual([]);

    const state = cardText(g.nodes[0]!);
    expect(state.lines[0]).toMatchObject({ mono: false, muted: true });
  });

  it("sizes a card to what it says", () => {
    const plain = cardHeight(node({ id: "a" }));
    expect(cardHeight(node({ id: "b", detail: ["t"] }))).toBe(plain + 17);
    expect(cardHeight(node({ id: "c", wrapper: "w" }))).toBe(plain + 24);
  });

  it("cuts a line to the width it is drawn in", () => {
    const text = "hive.sales.a_table_name_long_enough_to_need_cutting_at_the_card_edge";
    const cut = fitText(text, CARD_WIDTH - 28, FONT_MONO);
    expect(cut.endsWith("…")).toBe(true);
    expect(textWidth(cut, FONT_MONO)).toBeLessThanOrEqual(CARD_WIDTH - 28);
    expect(fitText("short", 200, FONT_MONO)).toBe("short");
  });
});

describe("flowModel: routes", () => {
  it("rounds the corners of an orthogonal route", () => {
    expect(roundedPath([])).toBe("");
    expect(roundedPath([{ x: 0, y: 0 }, { x: 10, y: 0 }])).toBe("M0,0 L10,0");
    expect(
      roundedPath([
        { x: 0, y: 0 },
        { x: 40, y: 0 },
        { x: 40, y: 40 },
      ]),
    ).toBe("M0,0 L32,0 Q40,0 40,8 L40,40");
  });
});
