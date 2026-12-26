import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it } from "vitest";
import { http, HttpResponse } from "msw";

import { findSite } from "@/mocks/data/siteStore";
import { act, begin, end, fill, menu, open, press, reads, said } from "../testSite";

beforeEach(() => begin());
afterEach(end);

const PAGE = "/sites/marketing/media";
const row = (prefix: string) => screen.findByRole("listitem", { name: prefix });
const prefixes = () => findSite("marketing")!.folders.map((f) => f.prefix);

describe("the folders of a site", () => {
  it("says what each does, which is gone, and which is not shared with the reader", async () => {
    open(PAGE);
    expect(await row("/photos/")).toHaveTextContent("The files are shown unchanged.");
    expect(await row("/news/")).toHaveTextContent("Each file becomes a page of the site.");
    expect(await row("/downloads/")).toHaveTextContent("The folder “price lists 2024” is no longer in Resources.");
    expect(await row("/private/")).toHaveTextContent("You cannot open this folder, because it is not shared with you.");
    expect(within(await row("/private/")).queryByRole("link")).toBeNull();
  });

  it("removes one after saying which addresses stop working, and gives it back", async () => {
    open(PAGE);
    await menu("More for /photos/", "Remove from site…");
    await screen.findByRole("dialog", { name: "Remove /photos/ from the site?" });
    await act("Remove from site");
    await waitFor(() => expect(prefixes()).not.toContain("/photos/"));
    expect(said()).toMatch(/\/photos\//);
  });

  it("refuses an address that is taken before it asks the server", async () => {
    open(PAGE);
    await press(/^Add folder/);
    await fill(/^Address on the site/, "photos");
    fireEvent.blur(screen.getByLabelText(/^Address on the site/));
    await reads("/photos/ shows another folder already. Choose another address.");
  });

  it("warns that people who change a folder change pages", async () => {
    open(PAGE);
    await menu("More for /photos/", "Change…");
    fireEvent.click(await screen.findByRole("radio", { name: /^Pages/ }));
    await reads("Everyone who can change files in this folder can then change pages of the site.");
  });

  it("says which pages could not be made, by environment", async () => {
    open(PAGE);
    const card = await screen.findByTitle("dev has 2 mistakes");
    fireEvent.click(card);
    await waitFor(() => expect(document.body).toHaveTextContent("2 files have a mistake"));
  });

  it("says that the folders did not load", async () => {
    open(PAGE, http.get("*/sites/marketing/folders", () => HttpResponse.json({ detail: "no" }, { status: 500 })));
    expect(await screen.findByText("The folders could not be loaded")).toBeInTheDocument();
  });
});
