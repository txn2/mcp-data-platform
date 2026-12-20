import { Suspense, type ReactElement } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { getResponse } from "msw";
import { handlers } from "@/mocks/handlers";
import { mockAssets } from "@/mocks/data/assets";
import { renderWithQuery, signIn, type SentRequest } from "@/test/applicationHarness";
import type { EffectiveConnection } from "@/api/admin/types";
import type { AttributeKind } from "@/api/portal/hooks/attributes";
import type { Resource } from "@/api/resources/types";
import { AssetMetadataSidebar } from "@/components/assetviewer/AssetMetadataSidebar";
import { ApplicationDetailPage } from "@/pages/applications/ApplicationDetailPage";
import { ApplicationsPage } from "@/pages/applications/ApplicationsPage";
import { MyAssetsPage } from "@/pages/assets/MyAssetsPage";
import { CollectionViewerPage } from "@/pages/collections/CollectionViewerPage";
import { CollectionsPage } from "@/pages/collections/CollectionsPage";
import { KnowledgePageDetail } from "@/pages/knowledge-pages/parts/KnowledgePageDetail";
import { KnowledgePageList } from "@/pages/knowledge-pages/parts/KnowledgePageList";
import { MyPromptsPage } from "@/pages/prompts/MyPromptsPage";
import { PromptViewerPage } from "@/pages/prompts/PromptViewerPage";
import { ResourcesPage } from "@/pages/resources/ResourcesPage";
import { ResourceSidebar } from "@/pages/resources/parts/ResourceSidebar";
import { ScriptDetailPage } from "@/pages/scripts/ScriptDetailPage";
import { ScriptListing } from "@/pages/scripts/ScriptListing";
import { ConnectionsPanel } from "@/pages/settings/ConnectionsPanel";
import { ConnectionViewer } from "@/pages/settings/connections/ConnectionViewer";
import { SiteDetailPage } from "@/pages/sites/SiteDetailPage";
import { SitesPage } from "@/pages/sites/SitesPage";
import { WebhookDetailPage } from "@/pages/webhooks/WebhookDetailPage";
import { WebhooksPage } from "@/pages/webhooks/WebhooksPage";

// Every kind of work that holds attributes has the same card on its page and
// the same filter on its list (#3157), each against the whole mock portal.

const go = vi.fn();

function serve(): SentRequest[] {
  const sent: SentRequest[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: string | Request, init?: RequestInit) => {
      const req = input instanceof Request ? input : new Request(new URL(input, window.location.origin), init);
      const url = new URL(req.url);
      sent.push({ method: req.method, path: url.pathname + url.search, body: init?.body });
      return (await getResponse(handlers, req)) ?? new Response(JSON.stringify({ detail: "no handler" }), { status: 404 });
    }),
  );
  return sent;
}

const show = (ui: ReactElement) => renderWithQuery(<Suspense>{ui}</Suspense>);

beforeEach(() => {
  // A table laid out by its width needs one; a test page has none.
  Object.defineProperty(HTMLElement.prototype, "clientWidth", { configurable: true, value: 1200 });
  signIn("admin@example.com", true);
});

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  go.mockReset();
  window.history.replaceState(null, "", "/");
});

const resource = { id: "res-001", scope: "global", scope_id: "", path: "documentation", filename: "sql-style-guide.md", display_name: "SQL Style Guide", description: "", mime_type: "text/markdown", size_bytes: 1, tags: [], uploader_sub: "u", uploader_email: "u@example.com", uri: "mcp://global/documentation/sql-style-guide.md", created_at: "2026-01-01T00:00:00Z", updated_at: "2026-01-01T00:00:00Z" } as unknown as Resource;

const connection: EffectiveConnection = { kind: "trino", name: "acme-warehouse", connection: "acme-warehouse", source: "both", tools: [], config: {} };

const asset = mockAssets[0]!;

describe("the card on every kind's page", () => {
  it.each<[AttributeKind, string, string, ReactElement]>([
    ["site", "marketing", "Client deliverable", <SiteDetailPage key="p" site="marketing" tab="environments" onNavigate={go} />],
    ["application", "shop", "Client deliverable", <ApplicationDetailPage key="p" app="shop" onNavigate={go} onBack={go} />],
    ["automation", "script-001", "Review", <ScriptDetailPage key="p" scriptId="script-001" onNavigate={go} onBack={go} />],
    ["collection", "col-001", "Review", <CollectionViewerPage key="p" collectionId="col-001" onNavigate={go} onBack={go} />],
    ["prompt", "prompt-001", "Review", <PromptViewerPage key="p" promptId="prompt-001" onNavigate={go} onBack={go} />],
    ["knowledge_page", "kp-seed-1", "Review", <KnowledgePageDetail key="p" id="kp-seed-1" canEdit onNavigate={go} onBack={go} onEdit={go} onDeleted={go} />],
    ["resource", "res-001", "Client deliverable", <ResourceSidebar key="p" resource={resource} canModify onNavigate={go} />],
    ["connection", "trino/acme-warehouse", "Review", <ConnectionViewer key="p" connection={connection} isReadOnly={false} onEdit={go} onDeleted={go} onNavigate={go} />],
    ["webhook_source", "email-events", "Review", <WebhookDetailPage key="p" name="email-events" onNavigate={go} onBack={go} />],
  ])("%s", async (kind, id, group, ui) => {
    const sent = serve();
    show(ui);
    const card = await screen.findByRole("region", { name: group }, { timeout: 4000 });
    expect(within(card).getByRole("button", { name: "Save" })).toBeInTheDocument();
    expect(sent.some((r) => r.path === `/api/v1/portal/item-attributes?kind=${kind}&id=${encodeURIComponent(id)}`)).toBe(true);
  });

  it("asset, beside its other details and not while they are edited", async () => {
    serve();
    const props = { asset, editName: "", editDesc: "", editTags: "", updateMutation: { mutate: go, isPending: false }, onNavigate: go } as unknown as Parameters<typeof AssetMetadataSidebar>[0];
    const page = show(<AssetMetadataSidebar {...props} editing={false} />);
    expect(await screen.findByRole("region", { name: "Client deliverable" })).toBeInTheDocument();
    page.unmount();
    show(<AssetMetadataSidebar {...props} editing />);
    await waitFor(() => expect(screen.queryByRole("region", { name: "Client deliverable" })).toBeNull());
  });
});

