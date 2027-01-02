import { expect, it } from "vitest";

import type { Chat } from "@/api/portal/chatTypes";
import { channelsOf, chatsNamed, directOf, isNew } from "./list";

const chat = (id: string, more: Partial<Chat> = {}): Chat => ({ id, kind: "direct", name: id, people: [], people_count: 2, unread: 0, named: false, read_seq: 0, level: "all", can: { write: true, moderate: false }, ...more });
const ids = (all: Chat[] = []) => all.map((c) => c.id);

const channel = (id: string, name: string, parent?: string, more: Partial<Chat> = {}) => chat(id, { kind: "project", name, people: [], project: { id, name, archived: false, key: id.toUpperCase(), parent }, ...more });

it("has General first, and the projects by name with those in them under them, whatever is new", () => {
  const all = channelsOf([channel("w", "Website", "h", { unread: 4 }), chat("dana", { unread: 2 }), channel("z", "zoo"), channel("h", "Harbor"), channel("o", "Ops", "w"), channel("a", "Alone", "not-mine"), chat("general", { kind: "general", name: "General", people: [] })]);
  expect(all.map((c) => `${c.depth} ${c.chat.name}`)).toEqual(["0 General", "0 Alone", "0 Harbor", "1 Website", "2 Ops", "0 zoo"]);
});

it("tells two of one name apart where nothing else does", () => {
  const all = channelsOf([channel("h", "Harbor"), channel("a", "Website"), channel("b", "Website"), channel("c", "Website", "h")]);
  expect(all.map((c) => c.apart)).toEqual([undefined, undefined, "A", "B"]);

  // The key is made from the name, so two of one name have the same until somebody changes it.
  const sameKey = (...days: string[]) => channelsOf(days.map((created_at, i) => channel(`p${i}`, "Website", undefined, { project: { id: `p${i}`, name: "Website", archived: false, key: "WEB", created_at } }))).map((c) => c.apart);
  expect(sameKey("2026-03-04T12:00:00", "2026-05-09T12:00:00")).toEqual(["created Mar 4, 2026", "created May 9, 2026"]);
  expect(sameKey("2026-03-04T12:00:00", "2026-03-04T15:30:00")).toEqual(["created Mar 4, 2026, 12:00 PM", "created Mar 4, 2026, 3:30 PM"]);
});

it("counts as new what the reader wants alerts from", () => {
  expect(isNew(chat("x", { unread: 1 }))).toBe(true);
  expect(isNew(chat("x", { unread: 1, level: "none" }))).toBe(false);
});

it("shows the open chat with people although the list does not have it, and once", () => {
  expect(ids(directOf([chat("a"), channel("p", "P")], chat("b")))).toEqual(["b", "a"]);
  expect(ids(directOf([chat("a")], chat("a")))).toEqual(["a"]);
  expect(ids(directOf([chat("a")], channel("p", "P")))).toEqual(["a"]);
});

it("finds a chat by every word, also by who is in it, without accents", () => {
  const all = [chat("one", { name: "Zoë, Sam", people: [{ email: "zoe@example.com", name: "Zoë Ångström" }] }), chat("two", { name: "Harbor Street" })];
  expect(ids(chatsNamed(all, "zoe ang"))).toEqual(["one"]);
  expect(ids(chatsNamed(all, "STREET"))).toEqual(["two"]);
  expect(ids(chatsNamed(all, "street zoe"))).toEqual([]);
});
