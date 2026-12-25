import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import type { HttpHandler } from "msw";
import { afterEach, beforeEach, vi } from "vitest";

import { hushToast } from "@/lib/toast";
import { findAutomation, resetMockAutomations } from "@/mocks/data/automations/store";
import { forgetSources, saveSource } from "@/mocks/data/automations/code";
import { forgetVersions, historyOf, record } from "@/mocks/data/automations/versions";
import { handlers } from "@/mocks/handlers";
import { signIn } from "@/test/applicationHarness";
import { useAuthStore } from "@/stores/auth";
import { renderAt, serve, type SentRequest } from "@/test/serve";
import { AutomationRoutes } from "./AutomationRoutes";

// What the tests of the Automations pages have in common.

export const ME = "sarah.chen@example.com";

export function startWithMocks(): void {
  beforeEach(() => {
    localStorage.clear();
    signIn(ME, true);
    resetMockAutomations();
    forgetSources();
    forgetVersions();
  });
  afterEach(() => {
    cleanup();
    hushToast();
    vi.useRealTimers();
    vi.unstubAllGlobals();
  });
}

/** Reads as somebody who is no administrator, with or without the right to write automations. The mock server and the page agree on who it is. */
export function asAnalyst({ writes = true } = {}): void {
  localStorage.setItem("mock-persona", "analyst");
  signIn("lisa.chang@example.com", false);
  useAuthStore.setState((s) => ({ user: { ...s.user!, tools: writes ? ["manage_script"] : ["search"] } }));
}

/** Opens an address of the section. The handlers given first win. */
export function open(path: string, ...first: HttpHandler[]): SentRequest[] {
  const sent = serve(...first, ...handlers);
  renderAt(path, (at) => <AutomationRoutes route={at.currentPath.split(/\?|#/)[0]!} {...at} />);
  return sent;
}

/** Somebody else saves a version while the page is open. */
export function saveInBetween(id: string): void {
  const a = findAutomation(id)!;
  const source = `${historyOf(a)[0]!.source}\n# One more line.\n`;
  saveSource(a, source);
  record(a, ["code"], { source, change_summary: "It has one more line.", saved_by: "kevin.wilson@example.com" });
}

export const here = () => window.location.pathname.replace(/^\/portal/, "") + window.location.search;
export const row = async (name: string | RegExp) => (await screen.findByRole("link", { name })).closest("tr, li") as HTMLElement;
export const dialog = (name: string | RegExp) => screen.findByRole("dialog", { name });
export const tick = async (name: string | RegExp) => {
  const at = await screen.findByRole("checkbox", { name });
  await waitFor(() => { if ((at as HTMLButtonElement).disabled) throw new Error("not yet"); });
  fireEvent.click(at);
};
