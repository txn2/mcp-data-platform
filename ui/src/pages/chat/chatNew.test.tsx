import { act as later, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from "vitest";

import { itemChanged } from "@/lib/live/items";
import { chatNamed, chatRow, messageOf, say, touched } from "@/mocks/data/chatStore";
import { LEE } from "@/mocks/data/projectStore";
import { endChats, message, sentTo, serveChats, showChats } from "@/test/chats";
import { act, at, press, said, undo } from "@/test/projects";

// What is new in an open chat (#3602), wherever it stands and however it
// arrives, and what is beside the chat.

const WEB = "/chat/prj_web";
const ONE = "*/api/v1/portal/chats/prj_web";
const LAST = "Which door do they use?";

beforeAll(() => { Element.prototype.scrollIntoView = vi.fn(); });
beforeEach(() => { vi.spyOn(document, "hasFocus").mockReturnValue(true); });
afterEach(() => {
  vi.useRealTimers();
  vi.restoreAllMocks();
  endChats();
});

const web = () => chatNamed("prj_web")!;
const changed = () => later(() => itemChanged("chat:prj_web"));
const log = () => screen.findByRole("log", { name: "Messages" });
const line = async () => within(await log()).queryByRole("separator", { name: "New" });
const thread = () => screen.findByRole("complementary", { name: "Thread" });
const go = (name: RegExp) => fireEvent.click(screen.getByRole("link", { name }));

describe("a reply in a thread", () => {
  it("that the chat does not show is said, also after the chat was left, until its thread is opened", async () => {
    const sent = serveChats();
    // The second reply of Lisa is not read, and the chat says so nowhere else.
    web().read = 5;
    showChats(WEB);
    expect((await screen.findByRole("button", { name: "1 new reply" })).closest("[role=status]")).not.toBeNull();
    expect(screen.getByRole("button", { name: /^2 replies/ })).toHaveTextContent("2 repliesNew");
    await waitFor(() => expect(sentTo(sent, "PUT", "/read").pop()?.body).toEqual({ seq: 9 }));
    go(/Marcus Johnson/);
    await screen.findByText("Thank you for the numbers yesterday.");
    expect(screen.queryByRole("button", { name: "1 new reply" })).toBeNull();
    go(/Northwind website/);
    await press("1 new reply");
    const side = within(await thread());
    const rule = await side.findByRole("separator", { name: "New" });
    expect(rule.nextElementSibling).toHaveTextContent("They just called again.");
    await waitFor(() => expect(screen.queryByRole("button", { name: "1 new reply" })).toBeNull());
    expect(rule).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /^2 replies/ })).not.toHaveTextContent("New");
  });

  it("that arrives is said too, and is not once it was deleted", async () => {
    serveChats();
    showChats(WEB);
    await screen.findByText(LAST);
    const reply = say(web(), { text: "All is signed.", files: [], reply_to: "prj_web-m4" }, LEE);
    changed();
    expect(await screen.findByRole("button", { name: "1 new reply" })).toBeInTheDocument();
    Object.assign(reply, { text: "", deleted: { at: new Date().toISOString(), by: reply.by } });
    touched(web(), reply);
    changed();
    await waitFor(() => expect(screen.queryByRole("button", { name: "1 new reply" })).toBeNull());
  });

  it("to a message that is not loaded counts as read with the rest, since the page leads to it", async () => {
    const sent = serveChats("many");
    web().read = web().messages.length;
    const { seq } = say(web(), { text: "@sarah.chen(example.com) see this", files: [], reply_to: "prj_web-m1" }, LEE);
    showChats(WEB);
    expect(await screen.findByRole("button", { name: "1 new reply" })).toBeInTheDocument();
    expect(document.getElementById("message-prj_web-m1")).toBeNull();
    await waitFor(() => expect(sentTo(sent, "PUT", "/read").pop()?.body).toEqual({ seq }));
  });
});

