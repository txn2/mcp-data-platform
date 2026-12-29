import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { renderWithQuery } from "@/test/applicationHarness";
import type { AssetVersion } from "@/api/portal/types";
import { VersionHistoryPanel } from "./VersionHistoryPanel";
import { VersionViewDialog } from "./VersionViewDialog";

// Opening a version of an asset from its version history (#3161).

const version = (n: number, over: Partial<AssetVersion> = {}): AssetVersion => ({
  id: `v${n}`, asset_id: "a1", version: n, s3_key: `k${n}`, s3_bucket: "b", content_type: "text/markdown", size_bytes: 1024,
  created_by: "lee@example.com", change_summary: `Change ${n}`, created_at: "2026-12-02T16:01:00Z", ...over,
});

let asked: string[];
let status: number;
beforeEach(() => {
  asked = [];
  status = 200;
  vi.stubGlobal("fetch", vi.fn(async (input: string) => {
    asked.push(new URL(input, window.location.origin).pathname);
    return new Response(`# Orders\n\nbody of ${/versions\/(\d+)/.exec(input)?.[1]}`, { status });
  }));
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

function panel(versions: AssetVersion[], contentType = "text/markdown") {
  renderWithQuery(
    <VersionHistoryPanel versions={versions} currentVersion={versions[0]!.version} isLoading={false} compare={{ assetId: "a1", assetName: "orders-summary.md", contentType }} />,
  );
}

async function view(n: number) {
  fireEvent.click(screen.getByRole("button", { name: `Open version ${n}` }));
  return screen.findByRole("dialog", { name: `Version ${n}` });
}

describe("viewing a version", () => {
  it("opens an older version's text, and reads only that version", async () => {
    panel([version(5), version(2)]);
    const dialog = await view(2);
    expect(await within(dialog).findByRole("heading", { name: "Orders" })).toBeInTheDocument();
    expect(dialog).toHaveTextContent("body of 2");
    expect(dialog).toHaveTextContent("lee@example.com");
    expect(dialog).toHaveTextContent("Change 2");
    expect(asked).toEqual(["/api/v1/portal/assets/a1/versions/2/content"]);
  });

  it("opens on the page, with the code one press away", async () => {
    panel([version(5), version(2)]);
    const dialog = await view(2);
    expect(await within(dialog).findByRole("heading", { name: "Orders" })).toBeInTheDocument();
    expect(within(dialog).queryByTestId("version-source")).toBeNull();
    fireEvent.click(within(dialog).getByRole("radio", { name: "Code" }));
    expect(within(dialog).getByTestId("version-source")).toHaveTextContent("# Orders");
  });

  it("copies the text", async () => {
    const writeText = vi.fn().mockResolvedValue(undefined);
    vi.stubGlobal("navigator", { ...navigator, clipboard: { writeText } });
    panel([version(5), version(2)]);
    const dialog = await view(2);
    fireEvent.click(await within(dialog).findByRole("button", { name: /^Copy text/ }));
    expect(writeText).toHaveBeenCalledWith("# Orders\n\nbody of 2");
  });

  it("goes on to what changed in it, and comes back", async () => {
    panel([version(5), version(2)]);
    fireEvent.click(within(await view(5)).getByRole("button", { name: "Changes" }));
    const compare = await screen.findByRole("dialog", { name: "Compare versions" });
    fireEvent.click(within(compare).getByRole("button", { name: "Done" }));
    expect(screen.queryByTestId("version-compare")).toBeNull();
    expect(screen.getByRole("dialog", { name: "Version 5" })).toBeInTheDocument();
  });

  it("goes to the older and the newer one from here", async () => {
    panel([version(5), version(2)]);
    const dialog = await view(5);
    fireEvent.click(within(dialog).getByRole("button", { name: "Older version" }));
    expect(screen.getByRole("dialog", { name: "Version 2" })).toBeInTheDocument();
    expect(within(dialog).getByRole("button", { name: "Older version" })).toHaveAttribute("aria-disabled", "true");
  });

  it("offers no comparison where nothing came before", async () => {
    panel([version(4)]);
    expect(within(await view(4)).queryByRole("button", { name: "Changes" })).toBeNull();
  });

  it("opens a version that holds part of its content, saying so", async () => {
    panel([version(5), version(2, { metadata: { truncated: true, limit_applied: 250, limit_unit: "pages" } })]);
    const dialog = await view(2);
    expect(dialog).toHaveTextContent("This version is incomplete. The export reached its page limit of 250.");
    expect(within(dialog).queryByRole("button", { name: "Changes" })).toBeNull();
  });

  it("offers the download of a version too large to show, and never reads it", async () => {
    panel([version(5), version(2, { size_bytes: 900_000_000 })]);
    const dialog = await view(2);
    expect(within(dialog).getByTestId("version-too-large")).toHaveTextContent("Too large to show here");
    expect(within(dialog).getAllByRole("button", { name: /Download/ })).toHaveLength(1);
    expect(asked).toEqual([]);
  });

  // A page is shown up to 32 MB and its code up to 2 MB (#3704).
  it.each([[2, true], [3, false]])("opens a page of %i MB, with its code where that is short enough", async (mb, code) => {
    const html = { content_type: "text/html", size_bytes: mb * 1024 * 1024 };
    panel([version(5, html), version(2, html)], "text/html");
    const dialog = await view(2);
    expect(await within(dialog).findByTitle("HTML Preview")).toBeInTheDocument();
    expect(within(dialog).queryByRole("radio", { name: "Code" }) !== null).toBe(code);
  });

  it("says when the version could not be read", async () => {
    status = 404;
    panel([version(5), version(2)]);
    const dialog = await view(2);
    await waitFor(() => expect(dialog).toHaveTextContent("Version 2 could not be loaded."));
  });

  it("says when a version was saved with nothing in it", async () => {
    panel([version(5), version(2, { size_bytes: 0 })]);
    expect(await view(2)).toHaveTextContent("This version is emptyIt has no content.");
    expect(asked).toEqual([]);
  });
});

// The versions an approver opens (#2439) are a resource's as often as an asset's.
describe("viewing a resource's version", () => {
  const of = (content_type: string, name: string) => {
    const onClose = vi.fn();
    renderWithQuery(
      <VersionViewDialog
        file={{ kind: "resource", id: "r1", name }}
        version={{ version: 7, content_type, size_bytes: 2048, created_by: "lee@example.com", created_at: "2026-12-20T08:39:00Z" }}
        onClose={onClose}
      />,
    );
    return onClose;
  };

  it("reads the text from the resource's own route", async () => {
    const onClose = of("text/csv", "locations.csv");
    const dialog = await screen.findByRole("dialog", { name: "Version 7" });
    fireEvent.click(await within(dialog).findByRole("radio", { name: "Code" }));
    expect(within(dialog).getByTestId("version-source")).toHaveTextContent("body of 7");
    expect(asked).toEqual(["/api/v1/resources/r1/versions/7/content"]);
    fireEvent.click(within(dialog).getAllByRole("button", { name: "Close" })[0]!);
    expect(onClose).toHaveBeenCalled();
  });

  it("draws one that is not text as the file's page does, with its download", async () => {
    of("image/png", "store.png");
    const preview = await screen.findByTestId("version-preview");
    await waitFor(() => expect(preview.querySelector("img")).toHaveAttribute("src", "/api/v1/resources/r1/versions/7/content"));
    expect(screen.getByRole("link", { name: "Download" })).toHaveAttribute("href", "/api/v1/resources/r1/versions/7/content");
    expect(screen.queryByTestId("version-source")).toBeNull();
    expect(asked).toEqual([]);
  });
});
