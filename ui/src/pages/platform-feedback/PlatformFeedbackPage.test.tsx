import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse, type HttpHandler } from "msw";
import { useState } from "react";
import { afterEach, beforeEach, describe, expect, it } from "vitest";

import type { FeedbackWeek, Mark, PostPage } from "@/api/admin/hooks/platformFeedback";
import { hushToast, useToastState } from "@/lib/toast";
import { mockPosts } from "@/mocks/data/platformFeedback";
import { problem } from "@/mocks/handlers/answers";
import { platformFeedbackHandlers } from "@/mocks/handlers/platformFeedback";
import { sharedHandlers } from "@/mocks/handlers/shared";
import { signIn } from "@/test/applicationHarness";
import { renderWithQuery, serve } from "@/test/serve";
import { PlatformFeedbackPage } from "./PlatformFeedbackPage";
import { headingOf, sayBenefit, titleOf } from "./words";

const ADMIN = "/api/v1/admin/platform-feedback";
const PORTAL = "/api/v1/portal";
const BASE = "/admin/platform-feedback";

let path = "";
function At({ start }: { start: string }) {
  const [at, setAt] = useState(start);
  path = at;
  return <PlatformFeedbackPage route={at.split("?")[0]!} currentPath={at} onNavigate={setAt} />;
}

const kept = structuredClone(mockPosts);
beforeEach(() => signIn("sarah.chen@example.com", true));
afterEach(() => {
  cleanup();
  hushToast();
  mockPosts.splice(0, mockPosts.length, ...structuredClone(kept));
});

const around: HttpHandler[] = [
  http.get("/api/v1/admin/personas", () => HttpResponse.json({ personas: [{ name: "inventory-analyst", display_name: "Inventory Analyst" }], total: 1 })),
  http.get(`${PORTAL}/work/:ref`, () => HttpResponse.json({ work_item: ITEM })),
];
const ITEM = { id: "kp_1", reference: "OPS-41", project: "prj_ops", project_name: "Store operations", title: "Export everything", state: "todo" };

function open(at = BASE, ...first: HttpHandler[]) {
  const sent = serve(...first, ...around, ...platformFeedbackHandlers, ...sharedHandlers);
  renderWithQuery(<At start={at} />);
  return sent;
}
const press = async (name: string | RegExp, role = "button") => fireEvent.click(await screen.findByRole(role, { name }));
const menu = (button: HTMLElement) => fireEvent.keyDown(button, { key: "Enter" });
const row = async (name: RegExp) => (await screen.findByRole("link", { name })).closest("tr")!;
const said = () => useToastState.getState().shown?.text;
const marks = (sent: { path: string; body?: unknown }[]) => sent.filter((r) => r.path.endsWith("/posts/bulk")).map((r) => r.body as Mark);
const lists = (sent: { path: string }[]) => sent.filter((r) => r.path.includes("/posts/list")).map((r) => new URL(r.path, "http://x").searchParams);
const week = (change: Partial<FeedbackWeek>) => http.get(`${ADMIN}/week`, () => HttpResponse.json({ enabled: true, recorded: true, open: { blocked: 0, improvement: 0 }, undelivered: { blocked: 0, improvement: 0 }, reports: { blocked: 0, improvement: 0 }, asked: 0, not_accepted: 0, reasons: [], ...change }));

