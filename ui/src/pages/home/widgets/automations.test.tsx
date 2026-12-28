import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import type { ListedAutomation } from "@/api/automations/types";
import { hushToast } from "@/lib/toast";
import { automations as store, listed, ME, resetMockAutomations } from "@/mocks/data/automations/store";
import { signIn } from "@/test/applicationHarness";
import { automations } from "./automations";
import { asked, show } from "./testSections";

beforeEach(() => {
  signIn(ME, true);
  resetMockAutomations();
});
afterEach(() => {
  cleanup();
  hushToast();
  localStorage.removeItem("mock-persona");
  vi.unstubAllGlobals();
});

const rows = async () => (await screen.findAllByRole("listitem")).map((li) => li.textContent);
const row = (more: Partial<ListedAutomation>): ListedAutomation => ({ ...listed(store[0]!), owner: ME, state: "working", attention: false, can_change: true, library: false, cannot_run: undefined, ...more });
const only = (...items: ListedAutomation[]) => http.get("*/scripts/list", () => HttpResponse.json({ items, total: items.length }));
const FAILED: ListedAutomation["last_run"] = { id: "r1", status: "failed", created_at: new Date().toISOString(), failure: { message: "the warehouse did not answer" } } as ListedAutomation["last_run"];

it("asks for the person's own, those that need attention first and then the next to run", async () => {
  const sent = show("automations", automations);
  await rows();
  expect(asked(sent, "/scripts/list")).toEqual(["f.show=yours&sort=next_run&first=attention&per_page=5"]);
});

it("asks for what each setting says", async () => {
  const all = show("automations", automations, { show: "all", sort: "last", failed: false, n: 3 });
  await rows();
  expect(asked(all, "/scripts/list")).toEqual(["sort=-last_run&per_page=3"]);
  cleanup();
  const bad = show("automations", automations, { show: "attention", sort: "name" });
  await rows();
  expect(asked(bad, "/scripts/list")).toEqual(["f.show=attention&sort=name&first=attention&per_page=5"]);
});

it("says in red why one failed, until somebody looked at it", async () => {
  show("automations", automations, {}, only(row({ id: "a", display_name: "Sales report", state: "failed", attention: true, last_run: FAILED }), row({ id: "b", display_name: "Stock", state: "failed", last_run: { ...FAILED!, looked_at: new Date().toISOString() } })));
  const [bad, seen] = await screen.findAllByText(/the warehouse did not answer/);
  expect(bad).toHaveClass("text-destructive");
  expect(seen).not.toHaveClass("text-destructive");
  expect(seen).toHaveTextContent(/looked at/);
});

it("names the owner of another person's, and says what starts one without a plan", async () => {
  show("automations", automations, { show: "all" }, only(row({ id: "a", display_name: "Sign-ups", owner: "lisa.chang@example.com", schedules: [], next_run_at: undefined, starts: [{ type: "form", count: 1, on: 1 }] })));
  expect(await screen.findByRole("listitem")).toHaveTextContent(/form/i);
  await waitFor(() => expect(screen.getByRole("listitem")).toHaveTextContent("· Lisa Chang"));
});

it("has a button only where the setting is on and the person may run it", async () => {
  const items = only(row({ id: "a", display_name: "Mine" }), row({ id: "b", display_name: "Theirs", can_change: false }), row({ id: "c", display_name: "Shared code", library: true }));
  show("automations", automations, {}, items);
  await rows();
  expect(screen.queryByRole("button")).toBeNull();
  cleanup();
  show("automations", automations, { run: true }, items);
  await rows();
  expect(screen.getAllByRole("button").map((b) => b.getAttribute("aria-label"))).toEqual(["Run Mine now"]);
});

it("asks before it runs one, and then says that it is running", async () => {
  const sent = show("automations", automations, { run: true, show: "all", sort: "name", failed: false });
  const button = (await screen.findAllByRole("button", { name: /^Run .* now$/ }))[0]!;
  const name = button.getAttribute("aria-label")!.replace(/^Run | now$/g, "");
  fireEvent.click(button);
  fireEvent.click(within(await screen.findByRole("dialog")).getByRole("button", { name: "Run now" }));
  await waitFor(() => expect(sent.some((s) => s.method === "POST" && /\/scripts\/[^/]+\/runs$/.test(s.path))).toBe(true));
  await waitFor(() => expect(screen.getAllByRole("listitem").find((li) => li.textContent?.includes(name))).toHaveTextContent("Running now"));
});

it("reads again every five seconds while one runs, and stops when none does", async () => {
  vi.useFakeTimers({ shouldAdvanceTime: true });
  try {
    let state: ListedAutomation["state"] = "running";
    const sent = show("automations", automations, {}, http.get("*/scripts/list", () => HttpResponse.json({ items: [row({ state })], total: 1 })));
    await rows();
    expect(asked(sent, "/scripts/list")).toHaveLength(1);
    state = "working";
    await vi.advanceTimersByTimeAsync(5_100);
    await waitFor(() => expect(asked(sent, "/scripts/list")).toHaveLength(2));
    await vi.advanceTimersByTimeAsync(20_000);
    expect(asked(sent, "/scripts/list")).toHaveLength(2);
  } finally {
    vi.useRealTimers();
  }
});

it("says what belongs in it while it is empty", async () => {
  show("automations", automations, {}, only());
  expect(await screen.findByText(/You have no automations yet\. Create one/)).toBeInTheDocument();
  cleanup();
  show("automations", automations, { show: "attention" }, only());
  expect(await screen.findByText("No automation needs attention.")).toBeInTheDocument();
});
