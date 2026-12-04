import { describe, it, expect, vi, afterEach, beforeEach } from "vitest";
import { screen, fireEvent, waitFor, within } from "@testing-library/react";
import { resetSitesMock } from "@/mocks/handlers/sites";
import { renderWithQuery, signIn } from "@/test/applicationHarness";
import { SiteDetailPage } from "./SiteDetailPage";
import { SiteReleasePage } from "./SiteReleasePage";
import { moveLines } from "./SiteReleaseMoves";
import { changeFrom, changedFigure, filesFigure, signedBytes, sizeFigure } from "./releaseFormat";
import { serveSites } from "./siteTestServer";

// #2895: the Releases tab is one row per release, the whole row a link to its
// page, with the note cut to two lines, the changes from the release before,
// who published it and when; a Show filter and a find box narrow it. A
// release's page shows its figures, its note in full, every move that put it
// into an environment or took it out, and its changes from the release
// before, a release published whole included.

afterEach(() => vi.unstubAllGlobals());
beforeEach(() => resetSitesMock());

function releasesTab(onNavigate = vi.fn()) {
  serveSites();
  signIn("admin@example.com", true);
  renderWithQuery(<SiteDetailPage site="marketing" tab="releases" onNavigate={onNavigate} />);
  return onNavigate;
}

describe("the Releases tab (#2895)", () => {
  it("draws each release as one row naming its changes, when and by whom", async () => {
    releasesTab();
    const twelve = await screen.findByTestId("release-12");
    expect(within(twelve).getByTestId("release-changes-count")).toHaveTextContent("+1 ~2 −1");
    expect(within(twelve).getByTestId("release-changes-count")).toHaveTextContent("from 11");
    expect(within(twelve).getByTestId("release-published")).toHaveTextContent("jane.doe@example.com");
    expect(within(twelve).getByTestId("release-note")).toHaveClass("line-clamp-2");
    expect(within(screen.getByTestId("release-9")).getByTestId("release-changes-count")).toHaveTextContent("—");
    expect(within(screen.getByTestId("release-9")).getByTestId("release-changes-count")).toHaveTextContent("release 8’s files were removed");
  });

  it("opens a release from anywhere on its row, and keeps a new tab's address", async () => {
    const onNavigate = releasesTab();
    const row = await screen.findByTestId("release-11");
    expect(row).toHaveAttribute("href", "/portal/sites/marketing/releases/11");
    fireEvent.click(within(row).getByTestId("release-published"));
    expect(onNavigate).toHaveBeenCalledWith("/sites/marketing/releases/11");
    onNavigate.mockClear();
    fireEvent.click(row, { metaKey: true });
    expect(onNavigate).not.toHaveBeenCalled();
  });

  it("finds releases by note or file, and shows those an environment served", async () => {
    releasesTab();
    await screen.findByTestId("release-12");
    fireEvent.change(screen.getByLabelText("Find a release"), { target: { value: "pricing" } });
    await waitFor(() => expect(screen.queryByTestId("release-11")).toBeNull());
    expect(screen.getByTestId("release-12")).toBeInTheDocument();
    fireEvent.change(screen.getByLabelText("Find a release"), { target: { value: "nothing like it" } });
    expect(await screen.findByText("No release matches.")).toBeInTheDocument();
  });
});

describe("a release's page (#2895)", () => {
  function page(n: number) {
    serveSites();
    signIn("admin@example.com", true);
    renderWithQuery(<SiteReleasePage site="marketing" number={n} onNavigate={vi.fn()} />);
  }

  it("names who published it, its figures, and every move", async () => {
    page(11);
    expect(await screen.findByTestId("release-byline")).toHaveTextContent("by jane.doe@example.com · patch index.html · based on release 10");
    expect(screen.getByTestId("figure-changed")).toHaveTextContent("4 files");
    expect(screen.getByTestId("figure-changed")).toHaveTextContent("2 changed, 1 added, 1 deleted");
    expect(screen.getByTestId("figure-size")).toHaveTextContent("+2 KiB from release 10");
    const moves = screen.getByTestId("release-moves");
    expect(moves).toHaveTextContent("Published to dev");
    expect(moves).toHaveTextContent("Promoted to stage");
    expect(moves).toHaveTextContent("accepted by the person when their agent asked");
    expect(moves).toHaveTextContent("Replaced in dev by release 12");
    expect(await screen.findByText("Changes from release 10")).toBeInTheDocument();
  });

  it("compares a release published whole with the release before it", async () => {
    page(10);
    expect(await screen.findByTestId("release-byline")).toHaveTextContent("upload · published whole");
    expect(await screen.findByText("Changes from release 9 (the release before it)")).toBeInTheDocument();
  });

  it("keeps a removed release's figures and history, with no files or actions", async () => {
    page(8);
    expect(await screen.findByTestId("release-removed")).toHaveTextContent("Release 8 was removed");
    expect(screen.getByTestId("figure-files")).toHaveTextContent("Files removed; counts kept");
    expect(screen.getByTestId("release-moves")).toHaveTextContent("Removed by the daily cleanup");
    expect(screen.queryByText(/^All .* files$/)).toBeNull();
    expect(screen.queryByRole("button", { name: /Promote/ })).toBeNull();
    expect(screen.queryByLabelText("Compare with")).toBeNull();
  });
});

describe("release wording (#2895)", () => {
  const base = { number: 7, file_count: 214, total_bytes: 3_400_000, pruned: false };
  it("reads changes against the release before", () => {
    expect(changeFrom({ number: 1 })).toBe("first release");
    expect(changeFrom({ number: 7, changes: { added: 0, changed: 2, removed: 0, size_change: 0 } })).toBe("from 6");
    expect(changedFigure({ ...base, number: 1 })).toEqual({ label: "Files added", value: "214 files", sub: "First release" });
    expect(changedFigure(base).value).toBe("—");
    expect(filesFigure({ ...base, changes: { added: 1, changed: 0, removed: 0, size_change: -42 } }).sub).toBe("+1 from release 6");
    expect(sizeFigure({ ...base, changes: { added: 0, changed: 1, removed: 0, size_change: -2048 } }).sub).toBe("−2 KiB from release 6");
    expect(signedBytes(0)).toBe("No change");
  });

  it("lists a release's moves oldest first, then where each environment stands", () => {
    const at = "2026-12-03T16:12:00Z";
    const lines = moveLines(
      {
        number: 7,
        pruned: false,
        deployments: [
          { environment: "dev", action: "publish", from_release: 7, to_release: 8, actor: "sam@example.com", created_at: at },
          { environment: "prod", action: "promote", from_release: 6, to_release: 7, actor: "sam@example.com", decided_by: "approval", created_at: at },
          { environment: "dev", action: "publish", from_release: 6, to_release: 7, actor: "sam@example.com", created_at: at },
        ],
      },
      { environments: [{ name: "dev", release: 8 }, { name: "prod", release: 7 }] as never },
    );
    expect(lines.map((l) => l.what)).toEqual(["Published to dev", "Promoted to prod", "Replaced in dev by release 8", "Not in dev", "Serving in prod now"]);
    expect(lines[1]!.meta).toContain("approved by a person in Approvals");
    expect(lines[3]!.meta).toBe("dev serves release 8");
  });
});
