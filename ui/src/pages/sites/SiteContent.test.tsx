import { describe, it, expect, vi, afterEach, beforeEach } from "vitest";
import { screen, fireEvent, waitFor, within } from "@testing-library/react";
import { setCaptureAccount } from "@/mocks/handlers/siteOps";
import { resetSitesMock } from "@/mocks/handlers/sites";
import { renderWithQuery, signIn } from "@/test/applicationHarness";
import { SiteDetailPage } from "./SiteDetailPage";
import { SiteReleasePage } from "./SiteReleasePage";
import { captureName } from "./SiteCapture";
import { share } from "./SiteTraffic";
import { serveSites } from "./siteTestServer";

// An environment's folders (#2956), shared caching (#2965), pages from content
// (#2955), a captured page (#2949) and a release's warnings (#2960).

afterEach(() => vi.unstubAllGlobals());
beforeEach(() => resetSitesMock());

function environments(site = "marketing") {
  const sent = serveSites();
  signIn("admin@example.com", true);
  const onNavigate = vi.fn();
  renderWithQuery(<SiteDetailPage site={site} tab="environments" onNavigate={onNavigate} />);
  return { sent, onNavigate };
}

async function settings(env: string) {
  fireEvent.click(within(await screen.findByTestId(`env-${env}`)).getByRole("button", { name: "Settings" }));
  return screen.findByRole("dialog", { name: `${env} settings` });
}

const saved = (sent: { method: string; body?: unknown }[]) => sent.find((r) => r.method === "PUT")?.body as Record<string, unknown>;

describe("content on the environments", () => {
  it("says which record does not render and opens Content", async () => {
    const { onNavigate } = environments();
    const alert = await screen.findByTestId("content-failed-prod");
    expect(alert).toHaveTextContent("1 record in prod does not render");
    expect(alert).toHaveTextContent("posts/launch.json line 4");
    fireEvent.click(within(alert).getByRole("button", { name: "Open Content" }));
    expect(onNavigate).toHaveBeenCalledWith("/sites/marketing/media");
  });

  it("lists the folder each environment serves at each address (#3162)", async () => {
    environments();
    const dev = await screen.findByRole("table", { name: "Folders of dev" });
    expect(within(dev).getByRole("row", { name: "/news/ Global: Newsroom/drafts Its own Pages" })).toBeInTheDocument();
    expect(within(dev).getByRole("row", { name: "/media/ Global: sites/marketing/media Site default Files" })).toBeInTheDocument();
    const prod = screen.getByRole("table", { name: "Folders of prod" });
    expect(within(prod).getByRole("row", { name: "/news/ Global: Newsroom/live Site default Pages" })).toBeInTheDocument();
    expect(screen.getByTestId("env-folders-prod")).toHaveTextContent("Pages rendered");
  });

  it("shows no table for a site with no folders", async () => {
    environments("annual-report");
    await screen.findByTestId("env-dev");
    expect(screen.queryByTestId("env-folders-dev")).toBeNull();
  });
});

