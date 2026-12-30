import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import { afterEach, describe, expect, it } from "vitest";

import { changeItem, turnGroup } from "@/mocks/data/attributeStore";
import { items } from "@/mocks/data/workStore";
import { act, at, changes, endProjects, pick, press, said, serveProjects, showProjects, type } from "@/test/projects";

// What the portal shows and changes of the attributes of epics and work items (#3711).

afterEach(() => {
  turnGroup("prj_web", "planning", "work_item", true);
  turnGroup("prj_web", "billing", "epic", false);
  endProjects();
});

const WORK = "/projects/prj_web/work";
const PICK = "Pick which locations take bookings";
const fact = async (label: string) => {
  const dt = await within(await screen.findByLabelText("Facts")).findByText(label, { selector: "dt" });
  return dt.parentElement!.querySelector("dd")!;
};
const row = async (title: string) => (await screen.findByRole("link", { name: title })).closest("li")!;

describe("attributes where work is listed", () => {
  it("shows the ones for lists as columns, and on the cards of the board", async () => {
    serveProjects();
    showProjects(`${WORK}?view=list&group=none`);
    const x = await row(PICK);
    expect(await within(x).findByText("High")).toBeInTheDocument();
    expect(within(x).getByText("Stores")).toBeInTheDocument();
    expect(screen.getByText("Priority")).toBeInTheDocument();
    expect(x).not.toHaveTextContent("6h 30m");
    endProjects();

    serveProjects();
    showProjects(WORK);
    expect(await screen.findByText("Priority: High · Department: Stores")).toBeInTheDocument();
    expect(screen.getByText("Priority: Low")).toBeInTheDocument();
  });

  it("has no columns where no item has a value", async () => {
    turnGroup("prj_web", "planning", "work_item", false);
    serveProjects();
    showProjects(`${WORK}?view=list&group=none`);
    await row(PICK);
    expect(screen.queryByText("Priority")).toBeNull();
  });

  it("narrows the board and the list by an attribute, and keeps it in the address", async () => {
    serveProjects();
    showProjects(`${WORK}?view=list&group=none`);
    await row(PICK);
    await press("Attributes");
    expect(await screen.findByText(/or of its epic/)).toBeInTheDocument();
    await act("Priority");
    fireEvent.click(await screen.findByRole("checkbox", { name: "High" }));
    await act("Apply");
    await waitFor(() => expect(at()).toBe(`${WORK}?view=list&group=none&attr=planning.priority%3Ais%3Ahigh`));
    await act("Show 2 work items");
    expect(await screen.findByText("2 work items")).toBeInTheDocument();
    expect(screen.queryByText("Fix the footer links")).toBeNull();
    await press(/Remove .*Priority is High/);
    await waitFor(() => expect(at()).toBe(`${WORK}?view=list&group=none`));
  });

  it("finds a duration in whatever way it is typed", async () => {
    serveProjects();
    showProjects(`${WORK}?view=list&group=none`);
    await row(PICK);
    await press("Attributes");
    await act("Time estimate");
    await type("From", "2");
    fireEvent.blur(screen.getByRole("textbox", { name: "From" }));
    expect(await screen.findByText("Write 2h for hours or 2m for minutes.")).toBeInTheDocument();
  });

  it("says that a filter cannot be used, and lets go of it", async () => {
    serveProjects();
    showProjects(`${WORK}?view=list&attr=planning.nothing:set`);
    expect(await screen.findByText("This filter is not available")).toBeInTheDocument();
    await press(/Remove .*Unavailable filter/);
    expect(await screen.findByRole("link", { name: PICK })).toBeInTheDocument();
  });

  it("offers what only Leads see to Leads", async () => {
    serveProjects();
    showProjects(WORK);
    await press("Attributes");
    expect(await screen.findByRole("button", { name: /Agreed price/ })).toBeInTheDocument();
    endProjects();
    localStorage.setItem("mock-persona", "analyst");
    serveProjects();
    showProjects(WORK);
    await press("Attributes");
    expect(await screen.findByRole("button", { name: "Priority" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /Agreed price/ })).toBeNull();
    localStorage.removeItem("mock-persona");
  });

  it("carries the filter to the archive, where it is a filter and a column too", async () => {
    const old = items.find((x) => x.title === "Old booking form")!;
    changeItem("work_item", old.id, { attributes: { planning: { priority: "high" } }, quiet: true });
    const sent = serveProjects();
    showProjects(`${WORK}?attr=planning.priority:is:high`);
    await screen.findByText(PICK);
    await press("Archive");
    expect(await screen.findByText("Old booking form")).toBeInTheDocument();
    expect(screen.queryByText("Fax confirmations")).toBeNull();
    // It is on, and drawn where the window has the room.
    await press("Columns and sort");
    expect(await screen.findByRole("checkbox", { name: /^Priority.*Does not fit/ })).toBeInTheDocument();
    expect(sent.some((r) => r.path.includes("/work/list?") && r.path.includes("attr=planning.priority%3Ais%3Ahigh"))).toBe(true);
    changeItem("work_item", old.id, { attributes: { planning: { priority: null } }, quiet: true });
  });
});

