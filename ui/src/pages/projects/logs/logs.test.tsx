import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { entries, logs, seedLogs } from "@/mocks/data/logStore";
import { ME, store } from "@/mocks/data/projectStore";
import { findItem } from "@/mocks/data/workStore";
import { act, button, endProjects, menu, pick, press, said, serveProjects, showProjects, type, undo, wasChanged } from "@/test/projects";

// Logbooks on a project, an epic and a work item (#3712), against the mock portal.

const ITEM = "/projects/prj_web/work/WEB-26";
const EPIC = "/projects/prj_web/work/WEB-2";
const API = "*/api/v1/portal";
/** What is recorded in one logbook has a card under its name (#3736). */
const card = (log = "Time") => screen.findByRole("region", { name: new RegExp(`^${log} \\d+ entr`) });
const mine = () => entries.filter((e) => e.item === "kp_wi_26");
const rowOf = async (text: string | RegExp) => within(await card()).getAllByText(text)[0]!.closest("tr")!;
const dialog = (name = "Add entry") => screen.findByRole("dialog", { name });
const refused = (body: object, status = 400) => () => HttpResponse.json(body, { status });

beforeEach(seedLogs);
afterEach(() => { endProjects(); localStorage.clear(); vi.unstubAllGlobals(); });

describe("the entries on a work item", () => {
  it("are listed with their total, whose they are, and who left", async () => {
    serveProjects();
    showProjects(ITEM);
    const c = await card();
    expect(c).toHaveTextContent("Time 10 entries");
    expect(c).toHaveTextContent("18h");
    expect(within(c).getAllByRole("row")).toHaveLength(9);
    expect(within(await rowOf("Text goes out with the right link now")).getByText("assistant")).toHaveAttribute("title", "Recorded by an assistant for Sarah Chen");
    await press("Show 2 more");
    // Somebody who has left has no name in the portal.
    expect(await screen.findByText("omar.reyes@example.com")).toBeInTheDocument();
  });

  it("are a list on a phone, and are changed from it", async () => {
    vi.stubGlobal("innerWidth", 390);
    serveProjects();
    showProjects(ITEM);
    const c = await card();
    expect(within(c).queryByRole("table")).toBeNull();
    const line = (await within(c).findByText("Text goes out with the right link now")).closest("li")!;
    expect(line).toHaveTextContent(/Sarah Chen/);
    fireEvent.click(within(line).getByRole("button", { name: "Change this entry" }));
    expect(await dialog("Change entry")).toBeInTheDocument();
  });

  it("say so when they cannot be read, and are read again on request", async () => {
    let down = true;
    serveProjects(http.get(`${API}/log-entries`, () => (down ? HttpResponse.json({ detail: "down" }, { status: 500 }) : undefined)));
    showProjects(ITEM);
    await screen.findByText("The entries could not be loaded");
    down = false;
    await press("Try again");
    expect(await screen.findByText("Text goes out with the right link now")).toBeInTheDocument();
  });

  it("are recorded with the reader, today and the last choices", async () => {
    const sent = serveProjects();
    showProjects(ITEM);
    await press("Add entry");
    const form = await dialog();
    fireEvent.change(await within(form).findByRole("textbox", { name: /^Hours/ }), { target: { value: "1:30" } });
    await pick(/^Activity/, "Design");
    await type(/^Note/, "Drew the page");
    await act("Save");
    await waitFor(() => expect(mine()).toHaveLength(11));
    expect(mine()[10]).toMatchObject({ person: ME, values: { hours: 90, activity: "design" }, note: "Drew the page", by: ME });
    expect(sent.filter((r) => r.method === "POST" && r.path.endsWith("/log-entries"))).toHaveLength(1);
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(await card()).toHaveTextContent("Time 11 entries");

    await press("Add entry");
    // The choice is kept for the next one, the amount and the note are not.
    const next = await dialog();
    await waitFor(() => expect(within(next).getByRole("combobox", { name: /^Activity/ })).toHaveTextContent("Design"));
    expect(within(next).getByRole("textbox", { name: /^Hours/ })).toHaveValue("");
    expect(within(next).getByRole("textbox", { name: /^Note/ })).toHaveValue("");
  });

  it("can be taken back once recorded", async () => {
    serveProjects();
    showProjects(ITEM);
    await press("Add entry");
    fireEvent.change(await within(await dialog()).findByRole("textbox", { name: /^Hours/ }), { target: { value: "2h" } });
    await pick(/^Activity/, "Build");
    await act("Save");
    await waitFor(() => expect(mine()).toHaveLength(11));
    await waitFor(() => expect(said()).toBeTruthy());
    undo();
    await waitFor(() => expect(mine()).toHaveLength(10));
  });

  it("need the required fields, and show a refusal at its field", async () => {
    serveProjects(http.post(`${API}/log-entries`, refused({ detail: "Hours: write it as 1h 30m, 1.5h, 90m or 1:30", entry: 0, field: "hours" })));
    showProjects(ITEM);
    await press("Add entry");
    const form = await dialog();
    await within(form).findByRole("textbox", { name: /^Hours/ });
    await act("Save");
    expect(mine()).toHaveLength(10);
    expect(within(form).getAllByRole("alert").length).toBeGreaterThan(0);
    fireEvent.change(within(form).getByRole("textbox", { name: /^Hours/ }), { target: { value: "1h" } });
    await pick(/^Activity/, "Build");
    await act("Save");
    expect(await within(form).findByText("Write it as 1h 30m, 1.5h, 90m or 1:30")).toHaveAttribute("role", "alert");
    expect(within(form).getByRole("textbox", { name: /^Hours/ })).toHaveValue("1h");
    fireEvent.change(within(form).getByRole("textbox", { name: /^Hours/ }), { target: { value: "2h" } });
    await waitFor(() => expect(within(form).queryByText("Write it as 1h 30m, 1.5h, 90m or 1:30")).toBeNull());
  });

  it("are not recorded twice without a question", async () => {
    serveProjects();
    showProjects(ITEM);
    await press("Add entry");
    fireEvent.change(await within(await dialog()).findByRole("textbox", { name: /^Hours/ }), { target: { value: "90m" } });
    await pick(/^Activity/, "Build");
    await act("Save");
    const asked = await dialog("Record it again?");
    expect(asked).toHaveTextContent("Sarah Chen, today, Hours: 1h 30m, Activity: Build");
    expect(mine()).toHaveLength(10);
    fireEvent.click(within(asked).getByRole("button", { name: "Record again" }));
    await waitFor(() => expect(mine()).toHaveLength(11));
  });

  it("are changed in place, and the change can be taken back", async () => {
    serveProjects();
    showProjects(ITEM);
    const row = await rowOf("Went through the wording with the store managers");
    fireEvent.click(within(row).getByRole("button", { name: "Change this entry" }));
    const form = await dialog("Change entry");
    const hours = await within(form).findByRole("textbox", { name: /^Hours/ });
    expect(hours).toHaveValue("1h");
    fireEvent.change(hours, { target: { value: "2h" } });
    await act("Save");
    const it = () => mine().find((e) => e.id === "ent_2")!;
    await waitFor(() => expect(it().values.hours).toBe(120));
    await waitFor(() => expect(said()).toBeTruthy());
    undo();
    await waitFor(() => expect(it().values.hours).toBe(60));
  });

  it("keep what was typed when somebody else changed one first", async () => {
    serveProjects(http.patch(`${API}/log-entries/:id`, () => wasChanged("priya.patel@example.com")));
    showProjects(ITEM);
    fireEvent.click(within(await rowOf("Went through the wording with the store managers")).getByRole("button", { name: "Change this entry" }));
    const form = await dialog("Change entry");
    fireEvent.change(await within(form).findByRole("textbox", { name: /^Hours/ }), { target: { value: "3h" } });
    await act("Save");
    await within(form).findByRole("alert");
    expect(within(form).getByRole("textbox", { name: /^Hours/ })).toHaveValue("3h");
  });

  it("are deleted at once, and put back by Undo", async () => {
    serveProjects();
    showProjects(ITEM);
    fireEvent.click(within(await rowOf("Went through the wording with the store managers")).getByRole("button", { name: "Delete this entry" }));
    await waitFor(() => expect(mine()).toHaveLength(9));
    await waitFor(() => expect(said()).toBe("Entry deleted"));
    await waitFor(async () => expect(await card()).toHaveTextContent("17h"));
    undo();
    await waitFor(() => expect(mine()).toHaveLength(10));
    await waitFor(async () => expect(await card()).toHaveTextContent("18h"));
  });

  it("are in its history, with the values before a change", async () => {
    serveProjects();
    showProjects(ITEM);
    fireEvent.click(within(await rowOf("Went through the wording with the store managers")).getByRole("button", { name: "Change this entry" }));
    fireEvent.change(await within(await dialog("Change entry")).findByRole("textbox", { name: /^Hours/ }), { target: { value: "2h" } });
    await act("Save");
    fireEvent.mouseDown(await screen.findByRole("tab", { name: "History" }), { button: 0 });
    await press(/changed an entry in Time/);
    expect(await screen.findByText("Hours: 1h")).toBeInTheDocument();
    expect(screen.getByText("Hours: 2h")).toBeInTheDocument();
    // An entry is changed in its own row, not put back from here.
    expect(screen.queryByRole("button", { name: /^Restore previous/ })).toBeNull();
  });

  it("in two currencies are two figures, and a link opens outside", async () => {
    serveProjects();
    showProjects("/projects/prj_web/work/WEB-29");
    const c = await card("Site visits");
    expect(c).toHaveTextContent("Distance 35.5 milesTravel cost 60.50 EUR, 185.00 USD");
    expect(within(c).getByRole("link", { name: "https://photos.example.com/stores" })).toHaveAttribute("rel", "noopener noreferrer");
  });

  it("keep the value of a field that is retired, and are changed and put back around it", async () => {
    logs.find((l) => l.key === "time")!.fields.find((f) => f.key === "activity")!.retired = true;
    const one = mine().find((e) => e.person === ME && e.note === "Text goes out with the right link now")!;
    const { hours } = one.values;
    const sent = serveProjects();
    showProjects(ITEM);
    const line = await rowOf("Text goes out with the right link now");
    expect(line).toHaveTextContent("1h 30mBuild");
    fireEvent.click(within(line).getByRole("button", { name: "Change this entry" }));
    const form = await dialog("Change entry");
    expect(within(form).queryByRole("combobox", { name: /^Activity/ })).toBeNull();
    fireEvent.change(await within(form).findByRole("textbox", { name: /^Hours/ }), { target: { value: "2h" } });
    await act("Save");
    const now = () => entries.find((e) => e.id === one.id)!.values;
    await waitFor(() => expect(now()).toEqual({ hours: 120, activity: "build" }));
    await waitFor(() => expect(said()).toBe("Entry changed"));
    undo();
    await waitFor(() => expect(now()).toEqual({ hours, activity: "build" }));
    // Only what changed is sent, both times.
    expect(sent.filter((r) => r.method === "PATCH").map((r) => Object.keys((r.body as { values: object }).values))).toEqual([["hours"], ["hours"]]);
  });
});

