import { describe, expect, it } from "vitest";

import { changesOf, findSettings, sayNames, type SettingField } from "./settings";

interface Mail { on: boolean; host: string; password: string | null; told: string[] }
const FIELDS: SettingField<Mail>[] = [
  { id: "on", label: "Send email" },
  { id: "host", label: "Server" },
  { id: "password", label: "Password", secret: true },
  { id: "told", label: "Who is told", say: (v: string[]) => (v.length ? v.join(" and ") : "nobody") },
];
const SAVED: Mail = { on: true, host: "mail.example.com", password: null, told: ["Priya"] };

describe("changesOf", () => {
  it("says the old and the new value, and only of what changed", () => {
    expect(changesOf(FIELDS, SAVED, { ...SAVED, on: false, host: "", told: [] })).toEqual([
      { id: "on", label: "Send email", was: "on", now: "off" },
      { id: "host", label: "Server", was: "mail.example.com", now: "empty" },
      { id: "told", label: "Who is told", was: "Priya", now: "nobody" },
    ]);
    expect(changesOf(FIELDS, SAVED, { ...SAVED, told: ["Priya"] })).toEqual([]);
  });

  it("never says a secret", () => {
    expect(JSON.stringify(changesOf(FIELDS, SAVED, { ...SAVED, password: "hunter2" }))).not.toContain("hunter2");
  });
});

it("names two and counts the rest", () => {
  expect(sayNames(["Port"])).toBe("Port");
  expect(sayNames(["Port", "Server"])).toBe("Port, Server");
  expect(sayNames(["Port", "Server", "Sender", "Password"])).toBe("Port, Server and 2 more");
});

describe("findSettings", () => {
  const groups = [
    { title: "Delivery", items: [{ id: "email", label: "Email", words: "messages", settings: [{ id: "host", label: "Server", words: "smtp mail host maps" }, { id: "from", label: "Address of the sender" }] }] },
    { title: "Content", items: [{ id: "sites", label: "Sites", settings: [{ id: "big", label: "Largest file" }] }, { id: "maps", label: "Maps" }] },
  ];
  const found = (text: string) => findSettings(groups, text).map((f) => f.setting?.label ?? f.item.label);

  it("finds a setting by its name or another word for it, and a section by its own", () => {
    expect(found("largest")).toEqual(["Largest file"]);
    expect(found("smtp")).toEqual(["Server"]);
    expect(found("MAPS")[0]).toBe("Maps");
    expect(found("messages")).toEqual(["Email"]);
    expect(found("zebra")).toEqual([]);
  });

  it("puts a name before another word for it", () => {
    expect(found("maps")).toEqual(["Maps", "Server"]);
    expect(found("e")).toEqual(["Email", "Sites", "Server", "Address of the sender", "Largest file"]);
  });
});
