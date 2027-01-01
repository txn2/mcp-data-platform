import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeAll, describe, expect, it, vi } from "vitest";

import { endChats, sentTo, serveChats, showChats } from "@/test/chats";
import { act, at, pick, press } from "@/test/projects";

beforeAll(() => { Element.prototype.scrollIntoView = vi.fn(); });
afterEach(endChats);

const names = (part: string) => within(screen.getByRole("region", { name: part })).getAllByRole("link").map((l) => l.querySelector("bdi")!.textContent);
const search = async (words: string) => fireEvent.change(await screen.findByRole("searchbox"), { target: { value: words } });
const ready = () => screen.findByText("Kevin: Lunch at 12:30?");

describe("the list of chats", () => {
  it("has what is new on top, with how much, and the rest as projects and people", async () => {
    serveChats();
    showChats("/chat");
    await ready();
    expect(names("New")).toEqual(["Marcus Johnson", "Northwind website"]);
    expect(names("Projects")).toEqual(["Quarterly reporting"]);
    expect(names("People")).toEqual(["Emily, Kevin", "Lisa Chang", "Olivia Brooks"]);
    expect(screen.getByRole("link", { name: /Northwind website/ })).toHaveTextContent("3 new messages");
    expect(within(screen.getByRole("link", { name: /Lisa Chang/ })).getByRole("img", { name: "No alerts" })).toBeInTheDocument();
    fireEvent.click(screen.getByRole("link", { name: /Emily, Kevin/ }));
    expect(at()).toBe("/chat/cht-lunch");
    await waitFor(() => expect(screen.getByRole("link", { name: /Emily, Kevin/ })).toHaveAttribute("aria-current", "true"));
  });

  it("shows the first ones of many, and all of them when asked", async () => {
    serveChats("many");
    showChats("/chat");
    await ready();
    expect(names("People")).toHaveLength(25);
    fireEvent.click(within(screen.getByRole("region", { name: "People" })).getByRole("button", { name: /^Show all/ }));
    expect(names("People").length).toBeGreaterThan(100);
    expect(screen.getByRole("link", { name: /Northwind website/ })).toHaveTextContent("99+");
  });

  it("says so when there is none, and why nobody can be written to alone", async () => {
    serveChats("empty");
    showChats("/chat");
    expect(await screen.findByText("No chats yet")).toBeInTheDocument();
    expect(screen.queryByText("Choose a chat")).toBeNull();
    // The chat of a project nobody wrote in yet is found by the project's name.
    await search("website");
    fireEvent.click(await within(await screen.findByRole("region", { name: "Projects" })).findByRole("link", { name: /website/i }));
    expect(at()).toBe("/chat/prj_web");
    endChats();
    serveChats("off");
    showChats("/chat");
    expect(await screen.findByText(/^Chats between people are turned off here\./)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "New message" })).toBeNull();
  });

  it("is asked for again when it could not be read", async () => {
    serveChats("list-failed");
    showChats("/chat");
    expect(await screen.findByText("Your chats could not be loaded")).toBeInTheDocument();
    localStorage.setItem("mock-chats", "");
    await press("Try again");
    expect(await ready()).toBeInTheDocument();
  });
});

describe("finding", () => {
  it("finds a message with the words around it, and opens it", async () => {
    serveChats();
    showChats("/chat");
    await ready();
    await search("called");
    const hit = await within(await screen.findByRole("region", { name: "Messages" })).findByRole("link");
    expect(hit).toHaveTextContent("Lisa Chang in Northwind website");
    expect(hit.querySelector("mark")).toHaveTextContent("called");
    fireEvent.click(hit);
    expect(window.location.pathname + window.location.search + window.location.hash).toBe("/chat/prj_web?thread=prj_web-m4#message-prj_web-m4-r2");
  });

  it("says where a message is, and to whom it went in a chat with one person", async () => {
    serveChats();
    showChats("/chat");
    await ready();
    await search("day");
    const found = within(await screen.findByRole("region", { name: "Messages" }));
    await found.findAllByRole("link");
    expect(found.getAllByRole("link").map((l) => l.querySelector(".truncate")!.textContent.trim())).toEqual(["Lisa Chang in Northwind website", "Sarah Chen to Marcus Johnson", "Priya Patel in Quarterly reporting", "Lisa Chang"]);
  });

  it("finds a project nobody wrote in yet, and says when no message holds the words", async () => {
    serveChats();
    showChats("/chat");
    await ready();
    await search("supplier");
    expect(await screen.findByRole("link", { name: /Supplier onboarding/ })).toHaveTextContent("No messages yet");
    await search("elevator");
    expect(await screen.findByText("No message holds “elevator”.")).toBeInTheDocument();
    fireEvent.keyDown(screen.getByRole("searchbox"), { key: "Escape" });
    expect(await ready()).toBeInTheDocument();
    expect(screen.getByRole("searchbox")).toHaveValue("");
  });

  it("offers to write to somebody without a chat, and not to those who have one", async () => {
    const sent = serveChats();
    showChats("/chat");
    await ready();
    await search("da");
    const people = within(await screen.findByRole("region", { name: "Write to" }));
    fireEvent.click(people.getByRole("button", { name: /David Park/ }));
    await waitFor(() => expect(sentTo(sent, "POST", "/chats").map((r) => r.body)).toEqual([{ people: ["david.park@example.com"] }]));
    await waitFor(() => expect(at()).toMatch(/^\/chat\/cht-david/));
    expect(await screen.findByText("Nobody wrote here yet.", { exact: false })).toBeInTheDocument();
  });
});

describe("a new message", () => {
  it("asks who it is for, and opens the chat with them", async () => {
    const sent = serveChats();
    showChats("/chat");
    await ready();
    fireEvent.click(screen.getAllByRole("button", { name: "New message" })[0]!);
    await act("Write a message");
    expect(await screen.findByText("Choose who to write to.")).toBeInTheDocument();
    await pick(/^To/, /^Marcus Johnson/, "marcus");
    await act("Write a message");
    await waitFor(() => expect(sentTo(sent, "POST", "/chats").map((r) => r.body)).toEqual([{ people: ["marcus.johnson@example.com"] }]));
    await waitFor(() => expect(at()).toBe("/chat/cht-marcus"));
  });

  it("starts with the person that a link names, and does not offer the reader to themselves", async () => {
    serveChats();
    showChats("/chat?new=lisa.chang%40example.com");
    const sheet = within(await screen.findByRole("dialog"));
    expect(await sheet.findByText("Lisa Chang")).toBeInTheDocument();
    fireEvent.change(sheet.getByRole("combobox", { name: /^To/ }), { target: { value: "sarah" } });
    await waitFor(() => expect(screen.queryByRole("option", { name: /Sarah Chen/ })).toBeNull());
    await act("Cancel");
    expect(at()).toBe("/chat");
  });
});
