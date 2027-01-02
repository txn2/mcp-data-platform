import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeAll, describe, expect, it, vi } from "vitest";

import { endChats, sentTo, serveChats, showChats } from "@/test/chats";
import { act, at, pick, press } from "@/test/projects";

beforeAll(() => { Element.prototype.scrollIntoView = vi.fn(); });
afterEach(endChats);

const names = (part: string) => within(screen.getByRole("region", { name: part })).getAllByRole("link").map((l) => l.querySelector("bdi")!.textContent);
const search = async (words: string) => fireEvent.change(await screen.findByRole("searchbox"), { target: { value: words } });
const ready = () => screen.findByRole("link", { name: /Emily, Kevin/ });

describe("the list of channels", () => {
  it("has General, then the projects by name where they are, and under them the people", async () => {
    serveChats();
    showChats("/chat");
    await ready();
    expect(names("Channels")[0]).toBe("General");
    const all = names("Channels");
    expect(all[all.indexOf("Northwind website") + 1]).toBe("Signs and photos");
    expect(all).toContain("Supplier onboarding");
    expect(all).not.toContain("Spring sale 2025");
    expect(names("Direct messages")).toEqual(["Marcus Johnson", "Emily, Kevin", "Lisa Chang", "Olivia Brooks"]);
    expect(screen.getByRole("link", { name: /Northwind website/ })).toHaveTextContent("3 new messages");
    expect(within(screen.getByRole("link", { name: /Lisa Chang/ })).getByRole("img", { name: "No alerts" })).toBeInTheDocument();
    const before = names("Channels");
    fireEvent.click(screen.getByRole("link", { name: /Northwind website/ }));
    expect(at()).toBe("/chat/prj_web");
    await waitFor(() => expect(screen.getByRole("link", { name: /Northwind website/ })).toHaveAttribute("aria-current", "true"));
    expect(names("Channels")).toEqual(before);
  });

  it("is there again once a channel that was searched for is chosen, by a click or with Enter (#3768)", async () => {
    serveChats();
    showChats("/chat");
    await ready();
    const all = names("Channels");
    await search("supp");
    await waitFor(() => expect(names("Channels")).toEqual(["Supplier onboarding"]));
    fireEvent.click(screen.getByRole("link", { name: /Supplier onboarding/ }));
    await waitFor(() => expect(names("Channels")).toEqual(all));
    expect(screen.getByRole("searchbox")).toHaveValue("");
    await search("lisa");
    fireEvent.keyDown(screen.getByRole("searchbox"), { key: "Enter" });
    expect(at()).toBe("/chat/" + screen.getByRole("link", { name: /Lisa Chang/ }).getAttribute("href")!.split("/").pop()!);
    expect(screen.getByRole("searchbox")).toHaveValue("");
  });

  it("opens General until something is chosen", async () => {
    serveChats();
    showChats("/chat");
    await ready();
    expect(await screen.findByRole("heading", { level: 2, name: "General" })).toBeInTheDocument();
    expect(screen.getByText("Everyone is in this channel")).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "General" })).toHaveAttribute("aria-current", "true");
  });

  it("shows the first of many people, and all of them when asked", async () => {
    serveChats("many");
    showChats("/chat");
    await ready();
    expect(names("Direct messages")).toHaveLength(25);
    fireEvent.click(within(screen.getByRole("region", { name: "Direct messages" })).getByRole("button", { name: /^Show all/ }));
    expect(names("Direct messages").length).toBeGreaterThan(100);
    expect(screen.getByRole("link", { name: /Northwind website/ })).toHaveTextContent("99+");
  });

  it("says so when the reader is on no project, and why nobody can be written to alone", async () => {
    serveChats("alone");
    showChats("/chat");
    expect(await screen.findByText(/^You are not on a project yet\./)).toBeInTheDocument();
    expect(names("Channels")).toEqual(["General"]);
    endChats();
    serveChats("off");
    showChats("/chat");
    expect(await screen.findByText(/^Chats between people are turned off here\./)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "New message" })).toBeNull();
  });

  it("leads to a channel with something new that is out of sight", async () => {
    const rect = vi.spyOn(Element.prototype, "getBoundingClientRect").mockImplementation(function (this: Element) {
      const row = this.matches("[data-new]");
      return { top: row ? 900 : 0, bottom: row ? 929 : 600, height: row ? 29 : 600 } as DOMRect;
    });
    serveChats();
    showChats("/chat");
    await ready();
    fireEvent.click(await screen.findByRole("button", { name: "More new messages" }));
    expect(document.activeElement).toHaveAttribute("data-new");
    rect.mockRestore();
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
    expect(hit).toHaveTextContent("Northwind websiteLisa, ");
    expect(hit.querySelector("mark")).toHaveTextContent("called");
    fireEvent.click(hit);
    expect(window.location.pathname + window.location.search + window.location.hash).toBe("/chat/prj_web?thread=prj_web-m4#message-prj_web-m4-r2");
  });

  it("says where a message is, and who wrote it", async () => {
    serveChats();
    showChats("/chat");
    await ready();
    await search("day");
    const found = within(await screen.findByRole("region", { name: "Messages" }));
    await found.findAllByRole("link");
    expect(found.getAllByRole("link").map((l) => l.querySelector(".items-baseline")!.textContent.split(",")[0])).toEqual(["Northwind websiteLisa", "Marcus JohnsonYou", "Quarterly reportingPriya", "GeneralPriya", "Lisa ChangLisa"]);
  });

  it("finds a channel nobody wrote in yet, with the project it is in, and says when no message holds the words", async () => {
    serveChats();
    showChats("/chat");
    await ready();
    await search("supplier");
    await waitFor(() => expect(names("Channels")).toEqual(["Supplier onboarding"]));
    await search("signs");
    await waitFor(() => expect(within(screen.getByRole("region", { name: "Channels" })).getByRole("link")).toHaveTextContent("Signs and photosin Northwind website"));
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

it("names anybody in General, and says who is there without a button to add them", async () => {
  serveChats();
  showChats("/chat/general?about=1");
  const side = within(await screen.findByRole("complementary", { name: "About this channel" }));
  expect(await side.findByText(/^Everyone with an account here is in General\./)).toBeInTheDocument();
  expect(side.queryByRole("region", { name: "Work items" })).toBeNull();
  const box = screen.getByRole("textbox", { name: "Message to General" });
  fireEvent.change(box, { target: { value: "@em", selectionStart: 3, selectionEnd: 3 } });
  expect(await screen.findByRole("option", { name: /Emily Watson/ })).toBeInTheDocument();
  expect(screen.queryByRole("option", { name: /Marcus Johnson/ })).toBeNull();
});
