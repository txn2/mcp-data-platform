import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { renderWithQuery, signIn } from "@/test/applicationHarness";
import { ApiError } from "@/api/portal/client";
import type { ProjectView } from "@/api/portal/hooks/projects";
import type { Board, Epic, MyWork, WorkItem } from "@/api/portal/hooks/work";
import { readProjectPath } from "../ProjectPage";
import { ProjectWork } from "./ProjectWork";
import { MyWorkPage } from "./MyWorkPage";
import { asks, changeText, columns, dueText, filterSentence, keyboardStep, readFilter, refusedText, spotOf, writeFilter } from "./workModel";

vi.mock("@/components/feedback/FeedbackButton", () => ({ FeedbackButton: () => null }));

// #3260 (the Work tab) and #3261 (My work): what a person sees and does.

const VIEW: ProjectView = {
  id: "prj_web",
  name: "Acme website",
  description: "",
  status: "active",
  created_by: "dana@example.com",
  created_at: "2026-12-01T00:00:00Z",
  updated_at: "2026-12-01T00:00:00Z",
  role: "member",
  attributes: { groups: [], can_write: false, can_manage: false, addable: [] },
  team: { own: [], inherited: [] },
  children: [],
  related: [],
  items: {},
};

const counts = { total: 3, open: 2, closed: 1, closed_lately: 1, late: 0, blocked: 0 };
const epic = (id: string, title: string, perpetual: boolean): Epic => ({
  id,
  reference: `WEB-${id.length}`,
  number: 1,
  project: "prj_web",
  project_name: "Acme website",
  title,
  version: 1,
  perpetual,
  status: perpetual ? "active" : "open",
  late: false,
  counts,
  at_risk: [],
  created_by: "dana@example.com",
  created_at: "2026-12-01T00:00:00Z",
  updated_at: "2026-12-01T00:00:00Z",
});

const EPICS = [epic("ep_ongoing", "Ongoing work", true), epic("ep_launch", "Survey launch", false)];

const item = (n: number, title: string, state: WorkItem["state"], more: Partial<WorkItem> = {}): WorkItem => ({
  id: `kp_${n}`,
  reference: `WEB-${n}`,
  number: n,
  project: "prj_web",
  project_name: "Acme website",
  epic: "ep_launch",
  epic_reference: "WEB-9",
  epic_title: "Survey launch",
  title,
  version: 3,
  state,
  rank: n,
  late: false,
  state_at: "2026-12-20T00:00:00Z",
  created_by: "dana@example.com",
  created_at: "2026-12-10T00:00:00Z",
  updated_at: "2026-12-20T00:00:00Z",
  ...more,
});

const ITEMS = [
  item(14, "Rate the visit, 1 to 5", "todo", { assignee: "sam@example.com" }),
  item(12, "Texted link opens the receipt", "backlog", { assignee: "jordan@example.com" }),
  item(11, "Send survey texts in batches", "blocked", { blocked_reason: "Waiting on the SMS provider" }),
  item(8, "Receipt page on phone", "closed", { outcome: "done" }),
];

const board = (more: Partial<Board> = {}): Board => ({ project: "prj_web", key: "WEB", can_write: true, can_archive: false, epics: EPICS, items: ITEMS, poll_seconds: 15, closed_hidden: 0, hidden: 0, ...more });

interface Sent {
  method: string;
  path: string;
  body: unknown;
}

type Answer = (path: string, method: string, body: unknown) => Response | undefined;

const ok = (v: unknown, status = 200) => new Response(JSON.stringify(v), { status });

/** serve answers the work routes from a board, and first from answer, recording each request. */
function serve(b: Board | null, answer: Answer = () => undefined): Sent[] {
  const sent: Sent[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: string, init?: RequestInit) => {
      const url = new URL(input, window.location.origin);
      const method = init?.method ?? "GET";
      const body = typeof init?.body === "string" ? (JSON.parse(init.body) as unknown) : undefined;
      const path = url.pathname.replace("/api/v1/portal", "") + url.search;
      sent.push({ method, path, body });
      const special = answer(path, method, body);
      if (special) return special;
      if (!b) return ok({ detail: "no such project" }, 404);
      if (method === "PATCH") return ok({ work_item: { ...ITEMS[0], ...(body as object) } });
      if (method === "POST" && path.startsWith("/threads")) return ok({ id: "t1" }, 201);
      if (path.startsWith("/projects/prj_web/work")) return ok(b);
      return ok({ detail: "no handler" }, 404);
    }),
  );
  return sent;
}

