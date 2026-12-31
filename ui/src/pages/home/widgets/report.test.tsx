import { cleanup, screen } from "@testing-library/react";
import { http, HttpResponse, type HttpHandler } from "msw";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import type { SavedReport } from "@/api/portal/hooks/savedReports";
import { seedLogs } from "@/mocks/data/logStore";
import { ME } from "@/mocks/data/projectStore";
import { kept } from "@/mocks/handlers/savedReports";
import { signIn } from "@/test/applicationHarness";
import { report } from "./report";
import { asked, show } from "./testSections";

const saved: SavedReport = { id: "rep_1", name: "Open work", look: { log: "work_items", show: "count", rows: "person", columns: "state", dates: "all" }, owner: { email: ME, name: "Sarah Chen" }, shared: "", can_change: true, can_delete: true };

beforeEach(() => { signIn(ME, true); seedLogs(); kept.push(structuredClone(saved)); });
afterEach(() => { cleanup(); kept.length = 0; vi.unstubAllGlobals(); });

const draw = (settings: object = {}, ...first: HttpHandler[]) => show("report", report, { report: "rep_1", ...settings }, ...first);
const GONE = "Nothing to show. The report is no longer available, or nothing matches it.";
const answers = (status: number) => http.get("*/log-report", () => HttpResponse.json({ detail: "no" }, { status }));

it("shows the figures of the report as its page asks for them, and leads to it", async () => {
  const sent = draw();
  const link = await screen.findByRole("link", { name: /^Open report/ });
  expect(link).toHaveAttribute("href", expect.stringMatching(/\/work\?saved=rep_1&log=work_items&show=count&rows=person&columns=state&dates=all#reports$/));
  const [query] = asked(sent, "/log-report");
  expect(Object.fromEntries(new URLSearchParams(query))).toMatchObject({ log: "work_items", show: "count", rows: "person", columns: "state" });
  expect(screen.getByText("Sarah Chen")).toBeInTheDocument();
  cleanup();
  draw({ as: "table" });
  expect(await screen.findByRole("columnheader", { name: "To Do" })).toBeInTheDocument();
});

it("of a report that is deleted or no longer shared says so, and asks for no figure", async () => {
  kept.length = 0;
  const sent = draw();
  expect(await screen.findByText(GONE)).toBeInTheDocument();
  expect(asked(sent, "/log-report").filter((q) => q.includes("log=work_items"))).toEqual([]);
});

it.each([400, 403, 404])("of a logbook or field that is gone or refused (%d) says so, and shows no figure", async (status) => {
  draw({}, answers(status));
  expect(await screen.findByText(GONE)).toBeInTheDocument();
});

it("that could not be read is not one that is gone", async () => {
  draw({}, answers(503));
  expect(await screen.findByText("Not loaded")).toBeInTheDocument();
});

it("that is not chosen yet says where reports come from", async () => {
  draw({ report: "" });
  expect(await screen.findByText(/^Select a saved report/)).toBeInTheDocument();
});