describe("the lists", () => {
  it("shows the open blocked posts, the most reported first", async () => {
    const sent = open();
    const rows = await screen.findAllByRole("link", { name: /^(Export the sales|Read the stock)/ });
    expect(rows[0]).toHaveTextContent("Export the sales");
    expect(lists(sent)[0]!.getAll("f.kind")).toEqual(["blocked"]);
    expect(lists(sent)[0]!.getAll("f.st")).toEqual(["open"]);
    expect(screen.queryByText("Upload a price list of 80 MB")).toBeNull();
  });

  it("says how many reports were not accepted, and why", async () => {
    open();
    expect(await screen.findByText(/^4 reports were not accepted in the last 7 days\./)).toBeInTheDocument();
    await press("Show reasons");
    expect(screen.getByText("Already shipped or declined: 2")).toBeInTheDocument();
    await press("Hide reasons");
    expect(screen.queryByText("Already shipped or declined: 2")).toBeNull();
  });

  it("says nothing about reports when all were accepted", async () => {
    open(BASE, week({ reports: { blocked: 1, improvement: 0 }, asked: 1 }));
    expect(await row(/^Export the sales/)).toBeInTheDocument();
    expect(screen.queryByText(/not accepted in the last 7 days/)).toBeNull();
  });

  it("shows another status, and keeps it in the address", async () => {
    const sent = open();
    await press("Declined 1");
    expect(await screen.findByRole("link", { name: /^Upload a price list/ })).toBeInTheDocument();
    expect(path).toBe(`${BASE}?f.st=declined`);
    await press("All 70");
    expect(path).toBe(`${BASE}?f.st=all`);
    await waitFor(() => expect(lists(sent).some((asked) => asked.getAll("f.st").length === 0)).toBe(true));
    await press("Open 7");
    expect(path).toBe(BASE);
  });

  it("shows the posts that were not delivered", async () => {
    open();
    await press("View");
    expect(path).toContain("f.del=failed");
    expect(path).toContain("f.st=all");
    expect(await screen.findByRole("link", { name: /^Send the weekly report/ })).toBeInTheDocument();
    await waitFor(() => expect(screen.queryByText(/were not delivered/)).toBeNull());
  });

  it("shows what each proposal would change", async () => {
    const sent = open(`${BASE}/improvements`);
    expect(await screen.findByText("1 call instead of 9.")).toBeInTheDocument();
    expect(lists(sent)[0]!.getAll("f.kind")).toEqual(["improvement"]);
    await press("More filters");
    expect(within(await screen.findByRole("dialog", { name: "Filters" })).getByText("Benefit")).toBeInTheDocument();
  });

  it("says that a status has none, and shows the others", async () => {
    mockPosts.forEach((p) => { if (p.status === "planned") p.status = "open"; });
    open(`${BASE}?f.st=planned`);
    expect(await screen.findByText("No planned posts")).toBeInTheDocument();
    await press("Show all 70");
    expect(path).toBe(`${BASE}?f.st=all`);
  });

  it("says that nothing was ever reported, and that it is turned off", async () => {
    mockPosts.splice(0);
    open(BASE, week({ enabled: false }));
    expect(await screen.findByText("No reports yet")).toBeInTheDocument();
    expect(await screen.findByText("Platform feedback is turned off")).toBeInTheDocument();
    await press("Turn it on in Settings");
    expect(path).toBe("/admin/settings/platform-feedback");
  });

  it("says that the server cannot keep any", async () => {
    open(BASE, week({ recorded: false }));
    expect(await screen.findByText("Platform feedback is not available on this server")).toBeInTheDocument();
    expect(screen.queryByRole("tablist")).toBeNull();
  });

  it("goes to another part", async () => {
    open();
    const tab = await screen.findByRole("tab", { name: "Improvements 4" });
    fireEvent.mouseDown(tab);
    fireEvent.click(tab);
    fireEvent.keyDown(tab, { key: "Enter" });
    await waitFor(() => expect(path).toBe(`${BASE}/improvements`));
    await press("Settings");
    expect(path).toBe("/admin/settings/platform-feedback");
  });
});

