import { act as later, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http } from "msw";
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from "vitest";

import { forgetDrafts } from "@/lib/forgetDrafts";
import { itemChanged } from "@/lib/live/items";
import { chatNamed, say } from "@/mocks/data/chatStore";
import { LEE } from "@/mocks/data/projectStore";
import { endChats, message, sentTo, serveChats, showChats } from "@/test/chats";
import { act, at, menu, press, said, undo } from "@/test/projects";
import type { SentRequest } from "@/test/serve";

// One chat (#3602, #3603), against the chats of the mock portal: what is sent
// for each thing a person does, and what they see of it.

const WEB = "/chat/prj_web";
const LAST = "Which door do they use?";
const MENU = "More for this message";

let front = true;
beforeAll(() => { Element.prototype.scrollIntoView = vi.fn(); });
beforeEach(() => {
  front = true;
  vi.spyOn(document, "hasFocus").mockImplementation(() => front);
});
afterEach(() => {
  vi.restoreAllMocks();
  vi.useRealTimers();
  endChats();
});

const log = () => screen.findByRole("log", { name: "Messages" });
const box = () => screen.findByRole<HTMLTextAreaElement>("textbox", { name: /^Message to / });
const write = async (text: string) => fireEvent.change(await box(), { target: { value: text } });
const enter = async (more = {}) => fireEvent.keyDown(await box(), { key: "Enter", ...more });
const lastRead = (sent: SentRequest[]) => sentTo(sent, "PUT", "/read").pop()?.body;
const line = async () => within(await log()).queryByRole("separator", { name: "New" });
/** Chooses from the menu of a message. */
async function choose(text: string, item: string | RegExp) {
  fireEvent.keyDown(within(await message(text)).getByRole("button", { name: MENU }), { key: "Enter" });
  fireEvent.click(await screen.findByRole("menuitem", { name: item }));
}

/** jsdom lays nothing out: each message is 100 high here, and three of them are on the screen. */
function layOut() {
  const tall = (el: Element) => [...document.querySelectorAll("[data-message]")].indexOf(el);
  const inLog = (el: Element) => el.getAttribute("role") === "log";
  vi.spyOn(Element.prototype, "clientHeight", "get").mockImplementation(function (this: Element) { return inLog(this) ? 300 : 0; });
  vi.spyOn(Element.prototype, "scrollHeight", "get").mockImplementation(function (this: Element) { return inLog(this) ? 100 * document.querySelectorAll("[data-message]").length : 0; });
  vi.spyOn(HTMLElement.prototype, "offsetHeight", "get").mockReturnValue(100);
  vi.spyOn(Element.prototype, "getBoundingClientRect").mockImplementation(function (this: Element) {
    const row = tall(this);
    return new DOMRect(0, row < 0 ? 0 : row * 100 - screen.getByRole("log").scrollTop, 100, 100);
  });
}

