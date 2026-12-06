import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { render } from "@testing-library/react";

const { asset, versionsCalls } = vi.hoisted(() => ({
  asset: { value: {} as Record<string, unknown> | undefined },
  versionsCalls: [] as boolean[],
}));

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
    useAssetVersions: (_id: string, enabled: boolean) => {
      versionsCalls.push(enabled);
      return { data: enabled ? { data: [{ version: 1 }, { version: 2 }] } : undefined, isLoading: false };
    },
  };
});

// The viewer itself is not under test: only what the page hands it.
const { received } = vi.hoisted(() => ({ received: { versions: undefined as unknown } }));
vi.mock("@/components/AssetViewer", () => ({
  AssetViewer: (props: { versions?: unknown }) => {
    received.versions = props.versions;
    return null;
  },
}));
vi.mock("@/components/feedback/FeedbackButton", () => ({ FeedbackButton: () => null }));
vi.mock("@/components/share/SharedPageLink", () => ({ SharedPageLink: () => null }));
vi.mock("@/components/library/StarButton", () => ({ StarButton: () => null }));
vi.mock("@/components/access/RequestAccessPanel", () => ({ NoAccess: () => null }));
// The link layer (#2432) reads the server; it is not under test here.
vi.mock("@/components/assetmarks/AssetLinkProvider", () => ({
  AssetLinkProvider: ({ children }: { children: React.ReactNode }) => children,
}));

import { AssetViewerPage } from "./AssetViewerPage";
import { useAuthStore } from "@/stores/auth";

function renderPage() {
  render(<AssetViewerPage assetId="a1" onNavigate={vi.fn()} onBack={vi.fn()} />);
}

describe("AssetViewerPage history (#2226, #2290)", () => {
  beforeEach(() => {
    versionsCalls.length = 0;
    received.versions = undefined;
    useAuthStore.setState({ user: { user_id: "u", roles: [], is_admin: false } });
  });

  it("asks a viewer for no history and hands the viewer none", () => {
    asset.value = { id: "a1", is_owner: false, share_permission: "viewer", current_version: 3 };
    renderPage();
    expect(versionsCalls.every((e) => e === false)).toBe(true);
    expect(received.versions).toBeUndefined();
  });

  it("gives the owner the history, and an editor too while their persona withholds it from viewers", () => {
    asset.value = { id: "a1", is_owner: true, current_version: 3 };
    renderPage();
    expect(received.versions).toHaveLength(2);
    asset.value = { id: "a1", is_owner: false, share_permission: "editor", current_version: 3 };
    renderPage();
    expect(received.versions).toHaveLength(2);
  });

  it("gives a viewer the history when their persona's Earlier versions is on", () => {
    useAuthStore.setState({ user: { user_id: "u", roles: [], is_admin: false, portal: { history: true } } });
    asset.value = { id: "a1", is_owner: false, share_permission: "viewer", current_version: 3 };
    renderPage();
    expect(received.versions).toHaveLength(2);
  });

  it("gives an administrator the history of an asset shared to them as viewer", () => {
    useAuthStore.setState({ user: { user_id: "u", roles: [], is_admin: true } });
    asset.value = { id: "a1", is_owner: false, share_permission: "viewer", current_version: 3 };
    renderPage();
    expect(received.versions).toHaveLength(2);
  });
});

// Opening an asset is what Recent and the Unused counts read (#2504, #2509),
// reported once the asset has loaded and never for one that did not.
describe("AssetViewerPage open recording", () => {
  const posts: string[] = [];
  beforeEach(() => {
    posts.length = 0;
    vi.stubGlobal(
      "fetch",
      vi.fn(async (url: string, init?: RequestInit) => {
        if (init?.method === "POST") posts.push(`${url} ${String(init.body)}`);
        return new Response(null, { status: 204 });
      }),
    );
    useAuthStore.setState({ user: { user_id: "u", roles: [], is_admin: false } });
  });
  afterEach(() => vi.unstubAllGlobals());

  it("reports the open of a loaded asset once", () => {
    asset.value = { id: "a1", is_owner: true, current_version: 1 };
    renderPage();
    expect(posts).toHaveLength(1);
    expect(posts[0]).toContain("/recents");
    expect(posts[0]).toContain('"id":"a1"');
  });

  it("reports nothing for an asset that did not load", () => {
    asset.value = undefined;
    renderPage();
    expect(posts).toHaveLength(0);
  });
});
