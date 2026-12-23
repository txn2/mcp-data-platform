import { beforeEach, describe, expect, it, vi, afterEach } from "vitest";
import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { resetSitesMock } from "@/mocks/handlers/sites";
import { renderWithQuery, type SentRequest } from "@/test/applicationHarness";
import { SiteRoutes } from "./SiteRoutes";
import { serveSites } from "./siteTestServer";
import { changesSummary, missingSummary, startedFrom, statusNote } from "./branchFormat";
import { branchSource, keptByLabel } from "./releaseFormat";
import { day } from "./siteFormat";

// A site's branches in the portal (#2893): the list on the original, starting
// one, a branch's checks, releasing it and closing it, and an ended branch
// that offers no change.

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

const posted = (path: string) => sent.filter((r) => r.method !== "GET" && r.path === `/api/v1/portal/sites/${path}`).map((r) => r.body);

describe("the original's page", () => {
  it("lists its branches with what each started from and how it stands", async () => {
    const onNavigate = open("/sites/marketing/branches");
    const row = await screen.findByTestId("branch-marketing-2026");
    expect(row).toHaveTextContent("Redesign for next year");
    expect(row).toHaveTextContent("prod release 9");
    expect(row).toHaveTextContent("ana.lopez@example.com");
    expect(row).toHaveTextContent("Open3 releases since");
    expect(screen.getByTestId("branch-holiday-pages")).toHaveTextContent("Releasedas release 5");
    expect(screen.getByTestId("branch-nav-experiment")).toHaveTextContent("Closed");
    fireEvent.click(within(row).getByRole("link", { name: "marketing-2026" }));
    expect(onNavigate).toHaveBeenCalledWith("/sites/marketing-2026");
  });

  it("says so when there are none", async () => {
    open("/sites/annual-report/branches");
    expect(await screen.findByText("No branches yet.")).toBeInTheDocument();
  });

  it("offers neither the tab nor New branch to someone who only views it", async () => {
    open("/sites/docs/branches");
    expect(await screen.findByRole("heading", { name: "docs" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "New branch" })).toBeNull();
    expect(screen.queryByRole("tab", { name: "Branches" })).toBeNull();
    expect(screen.queryByTestId("branch-list")).toBeNull();
  });
});

