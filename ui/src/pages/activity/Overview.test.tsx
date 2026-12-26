import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse, type HttpHandler } from "msw";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { activityHandlers } from "@/mocks/handlers/activity";
import { callHandlers } from "@/mocks/handlers/calls";
import { sessionHandlers } from "@/mocks/handlers/sessions";
import { sharedHandlers } from "@/mocks/handlers/shared";
import { signIn } from "@/test/applicationHarness";
import { renderAt, serve } from "@/test/serve";
import { ActivityRoutes } from "./ActivityRoutes";

const SUMMARY = "/api/v1/portal/activity/summary";
const NONE = { calls: 0, failed: 0, median_ms: null, p95_ms: null };
const DAY = { from: "2026-12-23T05:00:00Z", to: "2026-12-24T05:00:00Z" };
const answer = (more: object) => http.get(SUMMARY, () => HttpResponse.json({ ...DAY, step: "day", total: NONE, before: null, parts: [{ ...DAY, ...NONE }], tools: [], tool_count: 0, slowest: [], retention_days: 90, ever: true, ...more }));

beforeEach(() => signIn("sarah.chen@example.com", false));
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

function open(search = "", ...first: HttpHandler[]) {
  const sent = serve(...first, ...activityHandlers, ...callHandlers, ...sessionHandlers, ...sharedHandlers);
  renderAt(`/activity${search}`, (at) => <ActivityRoutes route={at.currentPath.split("?")[0]!} {...at} />);
  return sent;
}

describe("The reader's activity in numbers (#3310)", () => {
  it("compares the calls with the time before, and leads to the ones that failed", async () => {
    const sent = open();
    expect(screen.getByRole("heading", { level: 1, name: "Activity" })).toBeInTheDocument();
    expect(await screen.findByText(/Data is kept for 90 days/)).toBeInTheDocument();
    expect(sent.some((s) => s.path.startsWith(`${SUMMARY}?f.at=7d`))).toBe(true);
    fireEvent.click(await screen.findByRole("link", { name: /, show Failed$/ }));
    await waitFor(() => expect(sent.some((s) => s.path.includes("/calls/list?") && s.path.includes("f.result=failed") && /f\.at=\d{4}-\d\d-\d\d\.\.\d{4}-\d\d-\d\d/.test(decodeURIComponent(s.path)))).toBe(true));
    expect(await screen.findByRole("tab", { name: "Calls", selected: true })).toBeInTheDocument();
  });

  it("leads to the calls of a tool that has any in the list, and names the others without a way to them", async () => {
    const sent = open();
    const query = await screen.findByRole("link", { name: /^Run a query/ });
    expect(within(query.closest("ul")!).getByText("Search").closest("button")).toBeNull();
    fireEvent.click(query);
    await waitFor(() => expect(sent.some((s) => s.path.includes("/calls/list?") && s.path.includes("f.tool=trino_query"))).toBe(true));
  });

  it("changes the time that is shown", async () => {
    const sent = open();
    fireEvent.click(await screen.findByRole("button", { name: /^24 h/ }));
    await waitFor(() => expect(sent.some((s) => s.path.startsWith(`${SUMMARY}?f.at=24h`))).toBe(true));
  });

  it("leads to the calls of the same hours that a number counts", async () => {
    const sent = open("?at=24h");
    fireEvent.click(await screen.findByRole("link", { name: /^Run a query/ }));
    const list = () => sent.map((s) => decodeURIComponent(s.path)).find((path) => path.includes("/calls/list?") && path.includes("f.tool=trino_query"));
    await waitFor(() => expect(list()).toMatch(/f\.at=[\d-]+T[\d:.]+Z\.\.[\d-]+T[\d:.]+Z/));
  });

  it("says that nothing ran in this time, and offers a longer one", async () => {
    const sent = open("?at=24h", answer({}));
    expect(await screen.findAllByText("No calls in this period.")).not.toHaveLength(0);
    expect(screen.getByText("No earlier data to compare with.")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Show 30 days" }));
    await waitFor(() => expect(sent.some((s) => s.path.startsWith(`${SUMMARY}?f.at=30d`))).toBe(true));
  });

  it("tells a person who never ran anything how to begin", async () => {
    open("", answer({ ever: false }));
    expect(await screen.findByText("No activity yet")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "How to connect an assistant" })).toBeInTheDocument();
  });

  it("says what did not load, and what still works", async () => {
    open("", http.get(SUMMARY, () => HttpResponse.json({ detail: "away" }, { status: 503 })));
    expect(await screen.findByText(/Your activity could not be loaded/)).toBeInTheDocument();
    expect(screen.getByText(/The Sessions and Calls tabs are still available\./)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Try again" })).toBeInTheDocument();
  });
});