const nav = vi.fn();
const renderTab = (location = "/projects/prj_web/work") => renderWithQuery(<ProjectWork view={VIEW} page="" location={location} onNavigate={nav} />);
const column = (name: string) => screen.getByRole("region", { name: new RegExp(`^${name}, \\d+ work items`) });
const openMenu = (ref: string, within_: HTMLElement) =>
  fireEvent.pointerDown(within(within_).getByRole("button", { name: `Actions for ${ref}` }), { button: 0, ctrlKey: false });

beforeEach(() => {
  nav.mockReset();
  signIn("sam@example.com", false);
});
afterEach(() => {
  vi.unstubAllGlobals();
  vi.useRealTimers();
});

describe("the Work tab's rules", () => {
  it("puts each item in its state's column, and asks first only for Blocked and Closed", () => {
    const cols = columns(ITEMS);
    expect(cols.todo.map((i) => i.reference)).toEqual(["WEB-14"]);
    expect(cols.closed.map((i) => i.reference)).toEqual(["WEB-8"]);
    expect([asks("todo"), asks("backlog"), asks("blocked"), asks("closed")]).toEqual([null, null, "reason", "outcome"]);
  });

  it("moves a picked-up card one column at a time, never past the board's edge", () => {
    const cols = columns(ITEMS);
    expect(keyboardStep(cols, { state: "todo", index: 0 }, "ArrowRight")).toEqual({ state: "blocked", index: 1 });
    expect(keyboardStep(cols, { state: "todo", index: 0 }, "ArrowLeft")).toEqual({ state: "backlog", index: 1 });
    expect(keyboardStep(cols, { state: "backlog", index: 0 }, "ArrowLeft")).toBeNull();
    expect(keyboardStep(cols, { state: "closed", index: 0 }, "ArrowRight")).toBeNull();
    expect(keyboardStep(cols, { state: "todo", index: 0 }, "a")).toBeNull();
  });

  it("writes a due date as a person reads it", () => {
    const now = new Date(2026, 11, 22);
    expect(dueText("2026-12-22", now)).toBe("Today");
    expect(dueText("2026-12-23", now)).toBe("Tomorrow");
    expect(dueText("2026-12-21", now)).toBe("Yesterday");
    expect(dueText("2027-01-06", now)).toBe("Jan 6");
    expect(dueText(undefined, now)).toBe("");
  });

  it("carries its filters in the address, so a copied link opens the same board", () => {
    const f = { epics: ["ep_launch"], assignee: "me", due: "week" as const };
    const q = writeFilter(f, "list");
    expect(readFilter(q.slice(1))).toEqual(f);
    expect(new URLSearchParams(q).get("view")).toBe("list");
    expect(writeFilter({ epics: [], assignee: "", due: "any" }, "board")).toBe("");
    expect(filterSentence(f, EPICS)).toBe("Epic: Survey launch and Assignee: me and Due: this week");
  });

  it("names a history entry in words, an epic by its title", () => {
    expect(changeText({ action: "work_state", actor: "a", agent: false, from: "todo", to: "doing", at: "" })).toBe("moved it from To Do to Doing");
    expect(changeText({ action: "work_moved", actor: "a", agent: false, from: "ep_ongoing", to: "ep_launch", at: "" }, EPICS)).toBe("moved it from Ongoing work to Survey launch");
    expect(changeText({ action: "work_assigned", actor: "a", agent: false, from: "", to: "sam@example.com", at: "" })).toBe("changed the assignee from none to sam@example.com");
  });

  it("says why a move was refused", () => {
    expect(refusedText(new ApiError(403, "not allowed"))).toMatch(/Viewer of this project now/);
    expect(refusedText(new ApiError(404, "no such epic or work item"))).toMatch(/no longer on this board/);
    expect(refusedText(new ApiError(400, "a blocked work item says why"))).toBe("a blocked work item says why");
  });

  it("reads the Work tab and a work item from a project address", () => {
    expect(readProjectPath("/projects/prj_web/work")).toEqual({ id: "prj_web", tab: "work", page: "" });
    expect(readProjectPath("/projects/prj_web/work/WEB-14?x=1")).toEqual({ id: "prj_web", tab: "work", page: "WEB-14" });
  });
});

