import { describe, it, expect, vi, afterEach, beforeEach } from "vitest";
import { screen, fireEvent, waitFor, within } from "@testing-library/react";
import { resetSitesMock } from "@/mocks/handlers/sites";
import { renderWithQuery, signIn } from "@/test/applicationHarness";
import { SiteDetailPage } from "./SiteDetailPage";
import { defaultSaveAs, splitSaveAs } from "./SiteReleaseDownload";
import { serveSites } from "./siteTestServer";

// #3091: the Releases tab reads 20 releases at a time from the server, newest
// first, and pages with Previous and Next over the server's total; finding and
// the environment filter page the same way. #3093: someone who can edit the
// site downloads a release from its row: the dialog files a zip in their
// Resources, says what it left out, and refuses a name already taken.

afterEach(() => vi.unstubAllGlobals());
beforeEach(() => resetSitesMock());

/** A page of n releases from top down, as the server answers it. */
function releasePage(top: number, n: number) {
  return Array.from({ length: n }, (_, i) => ({
    id: `rel_${top - i}`, number: top - i, source: "files (1)", note: `Release ${top - i}`, file_count: 1, total_bytes: 10, redirects: [],
    created_by: "ana@example.com", created_at: "2026-12-15T09:12:00Z", served_in: top - i === 300 ? ["dev"] : top - i === 298 ? ["stage", "prod"] : [], kept_by: [],
  }));
}

/** serveThreeHundred answers the release list as a site of 300 releases would, and the rest from the mocks. */
function serveThreeHundred() {
  const sent = serveSites();
  const mocks = globalThis.fetch;
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: string, init?: RequestInit) => {
      const url = new URL(input, window.location.origin);
      if (url.pathname.endsWith("/releases") && (init?.method ?? "GET") === "GET") {
        sent.push({ method: "GET", path: url.pathname + url.search, body: undefined });
        const offset = Number(url.searchParams.get("offset") ?? 0);
        const limit = Number(url.searchParams.get("limit") ?? 20);
        return new Response(JSON.stringify({ releases: releasePage(300 - offset, limit), total: 300, limit, offset }), { status: 200, headers: { "Content-Type": "application/json" } });
      }
      return mocks(input, init);
    }),
  );
  return sent;
}

function releasesTab(site = "marketing", admin = true) {
  const onNavigate = vi.fn();
  signIn("admin@example.com", admin);
  renderWithQuery(<SiteDetailPage site={site} tab="releases" onNavigate={onNavigate} />);
  return onNavigate;
}

describe("the paged release list (#3091)", () => {
  it("loads the first 20 from the server, not every release, and pages with Next and Previous", async () => {
    const sent = serveThreeHundred();
    releasesTab();
    expect(await screen.findByTestId("release-300")).toBeInTheDocument();
    expect(screen.getByTestId("release-281")).toBeInTheDocument();
    expect(screen.queryByTestId("release-280")).toBeNull();
    const pager = screen.getByTestId("release-pager");
    expect(pager).toHaveTextContent("1–20 of 300");
    const firstList = sent.filter((r) => r.path.includes("/releases?"));
    expect(firstList[0]?.path).toContain("limit=20");
    expect(firstList[0]?.path).not.toContain("offset");
    expect(within(pager).getByRole("button", { name: "Previous" })).toBeDisabled();

    fireEvent.click(within(pager).getByRole("button", { name: "Next" }));
    expect(await screen.findByTestId("release-280")).toBeInTheDocument();
    expect(screen.getByTestId("release-pager")).toHaveTextContent("21–40 of 300");
    expect(sent.some((r) => r.path.includes("offset=20") && r.path.includes("limit=20"))).toBe(true);

    fireEvent.click(within(screen.getByTestId("release-pager")).getByRole("button", { name: "Previous" }));
    expect(await screen.findByTestId("release-300")).toBeInTheDocument();
  });

  it("shows under each number the environments serving it now", async () => {
    serveThreeHundred();
    releasesTab();
    const row = await screen.findByTestId("release-298");
    expect(within(row).getByText("stage")).toBeInTheDocument();
    expect(within(row).getByText("prod")).toBeInTheDocument();
    expect(within(screen.getByTestId("release-299")).queryByText("prod")).toBeNull();
  });

  it("asks the server for an environment's releases, and starts again at the first page", async () => {
    const sent = serveThreeHundred();
    releasesTab();
    await screen.findByTestId("release-300");
    fireEvent.click(within(screen.getByTestId("release-pager")).getByRole("button", { name: "Next" }));
    await screen.findByTestId("release-280");
    fireEvent.click(screen.getByRole("combobox", { name: "Show" }));
    fireEvent.click(await screen.findByRole("option", { name: "Served in prod" }));
    await waitFor(() => expect(sent.some((r) => r.path.includes("environment=prod") && !r.path.includes("offset"))).toBe(true));
  });

  it("pages what a find matches from the server", async () => {
    const sent = serveSites();
    releasesTab();
    await screen.findByTestId("release-12");
    fireEvent.change(screen.getByLabelText("Find a release"), { target: { value: "pricing" } });
    await waitFor(() => expect(sent.some((r) => r.path.includes("find=pricing") && r.path.includes("limit=20"))).toBe(true));
    expect(await screen.findByTestId("release-pager")).toHaveTextContent("of");
  });
});

