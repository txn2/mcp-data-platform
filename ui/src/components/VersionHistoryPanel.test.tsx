import { afterEach, describe, expect, it, vi } from "vitest";
import { act, cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { VersionHistoryPanel } from "./VersionHistoryPanel";
import type { AssetVersion } from "@/api/portal/types";
import { renderWithQuery } from "@/test/applicationHarness";
import { useToastState } from "@/lib/toast";

afterEach(cleanup);

function version(n: number, metadata?: Record<string, unknown>): AssetVersion {
  return {
    id: `v${n}`,
    asset_id: "a1",
    version: n,
    s3_key: `k${n}`,
    s3_bucket: "b",
    content_type: "text/csv",
    size_bytes: 1024,
    created_by: "alice@example.com",
    change_summary: "Exported from Trino query",
    created_at: "2026-10-08T10:00:00Z",
    metadata,
  };
}

describe("VersionHistoryPanel", () => {
  it("marks the versions an export cut at a limit (#2057)", () => {
    render(
      <VersionHistoryPanel
        versions={[version(2, { truncated: true, limit_applied: 250, limit_unit: "pages" }), version(1)]}
        currentVersion={2}
        isLoading={false}
      />,
    );
    expect(screen.getByTestId("version-incomplete-2")).toHaveTextContent("The export reached its page limit of 250. The version is incomplete. It can be opened but not compared.");
    expect(screen.queryByTestId("version-incomplete-1")).not.toBeInTheDocument();
  });

  const list = (n: number) => Array.from({ length: n }, (_, i) => version(n - i));
  const target = { assetId: "a1", assetName: "sales.csv", contentType: "text/csv" };

  it("says so when the versions cannot be read, and when there is only one", () => {
    const onRetry = vi.fn();
    const { rerender } = render(<VersionHistoryPanel versions={[]} currentVersion={1} isLoading={false} failed onRetry={onRetry} />);
    expect(screen.getByRole("alert")).toHaveTextContent("The versions could not be loadedTry again in a moment.The asset itself is not affected.");
    fireEvent.click(screen.getByRole("button", { name: "Try again" }));
    expect(onRetry).toHaveBeenCalled();
    rerender(<VersionHistoryPanel versions={list(1)} currentVersion={1} isLoading={false} compare={target} />);
    expect(screen.getByText(/No earlier versions/)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Compare" })).not.toBeInTheDocument();
  });

  it("shows ten and then the rest, with the cursor on the first new one", async () => {
    render(<VersionHistoryPanel versions={list(75)} currentVersion={75} isLoading={false} compare={target} />);
    expect(screen.getAllByRole("listitem")).toHaveLength(10);
    fireEvent.click(screen.getByRole("button", { name: "Show 50 more (65 remaining)" }));
    expect(screen.getAllByRole("listitem")).toHaveLength(60);
    await waitFor(() => expect(screen.getByRole("button", { name: "Open version 65" })).toHaveFocus());
  });

  it("finds a version by its number first", () => {
    render(<VersionHistoryPanel versions={list(75)} currentVersion={75} isLoading={false} compare={target} />);
    const find = screen.getByRole("searchbox", { name: "Search versions" });
    fireEvent.change(find, { target: { value: "version 7" } });
    expect(screen.getAllByRole("listitem")[0]).toHaveTextContent("Version 7");
    fireEvent.change(find, { target: { value: "nobody" } });
    expect(screen.getByRole("status")).toHaveTextContent("No versions match “nobody”.");
  });

  const openMenu = (n: number) => {
    const button = screen.getByRole("button", { name: `More actions for version ${n}` });
    fireEvent.keyDown(button, { key: "Enter" });
  };

  it("goes back to a version, keeps the question open when that fails, and can undo it", async () => {
    const run = vi.fn().mockRejectedValueOnce(new Error("500")).mockResolvedValue(undefined);
    renderWithQuery(<VersionHistoryPanel versions={list(3)} currentVersion={3} isLoading={false} compare={target} goBack={{ run, asksWhy: true }} />);
    expect(screen.queryByRole("button", { name: "More actions for version 3" })).not.toBeInTheDocument();
    openMenu(1);
    fireEvent.click(await screen.findByRole("menuitem", { name: /Restore this version/ }));
    const question = await screen.findByRole("dialog", { name: "Restore version 1?" });
    expect(question).toHaveTextContent("A new version 4 is created from it and becomes the current version.");
    fireEvent.change(within(question).getByRole("textbox", { name: /Reason/ }), { target: { value: "the totals were wrong" } });
    fireEvent.click(within(question).getByRole("button", { name: "Restore" }));
    expect(await within(question).findByRole("alert")).toHaveTextContent("The version could not be restored. Try again.");
    fireEvent.click(within(question).getByRole("button", { name: "Try again" }));
    await waitFor(() => expect(question).not.toBeInTheDocument());
    expect(run).toHaveBeenLastCalledWith(1, "the totals were wrong");
    expect(useToastState.getState().shown?.text).toBe("Version 1 restored");
    act(() => useToastState.getState().shown?.undo?.());
    expect(run).toHaveBeenLastCalledWith(3, "");
  });

  it("does not look for the cursor once the panel is gone", async () => {
    const run = vi.fn().mockResolvedValue(undefined);
    const { unmount } = renderWithQuery(<VersionHistoryPanel versions={list(3)} currentVersion={3} isLoading={false} compare={target} goBack={{ run, asksWhy: true }} />);
    openMenu(1);
    fireEvent.click(await screen.findByRole("menuitem", { name: /Restore this version/ }));
    const question = await screen.findByRole("dialog", { name: "Restore version 1?" });
    const timers = vi.spyOn(globalThis, "setTimeout");
    const cleared = vi.spyOn(globalThis, "clearTimeout");
    fireEvent.click(within(question).getByRole("button", { name: "Restore" }));
    const started = () => timers.mock.calls.findIndex(([, ms]) => ms === 100);
    await waitFor(() => expect(started()).toBeGreaterThanOrEqual(0));
    unmount();
    expect(cleared).toHaveBeenCalledWith(timers.mock.results[started()]?.value);
    timers.mockRestore();
    cleared.mockRestore();
  });

  it("offers nobody who cannot change the asset to go back", async () => {
    render(<VersionHistoryPanel versions={list(2)} currentVersion={2} isLoading={false} compare={target} />);
    openMenu(1);
    expect(await screen.findByRole("menuitem", { name: /Compare with current/ })).toBeInTheDocument();
    expect(screen.queryByRole("menuitem", { name: /Cancel/ })).not.toBeInTheDocument();
  });
});
