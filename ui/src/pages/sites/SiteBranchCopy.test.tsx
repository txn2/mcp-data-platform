import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { resetSitesMock } from "@/mocks/handlers/sites";
import { renderWithQuery, type SentRequest } from "@/test/applicationHarness";
import type { BranchCheck } from "@/api/portal/hooks/sites";
import { SiteRoutes } from "./SiteRoutes";
import { serveSites } from "./siteTestServer";
import { branchSteps } from "./SiteBranchSteps";

// Copying the original's changes into a branch, and the steps of an open
// branch (#3083); where a site is changed (#3082).

let sent: SentRequest[];

beforeEach(() => {
  resetSitesMock();
  sent = serveSites();
});
afterEach(() => vi.unstubAllGlobals());

function open(route: string) {
  const onNavigate = vi.fn();
  renderWithQuery(<SiteRoutes route={route} onNavigate={onNavigate} />);
  return onNavigate;
}

const posted = (path: string) => sent.filter((r) => r.method === "POST" && r.path === `/api/v1/portal/sites/${path}`).map((r) => r.body);

/** rewrite serves the mocks, changing one site's answer. */
async function rewrite(path: string, change: (body: Record<string, unknown>) => Record<string, unknown>) {
  const { handlers } = await import("@/mocks/handlers");
  const { getResponse } = await import("msw");
  vi.stubGlobal("fetch", async (input: string, init?: RequestInit) => {
    const url = new URL(input, window.location.origin);
    const res = (await getResponse(handlers, new Request(url, init))) ?? new Response("{}", { status: 404 });
    if (url.pathname !== path) return res;
    return Response.json(change(await res.json()));
  });
}

const steps = () => screen.getByTestId("branch-steps");