describe("attributes on the page of a work item and an epic", () => {
  it("shows them beside its other facts, and changes one", async () => {
    const sent = serveProjects();
    showProjects(`${WORK}/WEB-26`);
    expect(await fact("Priority")).toHaveTextContent("High");
    expect(await fact("Time estimate")).toHaveTextContent("1h 30m");
    expect(await fact("Agreed price")).toHaveTextContent("Leads only");
    await press("Change Time estimate");
    await type("Time estimate", "2");
    await act("Save");
    expect(await screen.findByText("Write 2h for hours or 2m for minutes.")).toBeInTheDocument();
    expect(changes(sent).filter((c) => c.startsWith("PATCH"))).toEqual([]);
    await type("Time estimate", "2:15");
    await act("Save");
    await waitFor(async () => expect(await fact("Time estimate")).toHaveTextContent("2h 15m"));
    expect(said()).toBe("Time estimate saved");
    fireEvent.mouseDown(screen.getByRole("tab", { name: "History" }), { button: 0 });
    await waitFor(() => expect(document.body).toHaveTextContent("changed Time estimate"));
  });

  it("shows a reader the values and no way to change them", async () => {
    localStorage.setItem("mock-persona", "analyst");
    serveProjects();
    showProjects(`${WORK}/WEB-26`);
    expect(await fact("Priority")).toHaveTextContent("High");
    expect(within(await screen.findByLabelText("Facts")).queryByText("Agreed price")).toBeNull();
    expect(screen.queryByRole("button", { name: "Change Priority" })).toBeNull();
    localStorage.removeItem("mock-persona");
  });

  it("shows the ones of an epic", async () => {
    turnGroup("prj_web", "billing", "epic", true);
    serveProjects();
    showProjects(`${WORK}/WEB-2`);
    expect(await fact("Cost center")).toHaveTextContent("Not set");
    await press("Change Cost center");
    await type("Cost center", "4410");
    await act("Save");
    await waitFor(async () => expect(await fact("Cost center")).toHaveTextContent("4410"));
  });
});

describe("attributes of something new", () => {
  it("fills them in with a new work item", async () => {
    const sent = serveProjects();
    showProjects(WORK);
    await press("New work item");
    await type("Title", "Print the menus");
    await pick("Priority", "High");
    await type("Time estimate", "90m");
    await act("Create work item");
    await waitFor(() => expect(sent.find((r) => r.method === "POST" && r.path.endsWith("/work"))?.body).toMatchObject({ title: "Print the menus", attributes: { planning: { priority: "high" }, estimate: { "time-estimate": "90m" } } }));
    expect(await screen.findByText("Priority: High")).toBeInTheDocument();
  });

  it("says a refusal at the field it is about", async () => {
    serveProjects(http.post("*/projects/:id/work", () => HttpResponse.json({ detail: "Time estimate: write 2h for hours or 2m for minutes" }, { status: 400 })));
    showProjects(WORK);
    await press("New work item");
    await type("Title", "Print the menus");
    await type("Time estimate", "90m");
    await act("Create work item");
    expect(await screen.findByText("Time estimate: write 2h for hours or 2m for minutes")).toBeInTheDocument();
    expect(screen.queryByText("The work item could not be created")).toBeNull();
  });

  it("fills them in with a new epic", async () => {
    turnGroup("prj_web", "billing", "epic", true);
    const sent = serveProjects();
    showProjects(WORK);
    await press("New epic");
    await type("Name", "Open the store");
    await type("Cost center", "4410");
    await act("Create epic");
    await waitFor(() => expect(sent.find((r) => r.method === "POST" && r.path.endsWith("/epics"))?.body).toMatchObject({ attributes: { billing: { "cost-center": "4410" } } }));
  });
});

