import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { render, screen, cleanup, fireEvent, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { useAuthStore } from "@/stores/auth";
import { CollectionsPage } from "./collections/CollectionsPage";
import { AdminCollectionsPage } from "./collections/AdminCollectionsPage";
import { AdminAssetsPage } from "./assets/AdminAssetsPage";
import { MyAssetsPage } from "./assets/MyAssetsPage";
import { TrashPage } from "./library/TrashPage";
import { HomePage } from "./library/HomePage";
import { MyKnowledgeSection, MyMemorySection } from "./knowledge/MyKnowledgePage";
import { KnowledgeCaptureTab } from "./knowledge/capture/KnowledgeCaptureTab";
import { ChangesetsTab } from "./knowledge/capture/ChangesetsTab";
import { MyPromptsPage } from "./prompts/MyPromptsPage";
import { AdminPromptsPage } from "./prompts/AdminPromptsPage";
import { CollectionsManagerDialog } from "./prompts/CollectionsManagerDialog";
import { MyCallsPage } from "./activity/MyCallsPage";
import { MySessionsPage } from "./activity/MySessionsPage";
import { CallsPage } from "./calls/CallsPage";
import { SessionsPage } from "./sessions/SessionsPage";
import { CatalogsPanel } from "./settings/CatalogsPanel";
import { ConnectionsPanel } from "./settings/ConnectionsPanel";
import { PersonasPanel } from "./settings/PersonasPanel";
import { ToolsPage } from "./tools/ToolsPage";
import { ScriptListing } from "./scripts/ScriptListing";
import { SharedWithMe } from "./resources/browser/SharedWithMe";
import { ResourcesPage } from "./resources/ResourcesPage";
import { FeedbackPanel } from "@/components/feedback/FeedbackPanel";

// A list that did not load says so and offers to try again; it never says there is
// nothing there (#3545). Each page is drawn over its real queries and a server
// that fails, then one that answers.

const go = () => {};

const PAGES: [string, string, () => React.ReactElement][] = [
  ["Resources", "This folder could not be loaded", () => <ResourcesPage location="/resources" onNavigate={go} />],
  ["Resources shared with me", "The files shared with you could not be loaded", () => <SharedWithMe onOpen={go} />],
  ["Trash", "Trash could not be loaded", () => <TrashPage onNavigate={go} />],
  ["Assets", "Your assets could not be loaded", () => <MyAssetsPage onNavigate={go} />],
  ["Collections", "Your collections could not be loaded", () => <CollectionsPage onNavigate={go} />],
  ["Admin assets", "The assets could not be loaded", () => <AdminAssetsPage onNavigate={go} />],
  ["Admin collections", "The collections could not be loaded", () => <AdminCollectionsPage onNavigate={go} />],
  ["Home", "Recent could not be loaded", () => <HomePage onNavigate={go} />],
  ["My insights", "Your insights could not be loaded", () => <MyKnowledgeSection />],
  ["My memories", "Your memories could not be loaded", () => <MyMemorySection />],
  ["Insights", "The insights could not be loaded", () => <KnowledgeCaptureTab onNavigate={go} />],
  ["Changesets", "The changesets could not be loaded", () => <ChangesetsTab />],
  ["Prompts", "Your prompts could not be loaded", () => <MyPromptsPage onNavigate={go} />],
  ["Admin prompts", "The prompts could not be loaded", () => <AdminPromptsPage onNavigate={go} />],
  ["Prompt collections", "The collections could not be loaded", () => <CollectionsManagerDialog onClose={go} />],
  ["My calls", "Your calls could not be loaded", () => <MyCallsPage onNavigate={go} />],
  ["My sessions", "Your sessions could not be loaded", () => <MySessionsPage onNavigate={go} />],
  ["Calls", "The calls could not be loaded", () => <CallsPage onNavigate={go} />],
  ["Sessions", "The sessions could not be loaded", () => <SessionsPage onNavigate={go} />],
  ["Catalogs", "The catalogs could not be loaded", () => <CatalogsPanel />],
  ["Connections", "The connections could not be loaded", () => <ConnectionsPanel onNavigate={go} />],
  ["Personas", "The personas could not be loaded", () => <PersonasPanel />],
  ["Tools", "The tools could not be loaded", () => <ToolsPage />],
  ["Automations", "Your automations could not be loaded", () => <ScriptListing audience="owner" basePath="/scripts" onNavigate={go} />],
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

  it("shows Trash once trying again reaches the server", async () => {
    show(<TrashPage onNavigate={go} />);
    await screen.findByText("Trash could not be loaded");
    fetched.mockImplementation(() => Response.json({ items: [], total: 0, retention_days: 12 }));
    fireEvent.click(screen.getByRole("button", { name: "Try again" }));
    expect(await screen.findByText(/Trash is empty\. .* for 12 days/)).toBeInTheDocument();
  });
});