describe("New branch", () => {
  async function dialog(name: string, description = "") {
    const onNavigate = open("/sites/marketing");
    fireEvent.click(await screen.findByRole("button", { name: "New branch" }));
    const d = within(await screen.findByRole("dialog"));
    fireEvent.change(d.getByLabelText("Name"), { target: { value: name } });
    fireEvent.change(d.getByLabelText("Description"), { target: { value: description } });
    return { d, onNavigate };
  }

  it("starts from prod unless told otherwise, and opens the branch", async () => {
    const { d, onNavigate } = await dialog("spring-pages");
    expect(d.getByRole("radio", { name: /prod, release 9/ })).toBeChecked();
    expect(d.getByText("What people see at example.com now")).toBeInTheDocument();
    expect(d.getByText(/People with access to marketing don't get access/)).toBeInTheDocument();
    fireEvent.click(d.getByRole("radio", { name: /dev, release 12/ }));
    expect(await d.findByText("Preview address spring-pages--dev.pages.example.net")).toBeInTheDocument();
    fireEvent.click(d.getByRole("button", { name: "Create branch" }));
    await waitFor(() => expect(onNavigate).toHaveBeenCalledWith("/sites/spring-pages"));
    expect(posted("marketing/branches")).toEqual([{ name: "spring-pages", description: "", from: "dev" }]);
  });

  it("names the folders the caller cannot read", async () => {
    const { d } = await dialog("spring-pages", "with a private folder");
    await waitFor(() => expect(d.getByRole("button", { name: "Create branch" })).toBeEnabled());
    fireEvent.click(d.getByRole("button", { name: "Create branch" }));
    expect(await screen.findByText("/private/")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Open spring-pages" })).toBeInTheDocument();
  });

  it("refuses a name in use before it is sent", async () => {
    const { d } = await dialog("marketing");
    expect(await d.findByText(/exists\. Choose another name/)).toBeInTheDocument();
    expect(d.getByRole("button", { name: "Create branch" })).toBeDisabled();
  });

  it("offers only what the site has to start from", async () => {
    open("/sites/annual-report");
    fireEvent.click(await screen.findByRole("button", { name: "New branch" }));
    const d = within(await screen.findByRole("dialog"));
    expect(d.getAllByRole("radio")).toHaveLength(2);
    expect(d.getByRole("radio", { name: /dev, release 2/ })).toBeChecked();
  });
});

describe("a branch's page", () => {
  it("names its original and cannot be branched", async () => {
    const onNavigate = open("/sites/marketing-2026");
    const banner = await screen.findByTestId("branch-banner");
    expect(banner).toHaveTextContent(`Branch of marketing, started from prod release 9 on ${day("2026-10-14T16:00:00Z")}`);
    fireEvent.click(within(banner).getByRole("link", { name: "marketing" }));
    expect(onNavigate).toHaveBeenCalledWith("/sites/marketing");
    expect(screen.queryByRole("button", { name: "New branch" })).toBeNull();
    expect(screen.queryByRole("tab", { name: "Branches" })).toBeNull();
  });

  it("lists what the original changed and the pages it lacks, and adds the redirects", async () => {
    open("/sites/marketing-2026/release");
    expect(await screen.findByTestId("branch-change-about.html")).toHaveTextContent("ChangedIn this branch: Changed here too");
    expect(screen.getByTestId("branch-change-press/index.html")).toHaveTextContent("AddedIn this branch: Missing");
    expect(screen.getByText(/^Releases 10 to 12, since/)).toBeInTheDocument();
    const team = within(screen.getByTestId("missing-/team/"));
    expect(team.getByRole("textbox")).toHaveValue("/about/team/");
    expect(team.getByText("suggested")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Add 1 redirect" })).toBeEnabled();

    fireEvent.change(screen.getByLabelText("Redirect /blog/2025-launch/ to"), { target: { value: "blog" } });
    fireEvent.click(screen.getByRole("button", { name: "Add 2 redirects" }));
    expect(await screen.findByText(/must be a path or an https address/)).toBeInTheDocument();
    fireEvent.click(screen.getByRole("checkbox", { name: "Leave /blog/2025-launch/ gone" }));
    await waitFor(() => expect(screen.getByLabelText("Redirect /blog/2025-launch/ to")).toBeDisabled());
    expect(posted("marketing-2026/branch/left-gone")).toEqual([{ page: "/blog/2025-launch/", left_gone: true }]);
    fireEvent.click(screen.getByRole("button", { name: "Add 1 redirect" }));
    await waitFor(() => expect(screen.queryByTestId("missing-/team/")).toBeNull());
    expect(posted("marketing-2026/branch/redirects")[1]).toEqual({ redirects: [{ page: "/team/", to: "/about/team/" }] });
  });

  it("opens one file's change on the original", async () => {
    open("/sites/marketing-2026/release");
    fireEvent.click(await screen.findByRole("button", { name: "Compare about.html" }));
    expect(await screen.findByText("about.html, release 9 to 12")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Compare press/index.html" })).toBeNull();
  });

  it("says what a release does, releases, and is read-only after", async () => {
    const onNavigate = open("/sites/marketing-2026/release");
    fireEvent.click(await screen.findByRole("button", { name: "Release into marketing" }));
    const d = within(await screen.findByRole("dialog"));
    await waitFor(() => expect(d.getByTestId("branch-release-steps")).toHaveTextContent("Its files and redirects become release 13 of marketing, in dev."));
    expect(d.getByTestId("branch-release-steps")).toHaveTextContent("example.com keeps serving release 9 until you promote release 13 to prod.");
    expect(d.getByTestId("branch-release-checks")).toHaveTextContent("1 file changed on marketing and here, 2 files changed on marketing and not here");
    expect(d.getByTestId("branch-release-checks")).toHaveTextContent("2 missing pages");
    fireEvent.change(d.getByLabelText("Note"), { target: { value: "refuse" } });
    fireEvent.click(d.getByRole("button", { name: "Release into marketing" }));
    expect(await d.findByText(/so it is read-only/)).toBeInTheDocument();
    fireEvent.change(d.getByLabelText("Note"), { target: { value: "The redesign" } });
    fireEvent.click(d.getByRole("button", { name: "Release into marketing" }));
    fireEvent.click(await screen.findByRole("button", { name: "Open release 13" }));
    expect(onNavigate).toHaveBeenCalledWith("/sites/marketing/releases/13");
    expect(posted("marketing-2026/branch/release")[1]).toEqual({ release: 4, note: "The redesign" });
    expect(await screen.findByTestId("branch-released")).toHaveTextContent("Release 4 of this branch became release 13 of marketing");
    expect(screen.queryByRole("button", { name: "Release into marketing" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Import a website" })).toBeNull();
  });

  it("closes, saying what closing does first", async () => {
    open("/sites/marketing-2026/release");
    fireEvent.click(await screen.findByRole("button", { name: "Close branch" }));
    const d = within(await screen.findByRole("dialog"));
    expect(d.getByText(/marketing is not changed/)).toBeInTheDocument();
    fireEvent.click(d.getByRole("button", { name: "Close branch" }));
    expect(await screen.findByTestId("branch-closed")).toHaveTextContent(`admin@example.com closed this branch on ${day("2026-12-18T10:00:00Z")} without releasing it. marketing was not changed.`);
    expect(screen.getByTestId("branch-banner")).toHaveTextContent("This site is read-only.");
  });

  it("tells someone who does not manage the original whom to ask", async () => {
    const { handlers } = await import("@/mocks/handlers");
    const { getResponse } = await import("msw");
    vi.stubGlobal("fetch", async (input: string, init?: RequestInit) => {
      const url = new URL(input, window.location.origin);
      const res = (await getResponse(handlers, new Request(url, init))) ?? new Response("{}", { status: 404 });
      if (url.pathname !== "/api/v1/portal/sites/marketing") return res;
      return Response.json({ ...(await res.json()), permissions: { manage: false, own: false, delete: false } });
    });
    open("/sites/marketing-2026/release");
    expect(await screen.findByText("Only people who manage marketing can release into it. Ask jane.doe@example.com.")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Release into marketing" })).toBeNull();
    expect(screen.getByRole("button", { name: "Close branch" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Compare about.html" })).toBeNull();
  });
});

describe("the original after a release", () => {
  it("says which branch a release came from in Releases, on its page and in History", async () => {
    open("/sites/marketing/releases");
    expect(await screen.findByTestId("release-5")).toHaveTextContent("From branch holiday-pages, release 6");
  });

  it("links the release's page to the branch", async () => {
    const onNavigate = open("/sites/marketing/releases/5");
    fireEvent.click(await screen.findByRole("link", { name: "holiday-pages" }));
    expect(onNavigate).toHaveBeenCalledWith("/sites/holiday-pages");
  });

  it("links History's row to the branch", async () => {
    const onNavigate = open("/sites/marketing/history");
    expect(await screen.findByText("Branch released")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("link", { name: "holiday-pages" }));
    expect(onNavigate).toHaveBeenCalledWith("/sites/holiday-pages");
  });
});

describe("a branch that ended", () => {
  it("offers no publish, promote or edit", async () => {
    open("/sites/holiday-pages");
    expect(await screen.findByTestId("branch-banner")).toHaveTextContent(`Released into marketing on ${day("2026-11-02T09:00:00Z")}. This site is read-only.`);
    expect(screen.queryByRole("button", { name: /^Publish/ })).toBeNull();
    expect(screen.queryByRole("button", { name: "New environment" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Close branch" })).toBeNull();
  });

  it("keeps its files readable", async () => {
    open("/sites/nav-experiment/files");
    expect(await screen.findByTestId("files-about")).toHaveTextContent("This branch was closed, so its files are read-only.");
    expect(screen.queryByRole("button", { name: "New file" })).toBeNull();
  });
});

describe("how a branch reads", () => {
  const b = { original_id: "s", original: "shop", started_from: "prod", start_release: 4, status: "open", created_by: "a@b", created_at: "2026-10-14T00:00:00Z", name: "n", description: "", owner_email: "a@b", releases: 0 } as const;
  const c = { branch: "n", branch_release: 1, original: "shop", start_release: 4, original_release: 4, original_environment: "prod", started_at: b.created_at, changes: [], changes_total: 0, missing_pages: [], missing_total: 0 };

  it("says what it started from and how it stands", () => {
    expect(startedFrom({ started_from: "empty", start_release: 4 })).toBe("empty");
    expect(statusNote(b)).toBe("no release yet");
    expect(statusNote({ ...b, releases: 1 })).toBe("1 release since");
  });

  it("sums up the checks", () => {
    expect(changesSummary(c)).toBe("No changes on shop to copy");
    expect(changesSummary({ ...c, changes: [{ path: "a", there: "changed", here: "same" }], changes_total: 1 })).toBe("No changes on shop to copy");
    expect(missingSummary(c)).toBe("No missing pages");
    expect(missingSummary({ ...c, missing_pages: [{ page: "/a/", redirect_to: "", left_gone: true }], missing_total: 1 })).toBe("No missing pages, 1 left gone");
  });

  it("names the branch a release came from and is kept for", () => {
    expect(branchSource("branch redesign release 18")).toEqual({ branch: "redesign", release: 18 });
    expect(branchSource("site.zip")).toBeUndefined();
    expect(keptByLabel("branch redesign")).toBe("Branch redesign");
  });
});
