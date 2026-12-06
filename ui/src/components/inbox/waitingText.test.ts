import { describe, it, expect } from "vitest";
import type { WaitingEntry } from "@/api/portal/hooks/waiting";
import {
  aboutText,
  countText,
  formatSince,
  portalPath,
  repliesText,
  threadOfLink,
  toldText,
  unavailableText,
} from "./waitingText";

const entry = (about?: WaitingEntry["about"]): WaitingEntry => ({
  kind: "feedback",
  id: "t1",
  title: "Totals are off",
  since: "2026-12-05T10:00:00Z",
  link: "/portal/feedback#thread-t1",
  record: {},
  about,
});

describe("waitingText (#2907)", () => {
  it("heads the list with how many things need the reader", () => {
    expect(countText(1)).toBe("1 thing needs you");
    expect(countText(4)).toBe("4 things need you, newest first");
  });

  it("names the kinds that could not be read, and says the rest is current", () => {
    expect(unavailableText(["approval"])).toBe("Approval requests could not be loaded. Everything else here is current.");
    expect(unavailableText(["approval", "mention"])).toBe(
      "Approval requests and mentions could not be loaded. Everything else here is current.",
    );
    expect(unavailableText(["insight", "feedback", "access_request"])).toBe(
      "Insights, feedback threads and access requests could not be loaded. Everything else here is current.",
    );
  });

  it("says how long an entry has waited", () => {
    const now = new Date(2026, 11, 5, 15, 0);
    expect(formatSince(new Date(2026, 11, 5, 14, 59, 40).toISOString(), now)).toBe("Just now");
    expect(formatSince(new Date(2026, 11, 5, 14, 59).toISOString(), now)).toBe("1 minute ago");
    expect(formatSince(new Date(2026, 11, 5, 14, 20).toISOString(), now)).toBe("40 minutes ago");
    expect(formatSince(new Date(2026, 11, 5, 13, 30).toISOString(), now)).toBe("1 hour ago");
    expect(formatSince(new Date(2026, 11, 5, 9, 0).toISOString(), now)).toBe("6 hours ago");
    expect(formatSince(new Date(2026, 11, 4, 9, 5).toISOString(), now)).toMatch(/^Yesterday, /);
    expect(formatSince(new Date(2026, 11, 1, 9, 0).toISOString(), now)).toBe(
      new Date(2026, 11, 1).toLocaleDateString([], { weekday: "long" }),
    );
    expect(formatSince(new Date(2026, 10, 2, 9, 0).toISOString(), now)).toBe(
      new Date(2026, 10, 2).toLocaleDateString([], { month: "short", day: "numeric" }),
    );
    expect(formatSince("not a time", now)).toBe("");
  });

  it("turns a portal link into the shell's path, and finds the thread one opens", () => {
    expect(portalPath("/portal/assets/a1")).toBe("/assets/a1");
    expect(portalPath("/portal")).toBe("/");
    expect(portalPath("/elsewhere")).toBe("/elsewhere");
    expect(threadOfLink("/portal/feedback#thread-th_42")).toBe("th_42");
    expect(threadOfLink("/portal/feedback#recent")).toBeNull();
    expect(threadOfLink("/portal/assets/a1")).toBeNull();
  });

  it("names what an entry is about, or its kind of item", () => {
    expect(aboutText(entry({ type: "asset", id: "a1", title: "Q3 forecast" }))).toBe("Q3 forecast");
    expect(aboutText(entry({ type: "knowledge_page", id: "k1" }))).toBe("a knowledge page");
    expect(aboutText(entry({ type: "standalone", id: "" }))).toBe("a General feedback");
    expect(aboutText(entry())).toBe("an item");
  });

  it("counts a thread's replies after its first message", () => {
    expect(repliesText(1)).toBe("");
    expect(repliesText(2)).toBe("1 reply.");
    expect(repliesText(4)).toBe("3 replies.");
    expect(repliesText(0)).toBe("");
  });

  it("says who a status change tells and when (#2908)", () => {
    const at = "2026-12-05T15:10:00Z";
    const time = new Date(at).toLocaleTimeString([], { hour: "numeric", minute: "2-digit" });
    expect(toldText(undefined, "ann@example.com")).toBe("Nobody else is told.");
    expect(toldText({ author: false, others: 0, at }, "ann@example.com")).toBe("Nobody else is told.");
    expect(toldText({ author: true, others: 0, at }, "ann@example.com")).toBe(`ann@example.com is told at ${time}.`);
    expect(toldText({ author: true, others: 1, at }, "ann@example.com")).toBe(
      `ann@example.com and 1 other person in this thread are told at ${time}.`,
    );
    expect(toldText({ author: true, others: 3, at }, "ann@example.com")).toBe(
      `ann@example.com and 3 other people in this thread are told at ${time}.`,
    );
    expect(toldText({ author: false, others: 1, at }, "ann@example.com")).toBe(`1 person in this thread is told at ${time}.`);
    expect(toldText({ author: false, others: 2, at }, "ann@example.com")).toBe(`2 people in this thread are told at ${time}.`);
  });
});
