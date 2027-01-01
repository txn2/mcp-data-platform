import { beforeEach, expect, it } from "vitest";

import type { ChatMessage } from "@/api/portal/chatTypes";
import { forgetDrafts } from "@/lib/forgetDrafts";
import { dropDraft, keepDraft } from "@/lib/drafts";
import { useAuthStore } from "@/stores/auth";
import { chatDraft, draftIn, threadDraft } from "./drafts";
import type { Unsent } from "./outbox";
import { keyOf, withUnsent } from "./shown";

const ANN = { email: "ann@example.com", name: "Ann" };
const has = (seq: number, key?: string): ChatMessage => ({ id: `m${seq}`, seq, change: seq, chat: "c", by: ANN, mine: true, text: `text ${seq}`, files: [], reactions: [], at: "2026-12-09T10:00:00Z", key });
const waits = (key: string): Unsent => ({ key, chat: "c", text: key, files: [], at: "2026-12-09T10:01:00Z", state: "sending" });

beforeEach(() => localStorage.clear());

it("shows a message on its way after the others, and once when the server has it too", () => {
  const two = withUnsent([has(1)], [waits("k1"), waits("k2")], ANN);
  expect(two.map(keyOf)).toEqual(["m1", "k1", "k2"]);
  expect(two[1]).toMatchObject({ mine: true, by: ANN, unsent: { state: "sending" } });
  // It came with a change before the answer to sending it did.
  const both = withUnsent([has(1), has(2, "k1")], [waits("k1"), waits("k2")], ANN);
  expect(both.map(keyOf)).toEqual(["m1", "k1", "k2"]);
  expect(both[1]!.unsent).toBeUndefined();
});

it("has the draft of each chat for its row, for the person who wrote it alone", () => {
  const as = (email: string) => useAuthStore.setState({ user: { user_id: email, email, roles: [], is_admin: false } });
  as("ann@example.com");
  keepDraft(chatDraft("c"), { text: " half a word ", files: [] });
  keepDraft(chatDraft("d"), { text: "", files: [{ id: "f" }] });
  keepDraft(threadDraft("e", "m1"), { text: "in a thread", files: [] });
  expect(["c", "d", "e"].map(draftIn)).toEqual(["half a word", "A file", ""]);
  as("bo@example.com");
  expect(draftIn("c")).toBe("");
  as("ann@example.com");
  dropDraft(chatDraft("c"));
  expect(draftIn("c")).toBe("");
  forgetDrafts();
  expect(draftIn("d")).toBe("");
  expect(localStorage.length).toBe(0);
});
