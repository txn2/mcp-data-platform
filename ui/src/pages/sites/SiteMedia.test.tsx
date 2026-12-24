import { describe, it, expect, vi, afterEach, beforeEach } from "vitest";
import { screen, fireEvent, waitFor, within } from "@testing-library/react";
import { resetSitesMock } from "@/mocks/handlers/sites";
import { renderWithQuery, signIn } from "@/test/applicationHarness";
import { SiteDetailPage } from "./SiteDetailPage";
import { serveSites } from "./siteTestServer";

// #2591, #2955: a site serves Resources folders at addresses on every environment.
// Adding one publishes what is in it, so the dialog says where it becomes
// public, and the server refuses a folder the person cannot read.

afterEach(() => vi.unstubAllGlobals());
beforeEach(() => resetSitesMock());

function media() {
  renderWithQuery(<SiteDetailPage site="marketing" tab="media" onNavigate={vi.fn()} />);
}

describe("media folders (#2591)", () => {
  it("lists the folders a site serves and where they are public", async () => {
    serveSites();
    signIn("admin@example.com", true);
    media();
    const table = await screen.findByTestId("media-table");
    expect(table).toHaveTextContent("/media/");
    expect(table).toHaveTextContent("sites/marketing/downloads");
    expect(screen.getByTestId("media-public")).toHaveTextContent("prod has a public domain");
  });

  it("says what each folder is used for and which environments have their own", async () => {
    serveSites();
    signIn("admin@example.com", true);
    media();
    const rows = within(await screen.findByTestId("media-table")).getAllByRole("row");
    expect(rows[1]).toHaveTextContent("/media/FilesGlobal: sites/marketing/mediaNone");
    expect(rows[3]).toHaveTextContent("/news/PagesGlobal: Newsroom/livedev: Newsroom/drafts");
  });

  it("removes a folder from the site and leaves the rest as they are", async () => {
    const sent = serveSites();
    signIn("admin@example.com", true);
    media();
    fireEvent.click(await screen.findByRole("button", { name: "Change /downloads/" }));
    fireEvent.click(await screen.findByRole("button", { name: "Remove from site" }));
    await waitFor(() =>
      expect(sent.find((r) => r.method === "PATCH")?.body).toEqual({
        media: [
          { prefix: "/media/", scope: "global", scope_id: "", folder: "sites/marketing/media", content: false },
          { prefix: "/news/", scope: "global", scope_id: "", folder: "Newsroom/live", content: true },
        ],
      }),
    );
  });

  it("changes the folder behind an address", async () => {
    const sent = serveSites();
    signIn("admin@example.com", true);
    media();
    fireEvent.click(await screen.findByRole("button", { name: "Change /news/" }));
    const dialog = await screen.findByRole("dialog", { name: "Change /news/" });
    expect(within(dialog).getByRole("radio", { name: /^Pages/ })).toBeChecked();
    fireEvent.change(within(dialog).getByLabelText("Folder"), { target: { value: "/Newsroom/next/" } });
    fireEvent.click(within(dialog).getByRole("button", { name: "Save" }));
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    const body = sent.find((r) => r.method === "PATCH")?.body as { media: unknown[] };
    expect(body.media[2]).toEqual({ prefix: "/news/", scope: "global", scope_id: "", folder: "Newsroom/next", content: true });
  });

  it("adds a folder of pages, saying what becomes public", async () => {
    const sent = serveSites();
    signIn("admin@example.com", true);
    media();
    fireEvent.click(await screen.findByRole("button", { name: "Add folder" }));
    const dialog = await screen.findByRole("dialog", { name: "Add a folder to marketing" });
    expect(within(dialog).getByTestId("media-goes-public")).toHaveTextContent("becomes public at the public domains of prod");
    fireEvent.change(within(dialog).getByLabelText("Address"), { target: { value: "/brand/" } });
    fireEvent.change(within(dialog).getByLabelText("Folder"), { target: { value: "sites/marketing/brand" } });
    fireEvent.click(within(dialog).getByRole("radio", { name: /^Pages/ }));
    expect(dialog).toHaveTextContent("Anyone who can write to this folder can publish to this site.");
    fireEvent.click(within(dialog).getByRole("button", { name: "Add" }));
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    const body = sent.find((r) => r.method === "PATCH")?.body as { media: unknown[] };
    expect(body.media).toHaveLength(4);
    expect(body.media[3]).toMatchObject({ prefix: "/brand/", folder: "sites/marketing/brand", content: true });
  });

  it("mounts a project's folder, and says who can open its files on each environment (#3567)", async () => {
    const sent = serveSites();
    signIn("admin@example.com", true);
    media();
    fireEvent.click(await screen.findByRole("button", { name: "Add folder" }));
    const dialog = await screen.findByRole("dialog", { name: "Add a folder to marketing" });
    const opens = within(dialog).getByTestId("media-opens");
    expect(opens).toHaveTextContent("Who can open these files");
    expect(opens).toHaveTextContent(/dev.*: administrators, the site's owner, the people who manage it and whoever it is shared with/);
    expect(opens).toHaveTextContent(/prod: anyone at /);
    await within(dialog).findByRole("option", { name: "Northwind website" });
    fireEvent.change(within(dialog).getByLabelText("Library"), { target: { value: "project:prj_web" } });
    fireEvent.change(within(dialog).getByLabelText("Address"), { target: { value: "/plans/" } });
    fireEvent.change(within(dialog).getByLabelText("Folder"), { target: { value: "plans" } });
    fireEvent.click(within(dialog).getByRole("button", { name: "Add" }));
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    const body = sent.find((r) => r.method === "PATCH")?.body as { media: unknown[] };
    expect(body.media[3]).toMatchObject({ prefix: "/plans/", scope: "project", scope_id: "prj_web", folder: "plans" });
    await waitFor(() => expect(screen.getByTestId("media-table")).toHaveTextContent("Project Northwind website: plans"));
  });

  it("shows the refusal of a folder the person cannot read", async () => {
    serveSites();
    signIn("admin@example.com", true);
    media();
    fireEvent.click(await screen.findByRole("button", { name: "Add folder" }));
    const dialog = await screen.findByRole("dialog", { name: "Add a folder to marketing" });
    fireEvent.change(within(dialog).getByLabelText("Folder"), { target: { value: "reports/2026" } });
    fireEvent.click(within(dialog).getByRole("button", { name: "Add" }));
    expect(await within(dialog).findByTestId("media-refused")).toHaveTextContent("there is no folder reports/2026");
  });

  it("shows an environment's records, pages and the ones that failed", async () => {
    serveSites();
    signIn("admin@example.com", true);
    media();
    const figures = await screen.findByTestId("content-figures");
    expect(figures).toHaveTextContent("Records1,204Pages1,318");
    expect(figures).toHaveTextContent("Records that failed1");
    expect(screen.getByTestId("content-failures")).toHaveTextContent("posts/launch.json4");
    fireEvent.change(screen.getByLabelText("Environment"), { target: { value: "dev" } });
    expect(screen.queryByTestId("content-failures")).toBeNull();
  });

  it("is a tab for the people who manage the site only", async () => {
    serveSites();
    signIn("admin@example.com", true);
    renderWithQuery(<SiteDetailPage site="docs" tab="media" onNavigate={vi.fn()} />);
    await screen.findByRole("tab", { name: "Environments" });
    expect(screen.queryByRole("tab", { name: "Content" })).toBeNull();
    expect(screen.queryByTestId("media-table")).toBeNull();
  });
});