describe("marking posts", () => {
  it("marks one as planned from its menu, and takes it back", async () => {
    const sent = open();
    menu(within(await row(/^Export the sales/)).getByRole("button", { name: /^Actions for/ }));
    fireEvent.click(await screen.findByRole("menuitem", { name: "Mark as planned" }));
    await waitFor(() => expect(said()).toBe("The post was marked as planned"));
    expect(marks(sent)).toEqual([{ action: "planned", ids: ["pfb_blocked_1"], args: {} }]);
    await waitFor(() => expect(screen.queryByRole("link", { name: /^Export the sales/ })).toBeNull());
    useToastState.getState().shown!.undo!();
    expect(await screen.findByRole("link", { name: /^Export the sales/ })).toBeInTheDocument();
  });

  it("says that one could not be changed", async () => {
    open(BASE, http.post(`${ADMIN}/posts/bulk`, () => problem(500, "The posts could not be loaded.")));
    menu(within(await row(/^Export the sales/)).getByRole("button", { name: /^Actions for/ }));
    fireEvent.click(await screen.findByRole("menuitem", { name: "Mark as planned" }));
    await waitFor(() => expect(said()).toMatch(/^The post was not changed: /));
  });

  it("marks several as shipped in one release", async () => {
    const sent = open();
    for (const name of [/^Export the sales/, /^Read the stock/]) fireEvent.click(within(await row(name)).getByRole("checkbox"));
    await press("Mark as shipped…");
    const sheet = within(await screen.findByRole("dialog", { name: "Mark 2 posts as shipped" }));
    fireEvent.click(sheet.getByRole("button", { name: "Mark as shipped" }));
    expect(await sheet.findByText("Choose a release, or enter one.")).toBeInTheDocument();
    const field = sheet.getByRole("combobox", { name: /Release/ });
    fireEvent.focus(field);
    fireEvent.change(field, { target: { value: "v1.198" } });
    fireEvent.click(await screen.findByRole("option", { name: /v1\.198\.0/ }));
    fireEvent.click(sheet.getByRole("button", { name: "Mark as shipped" }));
    await waitFor(() => expect(said()).toBe("2 posts were marked as shipped in v1.198.0"));
    expect(marks(sent)).toEqual([{ action: "done", ids: ["pfb_blocked_1", "pfb_blocked_2"], args: { release: "v1.198.0" } }]);
    expect(screen.queryByRole("region", { name: /^Selected in/ })).toBeNull();
  });

  it("takes a release that nobody knows yet", async () => {
    const sent = open();
    fireEvent.click(within(await row(/^Export the sales/)).getByRole("checkbox"));
    await press("Mark as shipped…");
    const field = await screen.findByRole("combobox", { name: /Release/ });
    fireEvent.focus(field);
    fireEvent.change(field, { target: { value: "v9.9.9" } });
    fireEvent.click(await screen.findByRole("option", { name: /v9\.9\.9/ }));
    fireEvent.click(screen.getByRole("button", { name: "Mark as shipped" }));
    await waitFor(() => expect(marks(sent)[0]?.args).toEqual({ release: "v9.9.9" }));
  });

  it("keeps the reason when declining failed", async () => {
    open(BASE, http.post(`${ADMIN}/posts/bulk`, () => problem(500, "The database did not answer."), { once: true }));
    fireEvent.click(within(await row(/^Export the sales/)).getByRole("checkbox"));
    await press("Decline…");
    const sheet = within(await screen.findByRole("dialog", { name: "Decline post" }));
    fireEvent.change(sheet.getByRole("textbox", { name: /Reason/ }), { target: { value: "Exports do this already." } });
    fireEvent.click(sheet.getByRole("button", { name: "Decline" }));
    expect(await sheet.findByText("The change could not be saved")).toBeInTheDocument();
    expect(sheet.getByRole("textbox", { name: /Reason/ })).toHaveValue("Exports do this already.");
    fireEvent.click(sheet.getByRole("button", { name: "Decline" }));
    await waitFor(() => expect(said()).toBe("The post was marked as declined"));
  });

  it("says which were left alone", async () => {
    open(BASE, http.post(`${ADMIN}/posts/bulk`, () => HttpResponse.json({ action: "planned", requested: 1, applied: [], skipped: [{ id: "x", reason: "This post was not found." }], posts: [] })));
    menu(within(await row(/^Export the sales/)).getByRole("button", { name: /^Actions for/ }));
    fireEvent.click(await screen.findByRole("menuitem", { name: "Mark as planned" }));
    await waitFor(() => expect(said()).toBe("None changed: This post was not found."));
  });
});

