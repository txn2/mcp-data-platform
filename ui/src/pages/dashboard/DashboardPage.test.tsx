import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import { mockApiActivity, mockCallActivity } from "@/mocks/data/dashboard";
import { signIn } from "@/test/applicationHarness";
import { ADMIN, answers, openDashboard, press, where } from "./testPage";

beforeEach(() => signIn("sarah.chen@example.com", true));
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  localStorage.removeItem("mock-persona");
});

const attention = (items: object[], not_checked: object[] = []) => answers("/dashboard/attention", { checked_at: new Date().toISOString(), items, not_checked });

it("says first what is wrong, since when, and leads to where it is repaired", async () => {
  openDashboard();
  await screen.findByRole("heading", { name: "5 items need attention" });
  const box = screen.getByRole("region", { name: "Needs attention" });
  fireEvent.click(within(box).getByRole("button", { name: "Show" }));
  expect(within(box).getByText("File storage does not respond")).toBeInTheDocument();
  expect(within(box).getByText(/^Since .+ Files cannot be opened or saved\.$/)).toBeInTheDocument();
  await press("button", "View requests");
  expect(where()).toBe("/admin/audit/api/acme-billing-api?at=1h");
});

it("marks the tab that a problem is on, and folds the problems away on it", async () => {
  openDashboard("/admin/audit/events");
  expect(await screen.findByRole("tab", { name: /Health.*needs attention/i })).toBeInTheDocument();
  await waitFor(() => expect(screen.queryByText("File storage does not respond")).toBeNull());
  await press("button", "Show");
  expect(screen.getByText("File storage does not respond")).toBeInTheDocument();
});

it("says that nothing needs attention, and what could not be checked", async () => {
  openDashboard("/admin", attention([], [{ what: "copies", why: "no_answer" }]));
  expect(await screen.findByText("No problems found.")).toBeInTheDocument();
  expect(screen.getByText(/Instances cannot be checked because the metrics server does not respond\./)).toBeInTheDocument();
});

it("checks again without what was found a minute ago", async () => {
  const sent = openDashboard();
  await press("button", "Check again");
  await waitFor(() => expect(sent.some((s) => s.path.endsWith("/dashboard/attention?fresh=true"))).toBe(true));
});

it("words every problem the platform can find", async () => {
  const at = new Date(Date.now() - 3_600_000).toISOString();
  openDashboard("/admin", attention([
    { kind: "tool_failing", tab: "mcp", tool: { tool: "trino_query", title: "Run a query", calls: 40, failed: 22, usual: 1 } },
    { kind: "mail_not_set_up", tab: "deliveries", count: 1, mail_server: "none", kept_days: 7 },
    { kind: "mail_not_set_up", tab: "deliveries", count: 2, mail_server: "off", kept_days: 7 },
    { kind: "emails_not_sent", tab: "deliveries", count: 52, reason_name: "The mail server does not respond", at },
    { kind: "messages_not_sent", tab: "deliveries", count: 1, reason_name: "The channel was deleted", at },
    { kind: "copy_restarted", tab: "health", count: 1, at, others: 2 },
    { kind: "connection_failing", tab: "api", name: "store", connection: { connection: "store", requests: 100, failed: 50, usual: 0 } },
    { kind: "clock_is_wrong", tab: "health", count: 3 },
  ]));
  fireEvent.click(await screen.findByRole("button", { name: "Show" }));
  for (const words of [
    "“Run a query” fails more often than usual", "22 of 40 calls failed in the last hour. Usual number of failures: about 1.", "No mail server is configured", "Email is turned off", "1 email waiting. Emails are discarded after 7 days.",
    "52 emails were not sent", "1 message to a channel was not sent", "One instance restarted 1 hour ago", "2 other instances are running.", "Every second request to store fails", "Previously, none failed.", "Another problem was found",
  ]) expect(await screen.findByText(words)).toBeInTheDocument();
  await press("button", "View failed calls");
  expect(where()).toBe("/admin/audit/events?f.at=1h&f.event=mcp_tool_call&f.event=apigateway_invoke&f.st=failed&f.tool=trino_query");
});

/** An address without its filter by time, and that time. */
function parted(address: string) {
  const at = /f\.at=([^&]*)&/.exec(address);
  return { path: address.replace(at?.[0] ?? "", ""), at: decodeURIComponent(at?.[1] ?? "") };
}

it("leads from a number to the rows behind it, for the same time", async () => {
  openDashboard("/admin?at=24h");
  const { failed } = mockCallActivity("24h").now;
  await press("link", `${failed}, show Failed`);
  const { path, at } = parted(where());
  expect(path).toBe("/admin/audit/events?f.event=mcp_tool_call&f.event=apigateway_invoke&f.st=failed");
  const [from, until] = at.split("..").map((t) => new Date(t));
  // The chart's 24 hours begin at a full one, and the list is given the same.
  expect(from!.getMinutes()).toBe(0);
  expect(from!.getTime()).toBeGreaterThan(until!.getTime() - 24 * 3_600_000);
});

