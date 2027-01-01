import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import { afterEach, describe, expect, it } from "vitest";

import { DANA } from "@/mocks/data/projectStore";
import { findItem, items, patchItem } from "@/mocks/data/workStore";
import { act, at, button, changes, endProjects, menu, pick, press, said, serveProjects, showProjects, type, undo, wasChanged } from "@/test/projects";

afterEach(endProjects);

const WORK = "/projects/prj_web/work";
const PICK = "Pick which locations take bookings";
const column = (name: string) => screen.findByRole("group", { name: new RegExp(`^${name}, `) });
const one = (title: string) => items.find((x) => x.title === title)!;

describe("the board of a project", () => {
  it("moves an item from its menu, and takes the move back", async () => {
    const sent = serveProjects();
    showProjects(WORK);
    expect(await within(await column("To Do")).findByText(PICK)).toBeInTheDocument();
    await menu(`Move or open ${PICK}`, /^Move to Backlog/);
    await waitFor(() => expect(one(PICK).state).toBe("backlog"));
    expect(changes(sent)).toContain(`PATCH /projects/prj_web/work/${one(PICK).id}`);
    await waitFor(() => expect(said()).toContain("Backlog"));
    undo();
    await waitFor(() => expect(one(PICK).state).toBe("todo"));
  });

  it("asks what a blocked item waits for before it moves, and leaves it where it was without an answer", async () => {
    serveProjects();
    showProjects(WORK);
    await menu(`Move or open ${PICK}`, /^Move to Blocked/);
    await act("Move to Blocked");
    expect(await screen.findByText("Enter a reason.")).toBeInTheDocument();
    await act("Cancel");
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(one(PICK).state).toBe("todo");

    await menu(`Move or open ${PICK}`, /^Move to Blocked/);
    await type("Reason", "The managers have to answer first");
    await act("Move to Blocked");
    await waitFor(() => expect(one(PICK)).toMatchObject({ state: "blocked", blocked_reason: "The managers have to answer first" }));
  });

  it("asks how an item ended, and puts the note into its discussion", async () => {
    const sent = serveProjects();
    showProjects(WORK);
    await menu(`Move or open ${PICK}`, /^Move to Closed/);
    fireEvent.click(await screen.findByRole("radio", { name: /Dropped/ }));
    await type("Note", "We start with one location");
    await act("Move to Closed");
    await waitFor(() => expect(one(PICK)).toMatchObject({ state: "closed", outcome: "dropped" }));
    await waitFor(() => expect(sent.find((r) => r.method === "POST" && r.path.endsWith("/threads"))?.body).toMatchObject({ knowledge_page_id: one(PICK).id, body: "We start with one location" }));
  });

  it("reads all that was said about an item in one request", async () => {
    const sent = serveProjects(http.get("*/api/v1/portal/threads/of-page", () => HttpResponse.json({
      items: [{ id: "thr_1", kind: "comment", status: "open", excerpt: "Which week?", events: [{ id: "tev_1", event_type: "comment", author_email: DANA, body: "Which week?", created_at: "2026-12-20T10:00:00Z" }, { id: "tev_2", event_type: "comment", author_email: DANA, body: "The first one", created_at: "2026-12-20T11:00:00Z" }] }],
      total: 1, all: 1, page: 1, per_page: 50,
    })));
    showProjects(`${WORK}/WEB-23`);
    expect(await screen.findByText("Which week?")).toBeInTheDocument();
    expect(screen.getByText("The first one")).toBeInTheDocument();
    expect(sent.filter((r) => r.path.includes("/threads/of-page?"))).toHaveLength(1);
  });

  it("puts an item back that somebody else has changed, and says who", async () => {
    serveProjects(http.patch("*/projects/:id/work/:ref", () => wasChanged()));
    showProjects(WORK);
    await menu(`Move or open ${PICK}`, /^Move to Backlog/);
    expect((await screen.findAllByText(/Marcus Johnson just changed this item/)).length).toBeGreaterThan(0);
    expect(within(await column("To Do")).getByText(PICK)).toBeInTheDocument();
  });

  it("does not offer to try again what stays refused", async () => {
    serveProjects(http.patch("*/projects/:id/work/:ref", () => HttpResponse.json({ detail: "no" }, { status: 403 })));
    showProjects(WORK);
    await menu(`Move or open ${PICK}`, /^Move to Backlog/);
    expect((await screen.findAllByText(/You no longer have permission to edit this project/)).length).toBeGreaterThan(0);
    expect(screen.queryByRole("button", { name: "Try again" })).toBeNull();
    expect(screen.getByRole("button", { name: "OK" })).toBeInTheDocument();
  });

  it("offers a reader nothing that would be refused", async () => {
    localStorage.setItem("mock-persona", "analyst");
    serveProjects();
    showProjects(WORK);
    expect(await within(await column("To Do")).findByText(PICK)).toBeInTheDocument();
    expect(screen.getByText(/You can view work items and comment\. To make changes, ask a lead to make you a member\./)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /New work item|^Move or|^Actions for/})).toBeNull();
    await press(PICK);
    await waitFor(() => expect(at()).toBe(`${WORK}/WEB-23`));
  });

  it("keeps the filters in the address, and says what they hide", async () => {
    serveProjects();
    showProjects(`${WORK}?q=footer`);
    expect(await screen.findByText("Fix the footer links")).toBeInTheDocument();
    expect(screen.queryByText(PICK)).toBeNull();
    fireEvent.change(screen.getByRole("searchbox"), { target: { value: "nothing like it" } });
    expect(await screen.findByText("No matching work items")).toBeInTheDocument();
    await press("Show all work items");
    expect(await screen.findByText(PICK)).toBeInTheDocument();
    expect(at()).toBe(WORK);
  });

  it("narrows by day with one press", async () => {
    serveProjects();
    showProjects(WORK);
    await column("To Do");
    await press(/^Filters/);
    expect(await screen.findByRole("radio", { name: "Any time" })).toBeChecked();
    fireEvent.click(screen.getByRole("radio", { name: "Overdue" }));
    await act("Show 2 work items");
    await waitFor(() => expect(at()).toBe(`${WORK}?due=late`));
  });

  it("keeps the last answer on the page while the server does not answer", async () => {
    serveProjects(http.get("*/projects/:id/work", () => HttpResponse.json({ detail: "it is busy" }, { status: 503 })));
    showProjects(WORK);
    expect(await screen.findByText(/The work was not loaded|could not be loaded/)).toBeInTheDocument();
    expect(await button("Try again")).toBeInTheDocument();
    expect(screen.getByRole("heading", { level: 1, name: "Northwind website" })).toBeInTheDocument();
  });
});

