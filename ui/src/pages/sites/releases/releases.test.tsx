import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { http, HttpResponse } from "msw";

import { findSite, releaseOf } from "@/mocks/data/siteStore";
import { act, at, begin, changes, end, menu, open, press, reads, said } from "../testSite";

beforeEach(() => begin());
afterEach(() => { end(); vi.restoreAllMocks(); });

describe("the releases", () => {
  it("marks those that are online, and finds one by its note", async () => {
    const sent = open("/sites/marketing/releases");
    const [online] = await screen.findAllByRole("link", { name: "Release 41" });
    expect(online).toHaveAttribute("href", expect.stringContaining("/sites/marketing/releases/41"));
    expect(online!.closest("li")).toHaveTextContent("stage");
    fireEvent.change(screen.getByRole("searchbox"), { target: { value: "parking" } });
    await waitFor(() => expect(sent[sent.length - 1]!.path).toContain("q=parking"));
    await reads(/4 releases found\s*Release 33\s*The map shows the parking lots/);
  });

  it("names the file that a search found in a release", async () => {
    open("/sites/marketing/releases?q=contact.html");
    await reads(/In this release: contact\.html/);
  });

  it("goes back to an older one from its menu, with both pictures first", async () => {
    const to = findSite("marketing")!.moves.filter((m) => m.environment === "prod" && m.to < 39).pop()!.to;
    open(`/sites/marketing/releases/${to}`);
    await menu(`More actions for release ${to}`, "Roll back prod to this release…");
    const window = await screen.findByRole("dialog", { name: "Roll back prod" });
    expect(await within(window).findByAltText("New home page")).toHaveAttribute("src", expect.stringContaining(`/releases/${to}/`));
    await act(`Roll back to release ${to}`);
    await waitFor(() => expect(findSite("marketing")!.environments[2]!.release).toBe(to));
    expect(said()).toBe(`prod rolled back to release ${to}`);
  });

  it("explains releases to a site without any", async () => {
    open("/sites/careers/releases");
    expect(await screen.findByText("No releases yet")).toBeInTheDocument();
  });

  it("says that the list did not load", async () => {
    open("/sites/marketing/releases", http.get("*/api/v1/portal/sites/marketing/releases/list", () => HttpResponse.json({ detail: "no" }, { status: 500 })));
    expect(await screen.findByText("The releases could not be loaded")).toBeInTheDocument();
  });
});

describe("one release", () => {
  it("says where it is, what is different, and what the build warned of", async () => {
    open("/sites/marketing/releases/42");
    await reads(/The picture img\/holidays\.jpg has no description/);
    await reads("3 files are different");
    fireEvent.click(await screen.findByRole("button", { name: /^index\.html/ }));
    expect(await screen.findByRole("dialog", { name: "index.html" })).toBeInTheDocument();
  });

  it("compares with another release, in the address", async () => {
    open("/sites/marketing/releases/42");
    await press(/^Compared with release 41/);
    await screen.findByRole("dialog", { name: "Compare with another release" });
    fireEvent.change(screen.getByRole("combobox", { name: /^Release/ }), { target: { value: "39" } });
    fireEvent.click(await screen.findByRole("option", { name: /39/ }));
    await act("Compare");
    await reads(/Compared with release 39/);
    expect(at()).toContain("39");
  });

  it("says that a release does not exist", async () => {
    open("/sites/marketing/releases/999");
    expect(await screen.findByText("Release 999 not found")).toBeInTheDocument();
  });

  it("keeps the note of a release whose files were deleted, and offers nothing to go back to", async () => {
    open("/sites/marketing/releases/12");
    await reads(/The files of this release were deleted/);
    expect(screen.queryByRole("button", { name: /^Show files/ })).toBeNull();
    expect(releaseOf(findSite("marketing")!, 12)).toBeDefined();
  });

  it("downloads one, and says when that failed", async () => {
    open("/sites/marketing/releases/42", http.get("*/sites/marketing/releases/42/download*", () => HttpResponse.json({ detail: "busy" }, { status: 503 })));
    await menu("More actions for release 42", "Download…");
    await screen.findByRole("dialog", { name: "Download release 42" });
    await act("Download");
    await reads("The .zip file could not be downloaded");
  });

  it("saves a copy in Resources", async () => {
    const sent = open("/sites/marketing/releases/42");
    await menu("More actions for release 42", "Download…");
    fireEvent.click(await screen.findByRole("checkbox", { name: /^Also save a copy in Resources/ }));
    await act("Download");
    await reads("Select a folder.");
    expect(changes(sent)).toEqual([]);
  });
});