describe("reading", () => {
  it("shows the messages by day, with the line above what is new, which stays once it is read", async () => {
    // The messages are so many minutes old: early in a day the first of them are of the day before yesterday.
    vi.useFakeTimers({ toFake: ["Date"], now: new Date().setHours(18, 0, 0, 0) });
    const sent = serveChats();
    showChats(WEB);
    await screen.findByText(LAST);
    expect(within(await log()).getAllByRole("separator").map((r) => r.getAttribute("aria-label"))).toEqual(["Yesterday", "Today", "New"]);
    expect((await line())!.nextElementSibling).toHaveTextContent("Is somebody at Old Mill tomorrow");
    await waitFor(() => expect(sentTo(sent, "PUT", "/read").map((r) => r.body)).toEqual([{ seq: 9 }]));
    const row = screen.getByRole("link", { name: /Northwind website/ });
    await waitFor(() => expect(row).not.toHaveTextContent("new message"));
    expect(await line()).toBeInTheDocument();
  });

  it("is not read while nobody looks at the tab, and is once somebody does", async () => {
    front = false;
    const sent = serveChats();
    showChats(WEB);
    await screen.findByText(LAST);
    await later(async () => {});
    expect(sentTo(sent, "PUT", "/read")).toEqual([]);
    front = true;
    fireEvent(window, new Event("focus"));
    await waitFor(() => expect(sentTo(sent, "PUT", "/read")).toHaveLength(1));
  });

  it("is not read when its end was on the screen for less than a moment", async () => {
    layOut();
    const sent = serveChats();
    showChats(WEB);
    await screen.findByText(LAST);
    const scrollTo = async (y: number) => { (await log()).scrollTop = y; fireEvent.scroll(await log()); };
    await scrollTo(10_000);
    await scrollTo(0);
    await later(() => new Promise((done) => setTimeout(done, 900)));
    expect(sentTo(sent, "PUT", "/read")).toEqual([]);
    await scrollTo(10_000);
    await waitFor(() => expect(sentTo(sent, "PUT", "/read")).toHaveLength(1));
  });

  it("marks as new from a message on, does not read it again by itself, and takes that back", async () => {
    const sent = serveChats();
    showChats(WEB);
    await waitFor(() => expect(sentTo(sent, "PUT", "/read")).toHaveLength(1));
    await choose("They look great. With these we can finish", "Mark as new from here");
    await waitFor(() => expect(sentTo(sent, "PUT", "/read").map((r) => r.body)).toEqual([{ seq: 9 }, { seq: 1 }]));
    // Their own message is not new to them: the line is above the next one.
    expect((await line())!.nextElementSibling).toHaveTextContent("Bookings, week 49.");
    expect(said()).toBe("Marked as new from here");
    later(() => undo());
    await waitFor(() => expect(lastRead(sent)).toEqual({ seq: 9 }));
  });

  it("gets earlier messages when asked, and the part around a message that a link names", async () => {
    const sent = serveChats("many");
    showChats(WEB);
    await press("Show earlier messages");
    await waitFor(() => expect(sentTo(sent, "GET", "/messages").some((r) => /before=\d+/.test(r.path))).toBe(true));
    endChats();
    const again = serveChats("many");
    showChats(`${WEB}#message-prj_web-m10`);
    await waitFor(() => expect(document.getElementById("message-prj_web-m10")).toHaveFocus());
    expect(sentTo(again, "GET", "/messages")[0]!.path).toContain("around=prj_web-m10");
    expect(screen.queryByText(LAST)).toBeNull();
    // What is new is not read from a part that does not reach the end.
    expect(sentTo(again, "PUT", "/read")).toEqual([]);
    await press("Go to the newest");
    expect(await screen.findByText(LAST)).toBeInTheDocument();
  });

  it("shows what others write, change and delete while it is open, and reads out what they wrote", async () => {
    const sent = serveChats();
    showChats(WEB);
    await screen.findByText(LAST);
    const c = chatNamed("prj_web")!;
    const said = say(c, { text: "The **blue** one.", files: [] }, LEE);
    later(() => itemChanged("chat:prj_web"));
    expect(await screen.findByText("blue")).toBeInTheDocument();
    expect(sentTo(sent, "GET", "/changes").pop()!.path).toContain("since=");
    expect(screen.getByText("Lisa Chang: The blue one.")).toHaveAttribute("role", "status");
    await waitFor(() => expect(lastRead(sent)).toEqual({ seq: 10 }));
    // Once it is deleted, its text is neither shown nor read out.
    Object.assign(said, { text: "", deleted: { at: new Date().toISOString(), by: { email: LEE, name: "Lisa Chang" } }, change: ++c.change });
    later(() => itemChanged("chat:prj_web"));
    await waitFor(() => expect(screen.queryByText("blue")).toBeNull());
    expect(screen.queryByText("Lisa Chang: The blue one.")).toBeNull();
  });

  it("leads to what is new further down, and says nothing of what was read there", async () => {
    layOut();
    const sent = serveChats();
    showChats(WEB);
    await screen.findByText(LAST);
    await waitFor(() => expect(sentTo(sent, "PUT", "/read")).toHaveLength(1));
    const up = async () => { (await log()).scrollTop = 0; fireEvent.scroll(await log()); };
    await up();
    await later(async () => {});
    expect(screen.queryByRole("button", { name: /new message/ })).toBeNull();
    say(chatNamed("prj_web")!, { text: "The blue one.", files: [] }, LEE);
    later(() => itemChanged("chat:prj_web"));
    await press("1 new message");
    await waitFor(() => expect(lastRead(sent)).toEqual({ seq: 10 }));
    expect(screen.queryByRole("button", { name: /new message/ })).toBeNull();
  });

  it("says that there is no such chat, and that one could not be read", async () => {
    serveChats();
    showChats("/chat/nothing-here");
    expect(await screen.findByText("Chat not found")).toBeInTheDocument();
    endChats();
    serveChats("failed");
    showChats(WEB);
    expect(await screen.findByText("The messages could not be loaded", {}, { timeout: 4_000 })).toBeInTheDocument();
    expect(await box()).toBeInTheDocument();
  });
});