describe("the board", () => {
  it("shows a Member four columns of cards with what each waits on or how it ended", async () => {
    serve(board());
    renderTab();
    expect(await screen.findAllByText("Rate the visit, 1 to 5")).not.toHaveLength(0);
    expect(within(column("To Do")).getByText("WEB-14")).toBeTruthy();
    expect(within(column("Blocked")).getByText("Waiting on the SMS provider")).toBeTruthy();
    expect(within(column("Closed")).getByText("Done")).toBeTruthy();
    expect(within(column("Closed")).getByText("Last 14 days")).toBeTruthy();
    expect(screen.getByRole("button", { name: /New work item/ })).toBeTruthy();
    expect(screen.queryByText(/You are a Viewer/)).toBeNull();
    expect(screen.queryByText("Doing")).toBeNull();
  });

  it("moves a card from its menu and sends the new state", async () => {
    const sent = serve(board());
    renderTab();
    await screen.findAllByText("Rate the visit, 1 to 5");
    openMenu("WEB-14", column("To Do"));
    fireEvent.click(await screen.findByRole("menuitem", { name: /^Backlog/ }));
    await waitFor(() => expect(sent.some((r) => r.method === "PATCH")).toBe(true));
    const patch = sent.find((r) => r.method === "PATCH")!;
    expect(patch.path).toBe("/projects/prj_web/work/kp_14");
    expect(patch.body).toEqual({ state: "backlog", base_version: 3 });
  });

  it("asks for a reason before Blocked, and sends it", async () => {
    const sent = serve(board());
    renderTab();
    await screen.findAllByText("Rate the visit, 1 to 5");
    openMenu("WEB-14", column("To Do"));
    fireEvent.click(await screen.findByRole("menuitem", { name: /^Blocked/ }));
    const dialog = await screen.findByRole("dialog", { name: "Move WEB-14 to Blocked" });
    const move = within(dialog).getByRole("button", { name: "Move to Blocked" }) as HTMLButtonElement;
    expect(move.disabled).toBe(true);
    expect(within(dialog).getByText("Give a reason or pick a work item to move it.")).toBeTruthy();
    fireEvent.change(within(dialog).getByRole("textbox", { name: "Reason" }), { target: { value: "Waiting on the vendor" } });
    fireEvent.click(move);
    await waitFor(() => expect(sent.find((r) => r.method === "PATCH")?.body).toEqual({ state: "blocked", blocked_reason: "Waiting on the vendor", base_version: 3 }));
  });

  it("can block on another work item instead of a reason", async () => {
    const sent = serve(board());
    renderTab();
    await screen.findAllByText("Rate the visit, 1 to 5");
    openMenu("WEB-14", column("To Do"));
    fireEvent.click(await screen.findByRole("menuitem", { name: /^Blocked/ }));
    const dialog = await screen.findByRole("dialog");
    fireEvent.click(within(dialog).getByRole("option", { name: /WEB-12/ }));
    fireEvent.click(within(dialog).getByRole("button", { name: "Move to Blocked" }));
    await waitFor(() => expect(sent.find((r) => r.method === "PATCH")?.body).toEqual({ state: "blocked", blocked_by: "WEB-12", base_version: 3 }));
  });

  it("asks how a closed item ended, and adds the note to its discussion", async () => {
    const sent = serve(board());
    renderTab();
    await screen.findAllByText("Rate the visit, 1 to 5");
    openMenu("WEB-14", column("To Do"));
    fireEvent.click(await screen.findByRole("menuitem", { name: /^Closed/ }));
    const dialog = await screen.findByRole("dialog", { name: "Close WEB-14" });
    fireEvent.click(within(dialog).getByRole("radio", { name: /^Dropped/ }));
    fireEvent.change(within(dialog).getByRole("textbox", { name: "Note" }), { target: { value: "The stores asked not to." } });
    fireEvent.click(within(dialog).getByRole("button", { name: "Close as dropped" }));
    await waitFor(() => expect(sent.find((r) => r.method === "PATCH")?.body).toEqual({ state: "closed", outcome: "dropped", base_version: 3 }));
    await waitFor(() => expect(sent.find((r) => r.path === "/threads")?.body).toMatchObject({ kind: "comment", target_type: "knowledge_page", knowledge_page_id: "kp_14", body: "The stores asked not to." }));
  });

  it("puts a refused move back and says why", async () => {
    serve(board(), (_path, method) => (method === "PATCH" ? ok({ detail: "You are a Viewer of Acme website: you can read its work and join discussions" }, 403) : undefined));
    renderTab();
    await screen.findAllByText("Rate the visit, 1 to 5");
    openMenu("WEB-14", column("To Do"));
    fireEvent.click(await screen.findByRole("menuitem", { name: /^Backlog/ }));
    expect(await screen.findByText("WEB-14 was not moved")).toBeTruthy();
    expect(screen.getByText(/You are a Viewer of this project now/)).toBeTruthy();
    expect(within(column("To Do")).getByText("WEB-14")).toBeTruthy();
    expect(within(column("Backlog")).queryByText("WEB-14")).toBeNull();
  });

  it("moves a card with the keyboard: Space, an arrow, Space", async () => {
    const sent = serve(board());
    renderTab();
    await screen.findAllByText("Rate the visit, 1 to 5");
    const title = within(column("To Do")).getByRole("button", { name: "Rate the visit, 1 to 5" });
    fireEvent.keyDown(title, { key: " " });
    expect(screen.getByText("WEB-14 picked up in To Do.")).toBeTruthy();
    fireEvent.keyDown(title, { key: "ArrowLeft" });
    expect(screen.getByText("WEB-14 moved to Backlog, position 2 of 2.")).toBeTruthy();
    const moved = within(column("Backlog")).getByRole("button", { name: "Rate the visit, 1 to 5" });
    fireEvent.keyDown(moved, { key: " " });
    await waitFor(() => expect(sent.find((r) => r.method === "PATCH")?.body).toEqual({ state: "backlog", after: "WEB-12", base_version: 3 }));
  });

  it("puts a picked-up card back on Escape", async () => {
    const sent = serve(board());
    renderTab();
    await screen.findAllByText("Rate the visit, 1 to 5");
    const title = within(column("To Do")).getByRole("button", { name: "Rate the visit, 1 to 5" });
    fireEvent.keyDown(title, { key: " " });
    fireEvent.keyDown(title, { key: "ArrowLeft" });
    fireEvent.keyDown(within(column("Backlog")).getByRole("button", { name: "Rate the visit, 1 to 5" }), { key: "Escape" });
    expect(screen.getByText("WEB-14 put back in To Do.")).toBeTruthy();
    expect(within(column("To Do")).getByText("WEB-14")).toBeTruthy();
    expect(sent.some((r) => r.method === "PATCH")).toBe(false);
  });

  it("lets a Viewer read and open, never move or add", async () => {
    serve(board({ can_write: false }));
    renderTab();
    expect(await screen.findByText("You are a Viewer: you can read work items and join their discussions.")).toBeTruthy();
    expect(screen.queryByRole("button", { name: /New work item/ })).toBeNull();
    fireEvent.keyDown(within(column("To Do")).getByRole("button", { name: "Rate the visit, 1 to 5" }), { key: " " });
    expect(screen.queryByText(/picked up/)).toBeNull();
    openMenu("WEB-14", column("To Do"));
    expect(await screen.findByRole("menuitem", { name: "Open" })).toBeTruthy();
    expect(screen.queryByRole("menuitem", { name: /^Backlog/ })).toBeNull();
  });

  it("says so when a project has no work yet, and offers to add some", async () => {
    serve(board({ items: [] }));
    renderTab();
    expect(await screen.findByText("No work items on the board")).toBeTruthy();
    expect(screen.getByText(/New items go into Ongoing work/)).toBeTruthy();
  });

  it("says nothing matches the filters, and clears them", async () => {
    serve(board());
    renderTab("/projects/prj_web/work?due=week");
    expect(await screen.findByText("No work items match")).toBeTruthy();
    expect(screen.getByText("Nothing matches Due: this week. 4 work items are hidden by these filters.")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: /Clear filters/ }));
    expect(nav).toHaveBeenCalledWith("/projects/prj_web/work", { replace: true });
  });

  it("asks the route for one epic's work when one epic is picked", async () => {
    const sent = serve(board());
    renderTab("/projects/prj_web/work?epic=ep_launch&assignee=me");
    await screen.findAllByText("Rate the visit, 1 to 5");
    expect(sent[0]!.path).toBe("/projects/prj_web/work?epic=ep_launch&assignee=me");
  });

  it("shows columns while the board loads", () => {
    vi.stubGlobal("fetch", vi.fn(() => new Promise(() => undefined)));
    renderTab();
    expect(screen.getByLabelText("Loading work items")).toBeTruthy();
  });

  it("answers a project the reader cannot open as one that is not there", async () => {
    serve(null);
    renderTab();
    expect(await screen.findByText("Project not found")).toBeTruthy();
  });

  it("reads the board again every poll_seconds", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const sent = serve(board());
    renderTab();
    await screen.findAllByText("Rate the visit, 1 to 5");
    const reads = () => sent.filter((r) => r.method === "GET" && r.path.startsWith("/projects/prj_web/work")).length;
    const first = reads();
    await act(async () => {
      await vi.advanceTimersByTimeAsync(15_000);
    });
    await waitFor(() => expect(reads()).toBeGreaterThan(first));
  });

  it("lists the epics with their progress, opening onto their work items", async () => {
    serve(board());
    renderTab("/projects/prj_web/work?view=list");
    expect(await screen.findByRole("columnheader", { name: "Progress" })).toBeTruthy();
    expect(screen.getByText("1 of 3 closed")).toBeTruthy();
    expect(screen.getByText("2 open, 1 closed in the last 14 days")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Show work items of Survey launch" }));
    expect(screen.getByRole("button", { name: "Rate the visit, 1 to 5" })).toBeTruthy();
  });

  it("adds a work item into Ongoing work unless another epic is picked", async () => {
    const sent = serve(board(), (path, method) => (method === "POST" && path === "/projects/prj_web/work" ? ok(item(30, "New thing", "backlog"), 201) : undefined));
    renderTab();
    await screen.findAllByText("Rate the visit, 1 to 5");
    fireEvent.click(screen.getByRole("button", { name: /New work item/ }));
    const dialog = await screen.findByRole("dialog", { name: "New work item" });
    expect((within(dialog).getByLabelText("Epic") as HTMLSelectElement).value).toBe("ep_ongoing");
    fireEvent.change(within(dialog).getByLabelText("Title"), { target: { value: "New thing" } });
    fireEvent.click(within(dialog).getByRole("button", { name: "Create work item" }));
    await waitFor(() => expect(nav).toHaveBeenCalledWith("/projects/prj_web/work/WEB-30"));
    expect(sent.find((r) => r.method === "POST")?.body).toEqual({ title: "New thing", epic: "ep_ongoing" });
  });

  it("adds a dated epic", async () => {
    const sent = serve(board(), (path, method) => (method === "POST" && path === "/projects/prj_web/epics" ? ok(epic("ep_new", "Holiday menu", false), 201) : undefined));
    renderTab();
    await screen.findAllByText("Rate the visit, 1 to 5");
    fireEvent.click(screen.getByRole("button", { name: /New epic/ }));
    const dialog = await screen.findByRole("dialog", { name: "New epic" });
    fireEvent.change(within(dialog).getByLabelText("Title"), { target: { value: "Holiday menu" } });
    fireEvent.change(within(dialog).getByLabelText("Due"), { target: { value: "2027-01-15" } });
    fireEvent.click(within(dialog).getByRole("button", { name: "Create epic" }));
    await waitFor(() => expect(sent.find((r) => r.method === "POST")?.body).toEqual({ title: "Holiday menu", due: "2027-01-15" }));
  });
});

