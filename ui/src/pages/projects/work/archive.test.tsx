import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { useState } from "react";
import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { renderWithQuery, signIn } from "@/test/applicationHarness";
import type { ProjectView } from "@/api/portal/hooks/projects";
import type { ArchivePage, Board, WorkItem } from "@/api/portal/hooks/work";
import { ProjectWork } from "./ProjectWork";
import { archivable, changeText, daysAgo, readArchive, writeArchive } from "./workModel";

const feedback = vi.fn();
vi.mock("@/components/feedback/FeedbackButton", () => ({
  FeedbackButton: (props: { readOnly?: string }) => {
    feedback(props);
    return null;
  },
}));

// #3575: archiving from the board, the Archive view, and an archived item's page.

const VIEW = {
  id: "prj_web",
  name: "Acme website",
  role: "lead",
  team: { own: [{ email: "dana@example.com" }], inherited: [] },
} as unknown as ProjectView;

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
  state_at: "2026-10-02T12:00:00Z",
  created_by: "dana@example.com",
  created_at: "2026-09-10T12:00:00Z",
  updated_at: "2026-10-02T12:00:00Z",
  ...more,
});

const KEPT = { archived_at: "2026-12-01T12:00:00Z", archived_by: "dana@example.com" };
const LIVE = [item(14, "Rate the visit", "todo"), item(11, "Send texts", "blocked", { blocked_by: { id: "kp_3", reference: "WEB-3", title: "Old gateway", archived: true } }), item(8, "Receipt page", "closed", { outcome: "done" }), item(7, "Fax receipts", "backlog")];
const ARCHIVED = [item(3, "Old gateway", "closed", { outcome: "dropped", ...KEPT }), item(4, "Print receipts", "backlog", KEPT)];

const EPIC = { id: "ep_launch", reference: "WEB-9", title: "Survey launch", status: "open", counts: {}, at_risk: [] } as unknown as Board["epics"][number];
const board = (lead: boolean, more: Partial<Board> = {}): Board => ({ project: "prj_web", key: "WEB", can_write: true, can_archive: lead, epics: [EPIC], items: LIVE, poll_seconds: 15, closed_hidden: 0, hidden: 0, ...more });
const page = (lead: boolean, more: Partial<ArchivePage> = {}): ArchivePage => ({ items: ARCHIVED, total: ARCHIVED.length, limit: 50, offset: 0, can_archive: lead, ...more });

interface Sent {
  method: string;
  path: string;
  body: unknown;
}
type Answers = Record<string, unknown>;
const refusal = (status: number, detail: string) => new Response(JSON.stringify({ detail }), { status });

/** serve answers each "METHOD /path" from answers, longest match first, the board otherwise. */
function serve(b: Board, answers: Answers = {}): Sent[] {
  const sent: Sent[] = [];
  const keys = Object.keys(answers).sort((x, y) => y.length - x.length);
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: string, init?: RequestInit) => {
      const url = new URL(input, window.location.origin);
      const method = init?.method ?? "GET";
      const path = url.pathname.replace("/api/v1/portal/projects/prj_web", "") + url.search;
      sent.push({ method, path, body: typeof init?.body === "string" ? (JSON.parse(init.body) as unknown) : undefined });
      const key = keys.find((k) => `${method} ${path}`.startsWith(k));
      const found = key ? answers[key] : b;
      const v: unknown = typeof found === "function" ? (found as () => unknown)() : found;
      return v instanceof Response ? v : new Response(JSON.stringify(v), { status: 200 });
    }),
  );
  return sent;
}

/** At renders the Work tab at an address and follows where it goes. */
function At({ start, item: ref = "" }: { start: string; item?: string }) {
  const [at, setAt] = useState(`/projects/prj_web/work${start}`);
  return (
    <>
      <output data-testid="at">{at}</output>
      <ProjectWork view={VIEW} page={ref} location={at} onNavigate={setAt} />
    </>
  );
}
const show = (start = "", ref = "") => renderWithQuery(<At start={start} item={ref} />);
const at = () => screen.getByTestId("at").textContent ?? "";
const column = (name: string) => screen.getByRole("region", { name: new RegExp(`^${name}, \\d+ work items`) });
const openMenu = (ref: string, within_: HTMLElement) => {
  const button = within(within_).getByRole("button", { name: `Actions for ${ref}` });
  button.focus();
  fireEvent.keyDown(button, { key: "Enter" });
};
const posts = (sent: Sent[]) => sent.filter((r) => r.method === "POST");

