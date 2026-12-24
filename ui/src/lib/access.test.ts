import { describe, expect, it } from "vitest";

import { hasWord, isLast, sayAccess, whoToAsk, type Access, type AccessRole } from "./access";

const roles: AccessRole[] = [
  { value: "lead", label: "Lead", help: "", changes: true, needed: "a lead" },
  { value: "member", label: "Member", help: "", changes: true },
  { value: "viewer", label: "Viewer", help: "" },
];
const person = (name: string, role: string, more: Partial<Access> = {}): Access => ({ id: name, kind: "person", name, email: `${name.toLowerCase()}@example.com`, role, ...more });
const persona = (name: string, role: string, more: Partial<Access> = {}): Access => ({ id: `persona:${name}`, kind: "persona", name, role, ...more });
const through = { what: "the project", name: "Retail", href: "#" };
/** Without the marks that keep a name's own direction. */
const said = (list: Access[], anyone?: string) => {
  const a = sayAccess(list, roles, "this project", anyone);
  return `${a.opens} ${a.changes}`.replace(/[\u2068\u2069]/g, "").trim();
};

describe("the answer", () => {
  it.each([
    ["nobody", [], "Nobody can open this project yet."],
    ["you alone", [person("Priya", "lead", { you: true })], "Only you can open this project."],
    ["someone else alone", [person("Jordan", "lead")], "1 person can open this project. Jordan can change it."],
    ["you and a viewer", [person("Priya", "lead", { you: true }), person("Q", "viewer")], "2 people can open this project. You can change it."],
    ["all may change it", [person("Priya", "lead"), person("Q", "member")], "2 people can open this project. All of them can change it."],
    ["people and a persona", [person("Priya", "lead"), person("Q", "member"), persona("Analyst", "viewer")], "2 people and everyone with the persona Analyst can open this project. 2 people can change it."],
    ["a persona that may change it", [person("Priya", "lead"), persona("Analyst", "member")], "1 person and everyone with the persona Analyst can open this project. Priya and everyone with the persona Analyst can change it."],
    ["only personas", [persona("Analyst", "viewer")], "Everyone with the persona Analyst can open this project."],
    ["many personas", ["A", "B", "C", "D"].map((n) => persona(n, "viewer")), "Everyone with one of 4 personas can open this project."],
  ])("%s", (_, list, words) => expect(said(list as Access[])).toBe(words));

  it("counts someone once, with what they were given here", () => {
    expect(said([person("Q", "lead", { via: through }), person("Q", "viewer"), person("Jordan", "lead")])).toBe("2 people can open this project. Jordan can change it.");
  });

  it("says who else it is open to", () => {
    expect(said([person("Priya", "lead", { you: true })], "Anyone on the internet")).toBe("Anyone on the internet can open this project. Only you can change it.");
  });
});

describe("the last one who must stay", () => {
  const priya = person("Priya", "lead");
  it("is the only person added here with that role", () => {
    expect(isLast([priya, person("Q", "member")], priya, roles)).toBe(true);
    expect(isLast([priya, person("Alex", "lead")], priya, roles)).toBe(false);
  });
  it("does not count a persona, or someone through another project", () => {
    expect(isLast([priya, persona("Analyst", "lead"), person("Alex", "lead", { via: through })], priya, roles)).toBe(true);
  });
  it("is nobody where no role is needed", () => {
    expect(isLast([priya], priya, roles.map((r) => ({ ...r, needed: undefined })))).toBe(false);
  });
});

it("finds someone by name, address or role", () => {
  expect(hasWord(person("Zoë", "member"), roles, "zoe")).toBe(true);
  expect(hasWord(person("Zoë", "member"), roles, "memb")).toBe(true);
  expect(hasWord(person("Zoë", "member"), roles, "lead")).toBe(false);
});

it("names who to ask, and only a few of many", () => {
  const names = (n: number) => Array.from({ length: n }, (_, i) => person(`P${i}`, "lead"));
  const ask = (n: number) => whoToAsk(names(n), roles).replace(/[\u2068\u2069]/g, "");
  expect(ask(0)).toBe("");
  expect(ask(1)).toBe("That is P0.");
  expect(ask(2)).toBe("They are P0 and P1.");
  expect(ask(5)).toBe("They are P0, P1, P2 and 2 more.");
});
