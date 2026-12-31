import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { logs, seedLogs, turnLog } from "@/mocks/data/logStore";
import { store } from "@/mocks/data/projectStore";
import { findItem } from "@/mocks/data/workStore";
import { act, button, changes, endProjects, press, said, serveProjects, showProjects } from "@/test/projects";

// Budgets beside what is logged (#3713), the switches of a project's logbooks, and
// what goes with a project that is deleted (#3712).

const WORK = "/projects/prj_web/work";
const API = "*/api/v1/portal";
const facts = () => screen.findByLabelText("Facts");
const saved = vi.hoisted(() => ({ files: [] as string[] }));
vi.mock("@/lib/download", async (whole) => ({ ...(await whole<object>()), saveBlob: (_: Blob, name: string) => void saved.files.push(name) }));

beforeEach(() => { seedLogs(); saved.files = []; });
afterEach(() => { endProjects(); localStorage.clear(); vi.unstubAllGlobals(); });

describe("a budget", () => {
  it("that is passed says by how much, in words", async () => {
    serveProjects();
    showProjects(`${WORK}/WEB-28`);
    const f = await facts();
    expect(await within(f).findByText("3h over")).toBeInTheDocument();
    expect(f).toHaveTextContent("5h of 2h · 3h over");
    expect(within(f).getByRole("img", { name: "Hours budget: 250 percent used" })).toBeInTheDocument();
  });

  it("of the epic is on an item without its own", async () => {
    serveProjects();
    showProjects(`${WORK}/WEB-26`);
    expect(await within(await facts()).findByText("Hours budget of the epic")).toBeInTheDocument();
  });

  it("of an epic says what its work items were given of it", async () => {
    serveProjects();
    showProjects(`${WORK}/WEB-2`);
    expect(await within(await facts()).findByText("2h of this is given to its work items")).toBeInTheDocument();
  });

  it("is over the work of the project, with what was logged this month", async () => {
    serveProjects();
    showProjects(WORK);
    const card = await screen.findByRole("region", { name: "Recorded this month" });
    expect(card).toHaveTextContent("Hours budget of the project");
    expect(await within(card).findByRole("img", { name: /^Hours budget: \d+ percent used$/ })).toBeInTheDocument();
    const month = new Date().toLocaleDateString("en-US", { month: "long" });
    await waitFor(() => expect(card).toHaveTextContent(`Time in ${month}`));
  });

  it("is on the cards of the board, and an item without one says what is logged", async () => {
    serveProjects();
    showProjects(WORK);
    expect(await screen.findByText("3h over")).toBeInTheDocument();
    expect(screen.getByText("Logged: Time: 18h")).toBeInTheDocument();
  });

  it("is in the list, where an epic without one says so", async () => {
    serveProjects();
    showProjects(`${WORK}?view=list`);
    expect((await screen.findAllByText("3h over")).length).toBeGreaterThan(0);
    expect(screen.getAllByText("No budget").length).toBeGreaterThan(0);
    expect(screen.getAllByText("Logged").length).toBeGreaterThan(0);
  });

  it("is not named to a reader the server keeps it from: what is logged stays", async () => {
    serveProjects(http.get(`${API}/logged`, () => HttpResponse.json({ logs: [{ log: "time", label: "Time", count: 10, totals: [] }], recordable: ["time"], for_others: [], fields: { time: ["activity"] }, archived: false })));
    showProjects(`${WORK}/WEB-26`);
    expect(await screen.findByRole("region", { name: "Time 10 entries" })).toBeInTheDocument();
    expect(within(await facts()).queryByText(/budget of/)).toBeNull();
    await press("Add Time");
    const form = await screen.findByRole("dialog", { name: "Add entry" });
    await within(form).findByRole("combobox", { name: /^Activity/ });
    expect(within(form).queryByRole("textbox", { name: /^Hours/ })).toBeNull();
  });
});

describe("a logbook on a project", () => {
  const card = () => screen.findByRole("region", { name: "Logbooks" });

  it("is turned on and off by a Lead, but not one that every project has", async () => {
    const sent = serveProjects();
    showProjects("/projects/prj_web/details");
    const c = await card();
    expect(within(c).getByText("All projects")).toBeInTheDocument();
    const contact = within(c).getByRole("switch", { name: "Client contact" });
    expect(contact).not.toBeChecked();
    fireEvent.click(contact);
    await waitFor(() => expect(said()).toBe("Client contact is on for this project"));
    await waitFor(async () => expect(within(await card()).getByRole("switch", { name: "Client contact" })).toBeChecked());
    expect(changes(sent)).toContain("PUT /projects/prj_web/logs/contact");
    expect(within(c).queryByRole("switch", { name: "Time" })).toBeNull();
  });

  it("that is turned off takes no more entries, and what it has stays", async () => {
    turnLog("prj_web", "visits", false);
    serveProjects();
    showProjects("/projects/prj_web/details");
    expect(await screen.findByText(/Turning a logbook off stops new entries\. What was recorded stays and is counted\./)).toBeInTheDocument();
    expect(await screen.findByRole("switch", { name: "Site visits" })).not.toBeChecked();
    cleanup();
    showProjects(`${WORK}/WEB-29`);
    expect(await screen.findByRole("region", { name: /^Site visits/ })).toHaveTextContent("35.5 miles");
    await press("Add Time");
    const form = await screen.findByRole("dialog", { name: "Add entry" });
    await within(form).findByRole("textbox", { name: /^Hours/ });
    fireEvent.click(within(form).getByRole("combobox", { name: /^Logbook/ }));
    expect((await screen.findAllByRole("option")).map((o) => o.textContent)).toEqual(["Time"]);
  });

  it("is only shown to a Member", async () => {
    store.get("prj_web")!.summary.role = "member";
    serveProjects();
    showProjects("/projects/prj_web/details");
    const c = await card();
    expect(within(c).queryByRole("switch")).toBeNull();
    expect(within(c).getByText("On")).toBeInTheDocument();
    expect(within(c).getByText("Off")).toBeInTheDocument();
  });

  it("that could not be turned says why, and stays as it was", async () => {
    serveProjects(http.put(`${API}/projects/:id/logs/:log`, () => HttpResponse.json({ detail: "Only a Lead changes this" }, { status: 403 })));
    showProjects("/projects/prj_web/details");
    fireEvent.click(within(await card()).getByRole("switch", { name: "Client contact" }));
    expect(await within(await card()).findByRole("alert")).toHaveTextContent("Only a Lead changes this");
    expect(within(await card()).getByRole("switch", { name: "Client contact" })).not.toBeChecked();
  });

  it("can be the first of a deployment: a Lead sees one that is on nowhere", async () => {
    logs.splice(0, logs.length, { ...logs.find((l) => l.key === "contact")! });
    serveProjects();
    showProjects("/projects/prj_web/details");
    expect(within(await card()).getByRole("switch", { name: "Client contact" })).not.toBeChecked();
  });
});

