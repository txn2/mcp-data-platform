import { describe, expect, it } from "vitest";

import type { Chat, ChatMessage, ChatPerson } from "@/api/portal/chatTypes";
import { firstName, plainText, quoteOf, sayDayOf, sayLast, sayNotHere, sayRowTime, sayWhoIsHere, sayWhoReads, sayWhyNot, sayWriting } from "./words";

const NOW = new Date(2026, 11, 9, 15);
const SAM: ChatPerson = { email: "sam@example.com", name: "Sam Ortiz" };
const ZOE: ChatPerson = { email: "zoe@example.com", name: "Zoë Ångström" };
const NONE: ChatPerson = { email: "x.y@example.com", name: "x.y@example.com" };

const chat = (more: Partial<Chat> = {}): Chat => ({ id: "c", kind: "direct", name: "Sam Ortiz", people: [SAM], people_count: 2, unread: 0, named: false, read_seq: 0, level: "all", can: { write: true, moderate: false }, ...more });
const last = (more: Partial<Chat["last"]> = {}) => ({ seq: 1, by: SAM, mine: false, text: "See you", at: NOW.toISOString(), files: 0, ...more }) as Chat["last"];

it("says days and times as they are read", () => {
  expect(sayDayOf(new Date(2026, 11, 9, 0, 1), NOW)).toBe("Today");
  expect(sayDayOf(new Date(2026, 11, 8, 23, 59), NOW)).toBe("Yesterday");
  expect(sayDayOf(new Date(2026, 2, 1, 9), NOW)).toBe("Sunday, March 1");
  expect(sayDayOf(new Date(2025, 2, 1, 9), NOW)).toContain("2025");
  // A clock that is ahead is no reason to say a day that has not come.
  expect(sayDayOf(new Date(2026, 11, 10, 1), NOW)).toBe("Today");
  expect(sayRowTime(new Date(2026, 11, 9, 14, 3), NOW)).toBe("2:03 PM");
  expect(sayRowTime(new Date(2026, 11, 8, 14, 3), NOW)).toBe("Yesterday");
  expect(sayRowTime(new Date(2026, 11, 3, 14, 3), NOW)).toBe("Dec 3");
});

describe("names", () => {
  it("are short where several stand in a row", () => {
    expect(firstName(SAM)).toBe("Sam");
    expect(firstName(NONE)).toBe("x.y@example.com");
  });

  it("say who is writing, up to three", () => {
    expect(sayWriting([])).toBe("");
    expect(sayWriting([SAM])).toBe("Sam is writing…");
    expect(sayWriting([SAM, ZOE])).toBe("Sam and Zoë are writing…");
    expect(sayWriting([SAM, ZOE, NONE])).toBe("Sam, Zoë and x.y@example.com are writing…");
    expect(sayWriting([SAM, ZOE, NONE, { ...SAM, email: "b@example.com" }])).toBe("Several people are writing…");
  });

  it("say who does not see a message", () => {
    expect(sayNotHere(["Sam Ortiz"])).toBe("Sam Ortiz is not in this chat, and will not see it.");
    expect(sayNotHere(["Sam Ortiz", "Zoë Ångström"])).toBe("Sam Ortiz and Zoë Ångström are not in this chat, and will not see it.");
  });
});

it("says the last message with who wrote it, where that is not clear", () => {
  expect(sayLast(chat())).toBe("No messages yet");
  expect(sayLast(chat({ last: last() }))).toBe("See you");
  expect(sayLast(chat({ last: last({ mine: true }) }))).toBe("You: See you");
  expect(sayLast(chat({ last: last(), people: [SAM, ZOE], people_count: 3 }))).toBe("Sam: See you");
  expect(sayLast(chat({ kind: "project", people: [], last: last() }))).toBe("Sam: See you");
  expect(sayLast(chat({ last: last({ text: "", files: 1 }) }))).toBe("A file");
  expect(sayLast(chat({ last: last({ text: "", files: 3 }) }))).toBe("3 files");
  expect(sayLast(chat({ last: last({ text: "" }) }))).toBe("Deleted message");
  expect(sayLast(chat({ last: last({ text: "@zoe(example.com) can you?" }) }), { "zoe@example.com": "Zoë Ångström" })).toBe("@Zoë Ångström can you?");
});

it("says who is in a chat and whether they are here", () => {
  const wrote = (at: Date) => ({ at: at.toISOString() }) as ChatMessage;
  expect(sayWhoIsHere(chat({ kind: "project", people: [], people_count: 6 }))).toBe("6 people");
  expect(sayWhoIsHere(chat({ people: [SAM, ZOE], people_count: 3 }))).toBe("3 people");
  expect(sayWhoIsHere(chat({ people: [{ ...SAM, here: true }] }))).toBe("Has the portal open");
  expect(sayWhoIsHere(chat())).toBe("Not here now");
  expect(sayWhoIsHere(chat(), wrote(new Date(2026, 11, 9, 9)), NOW)).toBe("Last wrote at 9:00 AM");
  expect(sayWhoIsHere(chat(), wrote(new Date(2026, 11, 8, 9)), NOW)).toBe("Last wrote yesterday");
  expect(sayWhoIsHere(chat(), wrote(new Date(2026, 11, 2, 9)), NOW)).toBe("Last wrote on Dec 2");
  expect(sayWhoIsHere(chat({ why_not: "left" }))).toBe("No longer here");
  expect(sayWhoReads(chat())).toBe("Only you and Sam, and your assistants, can read this.");
  expect(sayWhoReads(chat({ people: [SAM, ZOE], people_count: 3 }))).toBe("Only the 3 of you, and your assistants, can read this.");
});

it("says why nobody can write", () => {
  expect(sayWhyNot(chat({ why_not: "archived" }))).toContain("archived");
  expect(sayWhyNot(chat({ why_not: "left" }))).toBe("Sam Ortiz no longer has an account. You can still read this chat.");
  expect(sayWhyNot(chat({ why_not: "left", people: [SAM, ZOE] }))).toContain("Nobody else here");
  expect(sayWhyNot(chat())).toContain("not write in it");
});

it("gives a message as a quote and as words alone", () => {
  expect(quoteOf("one\ntwo")).toBe("> one\n> two\n\n");
  expect(plainText("**Can** you ask @sam(example.com)?\n\n- now", { "sam@example.com": "Sam Ortiz" })).toMatch(/^Can you ask @Sam Ortiz\?\s+(- )?now$/);
  expect(plainText("@sam(example.com)", {})).toBe("@sam@example.com");
});