describe("how often asked", () => {
  const ASKED = `${BASE}/asked`;

  it("shows the sums and each persona, and what the columns mean", async () => {
    open(ASKED);
    expect(within(await screen.findByRole("group", { name: "Requests" })).getByText("66")).toBeInTheDocument();
    expect(screen.getByText("16% more than in the previous 7 days")).toBeInTheDocument();
    expect(screen.getByRole("heading", { name: "Reason for the request" })).toBeInTheDocument();
    await press("Inventory Analyst", "link");
    expect(path).toBe("/admin/personas/inventory-analyst");
  });

  it("asks for another time, and keeps it in the address", async () => {
    const sent = open(ASKED);
    await press("90 days");
    expect(path).toBe(`${ASKED}?days=90`);
    await waitFor(() => expect(sent.some((r) => r.path.includes("asked/list?days=90"))).toBe(true));
    await waitFor(() => expect(screen.getByRole("button", { name: "90 days" })).toHaveAttribute("aria-pressed", "true"));
    await press("7 days");
    expect(path).toBe(ASKED);
  });

  it("leads to what blocked the agents, also of somebody with several personas", async () => {
    open(ASKED);
    menu(await screen.findByRole("button", { name: "Actions for Store Manager, Regional Director" }));
    fireEvent.click(await screen.findByRole("menuitem", { name: "Show blocked reports" }));
    expect(new URLSearchParams(path.split("?")[1]).getAll("f.persona")).toEqual(["store-manager", "regional-director"]);
  });

  it("does not lead anywhere from an unknown persona", async () => {
    open(ASKED);
    menu(await screen.findByRole("button", { name: "Actions for Unknown" }));
    expect(await screen.findByRole("menuitem", { name: /Show blocked reports/ })).toHaveTextContent("The persona was not recorded");
  });

  it("says that nobody was asked", async () => {
    open(ASKED, http.get(`${ADMIN}/asked/list`, () => HttpResponse.json({ items: [], total: 0, all: 0, filters: {}, page: 1, per_page: 50, days: 7, sums: { asked: 0, reports: 0 } })));
    expect(await screen.findByText("No requests in the last 7 days")).toBeInTheDocument();
    expect(screen.queryByRole("group", { name: "Requests" })).toBeNull();
  });
});

