import { describe, expect, it } from "vitest";

import { changeOf, decide, factsOf, hitsOf, inTheWay, letIn, ownRule, sameRules, sayItems, tryRule, undoing, withOwn, wrongPattern, type Rule, type RuleItem, type RuleKind } from "./rule";
import { sayRange, tryAddress } from "./ruleAddress";
import { matcher, readPattern, within } from "./rulePattern";

const tools: RuleKind = { word: ["tool", "tools"], yes: "Can use", no: "Cannot use", says: () => "", how: "", example: "trino_*", help: "" };
const tables: RuleKind = { ...tools, word: ["table", "tables"], open: true, starts: true, example: "main.finance" };
const items: RuleItem[] = ["search", "trino_query", "trino_browse", "trino_execute", "manage_script"].map((id) => ({ id }));
const rows: RuleItem[] = ["main.sales.daily", "main.finance.budget", "main.finance_old.budget"].map((id) => ({ id }));
const allow = (pattern: string): Rule => ({ effect: "allow", pattern });
const deny = (pattern: string): Rule => ({ effect: "deny", pattern });
const open = (kind: RuleKind, rules: Rule[], all = items) => {
  const hits = hitsOf(kind, rules, all);
  return all.filter((i) => decide(kind, hits, i.id).ok).map((i) => i.id);
};
const note = (kind: RuleKind, rules: Rule[], at: number, all = items) => {
  const hits = hitsOf(kind, rules, all);
  return factsOf(kind, hits, hits[at]!, all).note;
};

describe("a pattern", () => {
  it.each([
    ["trino_*", "trino_query", true],
    ["trino_*", "Trino_query", false],
    ["*", "a/b", false],
    ["a?c", "a/c", false],
    ["*_*_*", "a_b_c", true],
    ["s[34]_list", "s3_list", true],
    ["s[^3]_list", "s3_list", false],
    ["[a-c]x", "bx", true],
    ["[^a]", "/", true],
    ["\\*", "*", true],
    ["\\*", "a", false],
    ["a.c", "abc", false],
    ["", "", true],
    ["[ab", "a", false],
    ["é?", "é😀", true],
  ])("%s and %s: %s", (pattern, name, matches) => expect(matcher(pattern)(name)).toBe(matches));

  it("many stars do not slow it down", () => {
    const from = performance.now();
    expect(matcher("*a".repeat(20) + "b")("a".repeat(200))).toBe(false);
    expect(performance.now() - from).toBeLessThan(500);
  });

  it.each([
    ["a\\", "Remove the backslash at the end"],
    ["[ab", "not closed"],
    ["[a\\", "not closed"],
    ["[]", "are empty"],
    ["[^]", "are empty"],
    ["[a-]", "A dash in brackets"],
    ["[-a]", "A dash in brackets"],
  ])("%s says what is wrong with it", (pattern, words) => expect(readPattern(pattern).wrong).toContain(words));

  it("knows when another one covers it", () => {
    expect(within("trino_*", "trino_ex*")).toBe(true);
    expect(within("trino_ex*", "trino_*")).toBe(false);
    expect(within("*", "a/b")).toBe(false);
    expect(within("s?_*", "s[34]_list")).toBe(true);
    expect(within("*a*", "*ba*")).toBe(true);
  });
});

describe("rules", () => {
  it("close everything until one allows it, and one that denies wins in any order", () => {
    expect(open(tools, [])).toEqual([]);
    expect(open(tools, [deny("trino_ex*"), allow("trino_*")])).toEqual(["trino_query", "trino_browse"]);
    expect(open(tools, [allow("trino_execute"), deny("trino_*")])).toEqual([]);
  });

  it("leave out whole parts of a name from its start, where that is how it is read", () => {
    expect(open(tables, [], rows)).toHaveLength(3);
    expect(open(tables, [deny("main.finance")], rows)).toEqual(["main.sales.daily", "main.finance_old.budget"]);
  });

  it("say when they do nothing", () => {
    expect(note(tools, [allow("trino_*"), allow("trino_ex*")], 1)).toBe("Already covered by trino_*");
    expect(note(tools, [allow("trino_*"), allow("trino_*y")], 0)).toBe("");
    expect(note(tools, [allow("search"), deny("trino_*")], 1)).toBe("Has no effect: access to them is already denied");
    expect(note(tools, [allow("search"), deny("trino_query")], 1)).toBe("Has no effect: access is already denied");
    expect(note(tools, [allow("trino_execute"), deny("trino_*")], 0)).toBe("Has no effect: all matches are already denied");
    expect(note(tools, [allow("zz_*")], 0)).toBe("No matching tools at the moment");
    expect(note(tools, [allow("*")], 0)).toBe("Matches every tool");
    expect(note(tables, [deny("main.finance"), deny("main.finance.budget")], 1, rows)).toBe("Already covered by main.finance");
  });

  it("show what a new one would open and close", () => {
    const hits = hitsOf(tools, [allow("trino_*")], items);
    const denies = tryRule(tools, hits, deny("*_ex*"), items);
    expect([denies.matched, denies.opens, denies.closes].map((l) => l.map((i) => i.id))).toEqual([["trino_execute"], [], ["trino_execute"]]);
    expect(tryRule(tools, hits, allow("*"), items).opens.map((i) => i.id)).toEqual(["search", "manage_script"]);
    expect(tryRule(tools, hits, allow("trino_*"), items).had).toBe(true);
  });

  it("refuse what the platform cannot read, and give an example", () => {
    expect(wrongPattern(tools, "trino_* s3_*")).toBe("Names cannot contain spaces or commas. Add one pattern at a time, such as trino_*.");
    expect(wrongPattern(tools, "[ab")).toContain("not closed");
    expect(wrongPattern(tables, "*.tmp_*")).toBe("Wildcards (*) are not supported here. Enter the start of the name, such as main.finance.");
    expect(wrongPattern(tables, "main..sales")).toContain("Separate the parts with a single dot, such as");
    expect(wrongPattern(tables, "main.sales")).toBe("");
  });
});

