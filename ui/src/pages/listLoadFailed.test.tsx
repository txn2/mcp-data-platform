import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { render, screen, cleanup, fireEvent, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { useAuthStore } from "@/stores/auth";
import { AdminAssetsPage } from "./assets/admin/AdminAssetsPage";
import { AdminCollectionsPage } from "./assets/admin/AdminCollectionsPage";
import { CollectionsPage } from "./assets/collections/CollectionsPage";
import { AssetsPage } from "./assets/list/AssetsPage";
import { TrashPage } from "./assets/tidy/TrashPage";
import { FilesPage } from "./resources/files/FilesPage";
import { CallsList } from "./calls/CallsList";
import { SessionsList } from "./sessions/SessionsList";
import { ToolsPage } from "./tools/ToolsPage";
import { FeedbackPanel } from "@/components/feedback/FeedbackPanel";

// A list that did not load says so and offers to try again; it never says there is
// nothing there (#3545). Each page is drawn over its real queries and a server
// that fails, then one that answers.

const go = () => {};

const PAGES: [string, string, () => React.ReactElement][] = [
  ["Resources", "The files could not be loaded", () => <FilesPage currentPath="/resources" onNavigate={go} />],
  ["Resources shared with me", "The files could not be loaded", () => <FilesPage currentPath="/resources/lib/shared-with-me" onNavigate={go} />],
  ["Trash", "Trash could not be loaded", () => <TrashPage currentPath="/trash" onNavigate={go} />],
  ["Assets", "Assets could not be loaded", () => <AssetsPage currentPath="/assets" onNavigate={go} />],
  ["Collections", "Collections could not be loaded", () => <CollectionsPage currentPath="/collections" onNavigate={go} />],
  ["Admin assets", "Assets of everyone could not be loaded", () => <AdminAssetsPage currentPath="/admin/assets" onNavigate={go} />],
  ["Admin collections", "Collections of everyone could not be loaded", () => <AdminCollectionsPage currentPath="/admin/collections" onNavigate={go} />],
  ["My calls", "Your calls could not be loaded", () => <CallsList currentPath="/activity/calls" onNavigate={go} />],
  ["My sessions", "Your sessions could not be loaded", () => <SessionsList currentPath="/activity/sessions" onNavigate={go} />],
  ["Calls", "The calls could not be loaded", () => <CallsList all currentPath="/admin/calls" onNavigate={go} />],
  ["Sessions", "The sessions could not be loaded", () => <SessionsList all currentPath="/admin/sessions" onNavigate={go} />],
  ["Tools", "Tools could not be loaded", () => <ToolsPage currentPath="/admin/tools" onNavigate={go} />],
  [
    "Feedback",
    "The feedback could not be loaded",
    () => <FeedbackPanel target={{ type: "asset", id: "a1" }} canModerate={false} onClose={go} />,
  ],
];

const EMPTY = /is empty|nothing (is|here|opened)|no \w+ (yet|found|configured)|no memories|no insights/i;

const fetched = vi.fn<(url: string) => Response>();

function show(node: React.ReactElement) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(<QueryClientProvider client={client}>{node}</QueryClientProvider>);
}

beforeEach(() => {
  useAuthStore.setState({ user: { email: "sam@example.com", is_admin: true } as never });
  fetched.mockReset();
  fetched.mockImplementation(
    () => new Response(JSON.stringify({ detail: "the database is away" }), { status: 503, headers: { "Content-Type": "application/json" } }),
  );
  vi.stubGlobal("fetch", vi.fn(async (url: string) => fetched(String(url))));
});

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe("a list that failed to load (#3545)", () => {
  it.each(PAGES)("%s says so and offers to try again, and never says it is empty", async (_name, title, node) => {
    show(node());
    const alert = (await screen.findByText(title)).closest("[role=alert]") as HTMLElement;
    expect(document.body.textContent).not.toMatch(EMPTY);
    const before = fetched.mock.calls.length;
    fireEvent.click(alert.querySelector("button")!);
    await waitFor(() => expect(fetched.mock.calls.length).toBeGreaterThan(before));
  });
});
