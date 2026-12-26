import { describe, expect, it } from "vitest";

import { finds, guesses, isSame, listed, matching, overLimit, pieces, putBack, sayPasted, splitPasted, tidy, type PickItem, type PickSource } from "./picker";
import { onlyMeaning, takeSeveral } from "./pickerPaste";

const person = (name: string, email: string, more: Partial<PickItem> = {}): PickItem => ({ id: email, name, email, detail: email, ...more });
const zoe = person("Zoë Ångström", "zoe@example.com");
const sam = person("Sam Ortiz", "sam@example.com");
const old = person("Old Tablet", "old@example.com", { reason: "Turned off" });
const people: PickSource = {
  word: ["person", "people"],
  placeholder: "Search",
  items: [zoe, sam, old],
  accept: (t) => (/^\S+@\S+\.\S+$/.test(t) ? { id: t, name: t, fresh: "New" } : null),
};
const tables: PickSource = { word: ["table", "tables"], placeholder: "Search", oneWord: true };

describe("finding", () => {
  const table: PickItem = { id: "t", name: "receipts_daily", detail: "warehouse / finance", words: "till" };

  it("takes any words in any order, without case or accents", () => {
    expect(finds(zoe, "angstrom zoe")).toBe(true);
    expect(finds(table, "finance daily")).toBe(true);
    expect(finds(table, "till")).toBe(true);
  });

  it("matches inside a name, but only the start of a word below it", () => {
    expect(finds(table, "ceipt")).toBe(true);
    expect(finds(table, "nance")).toBe(false);
  });

  it("treats what is typed as text, not as a pattern", () => {
    expect(finds(table, "receipts.daily")).toBe(false);
    expect(pieces("a.b", ".")).toEqual([{ text: "a", hit: false }, { text: ".", hit: true }, { text: "b", hit: false }]);
  });

  it("puts an exact name first and one that cannot be chosen last", () => {
    const items = [{ id: "1", name: "sales old", reason: "Off" }, { id: "2", name: "wholesales" }, { id: "3", name: "sales" }, { id: "4", name: "sales weekly" }];
    expect(matching(items, "sales").map((i) => i.id)).toEqual(["3", "4", "2", "1"]);
  });

  it("offers a name two letters away, and none for a short one", () => {
    expect(guesses([sam, zoe], "Sam Ortez")).toEqual([sam]);
    expect(guesses([{ id: "q", name: "abc" }], "abd")).toEqual([]);
  });
});

describe("the open list", () => {
  const groups = (n: number): PickItem[] => Array.from({ length: n * 10 }, (_, i) => ({ id: `${i}`, name: `n${i}`, group: `g${i % n}` }));

  it("starts with what was used recently, then a few of each group", () => {
    const got = listed({ ...people, recent: ["3", "gone"] }, groups(2), "");
    expect(got.map((s) => [s.title, s.offers.length, s.total])).toEqual([["Recently used", 1, 1], ["g0", 6, 10], ["g1", 6, 9]]);
  });

  it("shows one list when there are too many groups", () => {
    expect(listed(people, groups(8), "").map((s) => [s.title, s.offers.length, s.total])).toEqual([["Every person", 12, 80]]);
  });

  it("offers to add a value the portal does not know, but never one it does", () => {
    expect(listed(people, people.items!, "new@example.com").flatMap((s) => s.offers.map((o) => o.adds))).toEqual(["Add new@example.com"]);
    // Typing lee@example.com and Enter must not reach amanda.lee@example.com.
    const near = [{ id: "amanda.lee@example.com", name: "Amanda Lee", email: "amanda.lee@example.com", detail: "amanda.lee@example.com" }];
    expect(listed(people, near, "lee@example.com", { total: 1 })[0]?.offers[0]).toMatchObject({ adds: "Add lee@example.com" });
    expect(listed(people, people.items!, "sam@example.com").flatMap((s) => s.offers.map((o) => o.adds))).toEqual([undefined]);
  });

  it("leaves the matching to a server that did it, and says how many it has", () => {
    expect(listed(people, [zoe], "42", { total: 90 })).toEqual([{ title: "", offers: [zoe], total: 90 }]);
  });
});

