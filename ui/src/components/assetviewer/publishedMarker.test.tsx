import { describe, it, expect, vi, afterEach } from "vitest";
import { cleanup, render, screen } from "@testing-library/react";
import type { Asset, AssetVersion } from "@/api/portal/types";
import { VersionHistoryPanel } from "@/components/VersionHistoryPanel";
import { VersionControls, versionLabel } from "./contentControls";

// The published version is marked in both version lists for the owner and
// editors (#2510). A reader is served it as the newest, so it is never marked
// for them.

afterEach(cleanup);

function version(n: number): AssetVersion {
  return {
    id: `v${n}`,
    asset_id: "a1",
    version: n,
    s3_key: `k${n}`,
    s3_bucket: "b",
    content_type: "text/csv",
    size_bytes: 1024,
    created_by: "jane@example.com",
    change_summary: "",
    created_at: "2026-11-28T10:00:00Z",
  };
}

const versions = [version(5), version(4), version(3)];
const asset = { id: "a1", current_version: 5, published_version: 3 } as Asset;

describe("versionLabel", () => {
  it("names the current and the published version, and both on one", () => {
    expect(versionLabel(5, 5)).toBe("v5 (current)");
    expect(versionLabel(3, 5, 3)).toBe("v3 (published)");
    expect(versionLabel(5, 5, 5)).toBe("v5 (current, published)");
    expect(versionLabel(4, 5, 3)).toBe("v4");
  });
});

describe("version picker", () => {
  it("names the published version for the owner and editors", () => {
    render(
      <VersionControls asset={asset} versions={versions} selectedVersion={3} onSelectVersion={vi.fn()} viewingOldVersion canRevert onRevert={vi.fn()} />,
    );
    expect(screen.getByRole("combobox", { name: "Asset version" })).toHaveTextContent("v3 (published)");
  });

  it("does not name it for a reader", () => {
    render(
      <VersionControls
        asset={asset}
        versions={versions}
        selectedVersion={3}
        onSelectVersion={vi.fn()}
        viewingOldVersion
        canRevert={false}
        onRevert={vi.fn()}
      />,
    );
    expect(screen.getByRole("combobox", { name: "Asset version" })).toHaveTextContent(/^v3$/);
  });
});

describe("Versions panel", () => {
  it("marks the published version", () => {
    render(<VersionHistoryPanel versions={versions} currentVersion={5} isLoading={false} publishedVersion={3} />);
    expect(screen.getByTestId("version-published-3")).toHaveTextContent("What visitors see");
    expect(screen.queryByTestId("version-published-5")).toBeNull();
  });

  it("marks none when no version is given", () => {
    render(<VersionHistoryPanel versions={versions} currentVersion={5} isLoading={false} />);
    expect(screen.queryByText("What visitors see")).toBeNull();
  });
});