describe("one post", () => {
  const post = (n: number, query = "?f.kind=blocked&f.st=open") => `${BASE}/pfb_blocked_${n}${query}`;
  const changed = (change: Partial<PostPage>) => http.get(`${ADMIN}/:id/page`, async () => {
    const { reports: _reports, ...one } = mockPosts[0]!;
    return HttpResponse.json({ ...one, place: { position: 1, total: 1 }, ...change });
  });

  it("opens from the list with the way back to it", async () => {
    open(`${BASE}?q=stock`);
    await press(/^Read the stock/, "link");
    expect(await screen.findByRole("heading", { name: "Blocked on api_invoke_endpoint" })).toBeInTheDocument();
    expect(screen.getByText("Problem")).toBeInTheDocument();
    await press("Blocked");
    expect(path).toBe(`${BASE}?q=stock`);
  });

  it("goes on to the next one, also after deciding", async () => {
    open(post(1));
    expect(await screen.findByText("1 of 7")).toBeInTheDocument();
    menu(screen.getByRole("button", { name: "Decide" }));
    fireEvent.click(await screen.findByRole("menuitem", { name: "Mark as planned" }));
    expect(await screen.findByText(/^Decided by you/)).toBeInTheDocument();
    expect(await screen.findByRole("button", { name: "Change" })).toBeInTheDocument();
    await press("Next (J)");
    expect(path).toContain("pfb_blocked_2?");
    expect(await screen.findByRole("heading", { name: "Blocked on api_invoke_endpoint" })).toBeInTheDocument();
  });

  it("says what agents are told about a post that is closed", async () => {
    open(post(9, ""));
    expect(await screen.findByText("Decided by Marcus Johnson", { exact: false })).toBeInTheDocument();
    expect(screen.getByText(/^Files over 50 MB belong/)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Create task…" })).toBeNull();
    expect(screen.queryByText(/ of /, { selector: "[role=status]" })).toBeNull();
    cleanup();
    open(post(10, ""));
    expect(await screen.findByText(/informed that it was fixed in v1\.196\.0\./)).toBeInTheDocument();
    await press("Blocked");
    expect(path).toBe(BASE);
  });

  it("says who opened it again", async () => {
    open(post(1), changed({ status: "open", status_changed_by: "sarah.chen@example.com", status_changed_at: new Date().toISOString() }));
    expect(await screen.findByText(/^Marked as open by you/)).toBeInTheDocument();
    expect(screen.queryByText(/No decision yet/)).toBeNull();
  });

  it("shows long texts whole when asked", async () => {
    open(post(5));
    await press("Show more: Problem");
    expect(screen.getByRole("button", { name: "Show less: Problem" })).toHaveAttribute("aria-expanded", "true");
  });

  it("lists the reports, and leads to the calls", async () => {
    open(post(1));
    const cards = (await screen.findByRole("heading", { name: "Reports" })).parentElement!;
    await press("Show 9 more");
    expect(within(cards).getByText("14 of 14")).toBeInTheDocument();
    await press("Show fewer");
    expect(within(cards).getByText("5 of 14")).toBeInTheDocument();
    await press("1 more");
    fireEvent.click(within(cards).getByRole("link", { name: "View call" }));
    expect(path).toMatch(/^\/admin\/audit\/events\?open=evt-/);
  });

  it("reads more reports when they are asked for", async () => {
    mockPosts[0]!.reports = Array.from({ length: 45 }, (_, i) => ({ persona: "", calls: i === 0 ? ["something else"] : null, reported_at: new Date().toISOString() }));
    const sent = open(post(1));
    await press("Show 15 more");
    expect(screen.getByText("something else")).toBeInTheDocument();
    await press("Show 20 more");
    await press("Show 5 more");
    expect(await screen.findByText("45 of 45")).toBeInTheDocument();
    expect(sent.filter((r) => r.path.includes("/reports?")).length).toBe(3);
  });

  it("sends a message that failed again", async () => {
    const sent = open(post(4));
    expect(await screen.findByText("Not delivered after 5 attempts")).toBeInTheDocument();
    expect(screen.getByText("Slack answered: channel_not_found")).toBeInTheDocument();
    await press("Send again to platform-team");
    expect(await screen.findByText("Waiting to be sent")).toBeInTheDocument();
    expect(said()).toBe("The message is being sent to platform-team again");
    expect(sent.find((r) => r.path.endsWith("/resend"))?.body).toEqual({ channel: "platform-team" });
  });

  it("says why a message is not sent again", async () => {
    open(post(5));
    expect(await screen.findByText("This channel was deleted")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /^Send again/ })).toBeNull();
    cleanup();
    open(post(4), http.post(`${ADMIN}/:id/resend`, () => problem(500, "no")));
    await press("Send again to platform-team");
    await waitFor(() => expect(said()).toMatch(/^The message could not be sent again: /));
  });

  it("says that nobody was told", async () => {
    open(post(1), changed({ channels: [], people: [], has_channels: false }));
    await press("Open Settings");
    expect(path).toBe("/admin/settings/platform-feedback");
    cleanup();
    open(post(1), changed({ channels: [], people: [], has_channels: true }));
    expect(await screen.findByText(/^No messages\./)).toBeInTheDocument();
  });

  it("says that it is not there, or could not be loaded", async () => {
    open(`${BASE}/pfb_x%`);
    await press("View all posts");
    expect(path).toBe(BASE);
    cleanup();
    open(post(1), http.get(`${ADMIN}/:id/page`, () => problem(500, "no"), { once: true }));
    await press("Try again");
    expect(await screen.findByRole("heading", { name: "Blocked on trino_export" })).toBeInTheDocument();
  });

  it("shows a proposal", async () => {
    open(`${BASE}/pfb_improvement_1`);
    expect(await screen.findByRole("heading", { name: "Improvement to manage_asset" })).toBeInTheDocument();
    expect(screen.getByText("Fewer calls")).toBeInTheDocument();
    expect(screen.getByText("Observation")).toBeInTheDocument();
  });
});