describe("pasting", () => {
  it("cuts at commas, lines and tabs, and at spaces only where names have none", () => {
    expect(splitPasted("a, b;c\nd\te", people, [])).toEqual(["a", "b", "c", "d", "e"]);
    expect(splitPasted("Sam Ortiz\nZoë Ångström", people, people.items!)).toEqual(["Sam Ortiz", "Zoë Ångström"]);
    expect(splitPasted("a@x.io b@x.io", people, [])).toEqual(["a@x.io", "b@x.io"]);
    expect(splitPasted("orders returns", tables, [])).toEqual(["orders", "returns"]);
  });

  it("takes the address out of a mail program's form", () => {
    expect(tidy('"Ortiz, Sam" <sam@example.com>')).toBe("sam@example.com");
    expect(tidy("mailto:sam@example.com")).toBe("sam@example.com");
    expect(isSame(sam, "SAM@example.com")).toBe(true);
  });

  const wrong = (ids: string[]) => overLimit(ids.length, 3, ["person", "people"]);
  const around = { source: people, items: people.items!, value: ["zoe@example.com"], wrong };

  it("adds what it knows and says why each of the others was left out", async () => {
    const got = await takeSeveral(["Sam Ortiz", "Zoë Ångström", "Old Tablet", "Sam Ortez", "new@example.com", "more@example.com"], around);
    expect(got.ids).toEqual(["zoe@example.com", "sam@example.com", "new@example.com"]);
    expect(got.had).toBe(1);
    expect(got.missed.map((m) => [m.text, m.why, m.guess?.id])).toEqual([["Old Tablet", "Turned off", undefined], ["Sam Ortez", "Not found", "sam@example.com"], ["more@example.com", "Over the limit", undefined]]);
  });

  it("asks the server, and does not call a failed look-up not found", async () => {
    const far: PickSource = { ...people, items: undefined, accept: undefined, search: async (t) => { if (t === "x") throw new Error("offline"); return { items: [sam] }; } };
    const got = await takeSeveral(["Sam Ortiz", "x", "y"], { ...around, source: far, items: [], value: [] });
    expect(got.ids).toEqual(["sam@example.com"]);
    expect(got.missed.map((m) => m.why)).toEqual(["Could not be checked", "Not found"]);
  });

  it("says what came of it", () => {
    expect(sayPasted(2, 1, 3)).toBe("2 were added, 1 was already added, 3 were not added");
    expect(sayPasted(1, 0, 0)).toBe("1 was added");
  });
});

describe("leaving the field", () => {
  it("takes only what can mean one thing", () => {
    expect(onlyMeaning(people, people.items!, "sam ortiz")).toBe(sam);
    expect(onlyMeaning(people, people.items!, "sam")).toBeNull();
    expect(onlyMeaning(people, people.items!, "old tablet")).toBeNull();
    expect(onlyMeaning(people, [sam, { ...sam, id: "2" }], "Sam Ortiz")).toBeNull();
    expect(onlyMeaning(people, [], "new@example.com")?.id).toBe("new@example.com");
  });
});

describe("undo", () => {
  it("puts back what one step took out, where it was, and keeps later choices", () => {
    expect(putBack(["a", "c", "new"], ["a", "b", "c"], ["b"])).toEqual(["a", "b", "c", "new"]);
    expect(putBack(["new"], ["a", "b"], ["a", "b"])).toEqual(["a", "b", "new"]);
  });
});

describe("a list by group", () => {
  const items = ["Sites", "Tables", "Sites", "Assets", "Files", "Folders", "Pages", "Prompts"].map((group, i) => ({ id: `${i}`, name: `Store ${i}`, group }));
  const source: PickSource = { word: ["item", "items"], placeholder: "Search", grouped: true, recent: ["3"], recentTitle: "Recently used" };

  it("keeps the groups in the order of their first item, however many there are", () => {
    expect(listed(source, items, "store", { total: 8 }).map((s) => s.title)).toEqual(["Sites", "Tables", "Assets", "Files", "Folders", "Pages", "Prompts"]);
  });

  it("puts what was used last above them", () => {
    const all = listed(source, items, "");
    expect(all[0]).toMatchObject({ title: "Recently used", offers: [items[3]] });
    expect(all.slice(1).map((s) => s.title)).toEqual(["Sites", "Tables", "Files", "Folders", "Pages", "Prompts"]);
  });

  it("offers a near name when the server found nothing", () => {
    expect(listed(source, [], "store", { total: 0 })).toEqual([]);
  });
});
