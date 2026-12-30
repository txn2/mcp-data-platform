import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse, type HttpHandler } from "msw";
import { afterEach, describe, expect, it, vi } from "vitest";

import { useNavBadges } from "@/components/layout/nav/useNavBadges";
import { DANA, ME } from "@/mocks/data/projectStore";
import { items, setArchived } from "@/mocks/data/workStore";
import { useAuthStore } from "@/stores/auth";
import { act, changes, endProjects, menu, pick, press, said, serveProjects, undo, wasChanged } from "@/test/projects";
import { renderAt } from "@/test/serve";
import { WorkPage } from "./WorkPage";

// The page Work (#3709): the work of every project the reader opens.

afterEach(() => { endProjects(); vi.unstubAllGlobals(); });

const LATE = "Ask for the figures of November";
const FOOTER = "Fix the footer links";
const STORES = "Collect the numbers of the stores";
const SIGN = "Hang the first sign";
const one = (title: string) => items.find((x) => x.title === title)!;
const row = (title: string) => screen.getByRole("link", { name: title }).closest("li")!;
const titles = () => [...document.querySelectorAll("li[data-item] a[data-focus]")].map((a) => a.textContent);
const headings = () => screen.queryAllByRole("heading", { level: 2 }).map((h) => h.textContent);
const address = () => window.location.search + window.location.hash;

function Bar() {
  return <p data-testid="bar">{useNavBadges(true)["/work"]!.label}</p>;
}

function open(at: string, ...first: HttpHandler[]) {
  const sent = serveProjects(...first);
  const { onNavigate } = renderAt(at, (shown) => <><Bar /><WorkPage {...shown} /></>) as { onNavigate?: unknown };
  return { sent, onNavigate };
}
const lists = (sent: { path: string }[]) => sent.filter((r) => r.path.includes("/work/list")).map((r) => new URLSearchParams(r.path.split("?")[1]));

