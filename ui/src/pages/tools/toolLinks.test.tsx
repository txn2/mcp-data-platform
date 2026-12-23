import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { getResponse } from "msw";
import type { ToolDetail } from "@/api/admin/types";
import { handlers } from "@/mocks/handlers";
import { mockEnrichmentRules } from "@/mocks/data/enrichment";
import { mockPersonas } from "@/mocks/data/personas";
import { AuditLogPage } from "@/pages/audit/AuditLogPage";
import { ConnectionsPanel } from "@/pages/settings/ConnectionsPanel";
import { PersonasPanel } from "@/pages/settings/PersonasPanel";
import { renderWithQuery, signIn } from "@/test/applicationHarness";
import { ActivityTab } from "./tabs/ActivityTab";
import { EnrichmentTab } from "./tabs/EnrichmentTab";
import { VisibilityTab } from "./tabs/VisibilityTab";

// #3551: each link on a tool's page is followed to the page it opens, which
// has to show that tool. The link's own href is what the page is opened at.

const asked: string[] = [];
const gateway = Object.keys(mockEnrichmentRules)[0]!;

beforeEach(() => {
  asked.length = 0;
  signIn("admin@example.com", true);
  vi.stubGlobal("fetch", vi.fn(async (input: string, init?: RequestInit) => {
    const url = new URL(input, window.location.origin);
    asked.push(url.pathname + url.search);
    return (await getResponse(handlers, new Request(url, init))) ?? new Response("{}", { status: 404 });
  }));
});

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  window.history.replaceState(null, "", "/");
});

const tool = (over: Partial<ToolDetail> = {}) =>
  ({ name: "trino_query", description: "", toolkit_kind: "trino", connection: "", personas: [], hidden_by_global_deny: false, ...over }) as unknown as ToolDetail;

/** follow opens the address the link names, as the browser would, and answers its hash. */
async function follow(link: RegExp): Promise<string> {
  const href = (await screen.findByRole("link", { name: link })).getAttribute("href")!;
  cleanup();
  window.history.replaceState(null, "", href);
  return window.location.hash.slice(1);
}

describe("the links on a tool's page (#3551)", () => {
  it("opens Events filtered to the tool", async () => {
    renderWithQuery(<ActivityTab detail={tool()} />);
    const tab = await follow(/Open audit log/);
    renderWithQuery(<AuditLogPage initialTab={tab} />);
    expect(screen.getByRole("tab", { name: "Events" })).toHaveAttribute("aria-selected", "true");
    await waitFor(() => expect(asked.some((a) => /\/audit\/events\?.*tool_name=trino_query/.test(a))).toBe(true));
    expect(asked.filter((a) => /\/audit\/events\?/.test(a)).every((a) => a.includes("tool_name=trino_query"))).toBe(true);
    expect(screen.getByRole("combobox", { name: "Filter by tool" })).toHaveTextContent("trino_query");
  });

  it("names a tool no event has yet", async () => {
    renderWithQuery(<ActivityTab detail={tool({ name: "never_called" })} />);
    renderWithQuery(<AuditLogPage initialTab={await follow(/Open audit log/)} />);
    expect(screen.getByRole("combobox", { name: "Filter by tool" })).toHaveTextContent("never_called");
  });

  it("opens the personas whose rules decide about the tool, and every one on request", async () => {
    renderWithQuery(<VisibilityTab detail={tool({ name: "trino_browse" })} />);
    await follow(/Edit persona rules/);
    renderWithQuery(<PersonasPanel />);
    expect(await screen.findByText("trino_browse")).toBeInTheDocument();
    const names = () => mockPersonas.filter((p) => screen.queryAllByText(p.name, { selector: "span.font-mono" }).length > 0).map((p) => p.name);
    // Admin and the data engineer allow it by pattern, the executive denies it
    // by name; the analyst and the store manager have no rule about it.
    await waitFor(() => expect(names()).toEqual(expect.arrayContaining(["admin", "data-engineer", "finance-executive"])));
    expect(names()).not.toContain("inventory-analyst");
    expect(names()).not.toContain("store-manager");
    fireEvent.click(screen.getByRole("button", { name: "Show all personas" }));
    expect(names()).toHaveLength(mockPersonas.length);
    expect(window.location.search).toBe("");
  });

  it("opens the connection's enrichment rules, and closing them leaves the connection open", async () => {
    renderWithQuery(<EnrichmentTab detail={tool({ name: "x", connection: gateway })} />);
    await follow(/Manage rules for this connection/);
    expect(new URLSearchParams(window.location.search).get("name")).toBe(gateway);
    renderWithQuery(<ConnectionsPanel onNavigate={vi.fn()} />);
    const heading = await screen.findByRole("heading", { name: "Enrichment rules" });
    const drawer = heading.parentElement!.parentElement!;
    expect(drawer).toHaveTextContent(`for connection ${gateway}`);
    fireEvent.click(within(drawer).getByRole("button", { name: "Close" }));
    expect(screen.queryByRole("heading", { name: "Enrichment rules" })).toBeNull();
    expect(new URLSearchParams(window.location.search).get("rules")).toBeNull();
    expect(new URLSearchParams(window.location.search).get("name")).toBe(gateway);
  });
});