describe("Download release (#3093)", () => {
  it("is on a row only for someone who can edit the site", async () => {
    serveSites();
    releasesTab("docs", false);
    await screen.findByTestId("release-12");
    expect(screen.queryByRole("button", { name: "Download release 12" })).toBeNull();
  });

  it("files the pages as served in the person's Resources and says what it left out", async () => {
    const sent = serveSites();
    const onNavigate = releasesTab();
    fireEvent.click(await screen.findByRole("button", { name: "Download release 12" }));
    const dialog = await screen.findByRole("dialog");
    expect(within(dialog).getByText("Download release 12")).toBeInTheDocument();
    expect(within(dialog).getByText("The pages as served")).toBeInTheDocument();
    expect(within(dialog).getByText(/are not part of a release, so they are not in the/)).toHaveTextContent("Newsroom/live");
    expect(within(dialog).getByLabelText("Save in Resources as")).toHaveValue("exports/sites/marketing/marketing-12.zip");
    expect(within(dialog).getByText("In your library. Nobody else sees it until you share it.")).toBeInTheDocument();

    fireEvent.click(within(dialog).getByRole("button", { name: "Download" }));
    expect(await within(dialog).findByText("Release 12 is in Resources")).toBeInTheDocument();
    expect(within(dialog).getByText(/marketing-12.zip · 61 files/)).toBeInTheDocument();
    expect(within(dialog).getByText(/Left out: 25 pages from the content folder/)).toBeInTheDocument();
    const posted = sent.find((r) => r.method === "POST" && r.path.endsWith("/releases/12/export"));
    expect(posted?.body).toEqual({ rendered: true, path: "exports/sites/marketing", filename: "marketing-12.zip" });
    await waitFor(() => expect(sent.some((r) => r.path.endsWith("/res_export/content"))).toBe(true));

    fireEvent.click(within(dialog).getByRole("button", { name: "Open in Resources" }));
    expect(onNavigate).toHaveBeenCalledWith("/resources/res_export");
  });

  it("names the source zip apart, and shows a name already taken as the refusal", async () => {
    const sent = serveSites();
    releasesTab();
    fireEvent.click(await screen.findByRole("button", { name: "Download release 12" }));
    const dialog = await screen.findByRole("dialog");
    fireEvent.click(within(dialog).getByLabelText(/The source files/));
    expect(within(dialog).getByLabelText("Save in Resources as")).toHaveValue("exports/sites/marketing/marketing-12-source.zip");
    fireEvent.change(within(dialog).getByLabelText("Save in Resources as"), { target: { value: "exports/sites/marketing/taken.zip" } });
    fireEvent.click(within(dialog).getByRole("button", { name: "Download" }));
    expect(await within(dialog).findByText("The release was not downloaded")).toBeInTheDocument();
    expect(within(dialog).getByText("A file named taken.zip is already in exports/sites/marketing. Choose another name.")).toBeInTheDocument();
    expect(sent.find((r) => r.method === "POST" && r.path.endsWith("/export"))?.body).toEqual({ rendered: false, path: "exports/sites/marketing", filename: "taken.zip" });
    expect(sent.some((r) => r.path.endsWith("/content"))).toBe(false);
  });

  it("splits the name into its folder and file", () => {
    expect(splitSaveAs("/exports/sites/a/a-1.zip")).toEqual({ path: "exports/sites/a", filename: "a-1.zip" });
    expect(splitSaveAs("a-1.zip")).toEqual({ path: "", filename: "a-1.zip" });
    expect(defaultSaveAs("acme-docs", 298, true)).toBe("exports/sites/acme-docs/acme-docs-298.zip");
  });
});
