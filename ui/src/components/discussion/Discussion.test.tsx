import { act, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import type { ItemConversation } from "@/api/portal/hooks/itemTalk";
import type { ThreadEvent } from "@/api/portal/types";
import { keepDraft, readDraft } from "@/lib/drafts";
import { inBase } from "@/lib/inApp";
import { store } from "@/mocks/data/projectStore";
import { button, changes, endProjects, menu, press, said, serveProjects, showProjects, undo } from "@/test/projects";

// The discussion as a person uses it on a work item and on an epic (#3596),
// against the mock portal's routes.

const ITEM = "/projects/prj_web/work/WEB-23";
const EPIC = "/projects/prj_web/work/WEB-2";
const ME = "sarah.chen@example.com";
const MARCUS = "marcus.johnson@example.com";
const MORE = "More for this comment";

beforeEach(() => localStorage.clear());
afterEach(() => {
  endProjects();
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

const room = () => screen.findByRole("region", { name: "Discussion" });
const comments = () => screen.queryAllByRole("article");
const texts = () => comments().map((c) => within(c).getAllByTestId("comment-body")[0]!.textContent);
const show = (what: string) => fireEvent.mouseDown(screen.getByRole("tab", { name: what }), { button: 0 });
const box = () => screen.findByRole("textbox", { name: "Write a comment" });
const write = async (text: string) => fireEvent.change(await box(), { target: { value: text } });
// What is typed is in the box as well, so only what was posted counts.
const POSTED = { selector: "p" };
const findSaid = (text: string | RegExp) => screen.findByText(text, POSTED);
const cardOf = (text: string | RegExp) => screen.getByText(text, POSTED).closest<HTMLElement>("[data-testid^=timeline-card]")!;
const more = (text: string | RegExp, item: string) => {
  fireEvent.keyDown(within(cardOf(text)).getByRole("button", { name: MORE }), { key: "Enter" });
  fireEvent.click(screen.getByRole("menuitem", { name: item }));
};

let made = 0;
const at = (minutes: number) => new Date(Date.UTC(2026, 11, 1, 8, minutes)).toISOString();
const event = (minutes: number, body: string, e: Partial<ThreadEvent> = {}): ThreadEvent =>
  ({ id: `e${++made}`, thread_id: "", event_type: "comment", author_email: MARCUS, body, format: "markdown", created_at: at(minutes), ...e }) as ThreadEvent;
const talk = (id: string, ...events: ThreadEvent[]): ItemConversation => ({ id, kind: "comment", status: "open", events });
/** The list the server has now. It can be changed while the page is open. */
const talks = (now: { items: ItemConversation[] }) =>
  http.get("*/api/v1/portal/threads/of-page", ({ request }) => {
    const q = new URL(request.url).searchParams;
    const [page, per] = [Number(q.get("page")), Number(q.get("per_page"))];
    const lastOf = (c: ItemConversation) => c.events[c.events.length - 1]!.created_at;
    const all = [...now.items].sort((a, b) => Date.parse(lastOf(b)) - Date.parse(lastOf(a)));
    return HttpResponse.json({ items: all.slice((page - 1) * per, page * per), total: all.length, all: all.length, page, per_page: per });
  });

describe("reading a discussion", () => {
  const three = () => ({ items: [talk("a", event(1, "first")), talk("c", event(30, "third")), talk("b", event(2, "second"), event(40, "an answer"))] });

  it("starts with the comments, the newest first, and keeps the other order for the person", async () => {
    serveProjects(talks(three()));
    showProjects(ITEM);
    await screen.findByText("third");
    expect(screen.getByRole("tab", { name: "Comments" })).toHaveAttribute("aria-selected", "true");
    expect(texts()).toEqual(["third", "second", "first"]);
    await menu(/Newest first/, "Oldest first");
    expect(texts()).toEqual(["first", "second", "third"]);

    endProjects();
    serveProjects(talks(three()));
    showProjects(ITEM);
    await screen.findByText("third");
    expect(texts()).toEqual(["first", "second", "third"]);
  });

  it("shows comments, history, or both, with changes in a row on one line", async () => {
    serveProjects();
    showProjects(ITEM);
    await screen.findByText(/The Pier has nobody at the desk/);
    expect(screen.queryByText(/changed the title/)).toBeNull();
    show("History");
    expect(await screen.findByRole("button", { name: /changed the title/ })).toBeInTheDocument();
    expect(comments()).toEqual([]);
    show("All");
    expect(comments().length).toBeGreaterThan(0);
    expect(screen.queryByRole("button", { name: /changed the title/ })).toBeNull();
    fireEvent.click(screen.getAllByRole("button", { name: "Show" })[0]!);
    expect(screen.getByRole("button", { name: /changed the title/ })).toBeInTheDocument();
  });

  it("folds many replies to the last two, and a resolved comment to a line", async () => {
    serveProjects(talks({ items: [
      talk("long", event(1, "root"), ...[2, 3, 4, 5].map((n) => event(n, `reply ${n}`))),
      { ...talk("done", event(6, "**Settled** question"), event(7, "yes"), event(8, "", { event_type: "resolution", author_email: ME })), status: "resolved" },
    ] }));
    showProjects(ITEM);
    expect(await screen.findByText("reply 5")).toBeInTheDocument();
    expect(screen.queryByText("reply 3")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Show 2 earlier replies" }));
    expect(screen.getByText("reply 2")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Show only the last two" }));
    expect(screen.queryByText("reply 2")).toBeNull();

    expect(screen.getByText(/: Settled question/)).toBeInTheDocument();
    expect(screen.queryByText("yes")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Show" }));
    expect(screen.getByText("yes")).toBeInTheDocument();
  });

  it("shows what was written before Markdown as it was typed", async () => {
    serveProjects();
    showProjects(ITEM);
    const old = await screen.findByText(/Opening hours, as I wrote them down/);
    expect(old.textContent).toBe("Opening hours, as I wrote them down:\nPier: 9 to 5\n*Harbor Street*: 8 to 6, <closed on Mondays>");
  });

  it("opens 500 comments with the newest drawn, and keeps their order while more arrive", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const now = { items: Array.from({ length: 500 }, (_, i) => talk(`t${i}`, event(i, `comment number ${i}`))) };
    const sent = serveProjects(talks(now));
    showProjects(ITEM);
    await screen.findByText("comment number 499");
    expect(comments()).toHaveLength(50);
    expect(within(await room()).getByRole("heading", { name: "Discussion 500" })).toBeInTheDocument();
    expect(sent.filter((r) => r.path.includes("/threads/of-page?"))).toHaveLength(3);
    expect(texts()).toEqual(Array.from({ length: 50 }, (_, i) => `comment number ${499 - i}`));

    now.items = [...now.items, talk("new1", event(600, "came first")), talk("new2", event(601, "came next"))];
    now.items[3]!.events.push(event(602, "a late answer"));
    await act(() => vi.advanceTimersByTimeAsync(21_000));
    const news = await button("3 new comments");
    expect(texts()[0]).toBe("comment number 499");
    expect(screen.queryByText("came next")).toBeNull();
    fireEvent.click(news);
    expect(texts().slice(0, 3)).toEqual(["came next", "came first", "comment number 499"]);
    expect(screen.queryByRole("button", { name: /new comments/ })).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Show 50 more" }));
    expect(comments()).toHaveLength(100);
  });

  it("leads a link to its comment, however old it is", async () => {
    const now = { items: Array.from({ length: 80 }, (_, i) => talk(`t${i}`, event(i, `comment number ${i}`, { id: `ev${i}` }))) };
    serveProjects(talks(now));
    showProjects(`${ITEM}#comment-ev3`);
    const card = (await screen.findByText("comment number 3")).closest("[id]");
    await waitFor(() => expect(document.activeElement).toBe(card));
  });
});

describe("writing", () => {
  it.each([["a work item", ITEM], ["an epic", EPIC]])("posts Markdown on %s, and the box is empty again", async (_, where) => {
    const sent = serveProjects();
    showProjects(where);
    await write(`**Ready** on ${where}`);
    fireEvent.click(await button("Preview"));
    expect(screen.getByTestId("comment-preview").querySelector("strong")).toHaveTextContent("Ready");
    fireEvent.click(await button("Comment"));
    await waitFor(() => expect(sent.find((r) => r.method === "POST" && r.path.endsWith("/threads"))?.body).toMatchObject({ body: `**Ready** on ${where}`, format: "markdown", target_type: "knowledge_page" }));
    expect((await screen.findAllByText("Ready", { selector: "strong" })).length).toBeGreaterThan(0);
    await waitFor(async () => expect(await box()).toHaveValue(""));
  });

  it("keeps what was not posted for the person and the item, also when it could not be sent", async () => {
    serveProjects(http.post("*/api/v1/portal/threads", () => HttpResponse.json({ detail: "the database is away" }, { status: 503 })));
    showProjects(ITEM);
    await write("a long thought");
    fireEvent.click(await button("Comment"));
    expect(await screen.findByText(/It was not sent: .*Your text is still here\./)).toBeInTheDocument();
    expect(await box()).toHaveValue("a long thought");

    endProjects();
    serveProjects();
    showProjects(EPIC);
    expect(await box()).toHaveValue("");
    endProjects();
    serveProjects();
    showProjects(ITEM);
    expect(await box()).toHaveValue("a long thought");
  });

  it("answers, and opens a resolved comment again with the answer", async () => {
    const sent = serveProjects();
    showProjects(ITEM);
    const card = () => within(cardOf(/The Pier has nobody/).closest("article")!);
    await screen.findByText(/The Pier has nobody/);
    fireEvent.click(card().getByRole("button", { name: "Resolve" }));
    expect(await screen.findByText(/: The Pier has nobody/)).toBeInTheDocument();
    await waitFor(() => expect(said()).toBe("Resolved"));
    act(() => undo());
    await waitFor(() => expect(card().getByRole("button", { name: "Resolve" })).toBeInTheDocument());

    fireEvent.click(card().getByRole("button", { name: "Resolve" }));
    fireEvent.click(await button("Show"));
    fireEvent.click(card().getByRole("button", { name: "Reply" }));
    fireEvent.change(screen.getByRole("textbox", { name: "Write a reply" }), { target: { value: "One more thing" } });
    fireEvent.click(card().getAllByRole("button", { name: "Reply" }).pop()!);
    expect(await findSaid("One more thing")).toBeInTheDocument();
    await waitFor(() => expect(card().getByRole("button", { name: "Resolve" })).toBeInTheDocument());
    expect(sent.filter((r) => r.method === "PATCH").map((r) => (r.body as { status: string }).status)).toEqual(["resolved", "open", "resolved", "open"]);
  });

  it("offers the project's work items after a #, and names a pasted address of the portal", async () => {
    serveProjects();
    showProjects(ITEM);
    const field = (await box()) as HTMLTextAreaElement;
    // Its numbers are known with the project's side of the discussion.
    await screen.findAllByText(/^Files/);
    const put = (text: string) => {
      fireEvent.change(field, { target: { value: text, selectionStart: text.length, selectionEnd: text.length } });
    };
    put("After #footer");
    fireEvent.click(await screen.findByRole("option", { name: /Fix the footer links/ }));
    await waitFor(() => expect(field.value).toMatch(/^After WEB-\d+ $/));

    const address = `${window.location.origin}${inBase(EPIC)}`;
    fireEvent.paste(field, { clipboardData: { files: [], getData: () => address } });
    const before = field.value;
    put(`${before}${address}`);
    await waitFor(() => expect(field.value).toBe(`${before}[WEB-2 Booking launch](${address})`));
  });

  it("quotes a comment into the answer", async () => {
    serveProjects(talks({ items: [talk("q", event(1, "one\ntwo"))] }));
    showProjects(ITEM);
    await screen.findByText(/^one/);
    more(/^one/, "Quote");
    expect(await screen.findByRole("textbox", { name: "Write a reply" })).toHaveValue("> one\n> two\n\n");
  });

  it("asks before an answer is thrown away", async () => {
    serveProjects(talks({ items: [talk("q", event(1, "Which week?"))] }));
    showProjects(ITEM);
    await press("Reply");
    fireEvent.change(await screen.findByRole("textbox", { name: "Write a reply" }), { target: { value: "The first" } });
    expect(readDraft("comment-reply:q")?.value).toMatchObject({ text: "The first" });
    fireEvent.click(await button("Cancel"));
    fireEvent.click(await button("Keep writing"));
    expect(screen.getByRole("textbox", { name: "Write a reply" })).toHaveValue("The first");
    fireEvent.click(await button("Cancel"));
    fireEvent.click(await button("Throw it away"));
    expect(screen.queryByRole("textbox", { name: "Write a reply" })).toBeNull();
    expect(readDraft("comment-reply:q")).toBeNull();
  });
});

describe("one comment", () => {
  it("is changed by who wrote it, says so, and shows what it said before", async () => {
    serveProjects();
    showProjects(ITEM);
    await write("the wrong number");
    fireEvent.click(await button("Comment"));
    await findSaid("the wrong number");
    more("the wrong number", "Change");
    const field = await screen.findByRole("textbox", { name: "Change your comment" });
    fireEvent.change(field, { target: { value: "the right number" } });
    fireEvent.click(await button("Save"));
    await findSaid("the right number");
    fireEvent.click(within(cardOf("the right number")).getByRole("button", { name: "edited" }));
    expect(await within(await screen.findByRole("dialog", { name: "Before it was changed" })).findByText("the wrong number")).toBeInTheDocument();
  });

  it("keeps a text that somebody changed since, and replaces it only when it is saved again", async () => {
    let refused = 0;
    const sent = serveProjects(http.patch("*/api/v1/portal/threads/:id/events/:event", ({ request }) => {
      if (request.headers.get("If-Match") === '"later"') return undefined;
      refused++;
      return HttpResponse.json({ type: "urn:mcp-data-platform:problem:changed-since", title: "Conflict", status: 409, detail: "this was changed since you opened it", latest_version: "later" }, { status: 409 });
    }));
    showProjects(ITEM);
    await write("one two");
    fireEvent.click(await button("Comment"));
    await findSaid("one two");
    more("one two", "Change");
    const field = await screen.findByRole("textbox", { name: "Change your comment" });
    fireEvent.change(field, { target: { value: "mine" } });
    fireEvent.click(await button("Save"));
    expect(await screen.findByText(/changed somewhere else since you opened it/)).toBeInTheDocument();
    expect(field).toHaveValue("mine");
    fireEvent.click(await button("Save"));
    await waitFor(() => expect(sent.filter((r) => r.method === "PATCH")).toHaveLength(2));
    expect(refused).toBe(1);
  });

  it("is deleted after it was asked for, and can be taken back", async () => {
    serveProjects();
    showProjects(ITEM);
    await write("a mistake");
    fireEvent.click(await button("Comment"));
    await findSaid("a mistake");
    more("a mistake", "Delete…");
    fireEvent.click(await button("Delete it"));
    await waitFor(() => expect(screen.queryByText("a mistake", POSTED)).toBeNull());
    act(() => undo());
    expect(await findSaid("a mistake")).toBeInTheDocument();
  });

  it("takes a reaction and gives it back", async () => {
    const sent = serveProjects();
    showProjects(ITEM);
    await screen.findByText(/The Pier has nobody/);
    const card = () => within(cardOf(/The Pier has nobody/));
    expect(card().getByRole("button", { name: "Eyes, 1" })).toHaveAttribute("aria-pressed", "true");
    fireEvent.click(card().getByRole("button", { name: "React" }));
    fireEvent.click(card().getByRole("button", { name: "React with heart" }));
    expect(await card().findByRole("button", { name: "Heart, 1" })).toHaveAttribute("aria-pressed", "true");
    fireEvent.click(card().getByRole("button", { name: "Eyes, 1" }));
    await waitFor(() => expect(card().queryByRole("button", { name: /^Eyes/ })).toBeNull());
    expect(sent.filter((r) => r.path.endsWith("/reaction")).map((r) => r.body)).toEqual([{ reaction: "heart", on: true }, { reaction: "eyes", on: false }]);
  });

  it("copies its own link", async () => {
    const copied = vi.fn().mockResolvedValue(undefined);
    Object.defineProperty(navigator, "clipboard", { configurable: true, value: { writeText: copied } });
    serveProjects(talks({ items: [talk("q", event(1, "Which week?", { id: "ev-link" }))] }));
    showProjects(ITEM);
    await screen.findByText("Which week?");
    more("Which week?", "Copy link");
    await waitFor(() => expect(copied).toHaveBeenCalledWith(expect.stringMatching(/\/projects\/prj_web\/work\/WEB-23#comment-ev-link$/)));
  });

  it("does nothing with a script, an event handler or a script link, and loads no picture from elsewhere", async () => {
    const bad = "<script>window.hit=1</script>\n\n<img src=x onerror=\"window.hit=1\">\n\n[press](javascript:window.hit=1) ![p](https://elsewhere.example.com/p.png)";
    serveProjects(talks({ items: [talk("bad", event(1, bad), event(2, bad)), { ...talk("shut", event(3, bad), event(4, "", { event_type: "resolution" })), status: "resolved" }] }));
    showProjects(ITEM);
    const all = await room();
    await within(all).findAllByText("press");
    expect(all.querySelector("script, img, [onerror], a[href^=javascript]")).toBeNull();
    expect((window as { hit?: number }).hit).toBeUndefined();
  });
});

describe("a comment with tasks", () => {
  /** One comment of the reader, as a server keeps it. Each change waits until it is let go. */
  function served(body: string) {
    const e = event(1, body, { author_email: ME, version: "v1" });
    const based: (string | null)[] = [];
    const waiting: (() => void)[] = [];
    let n = 1;
    const change = http.patch("*/api/v1/portal/threads/:id/events/:event", async ({ request }) => {
      based.push(request.headers.get("If-Match"));
      const { body: next } = (await request.json()) as { body: string };
      await new Promise<void>((go) => waiting.push(go));
      if (based[based.length - 1] !== `"${e.version}"`) return HttpResponse.json({ type: "urn:mcp-data-platform:problem:changed-since", title: "Conflict", status: 409, detail: "changed", latest_version: e.version }, { status: 409 });
      return HttpResponse.json(Object.assign(e, { body: next, version: `v${++n}`, edited_at: at(n) }));
    });
    serveProjects(talks({ items: [talk("q", e)] }), change);
    showProjects(ITEM);
    const letGo = async () => { await waitFor(() => expect(waiting).toHaveLength(1)); waiting.pop()!(); };
    return { e, based, letGo };
  }
  const boxes = async () => within(await screen.findByTestId("comment-body")).findAllByRole<HTMLInputElement>("checkbox", { name: "Task" });
  const checked = async () => (await boxes()).map((b) => b.checked);

  it("keeps two boxes that are pressed one after the other, without a word of another change", async () => {
    const { e, based, letGo } = served("- [ ] one\n- [ ] two\n- [ ] three");
    fireEvent.click((await boxes())[0]!);
    fireEvent.click((await boxes())[1]!);
    expect(await checked(), "they are drawn as pressed before they are saved").toEqual([true, true, false]);
    await letGo();
    await letGo();
    await waitFor(() => expect(e.body).toBe("- [x] one\n- [x] two\n- [ ] three"));
    expect(based).toEqual(['"v1"', '"v2"']);
    fireEvent.click((await boxes())[0]!);
    await letGo();
    await waitFor(() => expect(e.body).toBe("- [ ] one\n- [x] two\n- [ ] three"));
    expect(said()).toBeUndefined();
  });

  it("says so when it was changed somewhere else, and shows what it says now", async () => {
    const { e, letGo } = served("- [ ] one\n- [ ] two");
    await boxes();
    Object.assign(e, { body: "- [ ] zero\n- [ ] one\n- [ ] two", version: "elsewhere" });
    fireEvent.click((await boxes())[1]!);
    await letGo();
    await waitFor(() => expect(said()).toBe("The task was not changed: you changed this comment somewhere else. Try again."));
    await waitFor(async () => expect(await checked()).toEqual([false, false, false]));
    expect(e.body).toContain("- [ ] two");
  });

  it("is changed from the text with its tasks as they were pressed", async () => {
    const { e, based, letGo } = served("- [ ] one");
    fireEvent.click((await boxes())[0]!);
    fireEvent.keyDown(screen.getByRole("button", { name: MORE }), { key: "Enter" });
    fireEvent.click(screen.getByRole("menuitem", { name: "Change" }));
    await letGo();
    const field = await screen.findByRole("textbox", { name: "Change your comment" });
    expect(field).toHaveValue("- [x] one");
    fireEvent.change(field, { target: { value: "- [x] one\n- [ ] two" } });
    fireEvent.click(await button("Save"));
    await letGo();
    fireEvent.click(await waitFor(async () => (await boxes())[1]!));
    await letGo();
    await waitFor(() => expect(e.body).toBe("- [x] one\n- [x] two"));
    expect(based).toEqual(['"v1"', '"v2"', '"v3"']);
    expect(said()).toBeUndefined();
  });
});

describe("a change that was kept", () => {
  const CHANGED = "This comment was changed since you began to write.";
  const mine = (e: Partial<ThreadEvent>) => talks({ items: [talk("q", event(1, "what it says now", { id: "ev", author_email: ME, ...e }))] });

  it.each([
    ["of an older version", { version: "v2" }, () => keepDraft("comment-change:ev", { text: "what I began", over: "v1" })],
    ["by v1.201.0, before the last change", { version: "v2", edited_at: "2099-01-01T00:00:00Z" }, () => keepDraft("comment-change:ev", { text: "what I began" })],
  ])("%s is shown with the text that would be replaced", async (_, now, keep) => {
    const based: (string | null)[] = [];
    serveProjects(mine(now), http.patch("*/api/v1/portal/threads/:id/events/:event", ({ request }) => {
      based.push(request.headers.get("If-Match"));
      return HttpResponse.json(event(1, "what I began", { id: "ev", author_email: ME, version: "v3" }));
    }));
    keep();
    showProjects(ITEM);
    expect(await screen.findByText(CHANGED)).toBeInTheDocument();
    expect(screen.getByText("what it says now")).toBeInTheDocument();
    expect(screen.getByRole("textbox", { name: "Change your comment" })).toHaveValue("what I began");
    // It is said again when the page is opened again, until it is saved or thrown away.
    endProjects();
    serveProjects(mine(now));
    showProjects(ITEM);
    expect(await screen.findByText(CHANGED)).toBeInTheDocument();
    expect(based).toEqual([]);
  });

  it("replaces the newer text once it is saved with that in sight", async () => {
    const based: (string | null)[] = [];
    serveProjects(mine({ version: "v2" }), http.patch("*/api/v1/portal/threads/:id/events/:event", ({ request }) => {
      based.push(request.headers.get("If-Match"));
      return HttpResponse.json(event(1, "what I began", { id: "ev", author_email: ME, version: "v3" }));
    }));
    keepDraft("comment-change:ev", { text: "what I began", over: "v1" });
    showProjects(ITEM);
    await screen.findByText(CHANGED);
    fireEvent.click(await button("Save"));
    expect(await findSaid("what I began")).toBeInTheDocument();
    expect(based).toEqual(['"v2"']);
    expect(readDraft("comment-change:ev")).toBeNull();
  });

  it("is only carried on where the comment is what it was", async () => {
    serveProjects(mine({ version: "v1" }));
    keepDraft("comment-change:ev", { text: "what I began", over: "v1" });
    showProjects(ITEM);
    expect(await screen.findByRole("textbox", { name: "Change your comment" })).toHaveValue("what I began");
    expect(screen.queryByText(CHANGED)).toBeNull();
  });
});

describe("who does what", () => {
  const mine = () => ({ items: [talk("a", event(1, "what Marcus said")), talk("b", event(2, "what I said", { author_email: ME }))] });
  const offered = (text: string) => {
    fireEvent.keyDown(within(cardOf(text)).getByRole("button", { name: MORE }), { key: "Enter" });
    const names = screen.getAllByRole("menuitem").map((m) => m.textContent);
    fireEvent.keyDown(screen.getByRole("menu"), { key: "Escape" });
    return names;
  };

  it.each([
    ["lead", ["Copy link", "Quote", "Make a work item…", "Delete…"], ["Copy link", "Quote", "Make a work item…", "Change", "Delete…"]],
    ["member", ["Copy link", "Quote", "Make a work item…"], ["Copy link", "Quote", "Make a work item…", "Change", "Delete…"]],
    ["viewer", ["Copy link", "Quote"], ["Copy link", "Quote", "Change", "Delete…"]],
  ] as const)("a %s comments, answers and changes their own", async (role, others, own) => {
    for (const where of [ITEM, EPIC]) {
      serveProjects(talks(mine()));
      store.get("prj_web")!.summary.role = role;
      showProjects(where);
      expect(await box()).toBeEnabled();
      await screen.findByText("what I said");
      await waitFor(() => expect(offered("what Marcus said")).toEqual(others));
      expect(offered("what I said")).toEqual(own);
      expect(within(cardOf("what Marcus said")).getByRole("button", { name: "Reply" })).toBeInTheDocument();
      expect(within(cardOf("what Marcus said")).getByRole("button", { name: "Resolve" })).toBeInTheDocument();
      endProjects();
      store.get("prj_web")!.summary.role = "lead";
    }
  });

  it("is only read on an archived item", async () => {
    serveProjects(talks(mine()));
    showProjects("/projects/prj_web/work/WEB-33");
    await screen.findByText("what I said");
    expect(screen.queryByRole("textbox", { name: "Write a comment" })).toBeNull();
    expect(screen.queryByRole("button", { name: /^(Reply|Resolve|React|Follow|Stop following)$/ })).toBeNull();
    expect(offered("what I said")).not.toContain("Change");
  });
});

describe("following", () => {
  it("says who follows, and is stopped and taken up again", async () => {
    const sent = serveProjects();
    showProjects(ITEM);
    fireEvent.click(await button("Stop following"));
    fireEvent.click(await button("Follow"));
    expect(await button("Stop following")).toBeInTheDocument();
    expect(changes(sent).filter((c) => c.includes("/following"))).toHaveLength(2);
    await menu("See who follows");
    expect(await screen.findByRole("menu")).toHaveTextContent(/Marcus Johnson/);
  });
});
