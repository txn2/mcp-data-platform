import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import type { HttpHandler } from "msw";

import { hushToast, useToastState } from "@/lib/toast";
import { resetAppData } from "@/mocks/data/appData";
import { resetMockApps } from "@/mocks/data/apps";
import { mockPace } from "@/mocks/handlers/appJobs";
import { peopleHandlers } from "@/mocks/handlers/people";
import { sharedHandlers } from "@/mocks/handlers/shared";
import { serveApplications, signIn } from "@/test/applicationHarness";
import { renderAt } from "@/test/serve";
import { ApplicationRoutes } from "./ApplicationRoutes";

// The pages of applications as the portal shows them, over the mock portal's
// own handlers. Work is done at the first look, so that no test waits for it.

export const OWNER = "sarah.chen@example.com";

export function begin(email = OWNER, admin = true) {
  signIn(email, admin);
  localStorage.setItem("mock-persona", admin ? "admin" : "analyst");
  resetMockApps();
  resetAppData();
  mockPace.looks = 0;
}

export function end() {
  cleanup();
  hushToast();
  mockPace.looks = 2;
  localStorage.removeItem("mock-persona");
}

/** Opens an address, such as "/applications/app-shop/releases". */
export function open(address: string, ...first: HttpHandler[]) {
  const sent = serveApplications(...first, ...peopleHandlers, ...sharedHandlers);
  renderAt(address, ({ currentPath, onNavigate }) => <ApplicationRoutes route={currentPath.replace(/[?#].*$/, "")} currentPath={currentPath} onNavigate={onNavigate} />);
  return sent;
}

export const button = (name: string | RegExp) => screen.findByRole("button", { name });
export const press = async (name: string | RegExp) => fireEvent.click(await button(name));
export const type = (label: string | RegExp, value: string) => fireEvent.change(screen.getByLabelText(label), { target: { value } });
export const said = () => useToastState.getState().shown?.text;
export const at = () => window.location.pathname.replace(/^\/portal(?=\/)/, "") + window.location.search;

/** Opens a menu by the name of its button, and chooses from it. */
export async function menu(name: string | RegExp, item?: string | RegExp) {
  fireEvent.keyDown(await button(name), { key: "Enter" });
  if (item) fireEvent.click(await screen.findByRole("menuitem", { name: item }));
}

/** Chooses in a field that is empty, or that holds something already. */
export async function pick(field: string | RegExp, choice: string | RegExp) {
  const box = await waitFor(() => screen.queryByRole("combobox", { name: field }) ?? screen.getAllByRole("button", { name: field }).find((b) => b.getAttribute("aria-haspopup") === "listbox")!);
  fireEvent.click(box);
  fireEvent.click(await screen.findByRole("option", { name: choice }));
}

/** Presses a button in the window that is open, which may still be loading what it asks about. */
export const act = async (name: string | RegExp) => fireEvent.click(await waitFor(() => within(screen.getByRole("dialog")).getByRole("button", { name }), { timeout: 4000 }));
