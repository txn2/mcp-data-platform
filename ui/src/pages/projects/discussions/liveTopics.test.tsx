import { act, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeAll, expect, it, vi } from "vitest";

import { followItems, itemChanged } from "@/lib/live/items";
import { projectTopicHandlers } from "@/mocks/handlers/projectTopics";
import { endProjects, serveProjects, showProjects } from "@/test/projects";

// What the server says of a project's topics (#3601) names the project: which
// topic it was is in no event.

const ON = "project:prj_web";
const BASE = "/api/v1/portal/projects/prj_web/topics/";

let watched: string[];
let unfollow: () => void;

beforeAll(() => { Element.prototype.scrollIntoView = vi.fn(); });
afterEach(() => {
  unfollow();
  endProjects();
});

function show(address: string) {
  const sent = serveProjects(...projectTopicHandlers);
  unfollow = followItems((items) => { watched = items; });
  showProjects(address);
  // How often a part of the topics was read, by the start of its path.
  return (part: string) => sent.filter((r) => r.method === "GET" && r.path.startsWith(BASE + part)).length;
}

it("reads the list and an open topic again when something is said in the project, and stops with the page", async () => {
  const read = show("/projects/prj_web/discussions");
  const list = await screen.findByRole("list", { name: "Topics" });
  expect(watched).toContain(ON);
  const before = read("list");
  act(() => itemChanged("project:prj_other"));
  act(() => itemChanged(ON));
  await waitFor(() => expect(read("list")).toBe(before + 1));

  const link = within(list).getAllByRole("link")[0]!;
  const id = new URL((link as HTMLAnchorElement).href).pathname.split("/").pop()!;
  fireEvent.click(link);
  await waitFor(() => expect(read(id)).toBeGreaterThan(0));
  await screen.findAllByRole("article");
  expect(watched).toContain(ON);
  const once = read(id);
  act(() => itemChanged(ON));
  await waitFor(() => expect(read(id)).toBe(once + 1));

  endProjects();
  expect(watched).not.toContain(ON);
});
