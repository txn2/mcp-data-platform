import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse, type HttpHandler } from "msw";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { hushToast, useToastState } from "@/lib/toast";
import { livePages, pageAt, pagesNow } from "@/mocks/data/pages";
import { knowledgePageHandlers } from "@/mocks/handlers/knowledgePages";
import { useAuthStore } from "@/stores/auth";
import { signIn } from "@/test/applicationHarness";
import { openKnowledge } from "@/test/knowledge";

vi.mock("@/components/MarkdownEditor", async () => (await import("@/test/plainEditor")).plainEditor);

const PATH = "/api/v1/portal/knowledge-pages";

let restore: () => void;
beforeEach(() => {
  signIn("sarah.chen@example.com", true);
  localStorage.clear();
  restore = pagesNow();
});
afterEach(() => {
  cleanup();
  hushToast();
  restore();
  vi.unstubAllGlobals();
});

const open = (address: string, ...first: HttpHandler[]) => openKnowledge(`/knowledge${address}`, ...first, ...knowledgePageHandlers);
const press = async (name: string | RegExp) => fireEvent.click(await screen.findByRole("button", { name }));
const field = (name: string) => screen.findByRole("textbox", { name });
const type = async (name: string, value: string) => fireEvent.change(await field(name), { target: { value } });
const said = () => useToastState.getState().shown;
const says = (text: string | RegExp) => waitFor(() => expect(said()?.text).toMatch(text));
const at = () => window.location.pathname.replace(/^\/portal/, "");
const reader = () => useAuthStore.setState({ user: { user_id: "d", email: "d@example.com", roles: [], is_admin: false, portal: { knowledge: "read" } } });
const named = (name: string) => livePages().find((p) => p.title === name);

describe("a new page", () => {
  it("is created, opened, and taken back with Undo", async () => {
    open("/new?title=Zebra%20crossings");
    expect(await field("Title")).toHaveValue("Zebra crossings");
    await type("Text", "Where they are.");
    await type("Summary", "All of them.");
    await press("Create the page");
    await says("The page is created");
    await waitFor(() => expect(at()).toMatch(/^\/knowledge\/pages\/kp-new-/));
    expect(named("Zebra crossings")).toMatchObject({ body: "Where they are.", summary: "All of them." });
    said()!.undo!();
    await says("The page is in Trash");
    expect(named("Zebra crossings")).toBeUndefined();
  });

  it("asks for a title, and takes the cursor there", async () => {
    const sent = open("/new");
    await type("Text", "Something");
    await press("Create the page");
    expect(await screen.findByText("Give the page a title.")).toBeInTheDocument();
    await waitFor(() => expect(document.activeElement).toBe(screen.getByRole("textbox", { name: "Title" })));
    expect(sent.some((r) => r.method === "POST")).toBe(false);
  });

  it("names pages with nearly this title while it is typed", async () => {
    open("/new");
    await type("Title", "Returns by post");
    expect(await screen.findByRole("link", { name: /Returns without a receipt/ })).toHaveAttribute("target", "_blank");
  });

  it("is not created twice: it can go into the page that is there", async () => {
    open("/new?title=Returns%20by%20post");
    await type("Text", "Send it with the label.");
    await type("Summary", "How to send it back.");
    await press("Create the page");
    const note = await screen.findByRole("alert");
    expect(note).toHaveFocus();
    expect(note).toHaveTextContent("Yours is not created yet.");
    await press("Add mine to it: “Returns without a receipt”");
    expect(await screen.findByRole("heading", { level: 1, name: "Edit “Returns without a receipt”" })).toBeInTheDocument();
    expect(((await field("Text")) as HTMLTextAreaElement).value).toMatch(/The store manager\.\n\nHow to send it back\.\n\nSend it with the label\.$/);
    await press("Save");
    await says("Saved.");
    expect(pageAt("kp-returns")!.body).toContain("Send it with the label.");
    await waitFor(() => expect(at()).toBe("/knowledge/pages/kp-returns"));
  });

  it("goes back to a page of its own, after asking when more was typed", async () => {
    open("/new?title=Returns%20by%20post");
    await type("Text", "Send it with the label.");
    await press("Create the page");
    await press("Add mine to it: “Returns without a receipt”");
    await screen.findByRole("heading", { level: 1, name: /^Edit/ });
    await type("Text", "All new");
    await press("Take it back to a page of its own");
    fireEvent.click(within(await screen.findByRole("dialog")).getByRole("button", { name: "Take it back" }));
    expect(await screen.findByRole("heading", { level: 1, name: "New page" })).toBeInTheDocument();
    expect(await field("Text")).toHaveValue("Send it with the label.");
    expect(await field("Title")).toHaveValue("Returns by post");
  });

  it("is created all the same, or written on", async () => {
    open("/new?title=Returns%20by%20post");
    await type("Text", "Send it with the label.");
    await press("Create the page");
    await press("Go on writing");
    expect(screen.queryByRole("alert")).toBeNull();
    await press("Create the page");
    await press("Create mine all the same");
    await says("The page is created");
    expect(named("Returns by post")).toBeDefined();
  });

  it("offers to add to a page only where that is possible, and says who changed it", async () => {
    const like = { id: "p1", title: "Returns, long ago", updated_by: "lisa.chang@example.com", updated_at: "2026-12-01T10:00:00Z", can_open: true, can_change: false };
    open("/new?title=Returns%20by%20post", http.post(PATH, () => HttpResponse.json({ candidates: [like, { ...like, id: "p2", title: "Returns", can_change: true }] }, { status: 409 })));
    await type("Text", "Send it with the label.");
    await press("Create the page");
    const [closed, mine] = within(await screen.findByRole("list", { name: "Pages that say nearly the same" })).getAllByRole("listitem");
    expect(closed).toHaveTextContent(/changed it .*You can only read it/);
    expect(within(closed!).queryByRole("button", { name: /Add mine to it/ })).toBeNull();
    expect(within(mine!).getByRole("button", { name: /Add mine to it/ })).toBeInTheDocument();
  });

  it("says when the other page could not be read, and keeps the text", async () => {
    open("/new?title=Returns%20by%20post", http.get(`${PATH}/kp-returns`, () => HttpResponse.json({ detail: "no" }, { status: 500 })));
    await type("Text", "Send it with the label.");
    await press("Create the page");
    await press("Add mine to it: “Returns without a receipt”");
    expect(await screen.findByText(/The page could not be read/)).toBeInTheDocument();
    expect(await field("Text")).toHaveValue("Send it with the label.");
  });

  it("is not offered to somebody who only reads", async () => {
    reader();
    open("/new");
    expect(await screen.findByText("You can only read Knowledge")).toBeInTheDocument();
    expect(screen.queryByRole("textbox")).toBeNull();
  });
});