beforeEach(() => {
  feedback.mockReset();
  signIn("sam@example.com", false);
});
afterEach(() => {
  vi.unstubAllGlobals();
});

describe("archiving from the board", () => {
  it("archives one card from its menu, opened with the keyboard, once confirmed", async () => {
    const sent = serve(board(true), { "POST /work-archive": { items: [LIVE[2]], refused: [] } });
    show();
    await screen.findAllByText("Receipt page");
    openMenu("WEB-8", column("Closed"));
    fireEvent.click(await screen.findByRole("menuitem", { name: "Archive…" }));
    const dialog = await screen.findByRole("dialog", { name: "Archive WEB-8" });
    expect(posts(sent)).toEqual([]);
    fireEvent.click(within(dialog).getByRole("button", { name: "Archive" }));
    expect(await screen.findByText("WEB-8 archived.")).toBeTruthy();
    expect(posts(sent)).toEqual([{ method: "POST", path: "/work-archive", body: { refs: ["WEB-8"] } }]);
    expect(screen.queryByRole("dialog")).toBeNull();
  });

  it("offers it on Closed and Backlog cards only", async () => {
    serve(board(true));
    show();
    await screen.findAllByText("Receipt page");
    openMenu("WEB-7", column("Backlog"));
    expect(await screen.findByRole("menuitem", { name: "Archive…" })).toBeTruthy();
    fireEvent.keyDown(screen.getByRole("menu"), { key: "Escape" });
    for (const [ref, name] of [["WEB-14", "To Do"], ["WEB-11", "Blocked"]] as const) {
      openMenu(ref, column(name));
      expect(await screen.findByRole("menuitem", { name: "Open" })).toBeTruthy();
      expect(screen.queryByRole("menuitem", { name: "Archive…" })).toBeNull();
      fireEvent.keyDown(screen.getByRole("menu"), { key: "Escape" });
    }
    expect(archivable(ARCHIVED[0]!)).toBe(false);
  });

  it("keeps the dialog open with the reason when the item is refused", async () => {
    const reason = "WEB-8 is in To Do, which is still work in hand: close it or move it to Backlog, then archive it";
    serve(board(true), { "POST /work-archive": { items: [], refused: [{ ref: "WEB-8", reason }] } });
    show();
    await screen.findAllByText("Receipt page");
    openMenu("WEB-8", column("Closed"));
    fireEvent.click(await screen.findByRole("menuitem", { name: "Archive…" }));
    fireEvent.click(within(await screen.findByRole("dialog")).getByRole("button", { name: "Archive" }));
    expect(await screen.findByText(reason)).toBeTruthy();
    expect(screen.getByRole("dialog")).toBeTruthy();
  });

  it("shows a Member no way to archive", async () => {
    serve(board(false));
    show();
    await screen.findAllByText("Receipt page");
    expect(screen.queryByRole("button", { name: /Archive closed before/ })).toBeNull();
    openMenu("WEB-8", column("Closed"));
    expect(await screen.findByRole("menuitem", { name: "Open" })).toBeTruthy();
    expect(screen.queryByRole("menuitem", { name: "Archive…" })).toBeNull();
  });

  it("shows how many were closed before a date, then archives exactly that many", async () => {
    let done = false;
    const sent = serve(board(true), {
      "GET /work-archive/closed-before": () => ({ closed_before: "x", count: 1200, archived: false }),
      "POST /work-archive/closed-before": () => {
        done = true;
        return { closed_before: "2026-11-01", count: 1200, archived: true };
      },
    });
    show();
    await screen.findAllByText("Receipt page");
    fireEvent.click(within(column("Closed")).getByRole("button", { name: /Archive closed before/ }));
    const dialog = await screen.findByRole("dialog", { name: "Archive closed work items" });
    expect((within(dialog).getByLabelText(/Closed before/) as HTMLInputElement).value).toBe(daysAgo(14));
    fireEvent.change(within(dialog).getByLabelText(/Closed before/), { target: { value: "2026-11-01" } });
    expect(await within(dialog).findByText("1,200 work items closed before this date.")).toBeTruthy();
    expect(done).toBe(false);
    fireEvent.click(within(dialog).getByRole("button", { name: "Archive 1,200 work items" }));
    expect(await screen.findByText("1,200 work items archived.")).toBeTruthy();
    expect(posts(sent)).toEqual([{ method: "POST", path: "/work-archive/closed-before", body: { date: "2026-11-01", count: 1200 } }]);
  });

  it("archives nothing when the number changed, and shows the new one", async () => {
    let count = 5;
    const detail = "The number of work items closed before 2026-11-01 is now 6, not 5. Nothing was archived.";
    serve(board(true), {
      "GET /work-archive/closed-before": () => ({ closed_before: "x", count, archived: false }),
      "POST /work-archive/closed-before": () => {
        count = 6;
        return refusal(409, detail);
      },
    });
    show();
    await screen.findAllByText("Receipt page");
    fireEvent.click(within(column("Closed")).getByRole("button", { name: /Archive closed before/ }));
    fireEvent.click(await screen.findByRole("button", { name: "Archive 5 work items" }));
    expect(await screen.findByText(detail)).toBeTruthy();
    expect(await screen.findByRole("button", { name: "Archive 6 work items" })).toBeTruthy();
  });

  it("archives nothing for a date with nothing closed before it", async () => {
    serve(board(true), { "GET /work-archive/closed-before": { closed_before: "x", count: 0, archived: false } });
    show();
    await screen.findAllByText("Receipt page");
    fireEvent.click(within(column("Closed")).getByRole("button", { name: /Archive closed before/ }));
    expect(await screen.findByText("No work items were closed before this date.")).toBeTruthy();
    expect((screen.getByRole("button", { name: "Archive" }) as HTMLButtonElement).disabled).toBe(true);
  });

  it("says a blocking item is archived", async () => {
    serve(board(false));
    show();
    await screen.findAllByText("Receipt page");
    expect(within(column("Blocked")).getByText(/Blocked by/).textContent).toBe("Blocked by WEB-3 (Archived)");
  });
});

