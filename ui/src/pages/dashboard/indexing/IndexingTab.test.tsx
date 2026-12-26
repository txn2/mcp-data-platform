import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import { hushToast, useToastState } from "@/lib/toast";
import { mockIndexing } from "@/mocks/data/indexing";
import { signIn } from "@/test/applicationHarness";
import { ADMIN, answers, openDashboard, press, where } from "../testPage";

beforeEach(() => signIn("sarah.chen@example.com", true));
afterEach(() => {
  cleanup();
  hushToast();
  vi.unstubAllGlobals();
  localStorage.removeItem("mock-persona");
});

const TAB = "/admin/audit/indexing";
const said = () => useToastState.getState().shown?.text;
const overview = (change: object) => answers("/index-jobs/overview", { ...mockIndexing(), ...change });
const refused = (path: string) => http.post(`${ADMIN}${path}`, () => HttpResponse.json({ detail: "The database is busy." }, { status: 503 }));
const more = async (item: string) => fireEvent.keyDown(await screen.findByRole("button", { name: `More for ${item}` }), { key: "Enter" });

it("groups what failed by the reason, and says what the service said", async () => {
  openDashboard(TAB);
  expect(await screen.findByText(/^10 items failed\./)).toBeInTheDocument();
  await more("Q4 Revenue Dashboard");
  await press("menuitem", "What the service said");
  await more("Q4 Revenue Dashboard");
  expect(await screen.findByRole("menuitem", { name: "Hide what the service said" })).toBeInTheDocument();
  await press("menuitem", "Open the asset");
  expect(where()).toMatch(/^\/admin\/assets\//);
});

it("tries one item again, and all of one reason", async () => {
  const sent = openDashboard(TAB);
  await press("button", "Try again: Q4 Revenue Dashboard");
  await waitFor(() => expect(said()).toBe("1 item is being indexed again"));
  await press("button", /^Try all again: The text is longer/);
  await waitFor(() => expect(said()).toMatch(/items are being indexed again$/));
  const bodies = sent.filter((s) => s.path.endsWith("/failed/bulk")).map((s) => s.body);
  expect(bodies).toEqual([{ action: "retry", keys: [expect.any(String)] }, { action: "retry", reason: expect.any(String) }]);
});

it("asks before an item is taken off, and says when it is still there", async () => {
  openDashboard(TAB, refused("/index-jobs/failed/bulk"));
  await more("Query playbook for 2026.pdf");
  await press("menuitem", "Take it off this list…");
  expect(await screen.findByRole("dialog", { name: "Take it off this list?" })).toHaveTextContent("This does not index it.");
  await press("button", "Take off the list");
  expect(await screen.findByText("It is still on the list: The database is busy.")).toBeInTheDocument();
});

it("takes an item off the list", async () => {
  openDashboard(TAB);
  await more("Query playbook for 2026.pdf");
  await press("menuitem", "Take it off this list…");
  await press("button", "Take off the list");
  await waitFor(() => expect(said()).toBe("Taken off the list"));
});

it("indexes what is missing of one kind, and says when that did not start", async () => {
  openDashboard(TAB);
  await press("button", "Index the missing: Assets");
  await waitFor(() => expect(said()).toMatch(/will be indexed again$/));
  cleanup();
  openDashboard(TAB, refused("/index-jobs/reindex"));
  await press("button", "Index the missing: Knowledge pages");
  await waitFor(() => expect(said()).toBe("Not started: The database is busy."));
});

it("asks before the rules are applied to every resource", async () => {
  const sent = openDashboard(TAB);
  await press("button", "Apply the rules again…");
  expect(await screen.findByRole("dialog", { name: "Apply the rules again?" })).toHaveTextContent("all 2,381 resources");
  await press("button", "Apply the rules");
  expect(await screen.findByText(/^Started .+ You can leave this page\.$/)).toBeInTheDocument();
  expect(sent.some((s) => s.method === "POST" && s.path.endsWith("/resources/index/reclassify"))).toBe(true);
});

it("says that there is no embedding service, and offers nothing that needs one", async () => {
  localStorage.setItem("mock-persona", "no-database");
  openDashboard(TAB);
  expect(await screen.findByText("There is no embedding service.")).toBeInTheDocument();
  expect(screen.queryByText("Could not be indexed")).toBeNull();
  expect(screen.queryByRole("button", { name: /^Index the missing/ })).toBeNull();
});

it("says since when the service has not answered", async () => {
  openDashboard(TAB, overview({ service: { state: "not_answering", last_at: new Date(Date.now() - 3_600_000).toISOString() }, failed: 0, reasons: [] }));
  expect(await screen.findByText("The embedding service has not answered for 1 hour.")).toBeInTheDocument();
  expect(screen.getByText("Nothing failed.")).toBeInTheDocument();
});

const MANUAL = "Store operations manual, 2026 edition, with the appendices of all regions and the checklists for opening and closing (final).pdf";

it("leads from a failed item to its runs, and from a run to its item", async () => {
  openDashboard(`${TAB}?at=24h`);
  await more(MANUAL);
  await press("menuitem", "See its runs");
  expect(where()).toBe(`${TAB}?f.item=resources/res-manual&at=24h`);
  expect(await screen.findByRole("button", { name: `Remove Item: ${MANUAL}` })).toBeInTheDocument();
  const table = await screen.findByRole("table");
  await waitFor(() => expect(within(table).getAllByRole("link")).toHaveLength(1));
  fireEvent.click(within(table).getByRole("link", { name: MANUAL }));
  expect(where()).toBe("/admin/resources/res-manual");
});

it("shows every run, and only what a reason led to", async () => {
  openDashboard(`${TAB}?f.st=failed`);
  expect(await screen.findByRole("button", { name: "Remove Result: Failed" })).toBeInTheDocument();
  const table = await screen.findByRole("table");
  expect(within(table).queryByText("Succeeded")).toBeNull();
});