describe("a page that is changed", () => {
  it("is saved with what changed, and taken back with Undo", async () => {
    const sent = open("/pages/kp-empty/edit");
    await type("Text", "Somebody who buys for the first time.");
    await type("What changed", "First text");
    await press("Save");
    await says("Saved.");
    const put = sent.find((r) => r.method === "PUT")!;
    expect(put.body).toMatchObject({ title: "What we call a new customer", change_summary: "First text" });
    expect(pageAt("kp-empty")!.body).toBe("Somebody who buys for the first time.");
    said()!.undo!();
    await waitFor(() => expect(pageAt("kp-empty")!.body).toBe(""));
  });

  it("keeps the text when saving fails", async () => {
    open("/pages/kp-empty/edit", http.put(`${PATH}/:id`, () => HttpResponse.json({ detail: "the database did not answer" }, { status: 500 })));
    await type("Text", "Mine");
    await press("Save");
    expect(await screen.findByText(/The database did not answer/)).toBeInTheDocument();
    expect(await field("Text")).toHaveValue("Mine");
  });

  it("does not write over what somebody else wrote", async () => {
    open("/pages/kp-empty/edit");
    await type("Text", "Mine");
    Object.assign(pageAt("kp-empty")!, { current_version: 2, body: "Theirs" });
    await press("Save");
    expect(await screen.findByText(/saved this page while you were writing/)).toBeInTheDocument();
    expect(pageAt("kp-empty")!.body).toBe("Theirs");
    expect(await field("Text")).toHaveValue("Mine");
    await press("Show the difference");
    await press("Save mine");
    await says("Saved.");
    expect(pageAt("kp-empty")!.body).toBe("Mine");
  });

  it("offers what was typed and not saved", async () => {
    open("/pages/kp-empty/edit");
    await type("Text", "Half a thought");
    await waitFor(() => expect(localStorage.length).toBeGreaterThan(0));
    await waitFor(() => expect(JSON.stringify(Array.from({ length: localStorage.length }, (_, i) => localStorage.getItem(localStorage.key(i)!)))).toContain("Half a thought"));
    cleanup();
    open("/pages/kp-empty/edit");
    await waitFor(() => expect(document.body.textContent).toMatch(/not saved|earlier/i));
  });

  it("says that a long page is found less well", async () => {
    open("/pages/kp-long/edit");
    expect(await screen.findByText(/This page has 40 headings/)).toBeInTheDocument();
  });

  it("is changed in its project when it belongs to one, and nowhere when it is built in", async () => {
    pageAt("kp-empty")!.project_id = "prj_web";
    open("/pages/kp-empty/edit");
    await waitFor(() => expect(at()).toMatch(/^\/projects\/prj_web/));
    cleanup();
    pageAt("kp-old")!.builtin = true;
    open("/pages/kp-old/edit");
    await waitFor(() => expect(at()).toBe("/knowledge/pages/kp-old"));
  });

  it("says when it is not there, or did not load", async () => {
    open("/pages/kp-nope/edit");
    expect(await screen.findByText("There is no page at this address")).toBeInTheDocument();
    cleanup();
    open("/pages/kp-empty/edit", http.get(`${PATH}/:id`, () => HttpResponse.json({ detail: "no" }, { status: 500 })));
    expect(await screen.findByRole("button", { name: "Try again" })).toBeInTheDocument();
    cleanup();
    reader();
    open("/pages/kp-empty/edit");
    expect(await screen.findByText("You can only read Knowledge")).toBeInTheDocument();
  });
});
