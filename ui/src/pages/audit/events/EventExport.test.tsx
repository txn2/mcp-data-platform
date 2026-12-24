import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { renderWithQuery } from "@/test/applicationHarness";
import * as download from "@/lib/download";
import { EventsTab } from "../tabs/EventsTab";
import { savedText, willSave } from "./EventExport";
import { dayEnd, dayStart } from "./EventFilters";

// #3557: Export saved the 20 rows on screen and did not say so, and no filter
// reached an older period.

let list = { total: 831, total_capped: false };
let answer: () => Response;
const asked: URL[] = [];

beforeEach(() => {
  asked.length = 0;
  list = { total: 831, total_capped: false };
  window.history.replaceState({}, "", "/portal/admin");
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: string) => {
      const url = new URL(input, window.location.origin);
      asked.push(url);
      if (url.pathname.endsWith("/events/export")) return answer();
      if (url.pathname.endsWith("/events/filters")) {
        return Response.json({ users: [], tools: [], toolkit_kinds: [], connections: [], sources: [], event_kinds: [] });
      }
      if (url.pathname.endsWith("/events")) {
        const row = { id: "e1", timestamp: "2026-12-14T23:58:00Z", user_id: "dana@example.com", tool_name: "trino_query", success: true };
        return Response.json({ data: list.total ? [row] : [], page: 1, per_page: 20, ...list });
      }
      return Response.json({ tools: [] });
    }),
  );
});

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

const exports = () => asked.filter((u) => u.pathname.endsWith("/events/export"));
const last = () => {
  const reads = asked.filter((u) => u.pathname.endsWith("/audit/events"));
  return reads[reads.length - 1]!.searchParams;
};

describe("exporting events", () => {
  it("saves every event the filters match, and says what the file holds", async () => {
    const save = vi.spyOn(download, "saveBlob").mockImplementation(() => {});
    answer = () =>
      new Response("timestamp\n", {
        headers: { "X-Matching-Events": "24790", "X-Saved-Events": "10000", "X-Matching-Events-Capped": "false", "X-Oldest-Event": "2026-12-01T12:00:00Z" },
      });
    list = { total: 10_000, total_capped: true };
    renderWithQuery(<EventsTab />);
    expect(await screen.findByText("Export saves the newest 10,000 of 10,000+ matching events. Narrow the dates to save the rest.")).toBeInTheDocument();

    fireEvent.change(screen.getByLabelText("From"), { target: { value: "2026-12-01" } });
    fireEvent.change(screen.getByLabelText("To"), { target: { value: "2026-12-14" } });
    await waitFor(() => expect(last().get("end_time")).toBe(dayEnd("2026-12-14")));
    expect(last().get("start_time")).toBe(dayStart("2026-12-01"));

    fireEvent.click(screen.getByRole("button", { name: "Export CSV" }));
    expect(await screen.findByText("audit-events.csv saved")).toBeInTheDocument();
    expect(screen.getByRole("status")).toHaveTextContent(/It holds the newest 10,000 of 24,790 matching events, back to .*2026.*\. The file says so in its last line\./);
    expect(save).toHaveBeenCalledWith(expect.any(Blob), "audit-events.csv");

    const q = exports()[0]!.searchParams;
    expect(Object.fromEntries(q)).toEqual({ format: "csv", start_time: dayStart("2026-12-01"), end_time: dayEnd("2026-12-14") });

    // What was saved is about the filters it was saved with.
    fireEvent.change(screen.getByLabelText("Search events"), { target: { value: "dana" } });
    await waitFor(() => expect(screen.queryByText("audit-events.csv saved")).toBeNull());
  });

  it("says why an export failed, and saves nothing", async () => {
    const save = vi.spyOn(download, "saveBlob").mockImplementation(() => {});
    answer = () => Response.json({ detail: "failed to export audit events" }, { status: 500 });
    renderWithQuery(<EventsTab />);
    expect(await screen.findByText("Export saves all 831 matching events.")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Export JSON" }));
    expect(await screen.findByText("The events could not be exported")).toBeInTheDocument();
    expect(screen.getByText("failed to export audit events")).toBeInTheDocument();
    expect(save).not.toHaveBeenCalled();
    expect(screen.getByRole("button", { name: "Export JSON" })).toBeEnabled();
  });

  it("says the events could not be loaded, with a way to try again", async () => {
    let down = true;
    const serve = fetch;
    vi.stubGlobal("fetch", vi.fn(async (input: string) =>
      down && new URL(input, window.location.origin).pathname.endsWith("/audit/events") ? Response.json({ detail: "down" }, { status: 500 }) : serve(input),
    ));
    renderWithQuery(<EventsTab />);
    expect(await screen.findByText("The events could not be loaded")).toBeInTheDocument();
    down = false;
    fireEvent.click(screen.getByRole("button", { name: "Try again" }));
    expect(await screen.findByText("Export saves all 831 matching events.")).toBeInTheDocument();
  });

  it("offers nothing to export when nothing matches", async () => {
    list = { total: 0, total_capped: false };
    renderWithQuery(<EventsTab />);
    await waitFor(() => expect(asked.some((u) => u.pathname.endsWith("/audit/events"))).toBe(true));
    expect(screen.getByRole("button", { name: "Export CSV" })).toBeDisabled();
    expect(screen.queryByText(/Export saves/)).toBeNull();
  });
});

describe("the words", () => {
  it("counts one, all and too many", () => {
    expect(willSave(1)).toBe("Export saves the 1 matching event.");
    expect(willSave(10_000)).toBe("Export saves all 10,000 matching events.");
    const file = { name: "audit-events.json", matchingCapped: false, oldest: null };
    expect(savedText({ ...file, saved: 1, matching: 1 })).toBe("It holds the 1 matching event.");
    expect(savedText({ ...file, saved: 831, matching: 831 })).toBe("It holds all 831 matching events.");
    expect(savedText({ ...file, saved: 10_000, matching: 10_000, matchingCapped: true })).toBe(
      "It holds the newest 10,000 of more than 10,000 matching events. The file says so in its note.",
    );
  });

  it("takes a day as the reader's own day", () => {
    expect(new Date(dayStart("2026-12-14")!).getHours()).toBe(0);
    expect(new Date(dayEnd("2026-12-14")!).getDate()).toBe(14);
    expect(dayStart("")).toBeUndefined();
    expect(dayEnd("20266-12-14")).toBeUndefined();
  });
});
