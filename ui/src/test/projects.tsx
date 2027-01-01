import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { HttpResponse, type HttpHandler } from "msw";

import { hushToast, useToastState } from "@/lib/toast";
import { resetLogs } from "@/mocks/data/logStore";
import { dates } from "@/mocks/data/planStore";
import { resetProjects } from "@/mocks/data/projectStore";
import { resetWork } from "@/mocks/data/workStore";
import { attributeHandlers } from "@/mocks/handlers/attributes";
import { attributeWorkHandlers } from "@/mocks/handlers/attributeWork";
import { knowledgePageHandlers } from "@/mocks/handlers/knowledgePages";
import { logHandlers } from "@/mocks/handlers/logs";
import { peopleHandlers } from "@/mocks/handlers/people";
import { projectItemHandlers } from "@/mocks/handlers/projectItems";
import { projectListHandlers } from "@/mocks/handlers/projectLists";
import { projectPageHandlers } from "@/mocks/handlers/projectPages";
import { projectPlanHandlers } from "@/mocks/handlers/projectPlan";
import { projectSecretHandlers } from "@/mocks/handlers/projectSecrets";
import { projectTimelineHandlers } from "@/mocks/handlers/projectTimeline";
import { projectWorkHandlers } from "@/mocks/handlers/projectWork";
import { projectHandlers } from "@/mocks/handlers/projects";
import { kept, savedReportHandlers } from "@/mocks/handlers/savedReports";
import { sharedHandlers } from "@/mocks/handlers/shared";
import { threadHandlers } from "@/mocks/handlers/threads";
import { userHandlers } from "@/mocks/handlers/users";
import { ProjectRoutes } from "@/pages/projects/ProjectRoutes";
import { useAuthStore } from "@/stores/auth";
import { renderAt, serve, type SentRequest } from "./serve";

/** Answers from the mock portal's projects, and first from what a test answers itself. Signs in the lead of most of them. */
export function serveProjects(...first: HttpHandler[]): SentRequest[] {
  const email = "sarah.chen@example.com";
  useAuthStore.setState({ user: { user_id: email, email, roles: [], is_admin: false }, authMethod: "cookie", apiKey: "" });
  return serve(
    ...first, ...sharedHandlers, ...logHandlers, ...savedReportHandlers, ...projectSecretHandlers, ...projectTimelineHandlers, ...projectPlanHandlers, ...projectWorkHandlers, ...projectListHandlers, ...projectItemHandlers,
    ...projectPageHandlers, ...projectHandlers, ...attributeHandlers, ...attributeWorkHandlers, ...knowledgePageHandlers, ...threadHandlers, ...peopleHandlers, ...userHandlers,
  );
}

/** Shows an address of the projects, such as "/projects/prj_web/work". */
export const showProjects = (address: string, staleTime?: number) =>
  renderAt(address, ({ currentPath, onNavigate }) => <ProjectRoutes route={currentPath.split(/[?#]/)[0]!} location={currentPath} onNavigate={onNavigate} />, staleTime);

/** The requests that change something, as "PATCH /projects/prj_web/work/WEB-23". */
export const changes = (sent: SentRequest[]) => sent.filter((r) => r.method !== "GET" && !r.path.endsWith("/recents")).map((r) => `${r.method} ${r.path.replace("/api/v1/portal", "")}`);

export function endProjects() {
  cleanup();
  hushToast();
  resetProjects();
  resetWork();
  resetLogs();
  dates.clear();
  kept.length = 0;
}

export const button = (name: string | RegExp) => screen.findByRole("button", { name });
export const press = async (name: string | RegExp) => fireEvent.click(await button(name));
export const type = async (label: string | RegExp, value: string) => fireEvent.change(await screen.findByRole("textbox", { name: label }), { target: { value } });
export const said = () => useToastState.getState().shown?.text;
/** Presses the Undo of the message that is shown. */
export const undo = () => useToastState.getState().shown?.undo?.();
export const at = () => window.location.pathname.replace(/^\/portal(?=\/)/, "") + window.location.search;

/** Opens a menu by the name of its button, and chooses from it. */
export async function menu(name: string | RegExp, item?: string | RegExp) {
  fireEvent.keyDown(await button(name), { key: "Enter" });
  if (item) fireEvent.click(await waitFor(() => screen.queryByRole("menuitemradio", { name: item }) ?? screen.getByRole("menuitem", { name: item })));
}

/** Chooses in a field that is empty, or that holds something already. `typed` looks for it first. */
export async function pick(field: string | RegExp, choice: string | RegExp, typed?: string) {
  const box = await waitFor(() => screen.queryByRole("combobox", { name: field }) ?? screen.getAllByRole("button", { name: field }).find((b) => b.getAttribute("aria-haspopup") === "listbox")!);
  fireEvent.click(box);
  if (typed) fireEvent.change(box, { target: { value: typed } });
  fireEvent.click(await screen.findByRole("option", { name: choice }));
}

/** Presses a button in the window that is open. */
export const act = async (name: string | RegExp) => fireEvent.click(await waitFor(() => within(screen.getByRole("dialog")).getByRole("button", { name })));

/** What a change is answered with where somebody else was first. */
export const wasChanged = (by = "marcus.johnson@example.com") =>
  HttpResponse.json({ type: "urn:mcp-data-platform:problem:changed-since", title: "Changed", status: 409, detail: "Someone else changed this since you opened it.", changed_by: by, changed_at: "2026-12-24T09:00:00Z" }, { status: 409 });
