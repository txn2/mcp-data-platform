import { fireEvent, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { http, HttpResponse } from "msw";

import { ApiError } from "@/api/portal/client";
import { findSite, newest } from "@/mocks/data/siteStore";
import { act, begin, changes, end, fill, menu, open, press, reads } from "../testSite";
import { useSendings } from "./sending";

beforeEach(() => begin());
afterEach(() => { end(); useSendings.setState({ sendings: {}, jobs: {} }); vi.restoreAllMocks(); });

const chooseFolder = async (files: Record<string, string>) => {
  await screen.findByRole("button", { name: "Choose a folder" });
  const input = document.querySelector<HTMLInputElement>("input[webkitdirectory]")!;
  const list = Object.entries(files).map(([path, text]) => {
    const f = new File([text], path.split("/").pop()!);
    Object.defineProperty(f, "webkitRelativePath", { value: path });
    return f;
  });
  fireEvent.change(input, { target: { files: list } });
};
const start = () => open("/sites/marketing");
const form = async () => { start(); await press("Publish files…"); };

describe("publishing files", () => {
  it("says what changes and what is lost before anything is sent", async () => {
    const sent = start();
    await press("Publish files…");
    await reads("This makes release 43 and shows it in dev. Other environments do not change.");
    await act("Publish to dev");
    await reads("Choose a folder or a .zip file.");
    await chooseFolder({ "site/index.html": "<h1>New</h1>", "site/new.html": "<p>More</p>" });
    await reads(/Compared with release 42: 1 file changed, 1 new\./);
    await reads(/\d+ files of release 42 are not among these files\./);
    expect(changes(sent).map((s) => s.path)).toEqual(["/sites/marketing/uploads/compare"]);
  });

  it("publishes into dev only, and offers the next step", async () => {
    const sent = start();
    await press("Publish files…");
    await chooseFolder({ "site/index.html": "<h1>New</h1>" });
    await reads(/Compared with release 42/);
    await fill("What changed", "New start page");
    await act("Publish to dev");
    await screen.findByText("Release 43 is in dev");
    await reads("stage still has release 41 until you promote this one.");
    expect(changes(sent).find((s) => s.path.endsWith("/publish"))?.body).toMatchObject({ note: "New start page" });
    expect(newest(findSite("marketing")!)!.number).toBe(43);
    expect(findSite("marketing")!.environments.map((e) => e.release)).toEqual([43, 41, 39]);
    await act("Promote to stage…");
    expect(await screen.findByRole("dialog", { name: "Promote release 43 to stage?" })).toBeInTheDocument();
  });

  it("promotes the release that was made, also before the site is read again", async () => {
    let made = false;
    const sent = open("/sites/marketing",
      http.get("*/api/v1/portal/sites/marketing", () => (made ? new Promise<undefined>(() => {}) : undefined)),
      http.post("*/sites/marketing/uploads/publish", () => { made = true; }));
    await press("Publish files…");
    await chooseFolder({ "site/index.html": "<h1>New</h1>" });
    await reads(/Compared with release 42/);
    await act("Publish to dev");
    await screen.findByText("Release 43 is in dev");
    await act("Promote to stage…");
    await screen.findByRole("dialog", { name: "Promote release 43 to stage?" });
    await act("Promote to stage");
    await waitFor(() => expect(changes(sent).find((s) => s.path.endsWith("/promote"))?.body).toMatchObject({ from: "dev", to: "stage", release: 43 }));
  });

  it("warns when there is no start page", async () => {
    await form();
    await chooseFolder({ "site/about.html": "x" });
    await reads("There is no file “index.html”.");
  });

  it("says that it waits for another publish", async () => {
    const job = { id: "sjob_w", kind: "publish", status: "running", phase: "Waiting for another publish", step: 1, steps: 4, environment: "dev", done: 0, total: 0, pages: 0, bytes: 0, skipped: [], forms: [] };
    open("/sites/marketing", http.get("*/sites/marketing/jobs", () => HttpResponse.json({ jobs: [job] })), http.get("*/sites/marketing/jobs/sjob_w", () => HttpResponse.json(job)));
    await reads("Waiting until another publish is done");
  });

  it("does not publish what the server refuses, and says why", async () => {
    const problems = [{ path: "film.mp4", reason: "It has 90 MB. Each file can have up to 64 MB." }];
    const sent = open("/sites/marketing", http.post("*/sites/marketing/uploads/compare", () => HttpResponse.json({ release: 42, files: 1, bytes: 1, new: { total: 0, first: [] }, changed: { total: 0, first: [] }, missing: { total: 0, first: [] }, same: 0, has_start: true, problems, problems_total: 1, send: [] })));
    await press("Publish files…");
    await chooseFolder({ "site/film.mp4": "x" });
    await reads("These files cannot be publishedfilm.mp4: It has 90 MB.");
    await act("Publish to dev");
    await reads("These files cannot be published. The reason is below.");
    expect(changes(sent).some((s) => s.path.endsWith("/publish"))).toBe(false);
  });

  it("says that the connection dropped, and sends only the rest", async () => {
    let drops = true;
    const sent = open("/sites/marketing", http.put("*/sites/marketing/uploads/*", () => (drops ? new HttpResponse(null, { status: 502 }) : undefined)));
    await press("Publish files…");
    await chooseFolder({ "site/index.html": "<h1>Changed</h1>" });
    await reads(/Compared with release 42/);
    await act("Publish to dev");
    await screen.findByText("The connection dropped");
    await reads("No release was made. dev still has release 42.");
    drops = false;
    await act("Send the rest");
    await screen.findByText("Release 43 is in dev");
    expect(changes(sent).filter((s) => s.path.endsWith("/publish"))).toHaveLength(1);
  });

  it("says why a comparison failed and compares again", async () => {
    let fails = true;
    open("/sites/marketing", http.post("*/sites/marketing/uploads/compare", () => (fails ? HttpResponse.json({ detail: "busy" }, { status: 503 }) : undefined)));
    await press("Publish files…");
    await chooseFolder({ "site/index.html": "x" });
    await reads("The comparison with the current release could not be loaded");
    await act("Publish to dev");
    await reads("These files could not be compared yet.");
    fails = false;
    await act("Try again");
    await reads(/Compared with release 42/);
  });

  it("asks before what was chosen is thrown away", async () => {
    await form();
    await fill("What changed", "Something");
    await act("Close");
    expect(await screen.findByRole("alertdialog")).toBeInTheDocument();
    expect(screen.getByLabelText("What changed")).toHaveValue("Something");
  });
});

describe("sending files in the background", () => {
  it("tells a refusal from a lost connection", async () => {
    const { send } = await import("./sending");
    const api = await import("@/api/sites/publish");
    const from = { name: "site", zip: false, files: [{ path: "a", sha256: "1", size: 1, file: new Blob(["a"]) }] };
    vi.spyOn(api, "compareFiles").mockRejectedValueOnce(new ApiError(413, "too large"));
    await send("careers", from, "");
    expect(useSendings.getState().sendings.careers).toMatchObject({ state: "refused", why: "Too large" });
    vi.spyOn(api, "compareFiles").mockRejectedValueOnce(new ApiError(502, "bad gateway"));
    await send("careers", from, "");
    expect(useSendings.getState().sendings.careers?.state).toBe("lost");
  });
});

describe("copying a website", () => {
  it("copies into dev, and leaves its forms and gaps to settle", async () => {
    const sent = start();
    await menu("More for this site", /^Copy a website into dev…/);
    await fill(/^Address of the website/, "not an address");
    await act("Start copying");
    await reads("This is not a complete web address.");
    await fill(/^Address of the website/, "www.example.org");
    await act("Start copying");
    await screen.findByText("www.example.org is copied");
    await reads(/pages? (has|have) a form/);
    await reads(/could not be copied/);
    expect(changes(sent)[0]?.body).toMatchObject({ url: "https://www.example.org" });
    const [choose] = await screen.findAllByRole("button", { name: /^Choose a form for/ });
    fireEvent.click(choose!);
    await screen.findByRole("dialog", { name: "Choose a form" });
    fireEvent.click(await screen.findByRole("combobox", { name: /^Form of this portal/ }));
    fireEvent.click((await screen.findAllByRole("option"))[0]!);
    await act("Use this form");
    await reads(/(The answers now arrive in this portal|The answers of \d+ of \d+ forms are still sent to the old website)\./);
  });
});
