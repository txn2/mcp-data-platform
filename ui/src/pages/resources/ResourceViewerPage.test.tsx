import { describe, it, expect, vi, beforeAll, beforeEach, afterEach } from "vitest";
import { render, screen, cleanup, fireEvent, waitFor, within } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { useAuthStore, type UserProfile } from "@/stores/auth";
import type { Resource } from "@/api/resources/types";
import { ResourceViewerPage } from "./ResourceViewerPage";

// A managed resource used to open in a dialog, where its preview was capped at
// half the viewport and the reader could not link to it (#1470). What is
// asserted here is the page that replaced it: it reads the resource it is
// addressed by, it carries the sections the dialog carried, it offers Download,
// Edit and Delete under the rule the dialog applied, and an id that names no
// resource says so rather than rendering an empty page.

const UPLOADER = "rachel-analyst";

const RESOURCE: Resource = {
  id: "res-1",
  scope: "persona",
  scope_id: "inventory-analyst",
  path: "references",
  filename: "seasonal-factors.csv",
  display_name: "Seasonal Factors",
  description: "Monthly demand multipliers.",
  mime_type: "text/csv",
  size_bytes: 64,
  s3_key: "resources/persona/inventory-analyst/references/seasonal-factors.csv",
  uri: "mcp://resources/inventory-analyst/seasonal-factors.csv",
  tags: ["demand"],
  uploader_sub: UPLOADER,
  uploader_email: "rachel.thompson@example.com",
  created_at: "2026-08-03T10:00:00Z",
  updated_at: "2026-08-17T10:00:00Z",
  usage: { reads_30d: 7, reads_90d: 19 },
};

const CSV = "month,factor\njanuary,0.82\nfebruary,0.91\n";

// stubApi answers every read the page makes, most specific path first. Anything
// unrecognized rejects, so a route the page starts using without this test
// knowing shows up as a failure rather than as a silent empty panel.
function stubApi(detail: Resource | null) {
  vi.stubGlobal(
    "fetch",
    vi.fn((input: RequestInfo | URL) => {
      const url = String(input);
      const json = (body: unknown, status = 200) =>
        Promise.resolve(new Response(JSON.stringify(body), { status }));

      if (url.endsWith("/content")) {
        return Promise.resolve(new Response(CSV, { status: 200 }));
      }
      if (url.endsWith("/versions")) {
        return json({
          current: 2,
          max_versions: 10,
          versions: [
            {
              resource_id: "res-1",
              version: 2,
              mime_type: "text/csv",
              size_bytes: 64,
              s3_key: "k2",
              uploader_sub: UPLOADER,
              uploader_email: "rachel.thompson@example.com",
              created_at: "2026-08-17T10:00:00Z",
            },
          ],
        });
      }
      if (url.endsWith("/tables")) return json({ table_registrations: [] });
      if (url.endsWith("/table-connections")) {
        return json({
          connections: [{ name: "warehouse", catalog: "scratch", schema: "uploads" }],
        });
      }
      if (url.endsWith("/used-by")) {
        return json({
          data: [{ id: "asset-q4", name: "Q4 report", public: true }],
          total: 1,
          hidden: 0,
        });
      }
      if (url.endsWith("/prompts")) {
        return json({ data: [{ id: "p-1", name: "restock", display_name: "Restock", scope: "user" }] });
      }
      if (url.includes("/api/v1/resources/")) {
        return detail ? json(detail) : json({ error: "not found" }, 404);
      }
      if (url.endsWith("/resources/res-1/access-request")) return json({ detail: "not found" }, 404);
      return Promise.reject(new Error(`unexpected request: ${url}`));
    }),
  );
}

function signIn(overrides: Partial<UserProfile> = {}) {
  useAuthStore.setState({
    user: {
      user_id: UPLOADER,
      email: "rachel.thompson@example.com",
      roles: ["dp_analyst"],
      is_admin: false,
      persona: "inventory-analyst",
      ...overrides,
    },
  });
}

function renderPage(props: { onBack?: () => void; onNavigate?: (path: string) => void } = {}) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={qc}>
      <ResourceViewerPage resourceId="res-1" onBack={props.onBack ?? (() => {})} onNavigate={props.onNavigate ?? (() => {})} />
    </QueryClientProvider>,
  );
}

// The CSV renderer is a lazily loaded chunk (ContentRenderer). The first
// import of it transforms the module and its parser, which on a loaded machine
// takes longer than a findBy waits, so the chunk is loaded before the page
// renders it rather than inside the first test's wait.
beforeAll(async () => {
  await import("@/components/renderers/CsvRenderer");
});

beforeEach(() => {
  // jsdom has no matchMedia; the loading indicator reads it for theme detection.
  window.matchMedia = vi.fn().mockReturnValue({
    matches: false,
    addEventListener: vi.fn(),
    removeEventListener: vi.fn(),
  }) as unknown as typeof window.matchMedia;
  signIn();
  stubApi(RESOURCE);
});

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  useAuthStore.setState({ user: null });
});

