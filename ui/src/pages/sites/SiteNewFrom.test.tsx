import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { resetSitesMock } from "@/mocks/handlers/sites";
import { renderWithQuery, type SentRequest } from "@/test/applicationHarness";
import { SiteRoutes } from "./SiteRoutes";
import { serveSites } from "./siteTestServer";

// A separate site made from a copy of another (#3256): what the copy takes and
// leaves is said before it is made, and what the original has that it does not
// is named after.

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

const posted = () => sent.filter((r) => r.method === "POST" && r.path.endsWith("/copies")).map((r) => r.body);

async function dialog(name: string, description = "") {
  const onNavigate = open("/sites/marketing");
  fireEvent.click(await screen.findByRole("button", { name: "New site from this" }));
  const d = within(await screen.findByRole("dialog"));
  fireEvent.change(d.getByLabelText("Name"), { target: { value: name } });
  fireEvent.change(d.getByLabelText("Description"), { target: { value: description } });
  return { d, onNavigate };
}

describe("New site from this", () => {
  it("says what it copies and what it does not, then what the original has", async () => {
    const { d, onNavigate } = await dialog("spring-fair", "Spring");
    const plan = await d.findByTestId("copy-plan");
    expect(plan).toHaveTextContent("148 files of release 9, which prod serves");
    expect(plan).toHaveTextContent("2 content folders and 1 media folder");
    expect(plan).toHaveTextContent("1 folder an environment serves in place of one");
    expect(plan).toHaveTextContent("Domains and the main address");
    expect(d.getByText("The new site is private and yours. Later changes to either site do not reach the other.")).toBeInTheDocument();
    expect(await d.findByText("Preview address spring-fair--dev.pages.example.net")).toBeInTheDocument();
    fireEvent.click(d.getByRole("button", { name: "Create site" }));

    expect(await screen.findByRole("heading", { name: "spring-fair was created" })).toBeInTheDocument();
    expect(posted()).toEqual([{ name: "spring-fair", description: "Spring", from: "prod" }]);
    expect(screen.getByText(/dev serves release 1, with 148 files and 3 folders from marketing\. Nobody else can open it yet\./)).toBeInTheDocument();
    expect(screen.getByTestId("not-copied")).toHaveTextContent("example.com");
    expect(screen.getByTestId("not-copied")).toHaveTextContent("Shared withsam.lee@example.com, the Events team");
    fireEvent.click(screen.getByRole("button", { name: "Open spring-fair" }));
    expect(onNavigate).toHaveBeenCalledWith("/sites/spring-fair");
  });

  it("copies from dev when that is picked", async () => {
    const { d } = await dialog("spring-fair");
    await d.findByTestId("copy-plan");
    fireEvent.click(d.getByRole("combobox", { name: "Copy from" }));
    fireEvent.click(await screen.findByRole("option", { name: "dev, release 12" }));
    expect(d.getByTestId("copy-plan")).toHaveTextContent("151 files of release 12, which dev serves");
    await waitFor(() => expect(d.getByRole("button", { name: "Create site" })).toBeEnabled());
    fireEvent.click(d.getByRole("button", { name: "Create site" }));
    await waitFor(() => expect(posted()).toEqual([{ name: "spring-fair", description: "", from: "dev" }]));
  });

  it("names a folder the caller cannot read, and stays open to try again", async () => {
    const { d } = await dialog("spring-fair", "with a private folder");
    await waitFor(() => expect(d.getByRole("button", { name: "Create site" })).toBeEnabled());
    fireEvent.click(d.getByRole("button", { name: "Create site" }));
    expect(await d.findByText(/event-photos\/originals.*No site was created\./)).toBeInTheDocument();
    expect(d.getByRole("button", { name: "Create site" })).toBeEnabled();
  });

  it("refuses a name in use before it is sent", async () => {
    const { d } = await dialog("marketing");
    expect(await d.findByText(/exists\. Choose another name/)).toBeInTheDocument();
    expect(d.getByRole("button", { name: "Create site" })).toBeDisabled();
  });

  it("is offered on a branch, beside Import a website", async () => {
    open("/sites/marketing-2026");
    expect(await screen.findByRole("button", { name: "New site from this" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Import a website" })).toBeInTheDocument();
  });

  it("is not offered to someone who only views the site", async () => {
    open("/sites/docs");
    expect(await screen.findByRole("heading", { name: "docs" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "New site from this" })).toBeNull();
  });
});
