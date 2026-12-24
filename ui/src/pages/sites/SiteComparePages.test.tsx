import { describe, it, expect, vi, afterEach, beforeEach } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse, getResponse } from "msw";
import { handlers } from "@/mocks/handlers";
import { resetSitesMock } from "@/mocks/handlers/sites";
import { renderWithQuery, signIn } from "@/test/applicationHarness";
import { ComparePages } from "./SiteComparePages";
import { SiteReleasePage } from "./SiteReleasePage";
import { UnifiedDiff } from "./SiteDiff";
import { serveSites } from "./siteTestServer";

// #3571: a release's page shows what changed in the pages it serves from the
// release compared with: the counts of the whole site, the paths in three
// groups with the first differing lines, and one page's whole change.

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});
beforeEach(() => resetSitesMock());

function compare() {
  const sent = serveSites();
  renderWithQuery(<ComparePages site="marketing" from={11} to={12} title="Changes from release 11" />);
  return sent;
}

describe("comparing two releases' pages (#3571)", () => {
  it("shows the counts and the groups, a different page with its lines from each side", async () => {
    compare();
    const counts = await screen.findByTestId("compare-counts");
    expect(counts).toHaveTextContent("Different3Added1Removed1Whitespace only41Identical15");

    const different = await screen.findByRole("region", { name: "Different" });
    const row = within(different).getByText("pricing/index.html").closest("li")!;
    expect(row).toHaveTextContent("Before, line 88<footer>Open daily, 9 to 5</footer>");
    expect(row).toHaveTextContent("After, line 88 <footer>Open weekdays, 9 to 5</footer>");
    const image = within(different).getByText("images/hero.webp").closest("li")!;
    expect(image).toHaveTextContent("Not a text file");
    expect(within(image).queryByRole("button")).toBeNull();

    const moved = screen.getByRole("region", { name: "Added or removed" });
    expect((await within(moved).findByText("images/logo-2026.svg")).closest("li")).toHaveTextContent("Added");
    expect(within(moved).getByText("images/logo.svg").closest("li")).toHaveTextContent("Removed");
    expect(screen.getByRole("region", { name: "Redirects" })).toHaveTextContent("/a → /b (301)Added");
  });

  it("reads the pages that differ in whitespace alone when they are opened, a part at a time", async () => {
    const sent = compare();
    const group = await screen.findByRole("region", { name: "Whitespace only" });
    const asked = () => sent.filter((r) => r.path.includes("change=whitespace")).length;
    expect(asked()).toBe(0);
    fireEvent.click(within(group).getByRole("button", { name: /Whitespace only/ }));
    expect(await within(group).findByText("guides/guide-25/index.html")).toBeInTheDocument();
    expect(within(group).queryByText("guides/guide-26/index.html")).toBeNull();
    fireEvent.click(within(group).getByRole("button", { name: "Load more (16 paths left)" }));
    expect(await within(group).findByText("guides/guide-41/index.html")).toBeInTheDocument();
    expect(within(group).queryByRole("button", { name: /Load more/ })).toBeNull();
    expect(asked()).toBe(2);

    fireEvent.click(within(group).getByRole("button", { name: "View change to guides/guide-01/index.html" }));
    expect(await within(await screen.findByRole("dialog")).findByText("Only whitespace differs.")).toBeInTheDocument();
  });

  it("opens a page's whole change", async () => {
    compare();
    fireEvent.click(await screen.findByRole("button", { name: "View change to pricing/index.html" }));
    const dialog = await screen.findByRole("dialog");
    expect(dialog).toHaveTextContent("pricing/index.html, release 11 to 12");
    expect(await within(dialog).findByTestId("file-diff")).toHaveTextContent("Open weekdays, 9 to 5");
    fireEvent.click(within(dialog).getAllByRole("button", { name: "Close" })[0]!);
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  });

  it("says why a removed release is not compared", async () => {
    serveSites();
    renderWithQuery(<ComparePages site="marketing" from={8} to={12} title="Changes from release 8" />);
    expect(await screen.findByText("release 8 was removed by the release limit, so it cannot be compared")).toBeInTheDocument();
  });
});

describe("what a comparison says when there is little to show (#3571)", () => {
  /** answer serves one comparison and one page's change in place of the mock's. */
  function answer(comparison: object, diff: object = {}) {
    const own = [
      http.get("*/compare-pages", () =>
        HttpResponse.json({ counts: { different: 0, added: 0, removed: 0, whitespace: 0, identical: 9 }, pages: [], total: 0, redirects_added: [], redirects_removed: [], ...comparison }),
      ),
      http.get("*/compare-pages/diff", () => HttpResponse.json({ path: "a.html", change: "different", diff: "", truncated: false, ...diff })),
      ...handlers,
    ];
    vi.stubGlobal("fetch", vi.fn(async (input: string, init?: RequestInit) => getResponse(own, new Request(new URL(input, window.location.origin), init))));
    renderWithQuery(<ComparePages site="marketing" from={1} to={2} title="Changes from release 1" />);
  }

  it("says two releases that serve the same are the same, and what it left out", async () => {
    answer({ left_out: "Pages made from content records are not compared." });
    expect(await screen.findByText("Every page and file is the same in both releases.")).toBeInTheDocument();
    expect(screen.getByText("Pages made from content records are not compared.")).toBeInTheDocument();
    expect(screen.queryByRole("region")).toBeNull();
  });

  it("says a long change is cut", async () => {
    answer(
      { counts: { different: 1, added: 0, removed: 0, whitespace: 0, identical: 0 }, pages: [{ path: "a.html", change: "different" }], total: 1 },
      { truncated: true, diff: "@@ -1 +1 @@\n-a\n+b\n" },
    );
    fireEvent.click(await screen.findByRole("button", { name: "View change to a.html" }));
    expect(await screen.findByText("The change is longer than this. The first 256 KB is shown.")).toBeInTheDocument();
  });
});

describe("who sees what changed in a page (#3571)", () => {
  it("shows it on the release's page to someone who manages the site", async () => {
    serveSites();
    signIn("admin@example.com", true);
    renderWithQuery(<SiteReleasePage site="marketing" number={12} onNavigate={vi.fn()} />);
    expect(await screen.findByTestId("compare-counts")).toBeInTheDocument();
    expect(screen.queryByTestId("release-changes")).toBeNull();
  });
});

describe("a change as lines", () => {
  it("keeps a changed line that begins with two dashes or pluses", () => {
    render(<UnifiedDiff text={"--- a release 1\n+++ a release 2\n@@ -1,2 +1,2 @@\n---accent: red;\n+++count;\n"} />);
    const diff = screen.getByTestId("file-diff");
    expect(diff).toHaveTextContent("--accent: red;");
    expect(diff).toHaveTextContent("++count;");
    expect(diff).not.toHaveTextContent("release");
  });
});
