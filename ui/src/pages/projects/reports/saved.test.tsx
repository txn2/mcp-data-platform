import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import type { SavedReport } from "@/api/portal/hooks/savedReports";
import { seedLogs } from "@/mocks/data/logStore";
import { ME, store } from "@/mocks/data/projectStore";
import { kept } from "@/mocks/handlers/savedReports";
import { WorkPage } from "@/pages/work/WorkPage";
import { useAuthStore } from "@/stores/auth";
import { act, button, changes, endProjects, menu, pick, press, said, serveProjects, showProjects, type, undo } from "@/test/projects";
import { renderAt } from "@/test/serve";

// Reports that are kept under a name (#3739), on the Work page and on a project.

const API = "*/api/v1/portal";
const by = { me: { email: ME, name: "Sarah Chen" }, dana: { email: "dana.lee@example.com", name: "Dana Lee" } };
const of = (more: Partial<SavedReport>): SavedReport => ({ id: "rep_1", name: "Open work", look: { log: "work_items", show: "count", rows: "state", dates: "all" }, owner: by.me, shared: "", can_change: true, can_delete: true, ...more });
const theirs = (more: Partial<SavedReport> = {}) => of({ owner: by.dana, shared: "everyone", can_change: false, can_delete: false, ...more });

beforeEach(() => { seedLogs(); HTMLElement.prototype.scrollIntoView = () => undefined; });
afterEach(() => { endProjects(); vi.unstubAllGlobals(); });

const open = (at: string, reports: SavedReport[] = [], ...first: Parameters<typeof serveProjects>) => {
  kept.push(...reports);
  const sent = serveProjects(...first);
  renderAt(at, (shown) => <WorkPage {...shown} />);
  return sent;
};
const OPENED = "/work?saved=rep_1&log=work_items&show=count&rows=state&dates=all#reports";
const title = (name: string) => screen.findByRole("heading", { name });
const last = (sent: { method: string; path: string; body: unknown }[], method: string) => sent.filter((r) => r.method === method && r.path.includes("/portal/reports")).pop()?.body;
const address = () => window.location.search + window.location.hash;

