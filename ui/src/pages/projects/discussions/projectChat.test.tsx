import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeAll, beforeEach, expect, it, vi } from "vitest";

import { resetChats } from "@/mocks/data/chatStore";
import { chatHandlers } from "@/mocks/handlers/chats";
import { projectTopicHandlers } from "@/mocks/handlers/projectTopics";
import { at, endProjects, press, serveProjects, showProjects } from "@/test/projects";

// The chat of a project in its Discussions (#3602), beside the topics.

const TOPICS = "/projects/prj_web/discussions";
const LAST = "Which door do they use?";

beforeAll(() => { Element.prototype.scrollIntoView = vi.fn(); });
beforeEach(() => resetChats());
afterEach(endProjects);

const serving = () => serveProjects(...chatHandlers, ...projectTopicHandlers);
const ways = async () => within(await screen.findByRole("group", { name: "Chat or topics" }));

it("is one press from the topics, and keeps an address of its own", async () => {
  serving();
  showProjects(TOPICS);
  await screen.findByRole("list", { name: "Topics" });
  expect((await ways()).getByRole("button", { name: /Topics/ })).toHaveTextContent(/^Topics \d+$/);
  fireEvent.click((await ways()).getByRole("button", { name: /chat/i }));
  expect(at()).toBe(`${TOPICS}/chat`);
  expect(await screen.findByText(LAST)).toBeInTheDocument();
  expect(screen.queryByRole("list", { name: "Topics" })).toBeNull();
  // The page is read from its top: the box does not take the cursor.
  expect(await screen.findByRole("textbox", { name: "Message to Northwind website" })).not.toHaveFocus();
  fireEvent.click((await ways()).getByRole("button", { name: /Topics/ }));
  expect(at()).toBe(TOPICS);
});

it("opens a thread and About beside it, and does not offer the project it is in", async () => {
  serving();
  showProjects(`${TOPICS}/chat`);
  fireEvent.click(await screen.findByRole("button", { name: /^2 replies/ }));
  expect(at()).toBe(`${TOPICS}/chat?thread=prj_web-m4`);
  expect(await screen.findByText("They just called again.")).toBeInTheDocument();
  await press("About this channel");
  expect(at()).toBe(`${TOPICS}/chat?about=1`);
  const side = within(await screen.findByRole("complementary", { name: /^About/ }));
  expect(await side.findByText("Emily Watson")).toBeInTheDocument();
  expect(side.queryByText("Open the project")).toBeNull();
});

it("opens in Chat", async () => {
  serving();
  showProjects(`${TOPICS}/chat`);
  const link = await screen.findByRole("link", { name: "Open in Chat" });
  expect(link).toHaveAttribute("href", expect.stringMatching(/\/chat\/prj_web$/));
  fireEvent.click(link);
  await waitFor(() => expect(at()).toBe("/chat/prj_web"));
});