describe("a new work item", () => {
  it("needs only a title, and can be taken back", async () => {
    serveProjects();
    showProjects(`${WORK}?new=item`);
    await act("Create work item");
    expect(await screen.findByText("Enter a title, such as “Order the tills”.")).toBeInTheDocument();
    await type("Title", "Order the tills");
    await pick("Assignee", /Marcus Johnson/);
    await act("Create work item");
    await waitFor(() => expect(one("Order the tills")).toMatchObject({ state: "backlog", assignee: "marcus.johnson@example.com", epic: "kp_ep_ongoing" }));
    await waitFor(() => expect(said()).toMatch(/^WEB-\d+ created$/));
    expect(at()).toBe(WORK);
    undo();
    await waitFor(() => expect(one("Order the tills")).toBeUndefined());
  });

  it("keeps what was typed when it is refused", async () => {
    serveProjects(http.post("*/projects/:id/work", () => HttpResponse.json({ detail: "The server is busy." }, { status: 503 })));
    showProjects(`${WORK}?new=item`);
    await type("Title", "Order the tills");
    await act("Create work item");
    expect(await screen.findByText("The work item could not be created")).toBeInTheDocument();
    expect(screen.getByRole("textbox", { name: "Title" })).toHaveValue("Order the tills");
  });
});