describe("an environment's folders", () => {
  it("gives an environment a folder of its own and sends only that", async () => {
    const { sent } = environments();
    const dialog = await settings("stage");
    fireEvent.change(within(dialog).getByLabelText("Folder for /news/"), { target: { value: "own" } });
    expect(within(dialog).getByRole("button", { name: "Save" })).toBeDisabled();
    fireEvent.change(within(dialog).getByLabelText("Folder"), { target: { value: "Newsroom/stage/" } });
    fireEvent.click(within(dialog).getByRole("button", { name: "Save" }));
    await waitFor(() => expect(saved(sent).media).toEqual([{ prefix: "/news/", scope: "global", scope_id: "", folder: "Newsroom/stage", content: true }]));
    expect(saved(sent)).not.toHaveProperty("shared_cache_seconds");
  });

  it("saves a change of only Pages or Files, and says what is served now (#3162)", async () => {
    const { sent } = environments();
    const dialog = await settings("dev");
    const serves = within(dialog).getByRole("group", { name: "What /news/ serves" });
    expect(within(serves).getByRole("radio", { name: /^Pages/ })).toBeChecked();
    fireEvent.click(within(serves).getByRole("radio", { name: /^Files/ }));
    fireEvent.click(within(dialog).getByRole("button", { name: "Save" }));
    expect(await screen.findByTestId("folders-saved")).toHaveTextContent("Saved. /news/ in dev now serves files.");
    expect(saved(sent).media).toEqual([{ prefix: "/news/", scope: "global", scope_id: "", folder: "Newsroom/drafts", content: false }]);
    const dev = screen.getByRole("table", { name: "Folders of dev" });
    expect(await within(dev).findByRole("row", { name: "/news/ Global: Newsroom/drafts Its own Files" })).toBeInTheDocument();
  });

  it("asks Pages or Files only of a folder of the environment's own", async () => {
    environments();
    const dialog = await settings("stage");
    expect(within(dialog).queryByRole("radio", { name: /^Pages/ })).toBeNull();
    fireEvent.change(within(dialog).getByLabelText("Folder for /media/"), { target: { value: "own" } });
    expect(within(dialog).getByRole("radio", { name: /^Files/ })).toBeChecked();
    fireEvent.change(within(dialog).getByLabelText("Library"), { target: { value: "user" } });
    expect(within(dialog).getByRole("radio", { name: /^Files/ })).toBeChecked();
  });

  it("goes back to the site's folder", async () => {
    const { sent } = environments();
    const dialog = await settings("dev");
    expect(within(dialog).getByLabelText("Folder for /news/")).toHaveValue("own");
    fireEvent.change(within(dialog).getByLabelText("Folder for /news/"), { target: { value: "site" } });
    fireEvent.click(within(dialog).getByRole("button", { name: "Save" }));
    await waitFor(() => expect(saved(sent).media).toEqual([{ prefix: "/news/", scope: "", scope_id: "", folder: "" }]));
  });

  it("sends no folder when none changed", async () => {
    const { sent } = environments();
    const dialog = await settings("dev");
    fireEvent.click(within(dialog).getByRole("button", { name: "Save" }));
    await waitFor(() => expect(saved(sent)).toBeDefined());
    expect(saved(sent)).not.toHaveProperty("media");
  });
});

describe("shared caching", () => {
  it("lets a proxy keep public pages, saying how late a change shows", async () => {
    const { sent } = environments();
    const dialog = await settings("stage");
    expect(within(dialog).queryByLabelText("Keep for")).toBeNull();
    fireEvent.click(within(dialog).getByLabelText("Let a CDN or proxy keep public pages"));
    fireEvent.change(within(dialog).getByLabelText("Keep for"), { target: { value: "60" } });
    expect(dialog).toHaveTextContent("can take up to 1 minute to show.");
    fireEvent.click(within(dialog).getByRole("button", { name: "Save" }));
    await waitFor(() => expect(saved(sent).shared_cache_seconds).toBe(60));
  });

  it("is turned off", async () => {
    const { sent } = environments();
    const dialog = await settings("prod");
    fireEvent.click(within(dialog).getByLabelText("Let a CDN or proxy keep public pages"));
    fireEvent.click(within(dialog).getByRole("button", { name: "Save" }));
    await waitFor(() => expect(saved(sent).shared_cache_seconds).toBe(0));
  });

  it("counts what came from the cache and never rounds it up to all of it", () => {
    expect(share(9999, 10000)).toBe("99.9%");
    expect(share(10000, 10000)).toBe("100%");
    expect(share(0, 0)).toBe("–");
  });
});