describe("My work", () => {
  it("shows every open item of the reader in any project, by due date, with how many are open on the tab and how many press in the bar", async () => {
    one(FOOTER).due = undefined;
    open("/work");
    await screen.findByRole("link", { name: LATE });
    const mine = items.filter((x) => x.assignee === ME && x.state !== "closed" && !x.archived_at);
    expect(titles().sort((a, b) => a!.localeCompare(b!))).toEqual(mine.map((x) => x.title).sort((a, b) => a.localeCompare(b)));
    expect(headings()).toEqual(["Overdue 2", "Next 7 days 2", "No due date 1"]);
    expect(await screen.findByRole("tab", { name: `My work ${mine.length}` })).toHaveAttribute("aria-selected", "true");
    await waitFor(() => expect(screen.getByTestId("bar")).toHaveTextContent("2 work items overdue or due today"));
    expect(screen.getByRole("status")).toHaveTextContent("5 items in 2 projects");
    expect(row(LATE)).toHaveTextContent(/Blocked: Finance closes the month on Friday · for \d+ days/);
    expect(screen.queryByRole("button", { name: /^Person/ })).toBeNull();
  });

  it("changes a status, a person and a day where the item is listed, and takes it back", async () => {
    const { sent } = open("/work");
    await screen.findByRole("link", { name: FOOTER });
    await menu(`Status of ${FOOTER}: To Do`, /Backlog/);
    await waitFor(() => expect(one(FOOTER).state).toBe("backlog"));
    await waitFor(() => expect(said()).toMatch(/moved to Backlog/));
    undo();
    await waitFor(() => expect(one(FOOTER).state).toBe("todo"));
    fireEvent.click(within(row(FOOTER)).getByRole("button", { name: /^Due date of/ }));
    fireEvent.click(await screen.findByRole("button", { name: "Tomorrow" }));
    await act("Save");
    await waitFor(() => expect(said()).toBe("Due tomorrow"));
    expect(changes(sent).every((c) => c.startsWith("PATCH /projects/prj_web/work/"))).toBe(true);
  });

  it("asks how an item ended before it is closed, and both numbers follow", async () => {
    open("/work");
    await screen.findByRole("link", { name: LATE });
    await waitFor(() => expect(screen.getByTestId("bar")).toHaveTextContent("3 work items overdue or due today"));
    await menu(`Status of ${LATE}: Blocked`, /^Closed/);
    await act("Move to Closed");
    await waitFor(() => expect(one(LATE)).toMatchObject({ state: "closed", outcome: "done" }));
    await waitFor(() => expect(screen.getByTestId("bar")).toHaveTextContent("2 work items overdue or due today"));
    expect(await screen.findByRole("tab", { name: "My work 4" })).toBeInTheDocument();
  });

  it("says on the row by name who changed an item first", async () => {
    open("/work", http.patch("*/projects/:id/work/:ref", () => wasChanged("priya.patel@example.com")));
    await screen.findByRole("link", { name: FOOTER });
    await menu(`Status of ${FOOTER}: To Do`, /Backlog/);
    expect(await within(row(FOOTER)).findByText(/Priya Patel just changed this item/)).toBeInTheDocument();
    fireEvent.click(within(row(FOOTER)).getByRole("button", { name: "OK" }));
    await waitFor(() => expect(within(row(FOOTER)).queryByText(/just changed this item/)).toBeNull());
  });

  it("says when nothing is assigned, when everything is closed, and when nothing matches", async () => {
    for (const x of items) if (x.assignee === ME) x.assignee = DANA;
    open("/work");
    expect(await screen.findByText("No work items assigned to you")).toBeInTheDocument();
    expect(screen.queryByRole("search")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Go to Projects" }));
    expect(window.location.pathname).toMatch(/\/projects$/);
    endProjects();

    for (const x of items) if (x.assignee === ME && x.title !== "Send the October pack") x.assignee = DANA;
    open("/work");
    expect(await screen.findByText("No open work items")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: /^Closed 1/ }));
    expect(await screen.findByRole("link", { name: "Send the October pack" })).toBeInTheDocument();
    expect(screen.getByRole("combobox", { name: "Closed in the last" })).toHaveTextContent("14 days");
    endProjects();

    open("/work?q=nothing-like-it");
    expect(await screen.findByText("No work items match")).toBeInTheDocument();
    fireEvent.click(screen.getAllByRole("button", { name: "Clear filters" })[1]!);
    expect(await screen.findByRole("link", { name: LATE })).toBeInTheDocument();
    expect(address()).toBe("#my-work");
  });

  it("says that it is loading, and that it could not be loaded, and tries again", async () => {
    let fails = true;
    open("/work", http.get("*/work/list", () => (fails ? HttpResponse.json({ detail: "down" }, { status: 503 }) : undefined)));
    expect(screen.getByText("Loading work items")).toBeInTheDocument();
    expect(await screen.findByText("Work items could not be loaded", {}, { timeout: 5_000 })).toBeInTheDocument();
    fails = false;
    fireEvent.click(screen.getByRole("button", { name: "Try again" }));
    expect(await screen.findByRole("link", { name: LATE })).toBeInTheDocument();
  });

  it("is not there for a person from outside the organization, and not asked for", async () => {
    const sent = serveProjects();
    useAuthStore.setState((s) => ({ user: { ...s.user!, portal: { external: true } } }));
    renderAt("/work", (shown) => <WorkPage {...shown} />);
    expect(await screen.findByText(/Work/)).toBeInTheDocument();
    expect(screen.queryByRole("tab")).toBeNull();
    expect(sent.filter((r) => /my-work|\/work\//.test(r.path))).toEqual([]);
  });
});

describe("All work", () => {
  it("groups by person, and counts work assigned to nobody", async () => {
    open("/work#all-work");
    await screen.findByRole("link", { name: SIGN });
    expect(headings()).toEqual(["Lisa Chang 1", "Marcus Johnson 4", "Mike Davis 1", "You 5", "Not assigned 1"]);
    expect(within(row("Booking thank-you page")).getByText("not on the team")).toBeInTheDocument();
  });

  it("narrows by a person and a status, which the address keeps, and says it in words", async () => {
    const { sent } = open("/work#all-work");
    await screen.findByRole("link", { name: SIGN });
    await press(/^Person/);
    const panel = await screen.findByRole("dialog", { name: "Person" });
    const box = (await within(panel).findAllByRole("checkbox")).find((b) => /Not assigned/.test(b.closest("label")!.textContent!))!;
    fireEvent.click(box);
    await waitFor(() => expect(titles()).toEqual(["Export bookings as CSV"]));
    fireEvent.click(within(panel).getByRole("button", { name: "Close" }));
    expect(address()).toBe("?f.person=#all-work");
    expect((await screen.findAllByText("Not assigned")).some((e) => e.tagName === "B")).toBe(true);
    fireEvent.click(screen.getByRole("button", { name: /^Clear filters/ }));
    fireEvent.click(await screen.findByRole("button", { name: /^Backlog \d/ }));
    fireEvent.click(await screen.findByRole("button", { name: /^To Do \d/ }));
    await waitFor(() => expect(titles()).toHaveLength(3));
    expect(address()).toBe("?f.state=blocked#all-work");
    const asked = lists(sent);
    expect(asked[asked.length - 1]!.getAll("f.state")).toEqual(["blocked"]);
    // The last one off starts again with the open ones.
    fireEvent.click(await screen.findByRole("button", { name: /^Blocked \d/ }));
    await waitFor(() => expect(address()).toBe("#all-work"));
  });

  it("takes a project with the ones below it, and an epic", async () => {
    open("/work#all-work");
    await screen.findByRole("link", { name: SIGN });
    await press(/^Project/);
    const panel = await screen.findByRole("dialog", { name: "Project" });
    const web = (await within(panel).findAllByRole("checkbox")).find((b) => /^Northwind website/.test(b.closest("label")!.textContent!))!;
    fireEvent.click(web);
    await waitFor(() => expect(screen.queryByRole("link", { name: STORES })).toBeNull());
    expect(screen.getByRole("link", { name: SIGN })).toBeInTheDocument();
    expect(address()).toBe("?f.project=prj_web&f.project=prj_signs#all-work");
    expect(await screen.findByText("Northwind website or Signs and photos")).toBeInTheDocument();
    fireEvent.click(within(panel).getByRole("button", { name: "Clear" }));
    await waitFor(() => expect(address()).toBe("#all-work"));
    fireEvent.click(within(panel).getByRole("button", { name: "Close" }));
    await press(/^Epic/);
    const epics = await screen.findByRole("dialog", { name: "Epic" });
    fireEvent.click((await within(epics).findAllByRole("checkbox")).find((b) => /New photos/.test(b.closest("label")!.textContent!))!);
    await waitFor(() => expect(titles()).toEqual(["Rate the session, 1 to 5"]));
  });

  it("narrows by an attribute the address names, says it in words, and clears it", async () => {
    const { sent } = open("/work?attr=planning.priority%3Ais%3Ahigh#all-work");
    await waitFor(() => expect(lists(sent).some((q) => q.getAll("attr").join() === "planning.priority:is:high" && q.get("group") === "person")).toBe(true));
    expect(await screen.findByText(/^Priority.*High$/)).toBeInTheDocument();
    const shown = titles();
    expect(shown.length).toBeGreaterThan(0);
    expect(shown.length).toBeLessThan(items.filter((x) => x.state !== "closed" && !x.archived_at).length);
    expect(screen.getByRole("status")).toHaveTextContent(new RegExp(`^${shown.length} items?`));
    expect(screen.getByRole("button", { name: /^Attributes ?1/ })).toBeInTheDocument();
    await press("Clear filters");
    await waitFor(() => expect(address()).toBe("#all-work"));
    await waitFor(() => expect(titles().length).toBeGreaterThan(shown.length));
  });

  it("orders by a heading, the other way when it is pressed again", async () => {
    const { sent } = open("/work?group=none#all-work");
    await screen.findByRole("link", { name: SIGN });
    expect(headings()).toEqual([]);
    await press(/^Sort by Changed/);
    await waitFor(() => expect(address()).toBe("?group=none&sort=-changed#all-work"));
    await press(/^Sort by Changed/);
    await waitFor(() => expect(address()).toBe("?group=none&sort=changed#all-work"));
    await press(/^Sort by Work item/);
    await waitFor(() => expect(lists(sent).pop()!.get("sort")).toBe("title"));
    await waitFor(() => expect(titles()[0]).toBe(LATE));
  });

  it("moves several items of two projects at once, says which stayed and why, and takes it back", async () => {
    const { sent } = open("/work#all-work", http.post("*/work/bulk", async ({ request }) => {
      const { items: asked } = (await request.clone().json()) as { items: { ref: string; base_version: number }[] };
      // The first time one of them is somebody else's to change.
      return asked.length === 2 ? HttpResponse.json({ items: [{ ...one(FOOTER), version: 2, project: "prj_web" }], refused: [{ ref: one(STORES).id, reason: "You can read this project, but not change it." }] }) : undefined;
    }));
    await screen.findByRole("link", { name: SIGN });
    fireEvent.click(within(row(FOOTER)).getByRole("checkbox"));
    fireEvent.click(within(row(STORES)).getByRole("checkbox"));
    const bar = await screen.findByRole("region", { name: "Change the selected items" });
    expect(within(bar).getByText("2 selected in 2 projects")).toBeInTheDocument();
    fireEvent.click(within(bar).getByRole("button", { name: "Assign" }));
    await pick("Assignee", /Marcus/);
    const left = await screen.findByRole("region", { name: "Not changed" });
    expect(left).toHaveTextContent(`1 item was not changed`);
    expect(within(left).getByRole("listitem")).toHaveTextContent(`${STORES} You can read this project, but not change it.`);
    expect(said()).toMatch(/^1 item assigned to Marcus/);
    expect(await screen.findByText("1 selected")).toBeInTheDocument();
    fireEvent.click(within(left).getByRole("button", { name: "Close" }));
    expect(screen.queryByRole("region", { name: "Not changed" })).toBeNull();
    one(FOOTER).version = 2;
    undo();
    await waitFor(() => expect(said()).toBe("Undone"));
    const bodies = sent.filter((r) => r.path.endsWith("/work/bulk")).map((r) => r.body as { items: object[] });
    expect(bodies.map((b) => b.items)).toEqual([
      [{ ref: one(FOOTER).id, base_version: 1, assignee: DANA }, { ref: one(STORES).id, base_version: 1, assignee: DANA }],
      [{ ref: one(FOOTER).id, base_version: 2, assignee: ME }],
    ]);
    fireEvent.click(screen.getByRole("button", { name: "Clear selection" }));
    expect(screen.queryByRole("region", { name: "Change the selected items" })).toBeNull();
  });

  it("blocks, closes and dates what is selected, with what each has to know", async () => {
    open("/work?group=none#all-work");
    await screen.findByRole("link", { name: SIGN });
    const all = screen.getByRole("checkbox", { name: /^Select all/ });
    fireEvent.click(all);
    const open12 = items.filter((x) => x.state !== "closed" && !x.archived_at).length;
    expect(screen.getByText(`${open12} selected in 3 projects`)).toBeInTheDocument();
    fireEvent.click(all);
    const choose = () => { for (const t of [FOOTER, STORES]) fireEvent.click(within(row(t)).getByRole("checkbox")); };
    choose();
    await menu("Status", /^Blocked/);
    await act("Move to Blocked");
    fireEvent.change(await screen.findByRole("textbox", { name: /What are they waiting for/ }), { target: { value: "The bank opens the account" } });
    await act("Move to Blocked");
    await waitFor(() => expect(one(FOOTER)).toMatchObject({ state: "blocked", blocked_reason: "The bank opens the account" }));
    await waitFor(() => expect(within(row(STORES)).getByText(/The bank opens the account/)).toBeInTheDocument());
    undo();
    await waitFor(() => expect(one(STORES).state).toBe("todo"));
    await waitFor(() => expect(within(row(STORES)).queryByText(/The bank/)).toBeNull());
    choose();
    await press("Due date");
    await act("Tomorrow");
    await act("Save");
    await waitFor(() => expect(said()).toBe("2 items due tomorrow"));
    choose();
    await press("Due date");
    await act("No due date");
    await waitFor(() => expect(one(FOOTER).due || "").toBe(""));
    choose();
    await menu("Status", /^Closed/);
    fireEvent.click(await screen.findByRole("radio", { name: /Dropped/ }));
    await act("Move to Closed");
    await waitFor(() => expect(one(FOOTER)).toMatchObject({ state: "closed", outcome: "dropped" }));
    await waitFor(() => expect(screen.queryByRole("link", { name: FOOTER })).toBeNull());
  });

  it("gives up the selection when the list is narrowed, and says when a change did not go through", async () => {
    open("/work#all-work", http.post("*/work/bulk", () => HttpResponse.json({ detail: "The server is busy." }, { status: 503 })));
    await screen.findByRole("link", { name: SIGN });
    fireEvent.click(within(row(FOOTER)).getByRole("checkbox"));
    await menu("Status", /^Backlog/);
    expect(await screen.findByText(/The items could not be changed\. The server is busy/)).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: /^To Do \d/ }));
    await waitFor(() => expect(screen.queryByRole("region", { name: "Change the selected items" })).toBeNull());
  });

  it("says when an address asks for an order there is not, and starts again", async () => {
    open("/work?sort=colour#all-work");
    expect(await screen.findByText("This link is outdated")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Show all work items" }));
    expect(await screen.findByRole("link", { name: SIGN })).toBeInTheDocument();
  });

  it("only shows what the reader may not change", async () => {
    open("/work#all-work", http.get("*/work/list", () => HttpResponse.json({
      items: [{ ...one(FOOTER), reference: "WEB-25", project_name: "Northwind website", epic_title: "Ongoing work", epic_reference: "WEB-1", late: false }], total: 1, all: 1, filters: {}, page: 1, per_page: 100, groups: [],
      projects: { prj_web: { name: "Northwind website", status: "archived", can_write: false, can_archive: false } },
    })));
    await screen.findByRole("link", { name: FOOTER });
    expect(within(row(FOOTER)).queryByRole("checkbox")).toBeNull();
    expect(within(row(FOOTER)).getByText("You can read this project, not change it")).toBeInTheDocument();
    expect(within(row(FOOTER)).getByText("Archived project")).toBeInTheDocument();
    expect(within(row(FOOTER)).queryByRole("button", { name: /^(Status|Assignee|Due date) of/ })).toBeNull();
    expect(screen.queryByRole("checkbox", { name: /^Select all/ })).toBeNull();
  });

  it("orders by a field on a phone, where the same facts stand under the title", async () => {
    vi.stubGlobal("innerWidth", 390);
    open("/work#all-work");
    await screen.findByRole("link", { name: SIGN });
    expect(screen.queryByRole("button", { name: /^Sort by/ })).toBeNull();
    expect(screen.getByRole("combobox", { name: "Order" })).toHaveTextContent("Sort by due");
    expect(within(row(FOOTER)).getByRole("button", { name: /^Assignee of/ })).toBeInTheDocument();
    expect(document.querySelector("[data-column=changed]")).toBeNull();
  });
});