describe("writing", () => {
  it("sends with Enter and not with Shift and Enter, shows the message at once, and has it once", async () => {
    const sent = serveChats();
    showChats(WEB);
    await screen.findByText(LAST);
    await write("The one on Mill Street.");
    await enter({ shiftKey: true });
    expect(sentTo(sent, "POST", "/messages")).toEqual([]);
    await enter();
    expect(await screen.findByText("The one on Mill Street.")).toBeInTheDocument();
    expect(await box()).toHaveValue("");
    await waitFor(() => expect(sentTo(sent, "POST", "/messages")).toHaveLength(1));
    expect(sentTo(sent, "POST", "/messages")[0]!.body).toEqual({ text: "The one on Mill Street.", key: expect.any(String) as string });
    later(() => itemChanged("chat:prj_web"));
    await waitFor(() => expect(sentTo(sent, "GET", "/changes").length).toBeGreaterThan(0));
    expect(screen.getAllByText("The one on Mill Street.").filter((e) => e.closest("article"))).toHaveLength(1);
    expect(await box()).toHaveFocus();
  });

  it("does not send while a name is composed, or nothing but spaces", async () => {
    const sent = serveChats();
    showChats(WEB);
    await write("   ");
    await enter();
    await write("東京");
    await enter({ isComposing: true });
    expect(sentTo(sent, "POST", "/messages")).toEqual([]);
  });

  it("waits without an answer, and the message that did arrive is there once", async () => {
    let lost = true;
    const sent = serveChats("", http.post("*/chats/prj_web/messages", async ({ request }) => {
      if (!lost) return undefined;
      const { text, key } = (await request.clone().json()) as { text: string; key: string };
      // The server took it, and its answer did not get here.
      say(chatNamed("prj_web")!, { text, key, files: [] });
      throw new TypeError("Failed to fetch");
    }));
    showChats(WEB);
    await write("The one on Mill Street.");
    await enter();
    expect(await screen.findByText("Waiting to be sent")).toBeInTheDocument();
    lost = false;
    fireEvent(window, new Event("online"));
    await waitFor(() => expect(screen.queryByText("Waiting to be sent")).toBeNull());
    const [first, second] = sentTo(sent, "POST", "/messages").map((r) => (r.body as { key: string }).key);
    expect(second).toBe(first);
    expect(chatNamed("prj_web")!.messages.filter((m) => m.text === "The one on Mill Street.")).toHaveLength(1);
    expect(screen.getAllByText("The one on Mill Street.").filter((e) => e.closest("article"))).toHaveLength(1);
  });

  it("says why a message was not taken, and sends it again or deletes it", async () => {
    const sent = serveChats("refused");
    showChats(WEB);
    await write("The one on Mill Street.");
    await enter();
    const own = await message("The one on Mill Street.");
    expect(await within(own).findByRole("alert")).toHaveTextContent("Not sent: A file of this message is no longer there.");
    fireEvent.click(within(own).getByRole("button", { name: "Send again" }));
    await waitFor(() => expect(sentTo(sent, "POST", "/messages")).toHaveLength(2));
    fireEvent.click(await within(own).findByRole("button", { name: "Delete it" }));
    await waitFor(() => expect(screen.queryByText("The one on Mill Street.")).toBeNull());
    later(() => undo());
    expect(await screen.findByText("The one on Mill Street.")).toBeInTheDocument();
  });

  it("keeps what is not sent for each chat, shows it in the list, and has nothing of it after signing out", async () => {
    serveChats();
    showChats(WEB);
    await write("half a sent");
    fireEvent.click(screen.getByRole("link", { name: /Marcus Johnson/ }));
    await screen.findByText("Thank you for the numbers yesterday.");
    expect(await box()).toHaveValue("");
    expect(screen.getByRole("link", { name: /Northwind website/ })).toContainElement(screen.getByRole("img", { name: "Not sent yet" }));
    fireEvent.click(screen.getByRole("link", { name: /Northwind website/ }));
    await waitFor(async () => expect(await box()).toHaveValue("half a sent"));
    const kept = () => Array.from({ length: localStorage.length }, (_, i) => localStorage.getItem(localStorage.key(i)!)).join();
    expect(kept()).toContain("half a sent");
    later(() => forgetDrafts());
    expect(kept()).not.toContain("half a sent");
  });

  it("quotes a message in the box", async () => {
    serveChats();
    showChats(WEB);
    await write("Look:");
    await choose(LAST, "Quote");
    await waitFor(async () => expect((await box()).value).toBe(`Look:\n\n> ${LAST}\n\n`));
  });
});