describe("the line above what is new", () => {
  it("is there when the reader comes back to a chat that they had open", async () => {
    serveChats();
    web().read = 9;
    showChats(WEB);
    await screen.findByText(LAST);
    expect(await line()).toBeNull();
    go(/Marcus Johnson/);
    await screen.findByText("Thank you for the numbers yesterday.");
    say(web(), { text: "The blue one.", files: [] }, LEE);
    go(/Northwind website/);
    await screen.findByText("The blue one.");
    expect((await line())!.nextElementSibling).toHaveTextContent("The blue one.");
  });

  it("is where the chat opens when more is new than one part of it holds", async () => {
    const sent = serveChats("many");
    const { read } = web();
    showChats(WEB);
    await waitFor(async () => expect(await line()).toBeInTheDocument());
    expect(sentTo(sent, "GET", "/messages").pop()!.path).toContain(`after=${read}`);
    expect((await line())!.nextElementSibling).toHaveAttribute("id", `message-${web().messages.find((m) => m.seq > read)!.id}`);
    expect(screen.queryByText(LAST)).toBeNull();
    expect(sentTo(sent, "PUT", "/read")).toEqual([]);
    await press("Show earlier messages");
    await waitFor(() => expect(sentTo(sent, "GET", "/messages").pop()!.path).toContain("before="));
    expect(await line()).toBeInTheDocument();
    await press("Go to the newest");
    await screen.findByText(LAST);
    await waitFor(() => expect(sentTo(sent, "PUT", "/read")).toHaveLength(1));
  });
});

it("reads the notice of a name that was added to what was read before, once", async () => {
  let told: number | undefined = 7;
  const sent = serveChats("", http.get(ONE, () => HttpResponse.json({ ...chatRow(web()), ...(told && { told }) })));
  web().read = 9;
  showChats(WEB);
  await waitFor(() => expect(sentTo(sent, "PUT", "/read").map((r) => r.body)).toEqual([{ seq: 9 }]));
  // Until the server says that it is read, it is not read again with everything that changes.
  const first = web().messages[0]!;
  first.text = "The photos are in.";
  touched(web(), first);
  changed();
  await message("The photos are in.");
  expect(sentTo(sent, "PUT", "/read")).toHaveLength(1);
  told = undefined;
  fireEvent.click(await screen.findByRole("button", { name: /^About/ }));
  fireEvent.click(await screen.findByRole("radio", { name: "Nothing" }));
  await waitFor(() => expect(chatNamed("prj_web")!.level).toBe("none"));
  await later(() => new Promise((done) => setTimeout(done, 50)));
  // Somebody names the reader in another message of before.
  told = 7;
  fireEvent.click(await screen.findByRole("radio", { name: "Every message" }));
  await waitFor(() => expect(sentTo(sent, "PUT", "/read")).toHaveLength(2));
});

it("says that nothing was marked as new where the server did not take it", async () => {
  serveChats("", http.put(`${ONE}/read`, () => HttpResponse.json({ detail: "the chat is closed" }, { status: 409 })));
  web().read = 9;
  showChats(WEB);
  fireEvent.keyDown(within(await message("The photos of Harbor Street")).getByRole("button", { name: "More for this message" }), { key: "Enter" });
  fireEvent.click(await screen.findByRole("menuitem", { name: "Mark as new from here" }));
  await waitFor(() => expect(said()).toMatch(/^It was not marked as new: /));
  await waitFor(async () => expect(await line()).toBeNull());
});

