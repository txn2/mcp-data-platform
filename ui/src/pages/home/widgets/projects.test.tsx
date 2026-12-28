import { cleanup, screen } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import { ME, resetProjects } from "@/mocks/data/projectStore";
import { signIn } from "@/test/applicationHarness";
import { projects } from "./projects";
import { asked, show } from "./testSections";

beforeEach(() => {
  signIn(ME, true);
  resetProjects();
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

const names = async () => (await screen.findAllByRole("link")).map((a) => a.querySelector("bdi")!.textContent);
const row = (name: string) => screen.findByRole("link", { name: new RegExp(`^${name}`) });

it("lists the projects a person is on, the one they opened last first", async () => {
  const sent = show("projects", projects);
  expect((await names()).slice(0, 2)).toEqual(["Quarterly reporting", "Northwind website"]);
  expect(asked(sent, "/projects/list")).toEqual(["f.status=active&f.role=lead&f.role=member&f.role=viewer&sort=-opened&per_page=5"]);
  const website = await row("Northwind website");
  expect(website).toHaveTextContent(/In Northwind · You lead it · changed/);
  expect(website).toHaveTextContent(/\d+ open/);
  expect(website).toHaveAttribute("href", expect.stringMatching(/\/projects\/prj_web$/));
});

it("says in red how much is late, and nothing of it where the numbers are off", async () => {
  const page = { items: [{ id: "p1", name: "Harbor Street", role: "member", open: 14, late: 1, updated_at: new Date().toISOString() }, { id: "p2", name: "Old Mill", role: "", open: 0, late: 0, updated_at: new Date().toISOString() }], total: 2 };
  const answer = http.get("*/projects/list", () => HttpResponse.json(page));
  show("projects", projects, {}, answer);
  expect(await screen.findByText("1 late")).toHaveClass("text-destructive");
  expect(await row("Harbor Street")).toHaveTextContent("Member · changed");
  expect(await row("Old Mill")).toHaveTextContent(/Old Millchanged .*0 open$/);
  cleanup();
  show("projects", projects, { counts: false }, answer);
  expect(await row("Harbor Street")).not.toHaveTextContent(/open|late/);
});

it("asks for what each setting says", async () => {
  const sent = show("projects", projects, { show: "lead", sort: "late", n: 3 });
  await names();
  cleanup();
  const all = show("projects", projects, { show: "all", sort: "name", n: 20 });
  await names();
  expect(asked(sent, "/projects/list")).toEqual(["f.status=active&f.role=lead&sort=-late&per_page=3"]);
  expect(asked(all, "/projects/list")).toEqual(["f.status=active&sort=name&per_page=20"]);
});

it("says what belongs in it while it is empty", async () => {
  const none = http.get("*/projects/list", () => HttpResponse.json({ items: [], total: 0 }));
  show("projects", projects, {}, none);
  expect(await screen.findByText("You are not on a project yet.")).toBeInTheDocument();
  cleanup();
  show("projects", projects, { show: "lead" }, none);
  expect(await screen.findByText("You do not lead a project.")).toBeInTheDocument();
});
