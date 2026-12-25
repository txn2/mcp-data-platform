import { describe, expect, it } from "vitest";
import type { ThreadEvent } from "@/api/portal/types";
import { checkInsightText, insightLength, lastSaid } from "./captureContent";

const event = (body?: string, over: Partial<ThreadEvent> = {}) => ({ event_type: "comment", body, ...over }) as ThreadEvent;

describe("lastSaid", () => {
  it("is the last message, where what was learned usually stands", () => {
    expect(lastSaid(" Title ", [event(" first "), event(" the answer "), event(undefined, { event_type: "status_change" })])).toBe("the answer");
  });
  it("skips deleted and empty messages", () => {
    expect(lastSaid("", [event("the message"), event("gone", { deleted_at: "2026-12-01" }), event("  ")])).toBe("the message");
  });
  it("uses the title when there is no message, and is empty with neither", () => {
    expect(lastSaid("Only a title", [])).toBe("Only a title");
    expect(lastSaid(undefined, undefined)).toBe("");
  });
});

describe("insightLength", () => {
  it("counts characters of the trimmed text, as the server does", () => {
    expect(insightLength("  é  ")).toBe(1);
    expect(insightLength("日本")).toBe(2);
    expect(insightLength("🎁")).toBe(1);
  });
});

describe("checkInsightText", () => {
  it("accepts text at each bound", () => {
    expect(checkInsightText("a".repeat(10)).ok).toBe(true);
    expect(checkInsightText("a".repeat(4000)).ok).toBe(true);
    expect(checkInsightText("a".repeat(4000)).count).toBe("4,000 of 4,000");
    expect(checkInsightText("a".repeat(4000)).hint).toBe("");
  });
  it("refuses one character past the limit and says by how much", () => {
    const got = checkInsightText("a".repeat(4001));
    expect(got).toMatchObject({ ok: false, count: "4,001 of 4,000" });
    expect(got.hint).toBe("1 too many. Shorten it to send it.");
  });
  it("counts a letter with an accent as one", () => {
    expect(checkInsightText("é".repeat(4000)).ok).toBe(true);
    expect(checkInsightText("é".repeat(4002)).hint).toBe("2 too many. Shorten it to send it.");
  });
  it("refuses text under the minimum", () => {
    expect(checkInsightText("too short")).toMatchObject({ ok: false, hint: "Write at least 10 characters." });
  });
});
