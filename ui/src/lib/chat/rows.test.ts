import { expect, it } from "vitest";

import type { ChatMessage } from "@/api/portal/chatTypes";
import { rowsOf } from "./rows";

// The machine of a test can be anywhere: the times are those of its own clock.
const at = (day: number, hour: number, minute = 0, second = 0) => new Date(2026, 11, day, hour, minute, second).toISOString();
const NOW = new Date(2026, 11, 9, 15);

const message = (seq: number, by: string, when: string, more: Partial<ChatMessage> = {}): ChatMessage => ({
  id: `m${seq}`, seq, change: seq, chat: "c", by: { email: `${by}@example.com`, name: by }, mine: by === "me", text: `text ${seq}`, files: [], reactions: [], at: when, ...more,
});
const drawn = (messages: ChatMessage[], options = {}) => rowsOf(messages, { now: NOW, ...options }).map((r) => (r.is === "message" ? `${r.named ? r.message.by.name : "."} ${r.message.seq}` : r.is === "new" ? "New" : r.text));

it("puts messages under their day, and those of one person within minutes under one name", () => {
  expect(drawn([
    message(1, "ann", at(7, 9)),
    message(2, "ann", at(8, 23, 58)),
    message(3, "ann", at(9, 0, 1)),
    message(4, "ann", at(9, 0, 6, 59)),
    message(5, "ann", at(9, 0, 13)),
    message(6, "bo", at(9, 0, 13)),
    message(7, "ann", at(9, 0, 14)),
  ])).toEqual(["Monday, December 7", "ann 1", "Yesterday", "ann 2", "Today", "ann 3", ". 4", "ann 5", "bo 6", "ann 7"]);
});

it("names everybody on a phone, after a deleted message, and when an assistant goes on for a person", () => {
  const two = [message(1, "ann", at(9, 9)), message(2, "ann", at(9, 9, 1))];
  expect(drawn(two, { apart: true })).toEqual(["Today", "ann 1", "ann 2"]);
  expect(drawn([{ ...two[0]!, deleted: { at: at(9, 10), by: two[0]!.by } }, two[1]!])).toEqual(["Today", "ann 1", "ann 2"]);
  expect(drawn([two[0]!, { ...two[1]!, sent_with: "Claude" }])).toEqual(["Today", "ann 1", "ann 2"]);
});

it("draws the line above the first new message of somebody else, with the name under it again", () => {
  const four = [message(4, "ann", at(9, 9)), message(6, "me", at(9, 9, 1)), message(7, "ann", at(9, 9, 2)), message(8, "ann", at(9, 9, 3))];
  expect(drawn(four, { readTo: 4 })).toEqual(["Today", "ann 4", "me 6", "New", "ann 7", ". 8"]);
  expect(drawn(four, { readTo: 7 })).toEqual(["Today", "ann 4", "me 6", "ann 7", "New", "ann 8"]);
  // Everything is read, or only the reader wrote since.
  expect(drawn(four, { readTo: 8 })).not.toContain("New");
  expect(drawn(four.slice(0, 2), { readTo: 4 })).not.toContain("New");
  expect(drawn(four)).not.toContain("New");
});

it("draws no line where what is new may begin before the first message that is loaded", () => {
  const two = [message(40, "ann", at(9, 9)), message(41, "bo", at(9, 9, 1))];
  expect(drawn(two, { readTo: 12, earlier: true })).not.toContain("New");
  expect(drawn(two, { readTo: 12, earlier: false })).toEqual(["Today", "New", "ann 40", "bo 41"]);
  expect(drawn(two, { readTo: 40, earlier: true })).toEqual(["Today", "ann 40", "New", "bo 41"]);
});

it("keeps the key of a message from before the server had it", () => {
  const keys = (m: ChatMessage) => rowsOf([m], { now: NOW }).map((r) => r.key);
  expect(keys(message(Number.MAX_SAFE_INTEGER, "me", at(9, 9), { id: "k1", key: "k1" }))).toEqual(keys(message(9, "me", at(9, 9), { id: "m9", key: "k1" })));
});