it("keeps the chosen time in the address, for this tab and the others", async () => {
  openDashboard();
  await press("button", /^24 hours/);
  expect(where()).toBe("/admin?at=24h");
  fireEvent.mouseDown(screen.getByRole("tab", { name: /^Health/ }));
  expect(where()).toBe("/admin/audit/health?at=24h");
});

it("says that calls are not recorded", async () => {
  localStorage.setItem("mock-persona", "no-database");
  openDashboard();
  expect(await screen.findByText("Calls are not recorded")).toBeInTheDocument();
  expect(screen.queryByText("Top Tools")).toBeNull();
});

it("keeps the page when the numbers do not come, and asks again", async () => {
  let down = true;
  openDashboard("/admin", http.get(`${ADMIN}/dashboard/mcp`, () => (down ? HttpResponse.json({ detail: "x" }, { status: 500 }) : undefined)));
  expect(await screen.findByText("The call data could not be loaded")).toBeInTheDocument();
  expect(await screen.findByRole("region", { name: "Needs attention" })).toBeInTheDocument();
  down = false;
  await press("button", "Try again");
  expect(await screen.findByText("Top Tools")).toBeInTheDocument();
});

it("shows the newest failed calls, and one of them whole", async () => {
  openDashboard();
  expect(await screen.findByText(/^Latest failed calls, last 7 days$/)).toBeInTheDocument();
  // Whichever is newest: which of the mock calls that is depends on the hour.
  const newest = await waitFor(() => screen.getAllByRole("link").flatMap((a) => [...a.querySelectorAll("time")])[0] ?? Promise.reject(new Error("no call is listed")));
  const at = newest.title;
  fireEvent.click(newest);
  await waitFor(() => expect(screen.getByRole("dialog")).toHaveTextContent(at));
});

it("says so where an address names no tab", async () => {
  openDashboard("/admin/audit/nothing");
  expect(await screen.findByText(/not found|no such/i)).toBeInTheDocument();
});

it("shows the requests of one connection and of one endpoint, and the way back up", async () => {
  openDashboard("/admin/audit/api");
  await press("link", /^acme-erp-api/);
  expect(where()).toBe("/admin/audit/api/acme-erp-api");
  fireEvent.click((await screen.findAllByRole("link", { name: /^GET \/v1\/invoices/ }))[0]!);
  expect(where()).toContain("/admin/audit/api/acme-erp-api?endpoint=");
  await press("link", "All connections");
  expect(where()).toBe("/admin/audit/api");
});

it("says that a connection is not there, and that there is no metrics server", async () => {
  openDashboard("/admin/audit/api/shop");
  expect(await screen.findByText("The connection “shop” does not exist")).toBeInTheDocument();
  cleanup();
  localStorage.setItem("mock-persona", "no-database");
  openDashboard("/admin/audit/api");
  expect(await screen.findByText(/Data about API requests/)).toBeInTheDocument();
});

it("shows what the platform depends on and all instances, the one in trouble first", async () => {
  openDashboard("/admin/audit/health");
  expect(await screen.findByText(/^Not responding for \d+ minutes\. /)).toBeInTheDocument();
  expect(screen.getByText("Memory almost full")).toBeInTheDocument();
  expect(screen.getByText("2 need attention, 1 working")).toBeInTheDocument();
  await press("button", /^Show charts for .*9wlzt$/);
  expect(await screen.findByRole("button", { name: /^Hide charts for/ })).toBeInTheDocument();
});

it("knows what it depends on without a metrics server", async () => {
  localStorage.setItem("mock-persona", "no-database");
  openDashboard("/admin/audit/health");
  expect(await screen.findByText("Database")).toBeInTheDocument();
  expect(screen.queryByText("Memory almost full")).toBeNull();
});

it("compares nothing where days were not measured", async () => {
  const week = mockApiActivity("7d")!;
  const steps = week.steps.map((s, i) => (i === 1 || i === 2 ? { ...s, measured: false } : s));
  openDashboard("/admin/audit/api?at=7d", http.get(`${ADMIN}/dashboard/api`, () => HttpResponse.json({ ...week, steps })));
  expect(await screen.findByText("2 of 7 days were not measured, so no comparison is shown.")).toBeInTheDocument();
  expect(screen.getAllByText("No comparison").length).toBeGreaterThan(2);
});

it("leads from the bar of an hour to the calls of that hour", async () => {
  openDashboard("/admin/audit/mcp?at=24h");
  const chart = await screen.findByRole("slider", { name: /^Activity/ });
  for (let i = 0; i < 24 && !where().includes("/events"); i++) {
    fireEvent.keyDown(chart, { key: "Enter" });
    if (!where().includes("/events")) fireEvent.keyDown(chart, { key: "ArrowLeft" });
  }
  const [from, to] = new URLSearchParams(window.location.search).get("f.at")!.split("..").map(Date.parse);
  expect(to! - from!).toBe(60 * 60_000);
});
