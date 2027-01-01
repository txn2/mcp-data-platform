import { describe, expect, it } from "vitest";

import type { ChatMessage } from "@/api/portal/chatTypes";
import { beginsLate, hasEdge, newestSeq, threadWith, withChanges, withOne, withPage, type Talk } from "./talk";

const ANN = { email: "ann@example.com", name: "Ann" };
const BO = { email: "bo@example.com", name: "Bo" };
const message = (seq: number, more: Partial<ChatMessage> = {}): ChatMessage => ({
  id: `m${seq}`, seq, change: seq, chat: "c", by: ANN, mine: false, text: `text ${seq}`, files: [], reactions: [], at: `2026-12-09T10:00:${String(seq).padStart(2, "0")}Z`, ...more,
});
const talk = (seqs: number[], more: Partial<Talk> = {}): Talk => ({ messages: seqs.map((s) => message(s)), earlier: false, later: false, change: Math.max(0, ...seqs), ...more });
const seqs = (t: { messages: ChatMessage[] }) => t.messages.map((m) => m.seq);

describe("what comes later", () => {
  it("joins in its place, whatever order it comes in and however often", () => {
    const once = withChanges(talk([1, 2, 5]), [message(7), message(6), message(3)]);
    expect(seqs(once)).toEqual([1, 2, 3, 5, 6, 7]);
    expect(once.change).toBe(7);
    expect(seqs(withChanges(once, [message(6), message(7)]))).toEqual(seqs(once));
  });

  it("does not put an older state of a message over a newer one", () => {
    const now = withChanges(talk([1, 2]), [message(1, { text: "changed twice", change: 9 })]);
    expect(withChanges(now, [message(1, { text: "changed once", change: 8 })]).messages[0]!.text).toBe("changed twice");
    expect(withOne(now, message(1, { text: "old answer", change: 3 })).messages[0]!.text).toBe("changed twice");
  });

  it("is left out where messages between are not loaded, and its change counts all the same", () => {
    const part = talk([10, 11], { earlier: true, later: true });
    const now = withChanges(part, [message(3, { change: 30 }), message(40), message(11, { text: "new words", change: 41 })]);
    expect(seqs(now)).toEqual([10, 11]);
    expect(now.messages[1]!.text).toBe("new words");
    expect(now.change).toBe(41);
  });

  it("counts a reply at its message once, with who wrote it", () => {
    const now = withChanges(talk([1, 2]), [message(3, { reply_to: "m1", by: BO }), message(4, { reply_to: "m1" })]);
    expect(seqs(now)).toEqual([1, 2]);
    expect(now.messages[0]!.thread).toMatchObject({ count: 2, last_seq: 4, people: [BO, ANN] });
    expect(withChanges(now, [message(4, { reply_to: "m1", change: 8, text: "changed" })]).messages[0]!.thread!.count).toBe(2);
    // The message itself came with the count of the server.
    const counted = message(1, { change: 5, thread: { count: 2, last_at: "", last_seq: 4, people: [BO] } });
    expect(withChanges(talk([1, 2]), [message(4, { reply_to: "m1" }), counted]).messages[0]!.thread!.count).toBe(2);
  });

  it("does not say that it knows every change after its own message alone", () => {
    expect(withOne(talk([1, 2]), message(9)).change).toBe(2);
    expect(seqs(withOne(talk([1, 2]), message(9)))).toEqual([1, 2, 9]);
  });
});

it("adds earlier and later messages without touching what is known of the other end", () => {
  const middle = talk([20, 21], { earlier: true, later: true, change: 50 });
  const before = withPage(middle, { messages: [message(18), message(19), message(20)], earlier: false, later: true, change: 60 }, "before");
  expect(before).toMatchObject({ earlier: false, later: true, change: 50 });
  expect(seqs(before)).toEqual([18, 19, 20, 21]);
  const after = withPage(before, { messages: [message(22)], earlier: true, later: false, change: 60 }, "after");
  expect(after).toMatchObject({ earlier: false, later: false });
  expect(seqs(after)).toEqual([18, 19, 20, 21, 22]);
});

it("gives an open thread its own replies and nobody else's", () => {
  const thread = { message: message(1), replies: [message(3, { reply_to: "m1" })] };
  const now = threadWith(thread, [message(5, { reply_to: "m1" }), message(6, { reply_to: "m2" }), message(1, { text: "changed", change: 7 }), message(8)]);
  expect(now.replies.map((r) => r.seq)).toEqual([3, 5]);
  expect(now.message.text).toBe("changed");
});

it("knows the newest place, also of a reply", () => {
  expect(newestSeq([])).toBe(0);
  expect(newestSeq([message(1, { thread: { count: 1, last_at: "", last_seq: 12, people: [] } }), message(9)])).toBe(12);
});

describe("a part of a chat", () => {
  it("is joined only where the message is still there that it was asked for from", () => {
    expect(hasEdge(talk([5, 6]), message(5))).toBe(true);
    expect(hasEdge(talk([50, 51]), message(5))).toBe(false);
    expect([hasEdge(talk([]), undefined), hasEdge(talk([1]), undefined)]).toEqual([true, false]);
  });

  it("begins late where something new may stand before it", () => {
    const latest = talk([60, 61], { earlier: true });
    expect(beginsLate(latest, 10)).toBe(true);
    expect(beginsLate(latest, 60)).toBe(false);
    expect(beginsLate({ ...latest, earlier: false }, 10)).toBe(false);
    expect(beginsLate(latest, 0)).toBe(false);
    expect(beginsLate({ ...latest, messages: latest.messages.map((m) => ({ ...m, mine: true })) }, 10)).toBe(false);
  });

  it("keeps from where it was read when earlier ones join it", () => {
    expect(withPage(talk([11, 12], { earlier: true, after: 10 }), talk([8, 9], { earlier: true }), "before").after).toBe(10);
  });
});
