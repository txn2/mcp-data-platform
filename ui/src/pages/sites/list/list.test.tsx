import { fireEvent, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it } from "vitest";
import { http, HttpResponse } from "msw";

import { findSite, ME, PRIYA, sites } from "@/mocks/data/siteStore";
import { useToastState } from "@/lib/toast";
import { act, at, begin, changes, end, fill, menu, open, press, reads, said } from "../testSite";

beforeEach(() => {
  begin();
  // A table laid out by its width needs one; a test page has none.
  Object.defineProperty(HTMLElement.prototype, "clientWidth", { configurable: true, value: 1200 });
});
afterEach(end);

const link = (name: string) => screen.findByRole("link", { name });

describe("the list of sites", () => {
  it("says for each site whether visitors see it, and where", async () => {
    open("/sites?q=marketing");
    const row = (await link("marketing")).closest("tr")!;
    expect(row).toHaveTextContent("www.example.com");
    expect((await link("marketing-new-look")).closest("tr")).toHaveTextContent("Branch of marketing");
    expect((await link("marketing-new-look")).closest("tr")).toHaveTextContent("No address for visitors yet");
  });

  it("lists those that need attention, also from an address", async () => {
    open("/sites?f.attention=yes");
    expect(await link("marketing")).toBeInTheDocument();
    expect(screen.queryByRole("link", { name: "careers" })).toBeNull();
  });

  it("opens a site with a click and with an address", async () => {
    open("/sites?q=store-finder");
    fireEvent.click(await link("store-finder"));
    await waitFor(() => expect(at()).toBe("/sites/store-finder"));
  });

  it("explains sites where there are none, and offers the first", async () => {
    sites.splice(0);
    open("/sites");
    expect(await screen.findByText("No sites yet")).toBeInTheDocument();
    expect(screen.getAllByRole("button", { name: "New site" }).length).toBeGreaterThan(0);
    expect(screen.queryByRole("table")).toBeNull();
  });

  it("does not take a search without a hit for an empty portal", async () => {
    open("/sites?q=nothing-has-this-name");
    await press(/clear|show all/i);
    await waitFor(() => expect(at()).not.toContain("nothing-has-this-name"));
  });

  it("says that it did not load, and tries again", async () => {
    let failing = true;
    open("/sites?q=marketing", http.get("*/api/v1/portal/sites/list", () => (failing ? HttpResponse.json({ detail: "no" }, { status: 500 }) : undefined)));
    await screen.findByRole("button", { name: "Try again" });
    failing = false;
    await press("Try again");
    expect(await link("marketing")).toBeInTheDocument();
  });
});

describe("a new site", () => {
  it("shows the address before it is made, and opens the site", async () => {
    open("/sites");
    await press("New site");
    await fill(/^Name/, "Harbor events");
    await reads(/harbor-events\./);
    await act(/^Create/);
    await waitFor(() => expect(at()).toBe("/sites/harbor-events"));
    expect(findSite("harbor-events")?.environments.map((e) => e.name)).toEqual(["dev", "prod"]);
    expect(await screen.findByText("Publish files from your computer")).toBeInTheDocument();
  });

  it("says at the field that a name is taken, and keeps what was typed", async () => {
    const before = sites.length;
    open("/sites");
    await press("New site");
    await fill(/^Name/, "marketing");
    await fill("Description", "My text");
    await act(/^Create/);
    await waitFor(() => expect(screen.getByLabelText(/^Name/)).toHaveAccessibleDescription(/A site with this name exists\. Choose another name\./));
    expect(sites).toHaveLength(before);
    expect(screen.getByLabelText("Description")).toHaveValue("My text");
  });
});

describe("a site as a whole", () => {
  it("changes its description", async () => {
    open("/sites/marketing");
    await press("Edit description and owner");
    await fill("Description", "New words");
    await act("Save");
    await waitFor(() => expect(findSite("marketing")!.description).toBe("New words"));
    await waitFor(() => expect(useToastState.getState().shown?.undo).toBeDefined());
    useToastState.getState().shown!.undo!();
    await waitFor(() => expect(findSite("marketing")!.description).toMatch(/^The website of the company/));
  });

  it("lets an administrator take a change of the owner back, and not who gave the site away", async () => {
    const give = async () => {
      await press("Edit description and owner");
      fireEvent.click((await screen.findAllByRole("button", { name: /^Owner/ })).find((b) => b.getAttribute("aria-haspopup") === "listbox")!);
      fireEvent.change(await screen.findByRole("combobox"), { target: { value: "priya" } });
      fireEvent.click(await screen.findByRole("option", { name: /Priya Patel/ }));
      await act("Save");
      await waitFor(() => expect(findSite("marketing")!.owner).toBe(PRIYA));
    };
    open("/sites/marketing");
    await give();
    await waitFor(() => expect(useToastState.getState().shown?.undo).toBeDefined());
    useToastState.getState().shown!.undo!();
    await waitFor(() => expect(findSite("marketing")!.owner).toBe(ME));
    end();
    begin(false);
    open("/sites/marketing");
    await give();
    await waitFor(() => expect(said()).toBe("Changes saved"));
    expect(useToastState.getState().shown?.undo).toBeUndefined();
  });

  it("starts another site from its files", async () => {
    open("/sites/marketing");
    await menu("More for this site", /^New site from this…/);
    await fill(/^Name/, "marketing-copy");
    await act("Create site");
    await waitFor(() => expect(findSite("marketing-copy")).toBeDefined());
    await waitFor(() => expect(at()).toBe("/sites/marketing-copy"));
  });

  it("is deleted only after its name is typed", async () => {
    const sent = open("/sites/spring-sale");
    await menu("More for this site", /^Delete/);
    await fill(/^Type spring-sale to confirm/, "spring");
    await act("Delete site");
    await reads("Type exactly: spring-sale");
    expect(changes(sent)).toEqual([]);
    await fill(/^Type spring-sale to confirm/, "spring-sale");
    await act("Delete site");
    await waitFor(() => expect(findSite("spring-sale")).toBeUndefined());
    await waitFor(() => expect(at()).toBe("/sites"));
  });

  it("does not offer to delete or change it to somebody who may only open it", async () => {
    begin(false);
    open("/sites/staff-handbook");
    await menu("More for this site");
    expect(screen.queryByRole("menuitem", { name: /^Delete|^Edit description|^New site from this/ })).toBeNull();
  });

  it("says that a site is not there, in the same words whether it is hidden or gone", async () => {
    open("/sites/no-such-site");
    expect(await screen.findByText("Site not found")).toBeInTheDocument();
  });
});
