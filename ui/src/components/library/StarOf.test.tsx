import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import { handlers } from "@/mocks/handlers";
import { MOCK_ME as ME } from "@/mocks/data/accessPeople";
import { ApplicationPage } from "@/pages/applications/ApplicationPage";
import { AutomationsPage } from "@/pages/automations/list/AutomationsPage";
import { AutomationPage } from "@/pages/automations/page/AutomationPage";
import { ReadPage } from "@/pages/knowledge/pages/ReadPage";
import { ProjectsPage } from "@/pages/projects/list/ProjectsPage";
import { PromptPage } from "@/pages/prompts/page/PromptPage";
import { signIn } from "@/test/applicationHarness";
import { renderAt, serve } from "@/test/serve";

beforeEach(() => signIn(ME, true));
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

type Sent = ReturnType<typeof serve>;
const opened = (sent: Sent) => sent.filter((s) => s.method === "POST" && s.path.endsWith("/recents")).map((s) => s.body);
const starred = (sent: Sent) => sent.filter((s) => s.method !== "GET" && s.path.includes("/favorites/")).map((s) => `${s.method} ${s.path.split("/favorites/")[1]}`);

it.each([
  ["prompt", "prompt-003", () => renderAt("/prompts/prompt-003", (p) => <PromptPage id="prompt-003" {...p} />)],
  ["automation", "script-002", () => renderAt("/automations/script-002", (p) => <AutomationPage id="script-002" base="/automations" {...p} />)],
  ["page", "kp-seed-2", () => renderAt("/knowledge/pages/kp-seed-2", (p) => <ReadPage id="kp-seed-2" {...p} />)],
  ["application", "stock-count", () => renderAt("/applications/app-stock", (p) => <ApplicationPage app="app-stock" tab="overview" {...p} />)],
] as const)("records that a %s was opened, and stars it beside its name", async (kind, id, draw) => {
  const sent = serve(...handlers);
  draw();
  const star = await screen.findByRole("button", { name: "Add to favorites" });
  await waitFor(() => expect(opened(sent)).toContainEqual({ kind, id }));
  fireEvent.click(star);
  expect(await screen.findByRole("button", { name: "Remove from favorites" })).toHaveAttribute("aria-pressed", "true");
  expect(starred(sent)).toEqual([`PUT ${kind}/${id}`]);
});

it("stars a row of a list, and says when it did not work", async () => {
  let refuses = false;
  const sent = serve(http.delete("*/favorites/:kind/:id", () => (refuses ? HttpResponse.json({ detail: "try later" }, { status: 503 }) : undefined)), ...handlers);
  renderAt("/projects", (p) => <ProjectsPage {...p} />);
  fireEvent.click(await screen.findByRole("button", { name: "Add Quarterly reporting to favorites" }));
  const off = await screen.findByRole("button", { name: "Remove Quarterly reporting from favorites" });
  refuses = true;
  fireEvent.click(off);
  await waitFor(() => expect(starred(sent)).toEqual(["PUT project/prj_report", "DELETE project/prj_report"]));
  expect(screen.getByRole("button", { name: "Remove Quarterly reporting from favorites" })).toBeInTheDocument();
});

it("leaves the pages of administrators without stars and without a record", async () => {
  const sent = serve(...handlers);
  renderAt("/admin/automations", (p) => <AutomationsPage {...p} />);
  await screen.findAllByRole("button", { name: /^More actions for/ });
  expect(screen.queryByRole("button", { name: /favorites$/ })).toBeNull();
  cleanup();
  renderAt("/admin/prompts/prompt-003", (p) => <PromptPage id="prompt-003" home="/admin/prompts" {...p} />);
  await screen.findByRole("heading", { level: 1, name: "Monthly report for a district" });
  expect(screen.queryByRole("button", { name: /favorites$/ })).toBeNull();
  expect(opened(sent)).toEqual([]);
});
