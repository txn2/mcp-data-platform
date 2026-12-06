import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, screen } from "@testing-library/react";
import type { ReactNode } from "react";

// What the asset page hands the viewer for the published version (#2510): the
// owner, an editor and an administrator get the Published version menu and the
// note; a viewer gets neither, whatever the asset carries.

const { asset } = vi.hoisted(() => ({ asset: { value: {} as Record<string, unknown> } }));

vi.mock("@/api/portal/hooks", () => {
  const mutation = { mutate: vi.fn(), isPending: false };
  return {
    useAsset: () => ({ data: asset.value, isLoading: false }),
    useMarkReadAbout: () => {},
    useAssetContent: () => ({ data: "# x", error: null, refetch: vi.fn() }),
    useUpdateAsset: () => mutation,
    useDeleteAsset: () => mutation,
    useUpdateAssetContent: () => mutation,
    useCopyAsset: () => mutation,
    useRevertVersion: () => mutation,
    useVersionContent: () => ({ data: undefined, isLoading: false }),
    useAssetVersions: () => ({ data: { data: [] }, isLoading: false }),
  };
});
vi.mock("@/api/portal/hooks/library", () => ({ useRecordOpen: () => {} }));
// The viewer itself is not under test: it renders the toolbar and notes the page hands it.
vi.mock("@/components/AssetViewer", () => ({
  AssetViewer: (props: { toolbarExtra?: ReactNode; contentNotes?: ReactNode }) => (
    <>
      {props.toolbarExtra}
      {props.contentNotes}
    </>
  ),
}));
vi.mock("@/components/assetmarks/AssetMarkControls", () => ({ AssetMarkControls: () => null }));
vi.mock("@/components/feedback/FeedbackButton", () => ({ FeedbackButton: () => null }));
vi.mock("@/components/share/SharedPageLink", () => ({ SharedPageLink: () => null }));
vi.mock("@/components/library/StarButton", () => ({ StarButton: () => null }));
vi.mock("@/components/access/RequestAccessPanel", () => ({ NoAccess: () => null }));
vi.mock("@/components/assetmarks/AssetLinkProvider", () => ({
  AssetLinkProvider: ({ children }: { children: ReactNode }) => children,
}));
vi.mock("@/api/portal/hooks/publishedVersion", async (orig) => {
  const mutation = () => ({ mutate: vi.fn(), reset: vi.fn(), isPending: false, error: null });
  return {
    ...(await orig<typeof import("@/api/portal/hooks/publishedVersion")>()),
    usePublishVersion: mutation,
    usePublishLatest: mutation,
    useStopPinning: mutation,
  };
});

import { AssetViewerPage } from "./AssetViewerPage";
import { useAuthStore } from "@/stores/auth";

function renderPage() {
  return render(<AssetViewerPage assetId="a1" onNavigate={vi.fn()} onBack={vi.fn()} />);
}

const pinned = { id: "a1", current_version: 5, published_version: 3 };

describe("AssetViewerPage published version (#2510)", () => {
  beforeEach(() => {
    useAuthStore.setState({ user: { user_id: "u", roles: [], is_admin: false } });
  });

  it("gives the owner the menu and the note", () => {
    asset.value = { ...pinned, is_owner: true };
    renderPage();
    expect(screen.getByTestId("asset-published-menu")).toHaveTextContent("Published: v3");
    expect(screen.getByTestId("asset-published-note")).toHaveTextContent("Readers see version 3, the published version.");
  });

  it("gives an editor and an administrator the menu", () => {
    asset.value = { ...pinned, is_owner: false, share_permission: "editor" };
    const { unmount } = renderPage();
    expect(screen.getByTestId("asset-published-menu")).toBeInTheDocument();
    unmount();
    useAuthStore.setState({ user: { user_id: "u", roles: [], is_admin: true } });
    asset.value = { ...pinned, is_owner: false, share_permission: "viewer" };
    renderPage();
    expect(screen.getByTestId("asset-published-menu")).toBeInTheDocument();
  });

  it("gives a viewer neither", () => {
    asset.value = { id: "a1", current_version: 3, published_version: 3, is_owner: false, share_permission: "viewer" };
    renderPage();
    expect(screen.queryByTestId("asset-published-menu")).toBeNull();
    expect(screen.queryByTestId("asset-published-note")).toBeNull();
  });
});
