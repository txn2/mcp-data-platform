import { describe, expect, it } from "vitest";

import type { ItemConversation } from "@/api/portal/hooks/itemTalk";
import type { ThreadEvent } from "@/api/portal/types";
import type { HistoryEntry } from "@/lib/discussion";
import { countOf, inOneLine, listed, says, strandsOf, waitingOf, writersOf } from "./strands";

const at = (n: number) => new Date(Date.UTC(2026, 11, 1, 8, n)).toISOString();
const said = (id: string, n: number, e: Partial<ThreadEvent> = {}) => ({ id, thread_id: "t", event_type: "comment", author_email: "Ana@example.com", body: id, created_at: at(n), ...e }) as ThreadEvent;
const talk = (id: string, events: ThreadEvent[], status = "open") => ({ id, kind: "comment", status, events }) as ItemConversation;
const all = () => true;

describe("comments with their replies", () => {
  it("stand the newest first by when they were written, whoever answered last", () => {
    const strands = strandsOf([talk("a", [said("a1", 1), said("a2", 50)]), talk("b", [said("b1", 9)])], all);
    expect(strands.map((s) => s.id)).toEqual(["b", "a"]);
    expect(countOf(strands)).toBe(3);
  });

  it("keep a deleted comment while it has replies or files, and leave out one with neither", () => {
    const gone = { deleted_at: at(5), body: undefined };
    expect(strandsOf([talk("a", [said("a1", 1, gone), said("a2", 2)])], all)[0]).toMatchObject({ root: { id: "a1" }, replies: [{ id: "a2" }] });
    expect(strandsOf([talk("a", [said("a1", 1, { ...gone, files_kept: 1 })])], all)).toHaveLength(1);
    expect(strandsOf([talk("a", [said("a1", 1, gone)])], all)).toEqual([]);
    expect(strandsOf([talk("a", [said("a1", 1), said("a2", 2, gone)])], all)[0]!.replies).toEqual([]);
  });

  it("say who resolved one last, and leave out one with no words in it", () => {
    const done = [said("a1", 1), said("r1", 2, { event_type: "resolution", author_email: "bo@example.com", body: undefined }), said("r2", 3, { event_type: "resolution", author_email: "cy@example.com", body: undefined })];
    expect(strandsOf([talk("a", done, "resolved")], all)[0]!.settled?.by).toBe("cy@example.com");
    expect(strandsOf([talk("a", done)], all)[0]!.settled).toBeUndefined();
    expect(strandsOf([talk("a", [said("s", 1, { event_type: "status_change", body: undefined })])], all)).toEqual([]);
  });

  it("wait while the reader has not been shown them", () => {
    const conversations = [talk("a", [said("a1", 1), said("a2", 2)]), talk("b", [said("b1", 3)])];
    const shown = (e: ThreadEvent) => e.id === "a1";
    expect(strandsOf(conversations, shown).map((s) => [s.id, s.replies.length])).toEqual([["a", 0]]);
    expect(waitingOf(conversations, shown).map((e) => e.id)).toEqual(["a2", "b1"]);
  });

  it("name everybody who wrote once, the last first", () => {
    expect(writersOf(strandsOf([talk("a", [said("a1", 1), said("a2", 2, { author_email: "bo@example.com" }), said("a3", 3)])], all))).toEqual(["ana@example.com", "bo@example.com"]);
  });
});

describe("finding and showing one", () => {
  it("looks in the words, the names and the files", () => {
    const [s] = strandsOf([talk("a", [said("a1", 1, { body: "Opening hours", files: [{ resource_id: "f", name: "plan.pdf" }] })])], all);
    const name = () => "Ana Cole";
    for (const words of ["hours", "cole OPENING", "plan.pdf"]) expect(says(s!, words, name)).toBe(true);
    expect(says(s!, "hours tuesday", name)).toBe(false);
  });

  it("reads as one line without its marks", () => {
    expect(inOneLine("# Plan\n\n- **one**, see [the page](https://example.com/x)")).toBe("Plan - one, see the page");
    expect(inOneLine("_Read_ store_id\n> as `text`\n| a | b |")).toBe("Read store_id as text a b");
  });

  it("puts changes between the comments, those in a row together", () => {
    const change = (id: string, n: number) => ({ id, at: `2026-12-01T09:${String(n).padStart(2, "0")}:00+01:00`, who: { email: "" }, did: [], kind: "field" }) as unknown as HistoryEntry;
    const strands = strandsOf([talk("a", [said("a1", 2)])], all);
    const now = [change("c1", 1), change("c3", 3), change("c4", 4)];
    const ids = (oldest: boolean) => listed(strands, now, oldest).map((l) => (l.kind === "strand" ? l.id : l.entries.map((e) => e.id).join("+")));
    expect(ids(false)).toEqual(["c4+c3", "a", "c1"]);
    expect(ids(true)).toEqual(["c1", "a", "c3+c4"]);
  });
});