describe("deleting a project", () => {
  // It has no sub-project, and entries once an item of it has some.
  const at = "/projects/prj_signs/details";

  it("says what is recorded in it, and offers the CSV of each logbook first", async () => {
    store.get("prj_signs")!.summary.role = "lead";
    const sent = serveProjects();
    showProjects(at);
    await press("Delete…");
    const sheet = await screen.findByRole("dialog", { name: /^Delete “/ });
    const list = await within(sheet).findByRole("list", { name: "Entries deleted with the project" });
    expect(list).toHaveTextContent(/Time: \d+ entr(y|ies), .*\d+[hm]/);
    fireEvent.click(within(list).getByRole("button", { name: "Download CSV of Time" }));
    await waitFor(() => expect(saved.files).toHaveLength(1));
    expect(saved.files[0]).toMatch(/^Time \d{4}-\d{2}-\d{2}\.csv$/);
    expect(sent.some((r) => r.path.endsWith("/log-report.csv?log=time&project=prj_signs"))).toBe(true);
  });

  it("waits for the count, and says so when there is none", async () => {
    store.get("prj_signs")!.summary.role = "lead";
    serveProjects(http.get(`${API}/logged`, () => HttpResponse.json({ detail: "down" }, { status: 500 })));
    showProjects(at);
    await press("Delete…");
    expect(await screen.findByText("The entries recorded in this project could not be loaded")).toBeInTheDocument();
    expect(screen.getByText("They are deleted with the project.")).toBeInTheDocument();
  });
});

describe("a change of a budget", () => {
  const change = async () => {
    showProjects(`${WORK}/WEB-28`);
    await press("Change Hours budget");
    const form = await screen.findByRole("dialog");
    fireEvent.change(within(form).getByRole("textbox", { name: /^Hours budget/ }), { target: { value: "6h" } });
    await act("Save");
  };

  it("is counted against at once, and its history has the value before and after", async () => {
    serveProjects();
    await change();
    expect(await screen.findByText("1h left")).toBeInTheDocument();
    fireEvent.mouseDown(await screen.findByRole("tab", { name: "History" }), { button: 0 });
    await press(/changed Hours budget/);
    const before = await screen.findByText("Before");
    expect(before.closest("dl")).toHaveTextContent("Before2hAfter6h");
  });

  it("has no values in the history where the server leaves them out", async () => {
    findItem(undefined, "kp_wi_28")!.history.push({ action: "attribute_changed", actor: "sarah.chen@example.com", agent: false, from: "", to: "Margin", at: new Date().toISOString() });
    serveProjects();
    showProjects(`${WORK}/WEB-28`);
    fireEvent.mouseDown(await screen.findByRole("tab", { name: "History" }), { button: 0 });
    await waitFor(() => expect(document.body).toHaveTextContent("changed Margin"));
    expect(screen.queryByRole("button", { name: /changed Margin/ })).toBeNull();
  });
});

describe("the figures", () => {
  it("follow a new entry at once", async () => {
    serveProjects();
    showProjects(`${WORK}/WEB-28`);
    await screen.findByText("3h over");
    await press("Add entry");
    const form = await screen.findByRole("dialog", { name: "Add entry" });
    fireEvent.change(await within(form).findByRole("textbox", { name: /^Hours/ }), { target: { value: "1h" } });
    fireEvent.click(within(form).getByRole("combobox", { name: /^Activity/ }));
    fireEvent.click(await screen.findByRole("option", { name: "Build" }));
    await act("Save");
    expect(await screen.findByText("4h over")).toBeInTheDocument();
  });

  it("are not drawn on an item with neither", async () => {
    const item = findItem(undefined, "kp_wi_28")!;
    expect(item).toBeTruthy();
    serveProjects();
    showProjects(`${WORK}/WEB-31`);
    await button("Add entry");
    expect(screen.queryByRole("region", { name: /entr(y|ies)$/ })).toBeNull();
  });
});