describe("a message", () => {
  it("is changed from its menu or with the arrow up, and the cursor comes back to it", async () => {
    const sent = serveChats();
    showChats(WEB);
    await screen.findByText(LAST);
    fireEvent.keyDown(await box(), { key: "ArrowUp" });
    const field: HTMLTextAreaElement = await screen.findByRole("textbox", { name: "Change the message" });
    expect([field.selectionStart, field.value.length > 0]).toEqual([field.value.length, true]);
    expect(field).toHaveValue("They look great. With these we can finish WEB-26.");
    expect(field).toHaveFocus();
    fireEvent.keyDown(field, { key: "Escape" });
    await waitFor(() => expect(screen.queryByRole("textbox", { name: "Change the message" })).toBeNull());
    await waitFor(() => expect(document.getElementById("message-prj_web-m2")).toHaveFocus());

    await choose("They look great. With these we can finish", "Change");
    fireEvent.change(await screen.findByRole("textbox", { name: "Change the message" }), { target: { value: "They are good." } });
    fireEvent.keyDown(screen.getByRole("textbox", { name: "Change the message" }), { key: "Enter" });
    await waitFor(() => expect(sentTo(sent, "PATCH", "/messages/prj_web-m2").map((r) => r.body)).toEqual([{ text: "They are good." }]));
    expect(within(await message("They are good.")).getByText("edited")).toBeInTheDocument();
  });

  it("is deleted after a question", async () => {
    const sent = serveChats();
    showChats(WEB);
    await choose("They look great. With these we can finish", "Delete…");
    expect(sentTo(sent, "DELETE", "/messages/prj_web-m2")).toEqual([]);
    await act("Delete it");
    expect(await screen.findByText("This message was deleted.")).toBeInTheDocument();
    expect(sentTo(sent, "DELETE", "/messages/prj_web-m2")).toHaveLength(1);
  });

  it("of somebody else is not changed, and not deleted in a chat between people", async () => {
    serveChats();
    showChats("/chat/cht-marcus");
    fireEvent.keyDown(within(await message("When are you getting")).getByRole("button", { name: MENU }), { key: "Enter" });
    expect((await screen.findAllByRole("menuitem")).map((i) => i.textContent)).toEqual(["Quote", "Copy link", "Copy text", "Mark as new from here"]);
  });

  it("takes a reaction, and gives it back", async () => {
    const sent = serveChats();
    showChats(WEB);
    const own = await message("I am. I have the keys.");
    fireEvent.click(await within(own).findByRole("button", { name: "Thanks, 1" }));
    const given = await within(own).findByRole("button", { name: "Thanks, 2" });
    expect(given).toHaveAttribute("aria-pressed", "true");
    fireEvent.click(given);
    expect(await within(own).findByRole("button", { name: "Thanks, 1" })).toHaveAttribute("aria-pressed", "false");
    expect(sentTo(sent, "PUT", "/reaction").map((r) => r.body)).toEqual([{ reaction: "thanks", on: true }, { reaction: "thanks", on: false }]);
  });

  it("is where Tab stops, one at a time, and the arrows go from one to the next", async () => {
    serveChats();
    showChats(WEB);
    const last = await message(LAST);
    const stops = async () => within(await log()).getAllByRole("article").filter((a) => a.tabIndex === 0);
    expect(await stops()).toEqual([last]);
    last.focus();
    fireEvent.keyDown(last, { key: "ArrowUp" });
    const before = await message("I am. I have the keys.");
    expect(before).toHaveFocus();
    expect(await stops()).toEqual([before]);
    fireEvent.keyDown(before, { key: "Home" });
    expect(await message("The photos of Harbor Street")).toHaveFocus();
  });

  it("becomes a topic, with its first sentence as the title and the whole of it as a quote", async () => {
    serveChats();
    showChats(WEB);
    await choose("Is somebody at Old Mill tomorrow at 7:30? The photographer comes with the lights.", /^Make a topic of it/);
    const sheet = within(await screen.findByRole("dialog"));
    expect(sheet.getByRole("textbox", { name: /^Title/ })).toHaveValue("Is somebody at Old Mill tomorrow at 7:30?");
    expect(sheet.getByRole("textbox", { name: "Message" })).toHaveValue("> Is somebody at Old Mill tomorrow at 7:30? The photographer comes with the lights.");
    await act("Post topic");
    await waitFor(() => expect(at()).toMatch(/^\/projects\/prj_web\/discussions\/.+/));
  });
});

