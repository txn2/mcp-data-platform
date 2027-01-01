import { expect, it } from "vitest";

import type { Chat } from "@/api/portal/chatTypes";
import { chatsNamed, isNew, sectionsOf, withOpen } from "./list";

const chat = (id: string, more: Partial<Chat> = {}): Chat => ({ id, kind: "direct", name: id, people: [], people_count: 2, unread: 0, named: false, read_seq: 0, level: "all", can: { write: true, moderate: false }, ...more });
const ids = (all: Chat[] = []) => all.map((c) => c.id);

it("puts what is new on top, without what the reader wants no alerts from", () => {
  const { fresh, projects, people } = sectionsOf([chat("a", { unread: 2 }), chat("p", { kind: "project" }), chat("quiet", { unread: 5, level: "none" }), chat("q", { kind: "project", unread: 1, level: "me" }), chat("b")]);
  expect(ids(fresh)).toEqual(["a", "q"]);
  expect(ids(projects)).toEqual(["p"]);
  expect(ids(people)).toEqual(["quiet", "b"]);
  expect(isNew(chat("x", { unread: 1, level: "none" }))).toBe(false);
});

it("keeps a chat under New while it is read", () => {
  expect(ids(sectionsOf([chat("a"), chat("b")], "b").fresh)).toEqual(["b"]);
});

it("shows the open chat although the list does not have it, and once", () => {
  expect(ids(withOpen([chat("a")], chat("b")))).toEqual(["b", "a"]);
  expect(ids(withOpen([chat("a")], chat("a")))).toEqual(["a"]);
  expect(withOpen(undefined, chat("a"))).toBeUndefined();
});

it("finds a chat by every word, also by who is in it, without accents", () => {
  const all = [chat("one", { name: "Zoë, Sam", people: [{ email: "zoe@example.com", name: "Zoë Ångström" }] }), chat("two", { name: "Harbor Street" })];
  expect(ids(chatsNamed(all, "zoe ang"))).toEqual(["one"]);
  expect(ids(chatsNamed(all, "STREET"))).toEqual(["two"]);
  expect(ids(chatsNamed(all, "street zoe"))).toEqual([]);
});