describe("a rule for one item", () => {
  it("is asked about first when another one keeps the item out", () => {
    const rules = [allow("trino_*"), deny("trino_ex*"), deny("*_execute")];
    const hits = hitsOf(tools, rules, items);
    expect(withOwn(tools, rules, hits, "trino_execute", "allow")).toBeNull();
    expect(inTheWay(hits, "trino_execute")).toEqual(rules.slice(1));
    // The allow that is left lets it in, so it gets no rule of its own.
    expect(letIn(tools, hits, "trino_execute")).toEqual([allow("trino_*")]);
    expect(letIn(tools, hitsOf(tools, rules.slice(1), items), "trino_execute")).toEqual([allow("trino_execute")]);
  });

  it("replaces the one it had", () => {
    const rules = [allow("search"), deny("search")];
    const hits = hitsOf(tools, rules, items);
    expect(ownRule(rules, "search")).toBe("deny");
    expect(withOwn(tools, rules, hits, "search", "allow")).toEqual([allow("search")]);
    expect(withOwn(tools, rules, hits, "search", "")).toEqual([]);
  });

  it("does not leave out a second time what is left out already", () => {
    const rules = [deny("main.finance")];
    const hits = hitsOf(tables, rules, rows);
    expect(withOwn(tables, rules, hits, "main.finance.budget", "deny")).toBe(rules);
    expect(withOwn(tables, rules, hits, "main.finance.budget", "")).toBeNull();
  });
});

describe("changes", () => {
  it("are named by what opens and closes", () => {
    const change = changeOf(tools, hitsOf(tools, [allow("trino_*")], items), hitsOf(tools, [allow("*_script")], items), items);
    expect(change.opens.map((i) => i.id)).toEqual(["manage_script"]);
    expect(change.closes).toHaveLength(3);
  });

  it("do not count the order of the rules", () => {
    expect(sameRules([allow("a"), deny("b")], [deny("b"), allow("a")])).toBe(true);
    expect(sameRules([allow("a")], [deny("a")])).toBe(false);
  });

  it("are undone in their place, and keep what was done after", () => {
    const was = [allow("a"), allow("b"), allow("c")];
    const undo = undoing(was, [allow("a"), allow("c")]);
    expect(undo([allow("a"), allow("c")])).toEqual(was);
    expect(undo([allow("c"), deny("d")])).toEqual([allow("b"), allow("c"), deny("d")]);
  });

  it("name the first few", () => {
    expect(sayItems(items, 2)).toBe("search, trino_query and 3 more");
    expect(sayItems(items.slice(0, 1), 2)).toBe("search");
  });
});

describe("an address", () => {
  const added = ["203.0.113.0/24", "2001:db8:40::/48", "::ffff:198.18.0.0/112"];
  it.each([
    ["203.0.113.7", "203.0.113.0/24"],
    ["::ffff:203.0.113.7", "203.0.113.0/24"],
    ["64:ff9b::cb00:7107", "203.0.113.0/24"],
    ["64:ff9b:1:cb00:71:700::", "203.0.113.0/24"],
    ["2002:cb00:7107::1", "203.0.113.0/24"],
    ["[2001:db8:40::9]", "2001:db8:40::/48"],
    ["198.18.4.4", "::ffff:198.18.0.0/112"],
  ])("%s is in %s", (address, range) => expect(tryAddress(address, added)).toEqual({ refused: true, range }));

  it.each([
    ["10.2.3.4", "Private networks"],
    ["::1", "This computer"],
    ["fe80::1%en0", "Link-local addresses, including cloud metadata services"],
    ["::", "Unspecified address"],
    ["2002:808:808::", "IPv4 addresses embedded in IPv6"],
  ])("%s is always refused", (address, always) => expect(tryAddress(address, added)).toEqual({ refused: true, always }));

  it("is not refused outside every range", () => {
    for (const a of ["198.51.100.200", "2001:4860:4860::8888", "172.32.0.1"]) expect(tryAddress(a, added)).toEqual({ refused: false });
  });

  it("is told from a name and from half an address", () => {
    expect(tryAddress("files.example.com", added)).toEqual({ unknown: "name" });
    expect(tryAddress("db.cluster.local.", added)).toEqual({ refused: true, name: true });
    for (const a of ["10.2.", "2001:db8:", "010.1.1.1", "1.2.3.256", "1::2::3"]) expect(tryAddress(a, added)).toEqual({ unknown: "incomplete" });
  });

  it("range says how many it is", () => {
    expect(sayRange("203.0.113.0/24")).toBe("256 addresses, 203.0.113.0 to 203.0.113.255");
    expect(sayRange("203.0.113.130/25")).toBe("128 addresses, 203.0.113.128 to 203.0.113.255");
    expect(sayRange("192.0.2.1/32")).toBe("One address");
    expect(sayRange("2001:db8:40::/48")).toBe("A range of IPv6 addresses");
  });
});