describe("what was said about the chat", () => {
  it("while its messages loaded is read after them", async () => {
    let give = () => {};
    const loaded = new Promise<void>((done) => { give = done; });
    serveChats("", http.get(`${ONE}/messages`, async () => {
      const c = web();
      const page = { messages: c.messages.filter((m) => !m.reply_to).map((m) => messageOf(c, m)), earlier: false, later: false, change: c.change };
      await loaded;
      return HttpResponse.json(page);
    }, { once: true }));
    showChats(WEB);
    await log();
    await waitFor(() => expect(screen.getByRole("log")).toHaveAttribute("aria-busy", "true"));
    await later(() => new Promise((done) => setTimeout(done, 20)));
    say(web(), { text: "The blue one.", files: [] }, LEE);
    changed();
    give();
    expect(await screen.findByText("The blue one.")).toBeInTheDocument();
  });

  it("is asked for again when nobody answered", async () => {
    let down = false;
    const sent = serveChats("", http.get(`${ONE}/changes`, () => (down ? HttpResponse.json({ detail: "busy" }, { status: 503 }) : undefined)));
    showChats(WEB);
    await screen.findByText(LAST);
    await waitFor(() => expect(sentTo(sent, "GET", "/changes")).toHaveLength(1));
    down = true;
    say(web(), { text: "The blue one.", files: [] }, LEE);
    vi.useFakeTimers({ shouldAdvanceTime: true });
    changed();
    await waitFor(() => expect(sentTo(sent, "GET", "/changes")).toHaveLength(2));
    await later(() => vi.advanceTimersByTimeAsync(100));
    down = false;
    await later(() => vi.advanceTimersByTimeAsync(5_000));
    await waitFor(() => expect(sentTo(sent, "GET", "/changes").length).toBeGreaterThan(2));
    expect(await screen.findByText("The blue one.")).toBeInTheDocument();
  });

  it("while a thread loaded is in it", async () => {
    let first = true;
    serveChats("", http.get(`${ONE}/messages/prj_web-m4/thread`, async () => {
      if (!first) return undefined;
      first = false;
      const c = web();
      const old = { message: messageOf(c, c.messages.find((m) => m.id === "prj_web-m4")!), replies: c.messages.filter((m) => m.reply_to === "prj_web-m4").map((m) => messageOf(c, m)) };
      say(c, { text: "All is signed.", files: [], reply_to: "prj_web-m4" }, LEE);
      itemChanged("chat:prj_web");
      await waitFor(() => expect(screen.getByRole("button", { name: /^3 replies/ })).toBeInTheDocument());
      return HttpResponse.json(old);
    }));
    showChats(WEB);
    fireEvent.click(await screen.findByRole("button", { name: /^2 replies/ }));
    expect(await within(await thread()).findByText("All is signed.")).toBeInTheDocument();
  });
});

describe("what is beside the chat", () => {
  it("is closed once, however fast the button is pressed twice", async () => {
    serveChats();
    showChats("/chat");
    fireEvent.click(await screen.findByRole("link", { name: /Northwind website/ }));
    fireEvent.click(await screen.findByRole("button", { name: /^2 replies/ }));
    const close = within(await thread()).getByRole("button", { name: "Close Thread" });
    const back = vi.spyOn(window.history, "back");
    fireEvent.click(close);
    fireEvent.click(close);
    expect(back).toHaveBeenCalledTimes(1);
    await waitFor(() => expect(screen.queryByRole("complementary", { name: "Thread" })).toBeNull());
    await later(() => new Promise((done) => setTimeout(done, 50)));
    expect(at()).toBe(WEB);
  });

  it("leaves the chat where the reader was once it is closed, and not at the message that a link named", async () => {
    serveChats();
    showChats(`${WEB}#message-prj_web-m2`);
    await waitFor(() => expect(document.getElementById("message-prj_web-m2")).toHaveFocus());
    // jsdom lays nothing out: that message is far up here.
    vi.spyOn(Element.prototype, "getBoundingClientRect").mockImplementation(function (this: Element) { return new DOMRect(0, this.id === "message-prj_web-m2" ? -900 : 0, 100, 100); });
    const moved = vi.fn();
    document.getElementById("message-prj_web-m2")!.scrollIntoView = moved;
    fireEvent.click(await screen.findByRole("button", { name: /^2 replies/ }));
    fireEvent.click(within(await thread()).getByRole("button", { name: "Close Thread" }));
    await waitFor(() => expect(at()).toBe(WEB));
    await later(() => new Promise((done) => setTimeout(done, 50)));
    expect(moved).not.toHaveBeenCalled();
  });

  it("asks before what was written there is lost", async () => {
    serveChats();
    showChats(WEB);
    fireEvent.click(await screen.findByRole("button", { name: /^2 replies/ }));
    const field = () => screen.getByRole("textbox", { name: "Write a reply" });
    await waitFor(() => expect(field()).toBeInTheDocument());
    fireEvent.change(field(), { target: { value: "half a sent" } });
    fireEvent.keyDown(field(), { key: "Escape" });
    fireEvent.keyDown(await screen.findByRole("dialog", { name: "Throw away what you wrote?" }), { key: "Escape" });
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(field()).toHaveValue("half a sent");
    fireEvent.click(within(await thread()).getByRole("button", { name: "Cancel" }));
    await act("Throw it away");
    await waitFor(() => expect(screen.queryByRole("complementary", { name: "Thread" })).toBeNull());
    fireEvent.click(screen.getByRole("button", { name: /^2 replies/ }));
    await thread();
    await waitFor(() => expect(field()).toHaveValue(""));
  });
});