describe("copying the original's changes", () => {
  it("copies one file, then the rest, and the list and the steps follow", async () => {
    open("/sites/marketing-2026/release");
    expect(await screen.findByRole("button", { name: "Copy all 2 not changed here" })).toBeEnabled();
    expect(steps()).toHaveTextContent("2. Carry over marketing's changes3 of 3 not carried over");
    expect(screen.getByText(/A copy goes into this branch's dev as a new release\./)).toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: "Copy to branch: css/site.css" }));
    await waitFor(() => expect(screen.getByTestId("branch-change-css/site.css")).toHaveTextContent("The same"));
    expect(posted("marketing-2026/branch/copy")).toEqual([{ paths: ["css/site.css"] }]);
    expect(screen.getByRole("status")).toHaveTextContent("Copied 1 file into release 5 of this branch.");
    expect(steps()).toHaveTextContent("2 of 3 not carried over");

    fireEvent.click(screen.getByRole("button", { name: "Copy all 1 not changed here" }));
    await waitFor(() => expect(screen.getByTestId("branch-change-press/index.html")).toHaveTextContent("The same"));
    expect(posted("marketing-2026/branch/copy")[1]).toEqual({ all_unchanged: true });
    expect(screen.getByRole("status")).toHaveTextContent("Copied 1 file into release 6 of this branch.");
    expect(steps()).toHaveTextContent("1 of 3 not carried over: about.html, changed in both");
    expect(screen.queryByRole("button", { name: /^Copy all/ })).toBeNull();
  });

  it("asks before replacing a file the branch changed too", async () => {
    open("/sites/marketing-2026/release");
    fireEvent.click(await screen.findByRole("button", { name: "Replace with marketing's: about.html" }));
    let d = within(await screen.findByRole("dialog"));
    expect(d.getByText("Replace about.html in this branch?")).toBeInTheDocument();
    expect(d.getByText(/This branch changed about.html too\. Its version will be replaced with marketing's current one\./)).toBeInTheDocument();
    fireEvent.click(d.getByRole("button", { name: "Cancel" }));
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(posted("marketing-2026/branch/copy")).toEqual([]);

    fireEvent.click(screen.getByRole("button", { name: "Replace with marketing's: about.html" }));
    d = within(await screen.findByRole("dialog"));
    fireEvent.click(d.getByRole("button", { name: "Replace" }));
    await waitFor(() => expect(screen.getByTestId("branch-change-about.html")).toHaveTextContent("The same"));
    expect(posted("marketing-2026/branch/copy")).toEqual([{ paths: ["about.html"], replace: true }]);
  });

  it("shows a refusal in the server's words", async () => {
    const { handlers } = await import("@/mocks/handlers");
    const { getResponse } = await import("msw");
    vi.stubGlobal("fetch", async (input: string, init?: RequestInit) => {
      const url = new URL(input, window.location.origin);
      if (url.pathname.endsWith("/branch/copy")) return Response.json({ detail: "css/site.css was changed in this branch since you opened this page" }, { status: 422 });
      return (await getResponse(handlers, new Request(url, init))) ?? new Response("{}", { status: 404 });
    });
    open("/sites/marketing-2026/release");
    fireEvent.click(await screen.findByRole("button", { name: "Copy to branch: css/site.css" }));
    expect(await screen.findByTestId("branch-copy-error")).toHaveTextContent("css/site.css was changed in this branch since you opened this page");
  });

  it("offers no copy to someone who does not manage the original", async () => {
    await rewrite("/api/v1/portal/sites/marketing", (b) => ({ ...b, permissions: { manage: false, own: false, delete: false } }));
    open("/sites/marketing-2026/release");
    expect(await screen.findByTestId("branch-change-about.html")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /^Copy (to branch|all)/ })).toBeNull();
    expect(screen.queryByRole("button", { name: /^Replace with/ })).toBeNull();
    expect(screen.queryByText(/A copy goes into this branch's dev/)).toBeNull();
    expect(steps()).toBeInTheDocument();
  });

  it("shows neither the copy nor the steps on a branch that ended", async () => {
    open("/sites/holiday-pages/release");
    expect(await screen.findByTestId("branch-released")).toBeInTheDocument();
    expect(screen.queryByTestId("branch-steps")).toBeNull();
    expect(screen.queryByRole("button", { name: /^Copy (to branch|all)/ })).toBeNull();
    open("/sites/nav-experiment");
    expect(await screen.findAllByTestId("branch-banner")).not.toHaveLength(0);
    expect(screen.queryByTestId("branch-steps")).toBeNull();
  });

  it("shows the steps on the branch's first tab too", async () => {
    open("/sites/marketing-2026");
    const s = await screen.findByTestId("branch-steps");
    expect(s).toHaveTextContent("1. This branch has a release of its ownRelease 4");
    expect(s).toHaveTextContent("3. Missing pages2 pages have no page or redirect");
    expect(s).toHaveTextContent("4. Release into marketingLands in marketing's dev");
    expect(s).toHaveTextContent("5. Promote on marketingWhat visitors notice");
    open("/sites/marketing");
    await screen.findAllByText("How this site works");
    expect(screen.getAllByTestId("branch-steps")).toHaveLength(1);
  });
});

describe("the steps of a branch", () => {
  const c: BranchCheck = {
    branch: "b", branch_release: 0, original: "shop", start_release: 4, original_release: 6, original_environment: "prod", started_at: "2026-10-14T00:00:00Z",
    changes: [], changes_total: 0, missing_pages: [], missing_total: 0,
  };
  it("are done from what the check knows", () => {
    expect(branchSteps(c).map((s) => [s.state, s.note])).toEqual([
      ["todo", "Publish to this branch's dev first"],
      ["done", "No changes on shop"],
      ["done", "Every page has a page or redirect"],
      ["next", "Lands in shop's dev"],
      ["next", "What visitors notice"],
    ]);
    const all = { ...c, branch_release: 3, changes: [{ path: "a", there: "changed" as const, here: "same" as const }], changes_total: 1 };
    expect(branchSteps(all)[1]).toEqual({ state: "done", title: "Carry over shop's changes", note: "All 1 the same" });
    const one = { ...c, missing_pages: [{ page: "/a/", redirect_to: "", left_gone: false }, { page: "/b/", redirect_to: "", left_gone: true }], missing_total: 2 };
    expect(branchSteps(one)[2]).toEqual({ state: "todo", title: "Missing pages", note: "1 page has no page or redirect" });
  });
});

describe("where a site is changed (#3082)", () => {
  it("says it once on the site's page", async () => {
    open("/sites/marketing");
    expect(await screen.findByText("You change this site here: ask an agent to edit dev, or edit its files in Files. Nothing needs to be downloaded first.")).toBeInTheDocument();
    expect(screen.queryByText(/working copy/i)).toBeNull();
  });

  it("starts a site with no release either way", async () => {
    await rewrite("/api/v1/portal/sites/marketing", (b) => ({
      ...b,
      environments: (b.environments as { name: string; release: number }[]).map((e) => ({ ...e, release: 0 })),
    }));
    const onNavigate = open("/sites/marketing");
    const card = within(await screen.findByTestId("no-release"));
    expect(card.getByText(/Publish makes the first release from files you already have elsewhere\./)).toBeInTheDocument();
    fireEvent.click(card.getByRole("button", { name: "Edit in Files" }));
    expect(onNavigate).toHaveBeenCalledWith("/sites/marketing/files");
    fireEvent.click(card.getByRole("button", { name: "Publish" }));
    expect(await screen.findByRole("dialog")).toHaveTextContent("Publish to dev");
  });

  it("sends a change to Files from the Upload tab", async () => {
    const onNavigate = open("/sites/marketing");
    fireEvent.click(await within(await screen.findByTestId("env-dev")).findByRole("button", { name: "Publish" }));
    const d = within(await screen.findByRole("dialog"));
    const note = /For files that already exist somewhere else\. To change marketing as it is now, edit it in/;
    expect(d.getByText(note)).toBeInTheDocument();
    fireEvent.mouseDown(d.getByRole("tab", { name: "Bucket prefix" }));
    fireEvent.click(d.getByRole("tab", { name: "Bucket prefix" }));
    await waitFor(() => expect(d.queryByText(note)).toBeNull());
    fireEvent.mouseDown(d.getByRole("tab", { name: "Upload" }));
    fireEvent.click(d.getByRole("tab", { name: "Upload" }));
    fireEvent.click(await d.findByRole("button", { name: "Files" }));
    expect(onNavigate).toHaveBeenCalledWith("/sites/marketing/files");
  });

  it("says what a branch is for where one is started, and how one is edited", async () => {
    open("/sites/marketing");
    fireEvent.click(await screen.findByRole("button", { name: "New branch" }));
    const d = within(await screen.findByRole("dialog"));
    expect(d.getByText(/A branch is a separate copy of the site for a change that takes long enough for marketing to move on meanwhile, such as a redesign\. For a smaller change, edit marketing's dev\./)).toBeInTheDocument();
    expect(d.getByText("With changes made and checked in dev, not yet promoted")).toBeInTheDocument();
    open("/sites/marketing/branches");
    expect(await screen.findByText("A branch is edited the same way, here, in its own dev. When it is ready, release it into marketing.")).toBeInTheDocument();
  });
});