describe("the task of a post", () => {
  const POST = `${BASE}/pfb_blocked_1`;
  const projects = http.get(`${PORTAL}/projects/list`, () => HttpResponse.json({ items: [{ id: "prj_ops", name: "Store operations", path: [] }], total: 1, all: 1, filters: {}, page: 1, per_page: 50 }));
  const making = http.post(`${PORTAL}/projects/:id/work`, () => HttpResponse.json(ITEM, { status: 201 }));

  async function fill() {
    await press("Create task…");
    const sheet = within(await screen.findByRole("dialog", { name: "New task" }));
    const field = sheet.getByRole("combobox", { name: /Project/ });
    fireEvent.focus(field);
    fireEvent.change(field, { target: { value: "Store" } });
    fireEvent.click(await screen.findByRole("option", { name: /Store operations/ }));
    fireEvent.click(sheet.getByRole("button", { name: "Create task" }));
    return sheet;
  }

  it("is made with the text of the post, and can be taken back", async () => {
    const sent = open(POST, projects, making, http.post(`${PORTAL}/projects/:id/work-archive`, () => HttpResponse.json({ items: [], refused: [] })));
    await fill();
    await press("OPS-41 Export everything", "link");
    expect(path).toBe("/projects/prj_ops/work/OPS-41");
    const body = sent.find((r) => r.path.endsWith("/work"))!.body as { title: string; text: string };
    expect(body.title).toMatch(/^Export the sales/);
    expect(body.text).toContain(`${BASE}/pfb_blocked_1`);
    useToastState.getState().shown!.undo!();
    await waitFor(() => expect(sent.find((r) => r.path.endsWith("/work-archive"))?.body).toEqual({ refs: ["kp_1"] }));
    expect(mockPosts[0]!.task).toBeUndefined();
  });

  it("makes no second task when only the link failed", async () => {
    const sent = open(POST, projects, making, http.put(`${ADMIN}/:id/task`, () => problem(500, "no"), { once: true }));
    const sheet = await fill();
    expect(await sheet.findByText("OPS-41 was created, but it is not linked to this post yet")).toBeInTheDocument();
    fireEvent.click(sheet.getByRole("button", { name: "Link again" }));
    await waitFor(() => expect(mockPosts[0]!.task).toBe("kp_1"));
    expect(sent.filter((r) => r.path.endsWith("/prj_ops/work"))).toHaveLength(1);
  });

  it("keeps what was entered when it was not created", async () => {
    open(POST, projects, http.post(`${PORTAL}/projects/:id/work`, () => problem(403, "You can only read this project.")));
    const sheet = await fill();
    expect(await sheet.findByText("The task could not be created")).toBeInTheDocument();
    expect(sheet.getByRole("textbox", { name: /Title/ })).toHaveValue("Export the sales of all 212 stores for one year to a spreadsheet");
  });

  it("is said without its name where the reader may not see it, and can be removed", async () => {
    mockPosts[0]!.task = "kp_1";
    open(POST, http.get(`${PORTAL}/work/:ref`, () => problem(404, "no")));
    expect(await screen.findByText(/in a project that you do not have access to/)).toBeInTheDocument();
    await press("Unlink task");
    expect(await screen.findByRole("button", { name: "Create task…" })).toBeInTheDocument();
  });

  it("says that it could not be loaded, or removed", async () => {
    mockPosts[0]!.task = "kp_1";
    open(POST, http.get(`${PORTAL}/work/:ref`, () => problem(500, "no"), { once: true }), http.put(`${ADMIN}/:id/task`, () => problem(500, "no")));
    await press("Try again");
    await press("Unlink task");
    await waitFor(() => expect(said()).toMatch(/^The task could not be unlinked: /));
  });
});

describe("the words", () => {
  const post = { ...kept[0]! };
  it("names a post without a tool or a text", () => {
    expect(headingOf({ ...post, tool: "" })).toBe("Blocked");
    expect(headingOf({ ...post, kind: "improvement", tool: "" })).toBe("Improvement");
    expect(titleOf({ ...post, trying_to: " \n " })).toBe("No text");
    expect(titleOf({ ...post, trying_to: "Read\na file" })).toBe("Read a file");
    expect(sayBenefit({ ...post, benefit_kind: "" })).toBe("Not specified");
  });
});