describe("who records", () => {
  it("is nobody but themselves for a Member, where only Leads record for others", async () => {
    store.get("prj_web")!.summary.role = "member";
    serveProjects();
    showProjects(ITEM);
    await press("Add entry");
    const form = await dialog();
    expect(await within(form).findByText("Leads can record entries for others.")).toBeInTheDocument();
    await waitFor(() => expect(within(form).getByLabelText(/^Person/)).toBeDisabled());
  });

  it("is no Viewer: there is no button to add one, and the entries are read", async () => {
    store.get("prj_web")!.summary.role = "viewer";
    serveProjects();
    showProjects(ITEM);
    await card();
    expect(screen.queryByRole("button", { name: /^Add (entry|Time)$/ })).toBeNull();
    expect(screen.queryByRole("button", { name: "Change this entry" })).toBeNull();
  });

  it("is nobody on an archived item, whose entries stay", async () => {
    findItem(undefined, "kp_wi_26")!.archived_at = "2026-12-01T09:00:00Z";
    serveProjects();
    showProjects(ITEM);
    await card();
    expect(screen.queryByRole("button", { name: /^Add (entry|Time)$/ })).toBeNull();
    expect(screen.queryByRole("button", { name: "Delete this entry" })).toBeNull();
  });
});

describe("elsewhere in a project", () => {
  it("an epic lists its own entries and those of its work items, with what each is on", async () => {
    serveProjects();
    showProjects(EPIC);
    const c = await card();
    expect(await within(c).findByRole("columnheader", { name: "On" })).toBeInTheDocument();
    const to = within(c).getAllByRole("link", { name: /Confirmation text/ })[0]!;
    fireEvent.click(to);
    await waitFor(() => expect(window.location.pathname).toMatch(/\/projects\/prj_web\/work\/WEB-26$/));
  });

  it("the project's own page records on the project itself", async () => {
    serveProjects();
    showProjects("/projects/prj_web");
    await press("Add entry");
    const form = await dialog();
    fireEvent.change(await within(form).findByRole("textbox", { name: /^Hours/ }), { target: { value: "1h" } });
    await pick(/^Activity/, "Meeting");
    await act("Save");
    await waitFor(() => expect(entries[entries.length - 1]).toMatchObject({ kind: "project", item: "prj_web", values: { hours: 60 } }));
  });

  it("a card of the board has Add entry in its menu", async () => {
    serveProjects();
    showProjects("/projects/prj_web/work?view=list");
    await menu(/^More actions for WEB-26|^More actions for Confirmation text/, "Add entry…");
    const form = await dialog();
    expect(await within(form).findByRole("textbox", { name: /^Hours/ })).toBeInTheDocument();
    expect(form).toHaveTextContent("WEB-26");
  });

  it("the Timeline says what an entry holds, and no field for Leads only", async () => {
    entries.push({ ...entries.find((e) => e.log === "time")!, id: "ent_trip", log: "visits", values: { distance: 12, cost: { amount: 731, currency: "USD" } } });
    serveProjects();
    showProjects("/projects/prj_web/timeline?view=log&range=all");
    const line = (await screen.findAllByText(/recorded Time on/))[0]!.closest("li")!;
    expect(line).toHaveTextContent(/recorded Time on .+: Hours \d/);
    const trip = (await screen.findByText(/Distance 12 miles/)).closest("li")!;
    expect(trip).toHaveTextContent("recorded Site visits on");
    expect(trip).not.toHaveTextContent(/731|Travel cost/);
  });
});

describe("without a logbook", () => {
  it("no page of a project has anything of them, and Reports are of the work", async () => {
    const { resetLogs } = await import("@/mocks/data/logStore");
    resetLogs();
    for (const at of [ITEM, EPIC, "/projects/prj_web", "/projects/prj_web/work", "/projects/prj_web/work?view=list", "/projects/prj_web/details"]) {
      const sent = serveProjects();
      showProjects(at);
      await button(/^More actions/).catch(() => screen.findAllByRole("button", { name: /^More actions/ }));
      await waitFor(() => expect(sent.some((r) => r.path.endsWith("/logs"))).toBe(true));
      expect(screen.queryByRole("button", { name: /^Add (entry|Time)$/ })).toBeNull();
      // A report can be of the work items (#3739).
      expect(screen.getByRole("tab", { name: "Reports" })).toBeInTheDocument();
      expect(screen.queryByText(/^Logged|^Logbooks$|budget/i)).toBeNull();
      expect(sent.filter((r) => /\/logged|\/log-entries|\/log-report/.test(r.path))).toEqual([]);
      cleanup();
    }
  });
});
