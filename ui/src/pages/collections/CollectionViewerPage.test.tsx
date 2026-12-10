import { describe, it, expect, vi, beforeEach } from "vitest";
import { fireEvent, render, screen, within } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { CollectionViewerPage } from "./CollectionViewerPage";
import { CollectionEditorPage } from "./CollectionEditorPage";

// The viewer's action row is driven entirely by the authority the server
// resolved, so the collection hook is the only thing these tests vary.
vi.mock("@/api/portal/hooks", () => ({
  useCollection: vi.fn(),
  useMarkReadAbout: vi.fn(),
  useDeleteCollection: vi.fn(() => ({ mutateAsync: vi.fn(), isPending: false })),
  useUpdateCollection: vi.fn(() => ({ mutateAsync: vi.fn(), isPending: false })),
  useUpdateCollectionSections: vi.fn(() => ({ mutateAsync: vi.fn(), isPending: false })),
  useUpdateCollectionConfig: vi.fn(() => ({ mutate: vi.fn(), mutateAsync: vi.fn(), isPending: false })),
  useAssets: vi.fn(() => ({ data: { data: [] } })),
}));


vi.mock("@/components/knowledge/KnowledgeBacklinksButton", () => ({
  KnowledgeBacklinksButton: ({ urn }: { urn: string }) => <button type="button">Referenced by {urn}</button>,
}));

vi.mock("@/components/ShareDialog", () => ({
  ShareDialog: () => null,
}));

vi.mock("@/components/feedback/FeedbackButton", () => ({
  FeedbackButton: ({ canModerate }: { canModerate?: boolean }) => (
    <button type="button">{canModerate ? "Feedback (moderator)" : "Feedback"}</button>
  ),
}));

import { useCollection } from "@/api/portal/hooks";
const mockUseCollection = vi.mocked(useCollection);

function wrapper({ children }: { children: React.ReactNode }) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return <QueryClientProvider client={qc}>{children}</QueryClientProvider>;
}

function collectionWith(authority: {
  is_owner: boolean;
  can_edit: boolean;
  can_manage: boolean;
  share_permission?: string;
}) {
  return {
    id: "c1",
    owner_id: "u-owner",
    owner_email: "owner@example.com",
    name: "Quarterly Reviews",
    description: "",
    thumbnail_s3_key: "",
    sections: [],
    config: {},
    created_at: "2026-01-01T00:00:00Z",
    updated_at: "2026-06-01T00:00:00Z",
    ...authority,
  };
}

function renderViewer() {
  return render(
    <CollectionViewerPage collectionId="c1" onNavigate={vi.fn()} onBack={vi.fn()} />,
    { wrapper },
  );
}

describe("CollectionViewerPage: what an Editor share may do (#1294)", () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it("gives the owner every action", () => {
    mockUseCollection.mockReturnValue({
      data: collectionWith({ is_owner: true, can_edit: true, can_manage: true }),
      isLoading: false,
      // eslint-disable-next-line @typescript-eslint/no-explicit-any
    } as any);
    renderViewer();

    expect(screen.getByRole("button", { name: /edit/i })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /share/i })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /delete/i })).toBeInTheDocument();
    expect(screen.queryByText(/^Shared/)).not.toBeInTheDocument();
  });

  it("gives an Editor the edit control but not share or delete", () => {
    mockUseCollection.mockReturnValue({
      data: collectionWith({
        is_owner: false,
        can_edit: true,
        can_manage: false,
        share_permission: "editor",
      }),
      isLoading: false,
      // eslint-disable-next-line @typescript-eslint/no-explicit-any
    } as any);
    renderViewer();

    expect(screen.getByRole("button", { name: /edit/i })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /share/i })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /delete/i })).not.toBeInTheDocument();
    expect(screen.getByText("Shared (Editor)")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /moderator/i })).toBeInTheDocument();
  });

  it("gives a Viewer no write action at all", () => {
    mockUseCollection.mockReturnValue({
      data: collectionWith({
        is_owner: false,
        can_edit: false,
        can_manage: false,
        share_permission: "viewer",
      }),
      isLoading: false,
      // eslint-disable-next-line @typescript-eslint/no-explicit-any
    } as any);
    renderViewer();

    expect(screen.queryByRole("button", { name: /edit/i })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /share/i })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /delete/i })).not.toBeInTheDocument();
    expect(screen.getByText("Shared (Viewer)")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /moderator/i })).not.toBeInTheDocument();
  });
});

describe("CollectionViewerPage: the pages that reference it (#1792)", () => {
  it("names them on a button to the left of Feedback", () => {
    mockUseCollection.mockReturnValue({
      data: collectionWith({ is_owner: true, can_edit: true, can_manage: true }),
      isLoading: false,
      // eslint-disable-next-line @typescript-eslint/no-explicit-any
    } as any);
    renderViewer();

    const refs = screen.getByRole("button", { name: "Referenced by mcp:collection:c1" });
    const feedback = screen.getByRole("button", { name: /feedback/i });
    expect(refs.nextElementSibling).toBe(feedback);
  });
});

describe("CollectionEditorPage: authority the editor page reads", () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  function renderEditor() {
    return render(
      <CollectionEditorPage collectionId="c1" onBack={vi.fn()} onNavigate={vi.fn()} />,
      { wrapper },
    );
  }

  it("hides Delete from an Editor who may not manage the collection", () => {
    mockUseCollection.mockReturnValue({
      data: collectionWith({ is_owner: false, can_edit: true, can_manage: false }),
      isLoading: false,
      // eslint-disable-next-line @typescript-eslint/no-explicit-any
    } as any);
    renderEditor();

    expect(screen.getByRole("button", { name: /save/i })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /delete/i })).not.toBeInTheDocument();
  });

  it("refuses a Viewer the form rather than letting Save fail", () => {
    mockUseCollection.mockReturnValue({
      data: collectionWith({ is_owner: false, can_edit: false, can_manage: false }),
      isLoading: false,
      // eslint-disable-next-line @typescript-eslint/no-explicit-any
    } as any);
    renderEditor();

    expect(screen.getByText(/view access to this collection/i)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /save/i })).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: /back to collection/i })).toBeInTheDocument();
  });
});

describe("CollectionViewerPage: projects (#2990)", () => {
  it("offers Add to project on the collection's own page", async () => {
    mockUseCollection.mockReturnValue({
      data: collectionWith({ is_owner: true, can_edit: true, can_manage: true }),
      isLoading: false,
      // eslint-disable-next-line @typescript-eslint/no-explicit-any
    } as any);
    renderViewer();
    const line = screen.getByTestId("item-projects");
    fireEvent.click(within(line).getByRole("button", { name: "Add to project" }));
    expect(await screen.findByRole("dialog", { name: "Add to project" })).toBeInTheDocument();
  });
});