describe("capturing a page", () => {
  async function open(site = "marketing", env = "prod") {
    const run = environments(site);
    fireEvent.click(within(await screen.findByTestId(`env-${env}`)).getByRole("button", { name: "Capture" }));
    return { ...run, dialog: await screen.findByRole("dialog", { name: `Capture a page of ${env}` }) };
  }
  async function capture(dialog: HTMLElement, path: string) {
    fireEvent.change(within(dialog).getByLabelText("Path"), { target: { value: path } });
    fireEvent.click(within(dialog).getByRole("button", { name: "Capture" }));
  }

  it("shows the page and what is wrong with it", async () => {
    const { sent, dialog } = await open();
    await capture(dialog, "/blog/launch/");
    const shot = await within(dialog).findByTestId("captured");
    expect(shot).toHaveTextContent("It is 612 px wide on a 390 px phone.");
    expect(shot).toHaveTextContent("1 file did not load/media/team.jpg 404");
    expect(within(shot).getByRole("img", { name: "/blog/launch/ of prod" })).toHaveAttribute("src", expect.stringMatching(/^data:image\/png/));
    expect(within(shot).getByRole("link", { name: "Download" })).toHaveAttribute("download", "marketing-prod-blog-launch-phone.png");
    expect(sent.find((r) => r.path.endsWith("/prod/capture"))?.body).toEqual({ path: "/blog/launch/", size: "phone", full_page: false });
  });

  it("captures the whole page at a desktop's width", async () => {
    const { sent, dialog } = await open();
    fireEvent.click(within(dialog).getByRole("button", { name: "Desktop, 1280 px" }));
    fireEvent.click(within(dialog).getByLabelText("Full page"));
    await capture(dialog, "");
    await within(dialog).findByTestId("captured");
    expect(sent.find((r) => r.path.endsWith("/capture"))?.body).toEqual({ path: "/", size: "desktop", full_page: true });
    expect(dialog).not.toHaveTextContent("wider than the screen");
  });

  it("says when the site has no such page", async () => {
    const { dialog } = await open();
    await capture(dialog, "/blog/lunch/");
    expect(await within(dialog).findByTestId("captured")).toHaveTextContent("This site has no page at /blog/lunch/. This is its Not found page.");
  });

  it("shows a refusal", async () => {
    const { dialog } = await open();
    await capture(dialog, "/busy");
    expect(await within(dialog).findByTestId("capture-refused")).toHaveTextContent("Try again in 40 seconds.");
  });

  it("is offered to someone who only opens the site", async () => {
    const { dialog } = await open("docs");
    await capture(dialog, "/");
    await within(dialog).findByTestId("captured");
  });

  it("names a picture after its page", () => {
    const shot = { size: "desktop" as const, image: "data:image/jpeg;base64,x" };
    expect(captureName("news", "dev", "/?q=1", shot)).toBe("news-dev-home-desktop.jpg");
    expect(captureName("news", "dev", "/?q=1", shot, 2)).toBe("news-dev-home-desktop-2.jpg");
  });
});

describe("several pictures of a page", () => {
  async function open() {
    const { sent } = environments();
    fireEvent.click(within(await screen.findByTestId("env-prod")).getByRole("button", { name: "Capture" }));
    return { sent, dialog: await screen.findByRole("dialog", { name: "Capture a page of prod" }) };
  }
  const capture = (dialog: HTMLElement) => fireEvent.click(within(dialog).getByRole("button", { name: "Capture" }));

  it("draws every screen in one capture", async () => {
    const { sent, dialog } = await open();
    fireEvent.click(within(dialog).getByRole("button", { name: "All three" }));
    capture(dialog);
    const shot = await within(dialog).findByTestId("captured");
    expect(sent.filter((r) => r.path.endsWith("/capture")).map((r) => r.body)).toEqual([{ path: "/", sizes: ["phone", "tablet", "desktop"], full_page: false }]);
    expect(within(shot).getAllByRole("img")).toHaveLength(3);
    expect(within(within(shot).getByTestId("picture-tablet-1")).getByRole("link", { name: "Download" })).toHaveAttribute("download", "marketing-prod-home-tablet.png");
    expect(shot).toHaveTextContent("It is 612 px wide on a 390 px phone.");
    expect(shot).not.toHaveTextContent("820 px tablet.");
  });

  it("shows a long page's pictures in order down the page", async () => {
    const { dialog } = await open();
    fireEvent.change(within(dialog).getByLabelText("Path"), { target: { value: "/long/" } });
    fireEvent.click(within(dialog).getByLabelText("Full page"));
    capture(dialog);
    const shot = await within(dialog).findByTestId("captured");
    expect(within(shot).getAllByRole("img").map((i) => i.getAttribute("alt"))).toEqual([
      "/long/ of prod, phone", "/long/ of prod, phone, from 5000 px down", "/long/ of prod, phone, from 10000 px down",
    ]);
    expect(within(within(shot).getByTestId("picture-phone-3")).getByRole("link", { name: "Download" })).toHaveAttribute("download", "marketing-prod-long-phone-3.png");
  });

  it("sends no full page with one element or area", async () => {
    const { sent, dialog } = await open();
    fireEvent.click(within(dialog).getByLabelText("Full page"));
    fireEvent.click(within(dialog).getByRole("button", { name: "One element" }));
    expect(within(dialog).getByLabelText("Full page")).toBeDisabled();
    fireEvent.change(within(dialog).getByLabelText("CSS selector"), { target: { value: ".hero" } });
    capture(dialog);
    await within(dialog).findByTestId("captured");
    expect(sent.find((r) => r.path.endsWith("/capture"))?.body).toEqual({ path: "/", size: "phone", full_page: false, clip_selector: ".hero" });
  });
});

