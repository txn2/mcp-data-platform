import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it } from "vitest";
import { http, HttpResponse } from "msw";

import { findSite, newest } from "@/mocks/data/siteStore";
import { act, at, begin, changes, end, fill, open, press, reads } from "../testSite";

beforeEach(() => begin());
afterEach(end);

const RELEASE = "/sites/marketing-new-look/release";

describe("the branches of a site", () => {
  it("lists those that are open, and those that ended when asked", async () => {
    open("/sites/marketing/branches");
    expect(await screen.findByRole("link", { name: /^marketing-new-look/ })).toBeInTheDocument();
    expect(screen.queryByRole("link", { name: /^marketing-easter/ })).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: /^Ended/ }));
    expect(await screen.findByRole("link", { name: /^marketing-easter/ })).toBeInTheDocument();
  });

  it("starts one from dev, without a change for visitors", async () => {
    open("/sites/marketing/branches");
    await press(/^New branch/);
    await fill(/^Name/, "summer");
    await act("Create branch");
    await waitFor(() => expect(findSite("marketing-summer")?.branch).toMatchObject({ original: "marketing", status: "open" }));
    await waitFor(() => expect(at()).toContain("/sites/marketing-summer"));
  });

  it("says that the branches did not load", async () => {
    open("/sites/marketing/branches", http.get("*/sites/marketing/branches*", () => HttpResponse.json({ detail: "no" }, { status: 500 })));
    expect(await screen.findByText("The branches could not be loaded")).toBeInTheDocument();
  });
});

describe("releasing a branch", () => {
  it("copies what changed in the original, one file or all that are safe", async () => {
    open(RELEASE);
    await screen.findByRole("heading", { name: /4 files changed in marketing/ });
    fireEvent.click(await screen.findByRole("button", { name: /^Copy here ?css\/site\.css/ }));
    await screen.findByRole("heading", { name: /3 files changed in marketing/ });
    const theirs = newest(findSite("marketing")!)!.files["css/site.css"]!.sha;
    expect(newest(findSite("marketing-new-look")!)!.files["css/site.css"]!.sha).toBe(theirs);
  });

  it("lets a person choose where both changed a file, and remembers it", async () => {
    open(RELEASE);
    fireEvent.click(await screen.findByRole("button", { name: /^Compare… ?index\.html/ }));
    await screen.findByRole("dialog", { name: "index.html" });
    await act(/^Keep/);
    await waitFor(() => expect(screen.queryByRole("button", { name: /^Compare… ?index\.html/ })).toBeNull());
    end();
    open(RELEASE);
    await screen.findByRole("heading", { name: /3 files changed in marketing/ });
  });

  it("settles where an old link goes", async () => {
    const sent = open(RELEASE);
    fireEvent.click(await screen.findByRole("button", { name: /^Use suggestion ?\/prices/ }));
    await waitFor(() => expect(changes(sent)).toHaveLength(1));
    fireEvent.click(await screen.findByRole("button", { name: /^Choose… ?\/jobs/ }));
    fireEvent.click(await screen.findByRole("radio", { name: /^Show “Not found”/ }));
    await act("Save");
    await waitFor(() => expect(screen.queryByText(/pages? (is|are) missing in this branch/)).toBeNull());
  });

  it("says what is still open, and puts the branch into dev and not in front of visitors", async () => {
    open(RELEASE);
    await press("Release into marketing…");
    const window = await screen.findByRole("dialog", { name: "Release into marketing" });
    expect(window).toHaveTextContent("Unresolved: 4 files from step 1 and 2 pages from step 2.");
    await act("Release");
    expect(await screen.findByRole("dialog", { name: "Release 43 is now in dev of marketing" })).toHaveTextContent("The branch can no longer be changed.");
    const s = findSite("marketing")!;
    expect(s.environments.map((e) => e.release)).toEqual([43, 41, 39]);
    expect(findSite("marketing-new-look")!.branch).toMatchObject({ status: "released", released: 43 });
  });

  it("keeps the branch open when the release is refused", async () => {
    open(RELEASE, http.post("*/sites/marketing-new-look/branch/release", () => HttpResponse.json({ detail: "marketing has another release by now." }, { status: 409 })));
    await press("Release into marketing…");
    await act("Release");
    await reads(/The branch could not be released.*marketing has another release by now\./i);
  });

  it("only reads one that was closed", async () => {
    open("/sites/marketing-menu/release");
    expect(await screen.findByText("This branch was closed")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /^Release into/ })).toBeNull();
  });

  it("says how one ended, once on each page", async () => {
    open("/sites/marketing-easter/release");
    expect(await screen.findByText("Released as release 33 of marketing")).toBeInTheDocument();
    expect(screen.queryByText("This branch was released")).toBeNull();
    end();
    open("/sites/marketing-easter");
    expect(await screen.findByText("This branch was released")).toBeInTheDocument();
  });

  it("closes one after a question, from the note on every page", async () => {
    open("/sites/marketing-new-look");
    await press("Close branch…");
    const asked = await screen.findByRole("dialog", { name: "Close branch “marketing-new-look”?" });
    fireEvent.click(within(asked).getByRole("button", { name: "Close branch" }));
    await waitFor(() => expect(findSite("marketing-new-look")!.branch!.status).toBe("closed"));
  });
});
