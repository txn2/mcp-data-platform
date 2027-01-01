import { cleanup, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it } from "vitest";

import { closeDays, closedDays, entries, projectOf, seedLogs } from "@/mocks/data/logStore";
import { store } from "@/mocks/data/projectStore";
import { act, changes, endProjects, press, said, serveProjects, showProjects } from "@/test/projects";
import { isoDay } from "../work/workWords";
import { dayName, sayClosedReport } from "./closedWords";

// A logbook closed on a project up to a day (#3737), against the mock portal.

const DETAILS = "/projects/prj_web/details";
const now = new Date();
const lastMonth = isoDay(new Date(now.getFullYear(), now.getMonth(), 0));
const card = () => screen.findByRole("region", { name: "Logbooks" });
const sheet = () => screen.findByRole("dialog", { name: "Close days of Time" });
/** An hour on the project, on the last day of last month. */
const old = (id: string) => entries.push({ ...entries[0]!, id, kind: "project", item: "prj_web", day: lastMonth, values: { hours: 60, activity: "build" }, note: `Old ${id}` });

beforeEach(() => { seedLogs(); old("ent_old"); });
afterEach(() => { endProjects(); localStorage.clear(); });

describe("the days of a logbook", () => {
  it("are closed up to the last month by a Lead who saw what that covers", async () => {
    const sent = serveProjects();
    showProjects(DETAILS);
    await press("Close days of Time");
    const form = await sheet();
    // Of this project and those under it: on the 1st, yesterday's entry of another project is in the last month too.
    const covered = (id?: string): boolean => !!id && (id === "prj_web" || covered(store.get(id)?.summary.parent_id));
    const held = entries.filter((e) => e.log === "time" && e.day <= lastMonth && covered(projectOf(e.kind, e.item))).length;
    expect(await within(form).findByText(new RegExp(`^${held} entr(y|ies) up to ${dayName(lastMonth)}, `))).toBeInTheDocument();
    await act("Close days");
    await waitFor(() => expect(said()).toBe(`Time is closed up to ${dayName(lastMonth)}`));
    expect(sent.find((r) => r.method === "PUT")?.body).toEqual({ up_to: lastMonth, expected: held });
    expect(await within(await card()).findByText(`Closed up to ${dayName(lastMonth)} by Sarah Chen`)).toBeInTheDocument();
  });

  it("stay open where an entry was added since, and the new number is asked for", async () => {
    serveProjects();
    showProjects(DETAILS);
    await press("Close days of Time");
    const form = await sheet();
    const held = Number((await within(form).findByText(/^\d+ entr(y|ies) up to /)).textContent!.split(" ")[0]);
    old("ent_late");
    await act("Close days");
    expect(await within(form).findByRole("alert")).toHaveTextContent(`There are ${held + 1} entries up to that day now`);
    expect(await within(form).findByText(new RegExp(`^${held + 1} entries up to `))).toBeInTheDocument();
    expect(closedDays.size).toBe(0);
    await act("Close days");
    await waitFor(() => expect(said()).toBe(`Time is closed up to ${dayName(lastMonth)}`));
  });

  it("are opened again, except those that a project above has closed", async () => {
    closeDays("prj_web", "time", lastMonth);
    const sent = serveProjects();
    showProjects(DETAILS);
    await press("Change the closed days of Time");
    await act("Open all days");
    await waitFor(() => expect(said()).toBe("Time is open again"));
    expect(changes(sent)).toContain("DELETE /projects/prj_web/logs/time/closed");
    cleanup();

    const sub = [...store.values()].find((p) => p.summary.parent_id === "prj_web")!.summary;
    sub.role = "lead";
    closeDays("prj_web", "time", lastMonth);
    showProjects(`/projects/${sub.id}/details`);
    await press("Change the closed days of Time");
    await act("Open all days");
    await waitFor(() => expect(said()).toBe(`Time is closed up to ${dayName(lastMonth)}`));
  });

  it("are only said to a Member, whose entries of those days have no actions", async () => {
    closeDays("prj_web", "time", lastMonth);
    store.get("prj_web")!.summary.role = "member";
    entries.push({ ...entries[0]!, id: "ent_item", day: lastMonth, note: "Wrote the first text" });
    serveProjects();
    showProjects(DETAILS);
    expect(await within(await card()).findByText(/^Closed up to /)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /days of Time$/ })).toBeNull();
    cleanup();
    showProjects("/projects/prj_web/work/WEB-26");
    await press(/^Show \d+ more$/);
    const row = (await screen.findByText("Wrote the first text")).closest("tr")!;
    expect(row).toHaveTextContent(/Closed$/);
    expect(within(row).queryByRole("button")).toBeNull();
    expect(within((await screen.findByText("Text goes out with the right link now")).closest("tr")!).getByRole("button", { name: "Change this entry" })).toBeInTheDocument();
  });
});

describe("a report", () => {
  const line = "All days of this report are closed. Its entries can no longer change.";

  it("says under its table whether its days are closed", async () => {
    closeDays("prj_web", "time", lastMonth);
    serveProjects();
    const report = async (dates: string) => { cleanup(); showProjects(`/projects/prj_web/reports?log=time&dates=${dates}`); await screen.findByRole("table"); };
    await report("last");
    expect(await screen.findByText(line)).toBeInTheDocument();
    await report("all");
    expect(screen.getByText(`Closed up to ${dayName(lastMonth)}. Entries of later days can still change.`)).toBeInTheDocument();
    closedDays.clear();
    await report("last");
    expect(screen.queryByText(/closed/i)).toBeNull();
  });

  it("over projects that are closed up to different days names none", () => {
    expect(sayClosedReport({ period: "part" })).toBe("Some days of this report are closed, and others are still open.");
    expect([sayClosedReport({ period: "none" }), sayClosedReport(undefined)]).toEqual(["", ""]);
  });
});