describe("a thread", () => {
  it("opens beside the chat, takes a reply, and the cursor goes back to what opened it", async () => {
    const sent = serveChats();
    showChats(WEB);
    const opener = await screen.findByRole("button", { name: /^2 replies/ });
    opener.focus();
    fireEvent.click(opener);
    const side = within(await screen.findByRole("complementary", { name: "Thread" }));
    expect(await side.findByText("They just called again.")).toBeInTheDocument();
    expect(at()).toBe(`${WEB}?thread=prj_web-m4`);
    const field = side.getByRole("textbox", { name: "Write a reply" });
    expect(field).toHaveFocus();
    // What it is about is only to be read there.
    expect(side.getAllByRole("button", { name: MENU })).toHaveLength(2);
    fireEvent.change(field, { target: { value: "Done." } });
    fireEvent.keyDown(field, { key: "Enter" });
    expect(await side.findByText("Done.")).toBeInTheDocument();
    await waitFor(() => expect(sentTo(sent, "POST", "/messages")[0]?.body).toMatchObject({ text: "Done.", reply_to: "prj_web-m4" }));
    expect(await side.findByText("3 replies")).toBeInTheDocument();
    fireEvent.click(side.getByRole("button", { name: "Close Thread" }));
    await waitFor(() => expect(at()).toBe(WEB));
    await waitFor(() => expect(screen.getByRole("button", { name: /^3 replies/ })).toHaveFocus());
    // Closing went a step back: the next Back leaves the chat, and Forward opens the thread again.
    window.history.forward();
    await waitFor(() => expect(at()).toBe(`${WEB}?thread=prj_web-m4`));
  });

  it("closes with Escape, also one that a link opened", async () => {
    serveChats();
    showChats(`${WEB}?thread=prj_web-m4#message-prj_web-m4-r2`);
    const side = await screen.findByRole("complementary", { name: "Thread" });
    await within(side).findByText("They just called again.");
    fireEvent.keyDown(side, { key: "Escape" });
    await waitFor(() => expect(screen.queryByRole("complementary", { name: "Thread" })).toBeNull());
    await waitFor(() => expect(document.getElementById("message-prj_web-m4")).toHaveFocus());
  });
});