describe("the attributes a project uses", () => {
  const card = () => screen.findByRole("region", { name: "Attributes of work items and epics" });

  it("lets a Lead turn a group on and off", async () => {
    const sent = serveProjects();
    showProjects("/projects/prj_web/details");
    const c = await card();
    expect(within(c).getByText("Priority, Department and Agreed price, on every work item of this project.")).toBeInTheDocument();
    expect(within(c).getByText("All projects")).toBeInTheDocument();
    expect(within(c).getByRole("switch", { name: "Planning" })).toBeChecked();
    fireEvent.click(within(c).getByRole("switch", { name: "Billing" }));
    await waitFor(() => expect(within(c).getByRole("switch", { name: "Billing" })).toBeChecked());
    expect(sent.find((r) => r.method === "PUT")).toMatchObject({ path: expect.stringContaining("/projects/prj_web/attribute-groups/billing"), body: { kind: "epic", on: true } });
    expect(said()).toBe("Billing is on for the epics");
    expect(screen.getByText(/Sub-projects follow these settings unless they change them/)).toBeInTheDocument();
  });

  it("says why a change was refused, and keeps the switch as it was", async () => {
    serveProjects(http.put("*/projects/:id/attribute-groups/:group", () => HttpResponse.json({ detail: "Billing is on every project" }, { status: 400 })));
    showProjects("/projects/prj_web/details");
    const c = await card();
    fireEvent.click(within(c).getByRole("switch", { name: "Billing" }));
    expect(await within(c).findByText("Billing is on every project")).toBeInTheDocument();
    expect(within(c).getByRole("switch", { name: "Billing" })).not.toBeChecked();
  });

  it("tells everyone else what is on", async () => {
    localStorage.setItem("mock-persona", "analyst");
    serveProjects();
    showProjects("/projects/prj_web/details");
    const c = await card();
    expect(within(c).queryByRole("switch")).toBeNull();
    expect(within(c).getByText("On")).toBeInTheDocument();
    expect(within(c).getByText("Off")).toBeInTheDocument();
    expect(within(c).getByText("Priority and Department, on every work item of this project.")).toBeInTheDocument();
    localStorage.removeItem("mock-persona");
  });

  it("leaves out a group with no attributes in use, unless it is on", async () => {
    const empty = { description: "", kind: "work_item", attributes: [], everywhere: false };
    serveProjects(http.get("*/projects/:id/attribute-groups", () => HttpResponse.json({ groups: [{ ...empty, group: "old", label: "Old", on: false }, { ...empty, group: "kept", label: "Kept", on: true }] })));
    showProjects("/projects/prj_web/details");
    const c = await card();
    expect(within(c).getByText("No attributes, on every work item of this project.")).toBeInTheDocument();
    expect(within(c).queryByText("Old")).toBeNull();
  });

  it("is not there while no group is for work, and can be read again after a failure", async () => {
    serveProjects(http.get("*/projects/:id/attribute-groups", () => HttpResponse.json({ groups: [] })));
    showProjects("/projects/prj_web/details");
    await screen.findByRole("region", { name: /^Sub-projects/ });
    expect(screen.queryByText("Attributes of work items and epics")).toBeNull();
    endProjects();
    serveProjects(http.get("*/projects/:id/attribute-groups", () => HttpResponse.json({ detail: "busy" }, { status: 503 })));
    showProjects("/projects/prj_web/details");
    expect(await screen.findByText(/attributes of work items and epics/i)).toBeInTheDocument();
  });
});