describe("the Archive view", () => {
  const list = () => screen.findByRole("list", { name: "Archived work items" });

  it("opens beside the board, keeping the epic and assignee picked there", async () => {
    const sent = serve(board(true), { "GET /work-archive": page(true) });
    show("?epic=ep_launch&assignee=me");
    await screen.findAllByText("Receipt page");
    fireEvent.click(screen.getByRole("button", { name: "Archive" }));
    const rows = await list();
    expect(within(rows).getByText("Old gateway")).toBeTruthy();
    expect(within(rows).getByText(/^Dropped Oct 2, 2026/)).toBeTruthy();
    expect(within(rows).getAllByText("Archived Dec 1, 2026 by dana")).toHaveLength(2);
    expect(sent.some((r) => r.path === "/work-archive?epic=ep_launch&assignee=me")).toBe(true);
    fireEvent.click(within(rows).getByRole("button", { name: "Old gateway" }));
    expect(at()).toBe("/projects/prj_web/work/WEB-3");
  });

  it("asks the server for each filter, date and order", async () => {
    const sent = serve(board(true), { "GET /work-archive": page(true) });
    show("?view=archive&offset=50");
    await screen.findByRole("list", { name: "Archived work items" }).catch(() => undefined);
    fireEvent.change(screen.getByRole("combobox", { name: "Outcome" }), { target: { value: "dropped" } });
    fireEvent.change(screen.getByRole("combobox", { name: "Assignee" }), { target: { value: "dana@example.com" } });
    fireEvent.change(screen.getByRole("combobox", { name: "Epic" }), { target: { value: "ep_launch" } });
    fireEvent.click(screen.getByRole("button", { name: "Dates" }));
    fireEvent.change(screen.getByLabelText("Closed from"), { target: { value: "2026-10-01" } });
    fireEvent.change(screen.getByLabelText("Archived to"), { target: { value: "2026-12-05" } });
    fireEvent.change(screen.getByRole("combobox", { name: "Sort by" }), { target: { value: "title" } });
    fireEvent.click(screen.getByRole("button", { name: "Sorted descending, sort ascending" }));
    fireEvent.change(screen.getByRole("textbox", { name: "Search the archive" }), { target: { value: "gateway " } });
    const want = { outcome: "dropped", assignee: "dana@example.com", epic: "ep_launch", closed_from: "2026-10-01", archived_to: "2026-12-05", sort: "title", order: "asc", q: "gateway" };
    await waitFor(() => expect(Object.fromEntries(new URLSearchParams(sent[sent.length - 1]!.path.split("?")[1]))).toEqual(want));
    expect(readArchive(at().split("?")[1]!)).toEqual(want);
  });

  it("pages, and goes to the last page there is when the one asked for is past the end", async () => {
    const sent = serve(board(true), { "GET /work-archive": page(true, { total: 120 }), "GET /work-archive?offset=150": page(true, { items: [], total: 120, offset: 150 }) });
    show("?view=archive&offset=150");
    expect(await screen.findByText(/^101.120 of 120$/)).toBeTruthy();
    await waitFor(() => expect(at()).toBe("/projects/prj_web/work?view=archive&offset=100"));
    fireEvent.click(await screen.findByRole("button", { name: "Previous page" }));
    await waitFor(() => expect(sent.some((r) => r.path === "/work-archive?offset=50")).toBe(true));
  });

  it("restores the items a Lead selects, naming each that stays with why", async () => {
    const reason = "WEB-4 is in Backlog and its epic, Survey launch, is closed or archived: reopen the epic first";
    const sent = serve(board(true), { "GET /work-archive": page(true), "POST /work-restore": { items: [ARCHIVED[0]], refused: [{ ref: "WEB-4", reason }] } });
    show("?view=archive");
    await list();
    const restore = screen.getByRole("button", { name: "Restore" }) as HTMLButtonElement;
    expect(restore.disabled).toBe(true);
    fireEvent.click(screen.getByRole("checkbox", { name: "Select WEB-3" }));
    expect(screen.getByText("1 selected")).toBeTruthy();
    fireEvent.click(screen.getByRole("checkbox", { name: "Select all on this page" }));
    fireEvent.click(restore);
    expect(await screen.findByText("1 work item restored.")).toBeTruthy();
    expect(screen.getByText(reason)).toBeTruthy();
    expect(posts(sent)).toEqual([{ method: "POST", path: "/work-restore", body: { refs: ["WEB-3", "WEB-4"] } }]);
    await waitFor(() => expect(restore.disabled).toBe(true));
  });

  it("clears a selection one at a time and all at once", async () => {
    serve(board(true), { "GET /work-archive": page(true) });
    show("?view=archive");
    await list();
    const all = screen.getByRole("checkbox", { name: "Select all on this page" }) as HTMLInputElement;
    fireEvent.click(all);
    fireEvent.click(screen.getByRole("checkbox", { name: "Select WEB-4" }));
    expect(screen.getByText("1 selected")).toBeTruthy();
    expect(all.indeterminate).toBe(true);
    fireEvent.click(all);
    fireEvent.click(all);
    expect(screen.getByText("2 work items archived")).toBeTruthy();
  });

  it("lets a Member and a Viewer read and search it, with nothing to select or restore", async () => {
    serve(board(false, { can_write: false }), { "GET /work-archive": page(false) });
    show("?view=archive");
    expect(within(await list()).getByText("Old gateway")).toBeTruthy();
    expect(screen.getByRole("textbox", { name: "Search the archive" })).toBeTruthy();
    expect(screen.queryByRole("checkbox")).toBeNull();
    expect(screen.queryByRole("button", { name: "Restore" })).toBeNull();
  });

  it("says when nothing is archived, and when nothing matches", async () => {
    serve(board(true), { "GET /work-archive": page(true, { items: [], total: 0 }) });
    show("?view=archive&q=zzz");
    expect(await screen.findByText("No archived work items match")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Clear filters" }));
    expect(await screen.findByText("No archived work items")).toBeTruthy();
    expect(at()).toBe("/projects/prj_web/work?view=archive");
    expect((screen.getByRole("textbox", { name: "Search the archive" }) as HTMLInputElement).value).toBe("");
  });

  it("says why it could not be loaded", async () => {
    serve(board(true), { "GET /work-archive": () => refusal(400, "closed_from is a date written YYYY-MM-DD") });
    show("?view=archive&closed_from=2026-13-01");
    expect(await screen.findByText("closed_from is a date written YYYY-MM-DD", undefined, { timeout: 5000 })).toBeTruthy();
  });

  it("ignores an outcome, order and page an address cannot name", () => {
    expect(readArchive("view=archive&outcome=late&sort=due&offset=-5&order=up")).toEqual({});
    expect(writeArchive({})).toBe("?view=archive");
  });
});

describe("an archived item's page", () => {
  const kept = item(3, "Old gateway", "closed", {
    outcome: "dropped",
    text: "The first gateway.",
    history: [{ action: "work_archived", actor: "dana@example.com", agent: false, from: "", to: "", at: "2026-12-01T12:00:00Z" }],
    ...KEPT,
  });

  it("says who archived it and when, and is only read until a Lead restores it", async () => {
    const sent = serve(board(true), { "GET /work/WEB-3": { work_item: kept }, "POST /work-restore": { items: [kept], refused: [] } });
    show("", "WEB-3");
    const banner = await screen.findByRole("region", { name: "Archived" });
    expect(banner.textContent).toContain("Archived by dana on Dec 1, 2026.");
    const restore = await within(banner).findByRole("button", { name: "Restore" });
    expect(screen.queryByRole("button", { name: "Edit" })).toBeNull();
    expect(screen.queryByRole("combobox")).toBeNull();
    expect(screen.queryByText(/You are a viewer/)).toBeNull();
    expect(screen.getByText(/archived it/)).toBeTruthy();
    expect(feedback).toHaveBeenLastCalledWith(expect.objectContaining({ canModerate: false, readOnly: expect.stringMatching(/archived/) }));
    fireEvent.click(restore);
    await waitFor(() => expect(posts(sent)).toEqual([{ method: "POST", path: "/work-restore", body: { refs: ["WEB-3"] } }]));
    fireEvent.click(screen.getByRole("button", { name: "Open the archive" }));
    expect(at()).toBe("/projects/prj_web/work?view=archive");
  });

  it("tells a Member a Lead can restore it, and why a restore was refused", async () => {
    serve(board(false), { "GET /work/WEB-3": { work_item: kept } });
    show("", "WEB-3");
    expect(await screen.findByText(/A Lead can restore it/)).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Restore" })).toBeNull();
  });

  it("shows why a restore was refused", async () => {
    serve(board(true), { "GET /work/WEB-3": { work_item: kept }, "POST /work-restore": { items: [], refused: [{ ref: "WEB-3", reason: "reopen the epic first" }] } });
    show("", "WEB-3");
    fireEvent.click(await screen.findByRole("button", { name: "Restore" }));
    expect(await screen.findByText("reopen the epic first")).toBeTruthy();
  });

  it("names its archiving in words, and keeps the old state's name in its history", () => {
    const change = (action: string, from = "", to = "") => changeText({ action, actor: "a", agent: false, from, to, at: "" });
    expect(change("work_archived")).toBe("archived it");
    expect(change("work_restored")).toBe("restored it from the archive");
    expect(change("work_state", "todo", "doing")).toBe("moved it from To Do to Doing");
  });
});