describe("a report that is saved", () => {
  it("holds the choices and the rows that are shown, and never a figure", async () => {
    const sent = open("/work?log=work_items&dates=all#reports");
    await title("New report");
    expect(screen.queryByRole("group", { name: "Saved reports" })).toBeNull();
    await screen.findByRole("table");
    await press("Save report…");
    await type(/^Name/, " Open work ");
    await act("Save");
    await title("Open work");
    expect(last(sent, "POST")).toEqual({ name: "Open work", shared: "", look: { log: "work_items", show: "count", rows: "person", dates: "all" } });
    expect(screen.getByText("Only you can open it")).toBeInTheDocument();
    expect(address()).toMatch(/^\?saved=rep_\d+&log=work_items&show=count&rows=person&dates=all#reports$/);
    expect(said()).toBe("Report “Open work” saved");
  });

  it("says that it was changed, and is changed or put back", async () => {
    const sent = open(OPENED, [of({})]);
    await title("Open work");
    await screen.findByRole("table");
    expect(screen.queryByText(/Changed, not saved/)).toBeNull();
    await pick("Rows", "Project");
    expect(await screen.findByText(/Changed, not saved/)).toBeInTheDocument();
    await press("Discard changes");
    await waitFor(() => expect(address()).toBe(OPENED.slice(5)));
    expect(screen.queryByText(/Changed, not saved/)).toBeNull();
    await pick("Rows", "Project");
    await press("Save changes");
    await waitFor(() => expect(screen.queryByText(/Changed, not saved/)).toBeNull());
    expect(last(sent, "PATCH"), "the choices alone: not which report they are of").toEqual({ look: { log: "work_items", show: "count", rows: "project", dates: "all" } });
    expect(kept[0]!.look.rows).toBe("project");
  });

  it("is not changed by choosing closed work items and then open ones again", async () => {
    open(OPENED, [of({})]);
    await screen.findByRole("table");
    await pick("State", "Closed");
    expect(await screen.findByText(/Changed, not saved/)).toBeInTheDocument();
    await pick("State", "Open");
    await waitFor(() => expect(screen.queryByText(/Changed, not saved/)).toBeNull());
  });

  it("holds nothing of the logbook before while the next one loads", async () => {
    let answer = () => {};
    const sent = open("/work?log=time&show=hours&dates=all#reports", [], http.get("*/api/v1/portal/log-report", async ({ request }) => {
      if (request.url.includes("log=work_items")) await new Promise<void>((go) => { answer = go; });
    }));
    await screen.findByRole("table");
    await pick("What", "Work items");
    expect(await button("Download CSV")).toBeDisabled();
    await press("Save report…");
    await type(/^Name/, "All items");
    await act("Save");
    await title("All items");
    expect(last(sent, "POST")).toEqual({ name: "All items", shared: "", look: { log: "work_items", dates: "all" } });
    answer();
    expect(await screen.findByRole("table")).toBeInTheDocument();
    await waitFor(async () => expect(await button("Download CSV")).toBeEnabled());
  });

  it("is renamed and shared without its choices", async () => {
    const sent = open(OPENED.replace("rows=state", "rows=project"), [of({})]);
    await title("Open work");
    await menu("More actions for this report", "Share…");
    await type(/^Name/, "Our work");
    fireEvent.click(await screen.findByRole("radio", { name: "The team of a project" }));
    await pick(/^Project/, "Northwind website");
    await act("Save");
    await title("Our work");
    expect(last(sent, "PATCH")).toEqual({ name: "Our work", shared: "project", project: "prj_web" });
    expect(await screen.findByText(/^Shared with the team of Northwind website/)).toHaveTextContent("Changed, not saved");
  });

  it("by a name that is taken says so, and keeps what was typed", async () => {
    open("/work?log=work_items&dates=all#reports", [of({})]);
    await press("Save report…");
    await type(/^Name/, "open WORK");
    await act("Save");
    expect(await screen.findByText("You already have a report by that name")).toBeInTheDocument();
    expect(screen.getByRole("textbox", { name: /^Name/ })).toHaveValue("open WORK");
  });

  it("is deleted, and comes back as it was", async () => {
    open(OPENED, [of({})]);
    await title("Open work");
    await menu("More actions for this report", "Delete");
    await title("New report");
    expect(kept).toEqual([]);
    expect(address(), "what it showed stays").toBe("?log=work_items&show=count&rows=state&dates=all#reports");
    undo();
    expect(await button("Open work")).toBeInTheDocument();
    expect(kept[0]!.id).toBe("rep_1");
  });

  it("is chosen among those there are", async () => {
    open("/work#reports", [of({}), of({ id: "rep_2", name: "Hours", look: { log: "time", rows: "person", dates: "last" } })]);
    await press("Hours");
    await waitFor(() => expect(address()).toBe("?saved=rep_2&log=time&rows=person&dates=last#reports"));
    await press("New report");
    await waitFor(() => expect(address()).toBe("#reports"));
  });
});

describe("a report somebody else shared", () => {
  it("is shown with whose it is, and a copy of it is the reader's own", async () => {
    const sent = open(OPENED, [theirs()]);
    await title("Open work");
    expect(screen.getByText("Shared with everyone by Dana Lee")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "More actions for this report" })).toBeNull();
    await pick("Rows", "Project");
    expect(await button("Discard changes")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Save changes" })).toBeNull();
    await press("Save a copy…");
    expect(await screen.findByRole("textbox", { name: /^Name/ })).toHaveValue("Open work, copy");
    expect(screen.getByRole("radio", { name: "Only you" })).toBeChecked();
    await act("Save");
    await title("Open work, copy");
    expect(last(sent, "POST")).toMatchObject({ shared: "", look: { rows: "project" } });
    expect(kept[0]!.look.rows, "the first one stays").toBe("state");
  });

  it("is deleted by an administrator, who changes nothing in it", async () => {
    const sent = open(OPENED, [theirs({ can_delete: true })]);
    await title("Open work");
    await menu("More actions for this report");
    expect(screen.getAllByRole("menuitem").map((m) => m.textContent)).toEqual(["Delete"]);
    fireEvent.click(screen.getByRole("menuitem", { name: "Delete" }));
    await waitFor(() => expect(changes(sent)).toEqual(["DELETE /reports/rep_1"]));
  });

  it("over a logbook that is gone opens, says so and is changed", async () => {
    open("/work?saved=rep_1&log=visits-2025&show=cost&rows=person&dates=all#reports", [of({ look: { log: "visits-2025", show: "cost", rows: "person", dates: "all" } })]);
    await title("Open work");
    expect(await screen.findByText(/^The logbook of this report no longer exists, or you do not have access to it\. Choose another one/)).toBeInTheDocument();
    await pick("What", "Work items");
    await screen.findByRole("table");
    await press("Save changes");
    await waitFor(() => expect(kept[0]!.look).toEqual({ log: "work_items", show: "count", rows: "person", dates: "all" }));
  });
});

describe("sharing a report", () => {
  const sheet = async () => { await press("Save report…"); return within(await screen.findByRole("dialog")); };

  it("offers the projects a person adds to, and not one they only read", async () => {
    const [first, second] = [...store.values()].map((p) => p.summary);
    open("/work#reports", [], http.get(`${API}/projects`, () => HttpResponse.json({ projects: [{ ...first, name: "Read only", role: "viewer" }, { ...second, name: "Added to", role: "member" }] })));
    fireEvent.click((await sheet()).getByRole("radio", { name: "The team of a project" }));
    const field = within(screen.getByRole("dialog"));
    fireEvent.click(await waitFor(() => field.getByRole("combobox", { name: /^Project/ })));
    expect((await screen.findAllByRole("option")).map((o) => o.textContent)).toEqual(["Added to"]);
  });

  it("is not for a persona that shares nothing", async () => {
    const canShare = useAuthStore.getState().canShare;
    useAuthStore.setState({ canShare: () => false });
    open("/work#reports");
    const s = await sheet();
    for (const name of ["The team of a project", "Everyone"]) expect(s.getByRole("radio", { name: new RegExp(`^${name}`) })).toBeDisabled();
    expect(s.getAllByText("Your persona cannot share items.")).not.toHaveLength(0);
    useAuthStore.setState({ canShare });
  });

  it("starts with the project whose page it is on, and lists the reports over it", async () => {
    kept.push(of({ look: { log: "work_items", rows: "state", dates: "all", project: "prj_web" } }), of({ id: "rep_2", name: "Everywhere" }));
    const sent = serveProjects();
    showProjects("/projects/prj_web/reports?log=work_items&dates=all");
    expect(await button("Open work")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Everywhere" })).toBeNull();
    await screen.findByRole("table");
    await press("Save report…");
    await type(/^Name/, "Website work");
    fireEvent.click(screen.getByRole("radio", { name: "The team of a project" }));
    await act("Save");
    await title("Website work");
    expect(last(sent, "POST")).toMatchObject({ project: "prj_web", shared: "project", look: { project: "prj_web" } });
  });
});