describe("a work item", () => {
  const ITEM = `${WORK}/WEB-23`;

  it("says what it is, who does it and when it is due", async () => {
    serveProjects();
    showProjects(ITEM);
    expect(await screen.findByRole("heading", { name: PICK })).toBeInTheDocument();
    expect(screen.getByRole("region", { name: "Description" })).toHaveTextContent("Three of the seven locations");
    expect(await button("Change assignee")).toBeInTheDocument();
  });

  it("takes a press on a task of its description, and not over a text that is another one now", async () => {
    serveProjects();
    showProjects(ITEM);
    const tasks = async () => within(await screen.findByRole("region", { name: "Description" })).findAllByRole("checkbox", { name: "Task" });
    const pressed = (await tasks())[1]!;
    fireEvent.click(pressed);
    await waitFor(() => expect(findItem("prj_web", "WEB-23")!.text).toContain("- [x] Write down the opening hours"));
    await waitFor(async () => expect((await tasks()).map((b) => (b as HTMLInputElement).checked)).toEqual([true, true, false]));
    expect((await tasks())[1], "the box keeps its place, and with it the keyboard").toBe(pressed);
    findItem("prj_web", "WEB-23")!.version += 1;
    fireEvent.click((await tasks())[2]!);
    await waitFor(() => expect(said()).toMatch(/^The task was not changed: .* changed this since you opened it\. Try again\.$/));
    expect(findItem("prj_web", "WEB-23")!.text).toContain("- [ ] Choose the first one");
  });

  it("keeps two tasks that are pressed one after the other", async () => {
    const waiting: (() => void)[] = [];
    // Answers nothing itself: the mock portal does, once it is let go.
    serveProjects(http.patch("*/api/v1/portal/projects/prj_web/work/:ref", async () => { await new Promise<void>((go) => waiting.push(go)); }));
    showProjects(ITEM);
    const tasks = async () => within(await screen.findByRole("region", { name: "Description" })).findAllByRole<HTMLInputElement>("checkbox", { name: "Task" });
    const letGo = async () => { await waitFor(() => expect(waiting).toHaveLength(1)); waiting.pop()!(); };
    fireEvent.click((await tasks())[1]!);
    fireEvent.click((await tasks())[2]!);
    expect((await tasks()).map((b) => b.checked)).toEqual([true, true, true]);
    await letGo();
    await letGo();
    await waitFor(() => expect(findItem("prj_web", "WEB-23")!.text).toContain("- [x] Choose the first one"));
    expect(findItem("prj_web", "WEB-23")!.text).toContain("- [x] Write down the opening hours");
    expect(said()).toBeUndefined();
  });

  it("shows a viewer the tasks as they are", async () => {
    localStorage.setItem("mock-persona", "analyst");
    serveProjects();
    showProjects(ITEM);
    const about = within(await screen.findByRole("region", { name: "Description" }));
    expect(about.queryByRole("checkbox")).toBeNull();
    expect(about.getByText(/^Done:/)).toBeInTheDocument();
  });

  it("never writes over what somebody else saved meanwhile", async () => {
    serveProjects();
    showProjects(ITEM);
    await menu("More actions for this work item", "Edit title and description");
    await type("Title", "Pick the locations that take bookings");
    patchItem(findItem("prj_web", "WEB-23")!, { title: "Pick three locations" });
    findItem("prj_web", "WEB-23")!.version += 1;
    await press("Save");
    expect(await screen.findByText(/changed this while you were editing/)).toBeInTheDocument();
    expect(findItem("prj_web", "WEB-23")!.title).toBe("Pick three locations");
    expect(screen.getByRole("textbox", { name: "Title" })).toHaveValue("Pick the locations that take bookings");
    await press("Overwrite");
    await waitFor(() => expect(findItem("prj_web", "WEB-23")!.title).toBe("Pick the locations that take bookings"));
  });

  it("offers a picture for its description", async () => {
    serveProjects();
    showProjects(`${WORK}/WEB-23`);
    await press("Edit");
    // The comment box under it has an Image button of its own.
    fireEvent.click(await within(await screen.findByRole("region", { name: "Edit" })).findByRole("button", { name: "Image" }));
    expect(await screen.findByRole("dialog", { name: "Add image" })).toBeInTheDocument();
    await press("Cancel");
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(screen.getByRole("textbox", { name: "Title" })).toHaveValue(PICK);
  });

  it("is only read by a viewer, who can still take part in its discussion", async () => {
    localStorage.setItem("mock-persona", "analyst");
    serveProjects();
    showProjects(ITEM);
    expect(await screen.findByRole("heading", { name: PICK })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /^Change |^Edit$|^State of/ })).toBeNull();
    expect(await screen.findByRole("textbox")).toBeEnabled();
  });

  it("tells what was said and changed in one list, and shows what a text said before", async () => {
    serveProjects();
    showProjects(ITEM);
    expect(await screen.findByText(/The Pier has nobody at the desk/)).toBeInTheDocument();
    fireEvent.mouseDown(screen.getByRole("tab", { name: "All" }), { button: 0 });
    fireEvent.click(screen.getByRole("button", { name: "Show" }));
    fireEvent.click(await screen.findByRole("button", { name: /changed the title/ }));
    expect(await screen.findByText("Choose locations")).toBeInTheDocument();
  });

  it("changes its start and its due date in one request, which is one line of its history", async () => {
    const sent = serveProjects();
    showProjects(ITEM);
    const was = findItem("prj_web", "WEB-23")!.history.length;
    const patched = () => changes(sent).filter((c) => c.startsWith("PATCH "));
    await press(/^Change (the )?(start and )?due date/);
    fireEvent.change(await screen.findByLabelText("Start date"), { target: { value: "2027-03-20" } });
    fireEvent.change(screen.getByLabelText("Due date"), { target: { value: "2027-03-12" } });
    await act("Save");
    expect(await screen.findByText(/The start date is after the due date/)).toBeInTheDocument();
    expect(patched()).toEqual([]);

    fireEvent.change(screen.getByLabelText("Start date"), { target: { value: "2027-03-02" } });
    await act("Save");
    await waitFor(() => expect(findItem("prj_web", "WEB-23")).toMatchObject({ start: "2027-03-02", due: "2027-03-12" }));
    expect(patched()).toHaveLength(1);
    const { history } = findItem("prj_web", "WEB-23")!;
    expect(history).toHaveLength(was + 1);
    expect(history[history.length - 1]).toMatchObject({ action: "work_dates", to: "2027-03-02/2027-03-12" });
  });

  it("says that an address names nothing", async () => {
    serveProjects();
    showProjects(`${WORK}/WEB-999`);
    expect(await screen.findByText("Work item not found")).toBeInTheDocument();
  });
});