describe("a work item's page", () => {
  const view = (it: WorkItem) => (path: string, method: string) => (method === "GET" && path === `/projects/prj_web/work/${it.reference}` ? ok({ work_item: it }) : undefined);
  const renderPage = (ref: string) => renderWithQuery(<ProjectWork view={VIEW} page={ref} location={`/projects/prj_web/work/${ref}`} onNavigate={nav} />);

  it("shows its text, properties and history", async () => {
    const it = item(14, "Rate the visit, 1 to 5", "todo", {
      text: "Ask for a rating after the sale.",
      history: [{ action: "work_state", actor: "dana@example.com", agent: true, from: "backlog", to: "todo", at: "2026-12-20T00:00:00Z" }],
    });
    serve(board(), view(it));
    renderPage("WEB-14");
    expect(await screen.findByText("Ask for a rating after the sale.")).toBeTruthy();
    expect(screen.getByRole("complementary", { name: "Properties" })).toBeTruthy();
    expect(screen.getByText(/moved it from Backlog to To Do/)).toBeTruthy();
    expect(screen.getByText(/an agent for them/)).toBeTruthy();
  });

  it("changes its state where it is shown, asking first for Closed", async () => {
    const it = item(14, "Rate the visit, 1 to 5", "todo");
    const sent = serve(board(), view(it));
    renderPage("WEB-14");
    const state = (await screen.findByRole("combobox", { name: "State" })) as HTMLSelectElement;
    fireEvent.change(state, { target: { value: "closed" } });
    expect(await screen.findByRole("dialog", { name: "Close WEB-14" })).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Close as done" }));
    await waitFor(() => expect(sent.find((r) => r.method === "PATCH")?.body).toEqual({ state: "closed", outcome: "done", base_version: 3 }));
  });

  it("saves its text against the version shown, and says so when it changed meanwhile", async () => {
    const it = item(14, "Rate the visit, 1 to 5", "todo", { version: 3 });
    const sent = serve(board(), (path, method) =>
      method === "PATCH" ? ok({ detail: "the text changed since version 3; read it again and make the change on the version you are shown" }, 400) : view(it)(path, method),
    );
    renderPage("WEB-14");
    fireEvent.click(await screen.findByRole("button", { name: "Edit" }));
    fireEvent.change(screen.getByRole("textbox", { name: "Text" }), { target: { value: "New text" } });
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(await screen.findByText(/Nothing was saved\. the text changed since version 3/)).toBeTruthy();
    expect(sent.find((r) => r.method === "PATCH")?.body).toEqual({ title: "Rate the visit, 1 to 5", text: "New text", base_version: 3 });
  });

  it("answers a reference the reader cannot open as one that does not exist", async () => {
    serve(board(), (path) => (path === "/projects/prj_web/work/WEB-99" ? ok({ detail: "no such epic or work item" }, 404) : undefined));
    renderPage("WEB-99");
    expect(await screen.findByText("Work item not found")).toBeTruthy();
  });

  it("shows an epic with its progress and its work items", async () => {
    const e = { ...EPICS[1]!, reference: "WEB-9", due: "2027-01-31", at_risk: [{ id: "kp_31", reference: "WEB-31", title: "Late one", due: "2027-02-08" }] };
    serve(board(), (path, method) => (method === "GET" && path === "/projects/prj_web/work/WEB-9" ? ok({ epic: e }) : undefined));
    renderPage("WEB-9");
    expect(await screen.findByText("1 of 3 closed, 33%")).toBeTruthy();
    expect(screen.getByText(/WEB-31 is due Feb 8, after the epic/)).toBeTruthy();
    expect(((await screen.findByRole("combobox", { name: "Status" })) as HTMLSelectElement).value).toBe("open");
  });
});