describe("the application account a capture is drawn as", () => {
  const address = "https://marketing.pages.example.net/_auth/app/capture";
  async function open(account?: Parameters<typeof setCaptureAccount>[0]) {
    setCaptureAccount(account);
    const { sent } = environments();
    fireEvent.click(within(await screen.findByTestId("env-prod")).getByRole("button", { name: "Capture" }));
    return { sent, dialog: await screen.findByRole("dialog", { name: "Capture a page of prod" }) };
  }
  afterEach(() => setCaptureAccount());

  it("links to where one is confirmed, and shows the refusal of a capture without it", async () => {
    const { dialog } = await open({ needed: true, address });
    const panel = await within(dialog).findByTestId("capture-account");
    expect(panel).toHaveTextContent("prod signs people in through its application");
    expect(within(panel).getByRole("link", { name: "Sign in and confirm" })).toHaveAttribute("href", address);
    expect(within(panel).queryByRole("button", { name: "Stop using this account" })).toBeNull();
    fireEvent.click(within(dialog).getByRole("button", { name: "Capture" }));
    expect(await within(dialog).findByTestId("capture-refused")).toHaveTextContent(address);
  });

  it("names the confirmed account and removes it", async () => {
    const { sent, dialog } = await open({ needed: true, confirmed: true, signed_in: true, email: "dana@partner.example", address });
    const panel = await within(dialog).findByTestId("capture-account");
    expect(panel).toHaveTextContent("Drawn as dana@partner.example, your account in this application.");
    fireEvent.click(within(panel).getByRole("button", { name: "Stop using this account" }));
    await waitFor(() => expect(within(dialog).getByTestId("capture-account")).toHaveTextContent("confirm your account"));
    expect(sent.filter((r) => r.method === "DELETE").map((r) => r.path)).toEqual(["/api/v1/portal/sites/marketing/environments/prod/capture-account"]);
  });

  it("says when the confirmed account is signed out", async () => {
    const { dialog } = await open({ needed: true, confirmed: true, email: "dana@partner.example", address });
    const panel = await within(dialog).findByTestId("capture-account");
    expect(panel).toHaveTextContent("dana@partner.example is not signed in");
    expect(within(panel).getByRole("link", { name: "Sign in" })).toHaveAttribute("href", address);
  });

  it("shows nothing where the platform signs people in", async () => {
    const { sent, dialog } = await open();
    await waitFor(() => expect(sent.some((r) => r.path.endsWith("/capture-account"))).toBe(true));
    expect(within(dialog).queryByTestId("capture-account")).toBeNull();
  });
});

describe("a release's warnings", () => {
  it("lists them, and shows no card with none", async () => {
    serveSites();
    signIn("admin@example.com", true);
    const onNavigate = vi.fn();
    const { unmount } = renderWithQuery(<SiteReleasePage site="marketing" number={12} onNavigate={onNavigate} />);
    const card = await screen.findByTestId("release-warnings");
    expect(card).toHaveTextContent("Did you mean posts?");
    fireEvent.click(within(card).getByRole("button", { name: "blog/index.html" }));
    expect(onNavigate).toHaveBeenCalledWith("/sites/marketing/releases/12/file/blog%2Findex.html");
    unmount();
    renderWithQuery(<SiteReleasePage site="marketing" number={11} onNavigate={onNavigate} />);
    await screen.findByTestId("release-byline");
    expect(screen.queryByTestId("release-warnings")).toBeNull();
  });
});