describe("about a chat", () => {
  it("chooses what the reader is alerted about, and shows people, work items and files", async () => {
    const sent = serveChats();
    showChats(`${WEB}?about=1`);
    const side = within(await screen.findByRole("complementary", { name: /^About/ }));
    expect(await side.findByText("Emily Watson")).toBeInTheDocument();
    expect(side.getByRole("link", { name: "WEB-26" })).toHaveAttribute("href", expect.stringContaining("/projects/prj_web/work/WEB-26"));
    expect(side.getByRole("radio", { name: "Only when I am named" })).toBeChecked();
    fireEvent.click(side.getByRole("radio", { name: "Nothing" }));
    await waitFor(() => expect(sentTo(sent, "PUT", "/level").map((r) => r.body)).toEqual([{ level: "none" }]));
    await waitFor(() => expect(side.getByRole("radio", { name: "Nothing" })).toBeChecked());
  });
});

describe("where nobody can write", () => {
  it.each([
    ["an archived project", "archived", WEB, LAST, "This project is archived. Its channel can be read, and nobody can write in it."],
    ["somebody who left", "", "/chat/cht-olivia", "All my notes are in Resources.", "Olivia Brooks no longer has an account. You can still read this chat."],
  ])("%s has no box, and says so", async (_, state, address, text, why) => {
    serveChats(state);
    showChats(address);
    await screen.findAllByText(text);
    expect(await screen.findByText(why)).toBeInTheDocument();
    expect(screen.queryByRole("textbox", { name: /^Message to/ })).toBeNull();
    expect(screen.queryByRole("button", { name: "Reply in a thread" })).toBeNull();
  });
});

it("says who is writing, and tells that the reader is, at most every few seconds", async () => {
  serveChats("writing");
  showChats(WEB);
  expect(await screen.findByText("Marcus and Lisa are writing…")).toHaveAttribute("role", "status");
  endChats();
  const again = serveChats();
  showChats("/chat/cht-lisa");
  await write("a");
  await write("ab");
  await write("abc");
  await waitFor(() => expect(sentTo(again, "POST", "/writing")).toHaveLength(1));
});

it("is one column on a phone: the list, or a chat with the way back to it, where Enter makes a line", async () => {
  vi.stubGlobal("innerWidth", 390);
  const sent = serveChats();
  showChats("/chat");
  fireEvent.click(await screen.findByRole("link", { name: /Northwind website/ }));
  await screen.findByText(LAST);
  expect(screen.queryByRole("navigation", { name: "Chats" })).toBeNull();
  await write("The one on Mill Street.");
  await enter();
  expect(sentTo(sent, "POST", "/messages")).toEqual([]);
  await press("Send");
  await waitFor(() => expect(sentTo(sent, "POST", "/messages")).toHaveLength(1));
  await menu(MENU, "Reply in a thread").catch(() => undefined);
  await press("Back to all channels");
  expect(await screen.findByRole("navigation", { name: "Chats" })).toBeInTheDocument();
  vi.stubGlobal("innerWidth", 1024);
});