describe("My work", () => {
  const mine = (groups: MyWork["groups"]): MyWork => ({ count: groups.reduce((n, g) => n + g.items.length, 0), late: groups[0]?.items.length ?? 0, due: groups[0]?.items.length ?? 0, groups });

  it("lists the reader's work across projects, late first", async () => {
    const other = { ...item(3, "Fix the export", "todo"), project: "prj_ops", project_name: "Ops", epic_title: "Ongoing work" };
    serve(board(), (path) => (path === "/my-work" ? ok(mine([{ key: "late", label: "Late", items: [ITEMS[1]!] }, { key: "todo", label: "To Do", items: [other] }])) : undefined));
    renderWithQuery(<MyWorkPage onNavigate={nav} />);
    const late = await screen.findByRole("region", { name: "Late" });
    expect(within(late).getByText("Texted link opens the receipt")).toBeTruthy();
    expect(screen.getByText("Ops / Ongoing work")).toBeTruthy();
    expect(screen.getByText("2 open · 1 late")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Fix the export" }));
    expect(nav).toHaveBeenCalledWith("/projects/prj_ops/work/WEB-3");
  });

  it("changes a state in the item's own project", async () => {
    const other = { ...item(3, "Fix the export", "todo"), project: "prj_ops" };
    const sent = serve(board(), (path) => (path === "/my-work" ? ok(mine([{ key: "todo", label: "To Do", items: [other] }])) : undefined));
    renderWithQuery(<MyWorkPage onNavigate={nav} />);
    fireEvent.change(await screen.findByRole("combobox", { name: "State of WEB-3" }), { target: { value: "backlog" } });
    await waitFor(() => expect(sent.find((r) => r.method === "PATCH")).toMatchObject({ path: "/projects/prj_ops/work/kp_3", body: { state: "backlog" } }));
  });

  it("says when nothing is assigned", async () => {
    serve(board(), (path) => (path === "/my-work" ? ok({ count: 0, late: 0, due: 0, groups: [] }) : undefined));
    renderWithQuery(<MyWorkPage onNavigate={nav} />);
    expect(await screen.findByText("Nothing is assigned to you.")).toBeTruthy();
  });

  it("shows rows while it loads", () => {
    vi.stubGlobal("fetch", vi.fn(() => new Promise(() => undefined)));
    renderWithQuery(<MyWorkPage onNavigate={nav} />);
    expect(screen.getByLabelText("Loading your work")).toBeTruthy();
  });
});

describe("order, versions and what the board leaves out", () => {
  const two = [item(14, "Rate the visit, 1 to 5", "todo", { rank: 2 }), item(15, "Pick the stores", "todo", { rank: 1 }), item(12, "Texted link opens the receipt", "backlog")];

  it("orders each column by rank, and places a card before the next one or after the last", () => {
    const cols = columns(two);
    expect(cols.todo.map((i) => i.reference)).toEqual(["WEB-15", "WEB-14"]);
    expect(spotOf(cols, "kp_15")).toEqual({ before: "WEB-14" });
    expect(spotOf(cols, "kp_14")).toEqual({ after: "WEB-15" });
    expect(spotOf(cols, "kp_12")).toEqual({});
    expect(keyboardStep(cols, { state: "todo", index: 1 }, "ArrowUp")).toEqual({ state: "todo", index: 0 });
    expect(keyboardStep(cols, { state: "todo", index: 1 }, "ArrowDown")).toBeNull();
    expect(keyboardStep(cols, { state: "todo", index: 0 }, "ArrowUp")).toBeNull();
  });

  it("reorders a card within its column with the keyboard, sending where it goes", async () => {
    const sent = serve(board({ items: two }));
    renderTab();
    await screen.findAllByText("Rate the visit, 1 to 5");
    const title = within(column("To Do")).getByRole("button", { name: "Rate the visit, 1 to 5" });
    fireEvent.keyDown(title, { key: " " });
    fireEvent.keyDown(title, { key: "ArrowUp" });
    expect(screen.getByText("WEB-14 moved to To Do, position 1 of 2.")).toBeTruthy();
    fireEvent.keyDown(within(column("To Do")).getByRole("button", { name: "Rate the visit, 1 to 5" }), { key: " " });
    await waitFor(() => expect(sent.find((r) => r.method === "PATCH")?.body).toEqual({ before: "WEB-15", base_version: 3 }));
  });

  it("places a card dropped on another just before it", async () => {
    const sent = serve(board({ items: two }));
    renderTab();
    await screen.findAllByText("Rate the visit, 1 to 5");
    const target = within(column("Backlog")).getByRole("article", { name: /WEB-12/ });
    fireEvent.drop(target, { dataTransfer: { getData: () => "kp_14" } });
    await waitFor(() => expect(sent.find((r) => r.method === "PATCH")?.body).toEqual({ state: "backlog", before: "WEB-12", base_version: 3 }));
  });

  it("says who changed a card since the board was read, puts it back and reads the board again", async () => {
    const detail = "It changed since you opened the board: priya@example.com moved it to Blocked.";
    const sent = serve(board(), (_path, method) => (method === "PATCH" ? ok({ detail }, 409) : undefined));
    renderTab();
    await screen.findAllByText("Rate the visit, 1 to 5");
    const reads = () => sent.filter((r) => r.method === "GET" && r.path.startsWith("/projects/prj_web/work")).length;
    const before = reads();
    openMenu("WEB-14", column("To Do"));
    fireEvent.click(await screen.findByRole("menuitem", { name: /^Backlog/ }));
    expect(await screen.findByText(detail)).toBeTruthy();
    expect(screen.getByText("WEB-14 was not moved")).toBeTruthy();
    expect(within(column("To Do")).getByText("WEB-14")).toBeTruthy();
    await waitFor(() => expect(reads()).toBeGreaterThan(before));
  });

  it("offers the older closed items, and asks the route for every one", async () => {
    serve(board({ closed_hidden: 6 }));
    renderTab();
    fireEvent.click(await screen.findByRole("button", { name: "6 more closed, show all" }));
    expect(nav).toHaveBeenCalledWith("/projects/prj_web/work?closed=all", { replace: true });
  });

  it("reads every closed item when the address says so", async () => {
    const sent = serve(board());
    renderTab("/projects/prj_web/work?closed=all");
    await screen.findAllByText("Rate the visit, 1 to 5");
    expect(sent[0]!.path).toBe("/projects/prj_web/work?closed=all");
    expect(within(column("Closed")).getByText("All")).toBeTruthy();
    fireEvent.click(screen.getAllByRole("button", { name: "Only the last 14 days" })[0]!);
    expect(nav).toHaveBeenCalledWith("/projects/prj_web/work", { replace: true });
  });

  it("counts what the route's filters left out in the no-match message", async () => {
    serve(board({ items: [], hidden: 24 }));
    renderTab("/projects/prj_web/work?assignee=me");
    expect(await screen.findByText("Nothing matches Assignee: me. 24 work items are hidden by these filters.")).toBeTruthy();
  });

  it("adds an ongoing epic, with no due date", async () => {
    const sent = serve(board(), (path, method) => (method === "POST" && path === "/projects/prj_web/epics" ? ok(epic("ep_new", "Store requests", true), 201) : undefined));
    renderTab();
    await screen.findAllByText("Rate the visit, 1 to 5");
    fireEvent.click(screen.getByRole("button", { name: /New epic/ }));
    const dialog = await screen.findByRole("dialog", { name: "New epic" });
    expect(within(dialog).getByLabelText("Due")).toBeTruthy();
    fireEvent.click(within(dialog).getByRole("radio", { name: /Ongoing/ }));
    expect(within(dialog).queryByLabelText("Due")).toBeNull();
    fireEvent.change(within(dialog).getByLabelText("Title"), { target: { value: "Store requests" } });
    fireEvent.click(within(dialog).getByRole("button", { name: "Create epic" }));
    await waitFor(() => expect(sent.find((r) => r.method === "POST")?.body).toEqual({ title: "Store requests", ongoing: true }));
  });

  it("shows why the only ongoing epic was not archived, and offers another", async () => {
    const refusal = "Ongoing work is the project's only active ongoing epic, so it cannot be archived. Add another first.";
    const ongoing = { ...EPICS[0]!, reference: "WEB-1" };
    const sent = serve(board(), (path, method) => {
      if (method === "GET" && path === "/projects/prj_web/work/WEB-1") return ok({ epic: ongoing });
      return method === "PATCH" ? ok({ detail: refusal }, 400) : undefined;
    });
    renderWithQuery(<ProjectWork view={VIEW} page="WEB-1" location="/projects/prj_web/work/WEB-1" onNavigate={nav} />);
    fireEvent.change(await screen.findByRole("combobox", { name: "Status" }), { target: { value: "archived" } });
    const alert = await screen.findByRole("alert");
    expect(within(alert).getByText("Not archived")).toBeTruthy();
    expect(within(alert).getByText(refusal)).toBeTruthy();
    expect(sent.find((r) => r.method === "PATCH")?.body).toEqual({ status: "archived", base_version: 1 });
    fireEvent.click(within(alert).getByRole("button", { name: "New ongoing epic" }));
    const dialog = await screen.findByRole("dialog", { name: "New epic" });
    expect((within(dialog).getByRole("radio", { name: /Ongoing/ }) as HTMLInputElement).checked).toBe(true);
  });

  it("sends a property change against the version shown", async () => {
    const it14 = item(14, "Rate the visit, 1 to 5", "todo", { version: 7 });
    const sent = serve(board(), (path, method) => (method === "GET" && path === "/projects/prj_web/work/WEB-14" ? ok({ work_item: it14 }) : undefined));
    renderWithQuery(<ProjectWork view={VIEW} page="WEB-14" location="/projects/prj_web/work/WEB-14" onNavigate={nav} />);
    fireEvent.change(await screen.findByLabelText("Due"), { target: { value: "2027-01-09" } });
    await waitFor(() => expect(sent.find((r) => r.method === "PATCH")).toMatchObject({ path: "/projects/prj_web/work/kp_14", body: { due: "2027-01-09", base_version: 7 } }));
  });
});