describe("files", () => {
  it("in a chat between people are at most 25 MB", async () => {
    const sent = serveChats();
    showChats("/chat/cht-marcus");
    const large = new File(["x"], "film.mp4", { type: "video/mp4" });
    Object.defineProperty(large, "size", { value: (25 << 20) + 1 });
    fireEvent.change(await screen.findByLabelText("Files to attach"), { target: { files: [large] } });
    expect(await screen.findByText(/This file is larger than 25/)).toBeInTheDocument();
    expect(sentTo(sent, "POST", "/files")).toEqual([]);
  });

  it("that are not there any longer lead nowhere", async () => {
    serveChats();
    web().messages[0]!.files = [{ id: "cf-gone", name: "Harbor Street, front.jpg", type: "image/jpeg", size: 9, picture: true, href: "" }];
    showChats(WEB);
    const own = within(await message("The photos of Harbor Street"));
    expect(own.getByText("No longer available")).toBeInTheDocument();
    expect(own.queryByRole("link")).toBeNull();
    expect(own.queryByRole("img", { name: /Harbor Street/ })).toBeNull();
  });
});

it("says in About after how long messages are deleted, and nothing where they are kept", async () => {
  serveChats("kept");
  showChats(`${WEB}?about=1`);
  expect(await screen.findByText("Messages and their files are deleted after 90 days.")).toBeInTheDocument();
  endChats();
  document.body.replaceChildren();
  serveChats();
  showChats(`${WEB}?about=1`);
  await screen.findByText("Emily Watson");
  expect(screen.queryByText(/are deleted after/)).toBeNull();
});

it("deletes a message that waits, and sends it after all once that is taken back", async () => {
  let lost = true;
  const sent = serveChats("", http.post("*/chats/cht-marcus/messages", () => {
    if (lost) throw new TypeError("Failed to fetch");
  }));
  showChats("/chat/cht-marcus");
  const field = await screen.findByRole("textbox", { name: /^Message to / });
  fireEvent.change(field, { target: { value: "On Friday." } });
  fireEvent.keyDown(field, { key: "Enter", keyCode: 229 });
  expect(screen.queryByText("Waiting to be sent")).toBeNull();
  fireEvent.keyDown(field, { key: "Enter" });
  const own = await message("On Friday.");
  fireEvent.click(await within(own).findByRole("button", { name: "Delete it" }));
  await waitFor(() => expect(screen.queryByText("On Friday.")).toBeNull());
  lost = false;
  later(() => undo());
  fireEvent(window, new Event("online"));
  await waitFor(() => expect(chatNamed("cht-marcus")!.messages.slice(-1)[0]!.text).toBe("On Friday."));
  expect(new Set(sentTo(sent, "POST", "/messages").map((r) => (r.body as { key: string }).key)).size).toBe(1);
});
