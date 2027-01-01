import { act as later, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import { afterEach, beforeAll, describe, expect, it, vi } from "vitest";

import { REREAD, type TopicPage } from "@/api/portal/hooks/projectTopics";
import { projectTopicHandlers } from "@/mocks/handlers/projectTopics";
import { act, at, changes, endProjects, menu, press, said, serveProjects, showProjects, type, undo } from "@/test/projects";

// The Discussions of a project (#3597), against the mock portal: what is sent
// for each thing a person does, and what they see of it.

const WEB = "/projects/prj_web/discussions";
const TOPICS = "/projects/prj_web/topics";
const serving = (...first: Parameters<typeof serveProjects>) => serveProjects(...first, ...projectTopicHandlers);
const topics = () => screen.findByRole("list", { name: "Topics" });
const reply = async (from: RegExp) => (await screen.findAllByRole("article", { name: from }))[0]!;

beforeAll(() => { Element.prototype.scrollIntoView = vi.fn(); });
afterEach(() => {
  vi.useRealTimers();
  endProjects();
});

const readTopic = projectTopicHandlers.find((h) => h.info.header === "GET /api/v1/portal/projects/:id/topics/:topic")!;
/** A topic of the mock portal, as `now` answers it after its own answer. */
const topicAs = (id: string, now: (topic: TopicPage) => Response) =>
  http.get(`*/projects/prj_web/topics/${id}`, async (from) => now((await (await readTopic.run({ ...from, requestId: "r" }))!.response!.json()) as TopicPage));
const reread = () => later(async () => { await vi.advanceTimersByTimeAsync(REREAD); });

describe("the topics of a project", () => {
  it("are the open ones first, and any other choice is in the address", async () => {
    const sent = serving();
    showProjects(WEB);
    const rows = within(await topics()).getAllByRole("listitem");
    expect(rows[0]).toHaveTextContent("Who decides what, and where we write it down");
    expect(within(await topics()).queryByText("Parking at Old Mill")).toBeInTheDocument();
    expect(within(await topics()).queryByText("One phone number, or one for each location?")).toBeNull();
    const lists = () => sent.filter((r) => r.path.startsWith(`/api/v1/portal${TOPICS}/list`)).map((r) => r.path);
    expect(lists()[0]).toContain("f.show=open");
    expect(at()).toBe(WEB);
    fireEvent.click(screen.getByRole("button", { name: /^Closed/ }));
    expect(await screen.findByText("One phone number, or one for each location?")).toBeInTheDocument();
    expect(at()).toContain("f.show=closed");
  });

  it("are not shown when they could not be read, and are asked for again", async () => {
    let down = true;
    serving(http.get("*/projects/prj_web/topics/list", () => (down ? HttpResponse.json({ detail: "the topics could not be read" }, { status: 503 }) : undefined)));
    showProjects(WEB);
    expect(await screen.findByText(/The topics could not be loaded/)).toBeInTheDocument();
    down = false;
    await press("Try again");
    expect(await topics()).toBeInTheDocument();
  });

  it("are started with a title and a message, and nothing is sent without both", async () => {
    const sent = serving();
    showProjects(WEB);
    await press("New topic");
    await act("Post topic");
    const asked = () => changes(sent).filter((c) => !c.endsWith("/users/names"));
    expect(asked()).toEqual([]);
    await type("Title", "  Which slate ");
    await type("Message", "The dark one?");
    await act("Post topic");
    await waitFor(() => expect(said()).toBe("Topic posted"));
    expect(asked()[0]).toBe(`POST ${TOPICS}`);
    expect(sent.find((r) => r.path.endsWith("/topics"))!.body).toMatchObject({ title: "Which slate", body: "The dark one?", tags: [] });
    expect(at()).toMatch(/\/discussions\/tpc-new-\d+$/);
    expect(await screen.findByRole("heading", { level: 2, name: "Which slate" })).toBeInTheDocument();
    // The list was the page before it, without the sheet.
    await press("Back to Discussions");
    await waitFor(() => expect(at()).toBe(WEB));
    expect(within(await topics()).getByText("Which slate")).toBeInTheDocument();
  });

  it("are told as the reader chose", async () => {
    const sent = serving();
    showProjects(WEB);
    await menu(/^Notify me: every new topic/, /Only topics you take part in/);
    expect(await screen.findByRole("button", { name: /^Notify me: your topics/ })).toBeInTheDocument();
    expect(sent.find((r) => r.method === "PUT")!.body).toEqual({ news: "mine" });
  });
});

describe("a topic", () => {
  it("is marked read with its notifications once it is open", async () => {
    const sent = serving();
    showProjects(`${WEB}/tpc-reminder`);
    await screen.findByRole("heading", { level: 2, name: "Can the reminder go out the evening before?" });
    await waitFor(() => expect(changes(sent)).toEqual(expect.arrayContaining(["POST /threads/tpc-reminder/read", "POST /notifications/read"])));
    expect(sent.find((r) => r.path.endsWith("/notifications/read"))!.body).toEqual({ item_id: "tpc-reminder" });
  });

  it("is answered by one of its replies, and that is taken back", async () => {
    const sent = serving();
    showProjects(`${WEB}/tpc-reminder`);
    const last = await reply(/^Reply by/);
    fireEvent.keyDown(within(last).getByRole("button", { name: /^More/ }), { key: "Enter" });
    fireEvent.click(await screen.findByRole("menuitem", { name: /Mark as the answer/ }));
    expect(await screen.findByRole("region", { name: "Answer" })).toBeInTheDocument();
    expect(sent.find((r) => r.method === "PATCH")!.body).toEqual({ answer: "tpc-reminder-e3" });
    undo();
    await waitFor(() => expect(screen.queryByRole("region", { name: "Answer" })).toBeNull());
  });

  it("takes no reply while it is closed, and takes one again once it is open", async () => {
    const sent = serving();
    showProjects(`${WEB}/tpc-parking`);
    await screen.findByRole("textbox", { name: "Write a reply" });
    await menu("More actions for this topic", /Close topic/);
    expect(await screen.findByText("This topic is closed")).toBeInTheDocument();
    expect(screen.queryByRole("textbox", { name: "Write a reply" })).toBeNull();
    await press("Reopen topic");
    expect(await screen.findByRole("textbox", { name: "Write a reply" })).toBeInTheDocument();
    expect(sent.filter((r) => r.method === "PATCH").map((r) => r.body)).toEqual([{ closed: true }, { closed: false }]);
  });

  it("offers nothing to change to who neither leads the project nor started it", async () => {
    serving(topicAs("tpc-parking", (t) => HttpResponse.json({ ...t, can: { pin: false, change: false } })));
    showProjects(`${WEB}/tpc-parking`);
    await menu("More actions for this topic");
    expect((await screen.findAllByRole("menuitem")).map((i) => i.textContent)).toEqual(["Copy link"]);
  });

  it("is deleted after it is asked, says what stays, and comes back", async () => {
    const sent = serving();
    showProjects(`${WEB}/tpc-closed-location`);
    await menu("More actions for this topic", "Delete topic…");
    expect(await screen.findByRole("dialog")).toHaveTextContent("The work item made from it, WEB-23, stays.");
    await act("Delete topic");
    await waitFor(() => expect(at()).toBe(WEB));
    expect(changes(sent)).toContain(`DELETE ${TOPICS}/tpc-closed-location`);
    undo();
    expect(await screen.findByText("Do we show a location that is closed over the holidays?")).toBeInTheDocument();
  });

  it("is read again after a read that failed", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    let [title, status] = ["Parking at Old Mill", 200];
    const sent = serving(topicAs("tpc-parking", (t) => HttpResponse.json({ ...t, title }, { status })));
    const reads = () => sent.filter((r) => r.method === "GET" && r.path.endsWith("/topics/tpc-parking")).length;
    showProjects(`${WEB}/tpc-parking`);
    await screen.findByRole("heading", { level: 2, name: title });
    status = 502;
    const before = reads();
    await reread();
    await waitFor(() => expect(reads()).toBeGreaterThan(before));
    expect(screen.getByRole("heading", { level: 2, name: title })).toBeInTheDocument();
    [title, status] = ["Parking next door", 200];
    await reread();
    expect(await screen.findByRole("heading", { level: 2, name: title })).toBeInTheDocument();
  });

  it("that goes while it is open says so, and is not asked for again", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    let status = 200;
    const sent = serving(topicAs("tpc-parking", (t) => HttpResponse.json(t, { status })));
    showProjects(`${WEB}/tpc-parking`);
    await screen.findByRole("heading", { level: 2, name: "Parking at Old Mill" });
    status = 404;
    await reread();
    expect(await screen.findByText("This topic does not exist")).toBeInTheDocument();
    const reads = () => sent.filter((r) => r.path.endsWith("/topics/tpc-parking")).length;
    const before = reads();
    await reread();
    await reread();
    expect(reads()).toBe(before);
  });

  it("is saved with what was changed, and nothing of what others changed meanwhile", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const others: { tags?: string[] } = {};
    const sent = serving(topicAs("tpc-parking", (t) => HttpResponse.json({ ...t, ...others })));
    showProjects(`${WEB}/tpc-parking`);
    await menu("More actions for this topic", /^Edit title and tags/);
    await type("Title", "Parking next door ");
    others.tags = ["from-somebody-else"];
    await reread();
    expect(await screen.findByText("from-somebody-else")).toBeInTheDocument();
    await act("Save");
    await waitFor(() => expect(said()).toBe("Topic saved"));
    expect(sent.filter((r) => r.method === "PATCH").map((r) => r.body)).toEqual([{ title: "Parking next door" }]);
  });

  it("says that a work item was made and could not be linked", async () => {
    // The answer comes after the sheet that asked for it is gone, as it does over a network.
    let answer = () => {};
    const gone = new Promise<void>((done) => { answer = done; });
    const sent = serving(http.put("*/projects/prj_web/topics/tpc-reminder/work/:reference", async () => {
      await gone;
      return HttpResponse.json({ detail: "no message by that id in this topic" }, { status: 404 });
    }));
    showProjects(`${WEB}/tpc-reminder`);
    const last = await reply(/^Reply by/);
    fireEvent.keyDown(within(last).getByRole("button", { name: /^More/ }), { key: "Enter" });
    fireEvent.click(await screen.findByRole("menuitem", { name: /Make a work item/ }));
    expect(await within(await screen.findByRole("dialog")).findByText("Ongoing work")).toBeInTheDocument();
    await act("Create work item");
    await waitFor(() => expect(said()).toMatch(/^WEB-\d+ created$/));
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(changes(sent).some((c) => c.startsWith(`PUT ${TOPICS}/tpc-reminder/work/WEB-`))).toBe(true);
    answer();
    await waitFor(() => expect(said()).toMatch(/^WEB-\d+ was created, and could not be linked to the topic: no message by that id in this topic\.$/));
  });

  it("that is not there says so, and leads back to the list", async () => {
    serving();
    showProjects(`${WEB}/tpc-nothing`);
    await screen.findByText("This topic does not exist");
    await press("Show all topics");
    expect(await topics()).toBeInTheDocument();
  });
});