describe("an epic", () => {
  const EPIC = `${WORK}/WEB-2`;

  it("closes once its open work has moved to another one", async () => {
    const sent = serveProjects();
    showProjects(EPIC);
    await press("Close…");
    expect(await screen.findByText(/still open\. To close the epic, move/)).toBeInTheDocument();
    await act(/^Move \d+ items and close$/);
    await waitFor(() => expect(sent.find((r) => r.method === "PATCH")?.body).toMatchObject({ status: "closed", move_open_to: "kp_ep_ongoing" }));
    expect(await button("Reopen")).toBeInTheDocument();
    expect(items.filter((x) => x.epic === "kp_ep_booking" && x.state !== "closed")).toEqual([]);
  });

  it("lists what is late and what is due after its end, each once", async () => {
    serveProjects();
    showProjects(EPIC);
    const risk = await screen.findByRole("region", { name: "At risk" });
    expect(within(risk).getByRole("heading")).toHaveTextContent("2 items are overdue, 1 item is due after the epic ends");
    expect(within(risk).getAllByRole("link").map((a) => a.textContent!.split(" ")[0])).toEqual(["WEB-26", "WEB-28", "WEB-22"]);
  });

  it("adds work to itself", async () => {
    serveProjects();
    showProjects(EPIC);
    await press("New work item");
    await type("Title", "Test the form with two people");
    await act("Create work item");
    await waitFor(() => expect(one("Test the form with two people")).toMatchObject({ epic: "kp_ep_booking" }));
  });

  it("stays the last ongoing one until there is another", async () => {
    serveProjects();
    showProjects(`${WORK}/WEB-1`);
    await press("Archive…");
    expect(await screen.findByText("This epic cannot be archived yet")).toBeInTheDocument();
  });
});

describe("the list of work", () => {
  it("lists every epic with its work, and changes a state in its row", async () => {
    serveProjects();
    showProjects(`${WORK}?view=list`);
    expect(await screen.findByRole("region", { name: "Booking launch" })).toBeInTheDocument();
    await menu(`Status of ${PICK}: To Do`, "Backlog");
    await waitFor(() => expect(one(PICK).state).toBe("backlog"));
  });
});

describe("the archive", () => {
  it("puts an item back on the board, and can archive it again", async () => {
    serveProjects();
    showProjects(`${WORK}?view=archive`);
    await menu("Actions for Old booking form", "Restore");
    await waitFor(() => expect(one("Old booking form").archived_at).toBeUndefined());
    await waitFor(() => expect(said()).toContain("restored to the board"));
    undo();
    await waitFor(() => expect(one("Old booking form").archived_at).toBeDefined());
  });

  it("is only read by somebody who does not lead the project", async () => {
    localStorage.setItem("mock-persona", "analyst");
    serveProjects();
    showProjects(`${WORK}?view=archive`);
    expect(await screen.findByRole("link", { name: "Old booking form" })).toBeInTheDocument();
    expect(screen.queryByRole("checkbox")).toBeNull();
    fireEvent.keyDown(await button("Actions for Old booking form"), { key: "Enter" });
    await screen.findAllByRole("menuitem");
    expect(screen.queryByRole("menuitem", { name: "Restore" })).toBeNull();
  });

  it("counts closed items before it archives them", async () => {
    const sent = serveProjects();
    showProjects(WORK);
    await press("Archive closed items…");
    await act(/^Archive \d+ work items?$/);
    await waitFor(() => expect(sent.find((r) => r.method === "POST" && r.path.endsWith("closed-before"))?.body).toMatchObject({ count: 1 }));
    await waitFor(() => expect(said()).toBe("1 work item archived"));
  });
});
