import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { AssetVersion } from "@/api/portal/types";
import { VersionHistoryPanel } from "./VersionHistoryPanel";
import { comparable, hasRenderedText, renderedText } from "./VersionCompareDialog";

// Comparing an asset's versions on its page (#2600): each older version against
// the current one, the current one against the one before, any two, the
// rendered words of an HTML asset, and never a version that holds only part
// of its content, nor a binary asset.

const CONTENT: Record<number, string> = {
  1: "<h2>Open items</h2>\n<ul>\n<li>Renewal is due on March 1.</li>\n</ul>\n",
  2: "<h2>Open items</h2>\n<ul>\n<li>Renewal is due on March 1.</li>\n<li>They asked for SSO.</li>\n</ul>\n",
  3: "<h2>Open items</h2>\n<ul>\n<li>Renewal is due on February 15.</li>\n<li>They asked for SSO.</li>\n</ul>\n",
};

function version(n: number, metadata?: Record<string, unknown>): AssetVersion {
  return {
    id: `v${n}`,
    asset_id: "a1",
    version: n,
    s3_key: `k${n}`,
    s3_bucket: "b",
    content_type: "text/html",
    size_bytes: 1024,
    created_by: "dana@example.com",
    change_summary: `Edit ${n}`,
    created_at: "2026-11-10T10:00:00Z",
    metadata,
  };
}

function show(contentType: string, versions: AssetVersion[]) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={qc}>
      <VersionHistoryPanel versions={versions} currentVersion={3} isLoading={false} compare={{ assetId: "a1", assetName: "Call prep", contentType }} />
    </QueryClientProvider>,
  );
}

beforeEach(() => {
  vi.stubGlobal(
    "fetch",
    vi.fn((input: RequestInfo | URL) => {
      const m = /\/versions\/(\d+)\/content/.exec(String(input));
      const body = m ? CONTENT[Number(m[1])] : undefined;
      return Promise.resolve(body === undefined ? new Response("missing", { status: 404 }) : new Response(body, { status: 200 }));
    }),
  );
});

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe("comparing an asset's versions", () => {
  it("shows only what changed between an older version and the current one, with the counts", async () => {
    show("text/html", [version(3), version(2), version(1)]);
    expect(screen.getByRole("button", { name: "What changed in version 3" })).toBeInTheDocument();
    fireEvent.keyDown(screen.getByRole("button", { name: "More for version 2" }), { key: "Enter" });
    fireEvent.click(await screen.findByRole("menuitem", { name: /Compare with current/ }));
    expect(await screen.findByTestId("version-compare-stats")).toHaveTextContent("1 added, 1 removed");
    fireEvent.click(screen.getByRole("radio", { name: "Code" }));
    const lines = screen.getByTestId("version-compare-lines").textContent ?? "";
    expect(lines).toContain("−<li>Renewal is due on March 1.</li>");
    expect(lines).toContain("+<li>Renewal is due on February 15.</li>");
  });

  it("compares any two versions, the rendered words first, and never one with itself", async () => {
    show("text/html", [version(3), version(2), version(1)]);
    fireEvent.click(screen.getByRole("button", { name: "Compare" }));
    fireEvent.click(await screen.findByRole("button", { name: /^Before: Version 2/ }));
    const chooser = await screen.findByRole("dialog", { name: "Choose the version before" });
    const same = within(chooser).getByRole("button", { name: /^Version 3/ });
    expect(same).toHaveTextContent("Already on the other side");
    fireEvent.click(same);
    expect(chooser).toBeInTheDocument();
    fireEvent.click(within(chooser).getByRole("button", { name: /^Version 1/ }));
    expect(await screen.findByTestId("version-compare-stats")).toHaveTextContent("2 added, 1 removed");
    const lines = screen.getByTestId("version-compare-lines").textContent ?? "";
    expect(lines).toContain("+Renewal is due on February 15.");
    expect(lines).not.toContain("<li>");
  });

  it("says which version could not be read, and tries again", async () => {
    show("text/html", [version(8), version(2)]);
    fireEvent.click(screen.getByRole("button", { name: "Compare" }));
    expect(await screen.findByText("Version 8 could not be read.")).toBeInTheDocument();
    expect(screen.getByText("Version 2 is fine.")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Try again" })).toBeInTheDocument();
  });

  it("says when nothing changed, and when only the design did", async () => {
    CONTENT[4] = CONTENT[3]!.replace("<ul>", '<ul class="wide">');
    CONTENT[5] = CONTENT[4];
    show("text/html", [version(5), version(4), version(3)]);
    fireEvent.click(screen.getByRole("button", { name: "What changed in version 5" }));
    expect(await screen.findByText("These two are the same")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Done" }));
    fireEvent.click(screen.getByRole("button", { name: "What changed in version 4" }));
    expect(await screen.findByText(/Only the design is different: 1 line was changed in the code/)).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "See the code" }));
    expect(screen.getByTestId("version-compare-lines")).toHaveTextContent('<ul class="wide">');
  });

  it("says a version holding part of its content cannot be compared", () => {
    show("text/html", [version(3), version(2, { truncated: true, limit_applied: 100000, limit_unit: "rows" }), version(1)]);
    expect(screen.getByTestId("version-incomplete-2")).toHaveTextContent("The export that made it stopped at its row limit of 100,000, so only part was kept. It can be opened but not compared.");
    expect(screen.queryByRole("button", { name: "What changed in version 2" })).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "What changed in version 3" }));
    expect(screen.getByRole("button", { name: /^Before: Version 1/ })).toBeInTheDocument();
  });

  it("shows both pictures, and offers both files of what it cannot compare, without reading them", async () => {
    const image = [version(3), version(2)].map((v) => ({ ...v, content_type: "image/png" }));
    show("image/png", image);
    fireEvent.click(screen.getByRole("button", { name: "Compare" }));
    await waitFor(() => expect(screen.getByTestId("version-compare").querySelectorAll("figure img")).toHaveLength(2));
    cleanup();
    show("application/pdf", [version(3), version(2)]);
    fireEvent.click(screen.getByRole("button", { name: "Compare" }));
    expect(screen.getByText("These files cannot be compared here")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Version 2" })).toBeInTheDocument();
    expect(fetch).not.toHaveBeenCalled();
  });
});

describe("the compare helpers", () => {
  it("reads text assets as comparable and markup as having rendered text", () => {
    expect(comparable("text/csv")).toBe(true);
    expect(comparable("application/json")).toBe(true);
    expect(comparable("image/svg+xml")).toBe(true);
    expect(comparable("application/sql")).toBe(true);
    expect(comparable("application/octet-stream", "stores.csv")).toBe(true);
    expect(comparable("application/pdf")).toBe(false);
    expect(hasRenderedText("text/html")).toBe(true);
    expect(hasRenderedText("text/csv")).toBe(false);
  });

  it("keeps one block a line and drops scripts and styles", () => {
    expect(renderedText("<style>p{}</style><h1>Title</h1><p>One  <b>two</b></p><script>x()</script>line<br>next")).toBe(
      "Title\nOne two\nline\nnext",
    );
  });
});