const DELIVERABLE = "client-deliverable.billing-code:set";
const REVIEW = "review.review-on:set";

const LISTS: [AttributeKind, string, string, ReactElement][] = [
  ["site", DELIVERABLE, "marketing", <SitesPage key="l" onNavigate={go} />],
  ["application", DELIVERABLE, "shop", <ApplicationsPage key="l" onNavigate={go} />],
  ["automation", REVIEW, "Daily Sales Report", <ScriptListing key="l" audience="owner" basePath="/automations" onNavigate={go} />],
  ["asset", DELIVERABLE, "Q4 Revenue Dashboard", <MyAssetsPage key="l" onNavigate={go} />],
  ["collection", REVIEW, "Q4 Performance Review", <CollectionsPage key="l" onNavigate={go} />],
  ["prompt", REVIEW, "Discover Data Domains", <MyPromptsPage key="l" onNavigate={go} />],
  ["knowledge_page", REVIEW, "Fiscal Calendar", <KnowledgePageList key="l" canEdit onOpen={go} onCreate={go} onNavigate={go} />],
  ["resource", DELIVERABLE, "SQL Style Guide", <ResourcesPage key="l" location="/resources" onNavigate={go} />],
];

describe("the filters on every kind's list", () => {
  it.each(LISTS)("%s offers both, and lists what matches the address", async (_kind, term, name, ui) => {
    serve();
    const page = show(ui);
    expect(await screen.findByRole("button", { name: "Attributes" }, { timeout: 4000 })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Project: Any" })).toBeInTheDocument();
    page.unmount();
    window.history.replaceState(null, "", `/portal/list?attr=${encodeURIComponent(term)}`);
    show(ui);
    expect(await screen.findByRole("button", { name: "Attributes: 1" }, { timeout: 4000 })).toBeInTheDocument();
    expect((await screen.findAllByRole("button", { name }, { timeout: 4000 })).length).toBeGreaterThan(0);
  });

  it.each(LISTS)("%s says why a filter in the address is refused", async (_kind, _term, _name, ui) => {
    serve();
    window.history.replaceState(null, "", "/portal/list?attr=gone.gone:set");
    show(ui);
    expect(await screen.findByText("This filter can't be used", undefined, { timeout: 4000 })).toBeInTheDocument();
  });

  it("connections narrows its own rail, and gives it back", async () => {
    serve();
    window.history.replaceState(null, "", `/portal/admin/connections?attr=${encodeURIComponent(REVIEW)}`);
    show(<ConnectionsPanel onNavigate={go} />);
    expect(await screen.findByRole("button", { name: "Project: Any" }, { timeout: 4000 })).toBeInTheDocument();
    const rail = () => screen.queryAllByRole("button").map((b) => b.textContent ?? "");
    await waitFor(() => expect(rail().some((t) => t.startsWith("acme-warehouse"))).toBe(true));
    await waitFor(() => expect(rail().some((t) => t.startsWith("acme-shop"))).toBe(false));
    fireEvent.click(await screen.findByRole("button", { name: "Remove Review on is set" }));
    await waitFor(() => expect(rail().some((t) => t.startsWith("acme-shop"))).toBe(true));
  });

  it("the file manager writes a file's values as words, so a click on one selects the file", async () => {
    serve();
    show(<ResourcesPage location="/resources/lib/global/documentation" onNavigate={go} />);
    const value = within(await screen.findByTestId("row-res-001")).findByText("ACME-2041");
    fireEvent.click(await value);
    expect(await screen.findByTestId("preview-file")).toBeInTheDocument();
    expect(go).not.toHaveBeenCalledWith(expect.stringMatching(/^\/attributes\//));
  });

  it("webhook sources narrows its own table, with a column, and gives it back", async () => {
    serve();
    window.history.replaceState(null, "", `/portal/admin/webhooks?attr=${encodeURIComponent(REVIEW)}`);
    show(<WebhooksPage onNavigate={go} />);
    const table = (await screen.findByRole("columnheader", { name: "Review on" }, { timeout: 4000 })).closest("table")!;
    const names = () => within(table).getAllByRole("row").slice(1).map((r) => r.querySelector("td")!.textContent ?? "");
    await waitFor(() => expect(names()).toEqual([expect.stringMatching(/^email-events/)]));
    expect(screen.getByRole("button", { name: "Project: Any" })).toBeInTheDocument();
    fireEvent.click(await screen.findByRole("button", { name: "Remove Review on is set" }));
    await waitFor(() => expect(names().some((n) => n.startsWith("crm-contacts"))).toBe(true));
  });
});