describe("a managed resource opens as a page", () => {
  it("renders the resource's content in one scroll region, not two nested ones", async () => {
    renderPage();
    const content = await screen.findByTestId("resource-content");
    expect(await screen.findByText("january")).toBeTruthy();
    // The dialog wrapped this same renderer in a max-h-[50vh] scrolling box,
    // itself inside the scrolling column that held every other section. On the
    // page nothing between the content and the document caps its height or
    // scrolls it: the portal's page area is the one scroll region.
    const capped: string[] = [];
    for (let el = content.parentElement; el; el = el.parentElement) {
      if (/max-h-|overflow-y-auto|overflow-auto/.test(el.className)) capped.push(el.className);
    }
    expect(capped).toEqual([]);
  });

  it("carries the sections the dialog carried", async () => {
    renderPage();
    expect(await screen.findByTestId("resource-usage")).toBeTruthy();
    expect(await screen.findByTestId("resource-versions")).toBeTruthy();
    expect(await screen.findByTestId("resource-used-by-prompts")).toBeTruthy();
    // Beside the prompts list, the assets whose content references this file
    // (#1475): the same question asked of a different consumer.
    expect(await screen.findByTestId("used-by-assets")).toBeTruthy();
    expect(await screen.findByText("Query as a table")).toBeTruthy();
    expect(screen.getByText(RESOURCE.uri)).toBeTruthy();
  });

  it("says so when the id names no resource, and leads to the library", async () => {
    stubApi(null);
    const onNavigate = vi.fn();
    renderPage({ onNavigate });
    expect(await screen.findByRole("heading", { name: "This resource is not here" })).toBeInTheDocument();
    fireEvent.click(screen.getByRole("link", { name: "Resources" }));
    expect(onNavigate).toHaveBeenCalledWith("/resources");
  });
});

describe("what the page lets the reader do to the resource", () => {
  it("offers Download, Edit and Delete to the uploader", async () => {
    renderPage();
    expect(await screen.findByRole("button", { name: "Download" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "Edit details" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "Delete" })).toBeTruthy();
  });

  it("offers only Download to somebody else's reader", async () => {
    signIn({ user_id: "someone-else", email: "someone.else@example.com" });
    renderPage();
    expect(await screen.findByRole("button", { name: "Download" })).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Edit details" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Delete" })).toBeNull();
  });

  // CanModifyResource grants whoever uploaded the file and whoever may add to
  // the library it is in, on whatever route the request arrives (#1527). Reading
  // it off the section the page was mounted in instead left an administrator
  // browsing their own portal with no Edit button on a file the server would
  // have let them rewrite.
  it("offers all three to an administrator reading somebody else's resource", async () => {
    signIn({ user_id: "operator", email: "operator@example.com", is_admin: true });
    renderPage();
    expect(await screen.findByRole("button", { name: "Edit details" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "Delete" })).toBeTruthy();
  });

  it("offers them to a person who writes the persona folder the file is in (#2899)", async () => {
    signIn({
      user_id: "operator",
      email: "operator@example.com",
      roles: ["dp_inventory"],
      persona: "inventory-analyst",
      write_persona_folders: ["inventory-analyst"],
    });
    renderPage();
    expect(await screen.findByRole("button", { name: "Edit details" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "Delete" })).toBeTruthy();
  });

  // A resource is captured by the same capturer as an asset and stored under
  // the same rule, and its owner had neither the picture nor the button until
  // this: a capture that rendered an error is a valid PNG and is stored like
  // any other, so without a control only replacing the content replaced it
  // (#1568).
  it("shows the stored tile and the control that takes it again", async () => {
    stubApi({
      ...RESOURCE,
      thumbnail_s3_key: "resources/res-1/.thumbnail.png",
      thumbnail_captured_at: RESOURCE.updated_at,
      thumbnail_dark_s3_key: "resources/res-1/.thumbnail_dark.png",
      thumbnail_dark_captured_at: RESOURCE.updated_at,
    });
    renderPage();

    const panel = await screen.findByTestId("thumbnail-panel");
    expect(
      within(panel).getByAltText("Thumbnail for Seasonal Factors").getAttribute("src"),
    ).toContain("/api/v1/resources/res-1/thumbnail");
    expect(within(panel).getByRole("button", { name: /recapture/i })).toBeTruthy();
  });

  // Storing a capture is the authority to change the file, which is the rule
  // the clear route enforces; offering the control to anyone else would end in
  // a refused request.
  it("withholds the thumbnail panel from a reader who may not change the file", async () => {
    signIn({ user_id: "someone-else", email: "someone.else@example.com", persona: undefined });
    renderPage();
    await screen.findByTestId("resource-usage");
    expect(screen.queryByTestId("thumbnail-panel")).toBeNull();
  });

  it("withholds it for a type nothing rasterizes", async () => {
    stubApi({ ...RESOURCE, mime_type: "application/zip", filename: "archive.zip" });
    renderPage();
    await screen.findByTestId("resource-usage");
    expect(screen.queryByTestId("thumbnail-panel")).toBeNull();
  });

  it("leaves the page once the resource it addresses is deleted", async () => {
    const onBack = vi.fn();
    renderPage({ onBack });
    fireEvent.click(await screen.findByRole("button", { name: "Delete" }));
    const dialog = await screen.findByRole("dialog");
    fireEvent.click(within(dialog).getByRole("button", { name: "Delete" }));
    await waitFor(() => expect(onBack).toHaveBeenCalled());
  });
});
