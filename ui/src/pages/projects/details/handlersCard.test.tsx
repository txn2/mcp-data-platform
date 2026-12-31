import { screen, within } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import { afterEach, expect, it } from "vitest";

import type { ProjectHandler } from "@/api/portal/hooks/projectHandlers";
import { endProjects, serveProjects, showProjects } from "@/test/projects";

// What a project starts, on its Details (#3740).

afterEach(endProjects);

const DANA = { email: "dana@example.com", name: "Dana Lee" };
const at = "2026-12-20T09:00:00Z";
const one = (name: string, more: Partial<ProjectHandler>): ProjectHandler => ({ handler: `h-${name}`, enabled: true, events: ["state"], automation: { id: `au-${name}`, name, can_open: false }, owner: DANA, runs: 0, ...more });

async function details(handlers: ProjectHandler[]) {
  serveProjects(http.get("/api/v1/portal/projects/:id/handlers", () => HttpResponse.json({ handlers })));
  showProjects("/projects/prj_web/details");
  return screen.findByRole("region", { name: /^Automations/ });
}
const line = async (card: HTMLElement, name: string) => (await within(card).findByText(name)).closest("li")!;

it("says what each automation runs for, whose it is and how its last run went", async () => {
  const card = await details([
    one("Blocked work", { only_when: [{ what: "State", is: "Blocked" }], sub_projects: true, runs: 31, automation: { id: "au-1", name: "Blocked work", can_open: true }, last: { id: "r1", status: "succeeded", at } }),
    one("Travel costs", { events: ["entry", "comment"], runs: 1, last: { id: "r2", status: "failed", at, error: "The code stopped at line 12." } }),
    one("New", {}),
    one("Off", { enabled: false, not_run: { count: 1, at, reason: "x" } }),
  ]);
  const first = await line(card, "Blocked work");
  expect(first).toHaveTextContent("Changed state, only when State is Blocked");
  expect(first).toHaveTextContent("Owned by Dana Lee · Also in sub-projects · 31 runs");
  expect(within(first).getByRole("link", { name: "Blocked work" })).toHaveAttribute("href", expect.stringContaining("/automations/au-1?open=h-Blocked%20work"));
  const failed = await line(card, "Travel costs");
  expect(failed).toHaveTextContent(/Failed .*The code stopped at line 12\./);
  expect(within(failed).queryByRole("link")).toBeNull();
  expect(await line(card, "New")).toHaveTextContent("Has not run yet");
  const off = await line(card, "Off");
  expect(off).toHaveTextContent("Turned off");
  expect(off).not.toHaveTextContent("did not start it");
});

it("says why one stopped, and what happened that started no run", async () => {
  const card = await details([
    one("Handover", { enabled: false, stopped: "Marcus Johnson no longer leads this project. A Lead can add it again.", not_run: { count: 1, at, reason: "x" } }),
    one("Back and forth", { last: { id: "r1", status: "succeeded", at }, not_run: { count: 2, at, reason: "a chain of automations stopped after 5 steps" } }),
  ]);
  const stopped = await line(card, "Handover");
  expect(stopped).toHaveTextContent("Stopped. Marcus Johnson no longer leads this project.");
  expect(stopped).not.toHaveTextContent("Turned off");
  expect(await line(card, "Back and forth")).toHaveTextContent(/2 events did not start it, the last one .*: a chain of automations stopped after 5 steps\./);
});

it("says that nothing starts an automation, and who adds one", async () => {
  const card = await details([]);
  expect(await within(card).findByText(/^Nothing in this project starts an automation\. A Lead adds a project event on the page of an automation/)).toBeVisible();
});