describe("Summary", () => {
  it("counts by person, and each number opens as many items", async () => {
    open("/work#summary");
    const table = await screen.findByRole("table", { name: "Work items by person" });
    const cell = (name: string) => within(table).getByRole("link", { name });
    expect(cell("1 open, Not assigned")).toBeInTheDocument();
    expect(cell("3 Blocked, All").getAttribute("href")).toBeTruthy();
    const mine = within(table).getAllByRole("link", { name: /^\d+ Blocked, / })[0]!;
    const n = parseInt(mine.textContent!, 10);
    fireEvent.click(mine);
    expect(await screen.findByRole("tab", { name: "All work" })).toHaveAttribute("aria-selected", "true");
    await waitFor(() => expect(screen.getByRole("status")).toHaveTextContent(new RegExp(`^${n} item`)));
  });

  it("counts by project with the ones below, for the period and the project chosen", async () => {
    const { sent } = open("/work?by=project#summary");
    const table = await screen.findByRole("table", { name: "Work items by project" });
    expect(within(table).getAllByRole("rowheader").map((h) => h.textContent)).toEqual(["Northwind website", "Signs and photos", "Quarterly reporting", "All"]);
    await press("By person");
    await waitFor(() => expect(address()).toBe("#summary"));
    expect(sent.some((r) => r.path.includes("/work/summary?by=project&closed_in=14d"))).toBe(true);
  });

  it("says when there is no work, when none matches, and when it could not be counted", async () => {
    items.forEach((x) => setArchived(x, true));
    open("/work#summary");
    expect(await screen.findByText("No work items yet")).toBeInTheDocument();
    endProjects();
    open("/work?q=nothing-like-it#summary");
    expect(await screen.findByText("No work items match")).toBeInTheDocument();
    fireEvent.click(screen.getAllByRole("button", { name: "Clear filters" })[0]!);
    expect(await screen.findByRole("table")).toBeInTheDocument();
    endProjects();
    open("/work#summary", http.get("*/work/summary", () => HttpResponse.json({ detail: "down" }, { status: 503 })));
    expect(await screen.findByText("Work items could not be loaded", {}, { timeout: 5_000 })).toBeInTheDocument();
  });
});

describe("the page around them", () => {
  it("opens another part without the filters of this one, and copies the address", async () => {
    const copied = vi.fn(() => Promise.resolve());
    vi.stubGlobal("navigator", { ...navigator, clipboard: { writeText: copied } });
    open("/work?q=footer&f.due=late#my-work");
    await press("Copy link");
    await waitFor(() => expect(copied).toHaveBeenCalledWith(expect.stringMatching(/\/work\?q=footer&f\.due=late#my-work$/)));
    fireEvent.mouseDown(screen.getByRole("tab", { name: "All work" }), { button: 0 });
    await waitFor(() => expect(address()).toBe("#all-work"));
  });

  it("makes a new work item in the project that is chosen", async () => {
    open("/work");
    await press("New work item");
    await pick("Project", /Quarterly reporting/);
    fireEvent.change(await screen.findByRole("textbox", { name: /^Title/ }), { target: { value: "Book the printer" } });
    await act("Create work item");
    await waitFor(() => expect(one("Book the printer")).toMatchObject({ project: "prj_report", state: "backlog" }));
  });
});
