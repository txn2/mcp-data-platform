import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse, type HttpHandler } from "msw";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { allFiles, fileNamed, trashed, versionsOfFile } from "@/mocks/data/fileStore";
import { mockResourceVersions } from "@/mocks/data/resources";
import { handlers } from "@/mocks/handlers";
import { useAuthStore } from "@/stores/auth";
import { Toasts } from "@/components/ui/toast";
import { renderAt, serve } from "@/test/serve";
import { FilePage } from "./FilePage";

const ME = "sarah.chen@example.com";
const TEXT = "res-001";
const AT = "/api/v1/resources";

function open(id: string, { base = "/resources", query = "", first = [] }: { base?: string; query?: string; first?: HttpHandler[] } = {}) {
  const sent = serve(...first, ...(handlers as HttpHandler[]));
  const page = renderAt(`${base}/${id}${query}`, (at) => <><FilePage id={id} base={base} {...at} /><Toasts /></>);
  return { sent, ...page };
}

const signIn = (admin: boolean) => useAuthStore.setState({ user: { user_id: ME, email: ME, roles: admin ? ["admin"] : ["analyst"], is_admin: admin, persona: admin ? "admin" : "analyst" } as never });
const menu = async () => fireEvent.pointerDown(await screen.findByRole("button", { name: "More actions" }), { button: 0, ctrlKey: false });
const choose = async (name: RegExp) => { await menu(); fireEvent.click(await screen.findByRole("menuitem", { name })); };
const items = async () => { await menu(); return (await screen.findAllByRole("menuitem")).map((i) => i.textContent); };

let was: object;
let versions: (typeof mockResourceVersions)[string];

beforeEach(() => {
  localStorage.setItem("mock-persona", "admin");
  signIn(true);
  was = { ...fileNamed(TEXT) };
  versions = [...versionsOfFile(fileNamed(TEXT)!)];
});

afterEach(() => {
  cleanup();
  trashed.clear();
  Object.assign(fileNamed(TEXT)!, was);
  mockResourceVersions[TEXT] = versions;
  vi.unstubAllGlobals();
});

describe("A file", () => {
  it("is called what people call it, says its version, and where it is kept", async () => {
    open(TEXT);
    expect(await screen.findByRole("heading", { level: 1, name: "SQL Style Guide" })).toBeTruthy();
    expect(await screen.findByText("Version 3")).toBeTruthy();
    expect(screen.getByRole("button", { name: "Global" })).toBeTruthy();
  });

  it.each([
    ["their own", ME, true],
    ["anybody else's", "dana.kim@example.com", false],
  ])("attached to a project's discussion: a Viewer deletes %s only, and moves or shares none (#3595)", async (_, uploader_email, deletes) => {
    localStorage.setItem("mock-persona", "analyst");
    signIn(false);
    const attached = { ...fileNamed(TEXT)!, scope: "project", scope_id: "prj_supplier", path: "discussions/sup-1", uploader_email, uploader_sub: uploader_email };
    open(TEXT, { first: [http.get(`${AT}/${TEXT}`, () => HttpResponse.json(attached))] });
    await screen.findByRole("heading", { level: 1 });
    const offered = await items();
    expect(offered.includes("Delete…")).toBe(deletes);
    expect(offered.filter((i) => /^(Move|Share)/.test(i ?? ""))).toEqual([]);
  });

  it("is no longer new once it is open", async () => {
    const { sent } = open(TEXT);
    await waitFor(() => expect(sent.filter((r) => r.path === `/api/v1/portal/resources/${TEXT}/opened`)).toHaveLength(1));
  });

  it("tells who opens it, how it is found and how often it is read", async () => {
    open(TEXT, { query: "?tab=details" });
    expect(await screen.findByText("Everyone signed in")).toBeTruthy();
    expect(screen.getByText("File contents, name, description and tags")).toBeTruthy();
    expect(screen.getByText(/in the last 30 days/)).toBeTruthy();
  });

  it("offers every change to whoever keeps the folder", async () => {
    open(TEXT);
    await screen.findByText("Version 3");
    await waitFor(async () => expect(await items()).toEqual(expect.arrayContaining([expect.stringContaining("New version…"), "Move to…", "Delete…"])));
  });

  it("offers no change to someone who only reads", async () => {
    localStorage.setItem("mock-persona", "analyst");
    signIn(false);
    const file = allFiles.find((f) => f.display_name.startsWith("Returns without a receipt"))!;
    open(file.id);
    await screen.findByRole("heading", { level: 1, name: file.display_name });
    expect(await items()).toEqual(["Add to project…", "Copy link", "Copy reference"]);
    expect(screen.queryByRole("button", { name: "Share" })).toBeNull();
  });
});

describe("Its versions", () => {
  it("opens an earlier one on the page and goes back", async () => {
    open(TEXT, { query: "?version=1" });
    expect(await screen.findByText("You are viewing version 1,")).toBeTruthy();
    expect(screen.getByRole("button", { name: "Download version 1" })).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Back to current version" }));
    await waitFor(() => expect(screen.queryByText("You are viewing version 1,")).toBeNull());
    expect(window.location.search).toBe("");
  });

  it("makes an earlier one the current one, and takes that back", async () => {
    open(TEXT, { query: "?version=1" });
    fireEvent.click(await screen.findByRole("button", { name: "Restore version 1…" }));
    fireEvent.click(within(await screen.findByRole("dialog")).getByRole("button", { name: "Restore" }));
    expect(await screen.findByText("Version 1 was restored")).toBeTruthy();
    expect(versionsOfFile(fileNamed(TEXT)!)[0]).toMatchObject({ version: 4, restored_from: 1 });
    fireEvent.click(screen.getByRole("button", { name: "Undo" }));
    await waitFor(() => expect(versionsOfFile(fileNamed(TEXT)!)[0]).toMatchObject({ version: 5, restored_from: 3 }));
  });

  it("says that they could not be read, and keeps the file", async () => {
    open(TEXT, { query: "?tab=versions", first: [http.get(`${AT}/:id/versions`, () => new HttpResponse(null, { status: 400 }))] });
    expect(await screen.findByText("The versions could not be loaded")).toBeTruthy();
    expect(screen.getByText(/Try again in a moment\./)).toBeTruthy();
    expect(screen.getAllByRole("heading", { level: 1, name: "SQL Style Guide" })).not.toHaveLength(0);
  });

  it("says when an export stopped before the end", async () => {
    open("res-008");
    expect(await screen.findByText("This file is incomplete.")).toBeTruthy();
    expect(screen.getByText(/the limit of 100,000 rows/)).toBeTruthy();
  });
});

describe("Changing it", () => {
  it("changes how search finds it, and nothing else of it", async () => {
    const { sent } = open(TEXT);
    await choose(/Name, description/);
    fireEvent.click(await screen.findByRole("radio", { name: /Folder only/ }));
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(sent.find((r) => r.method === "PATCH")?.body).toMatchObject({ index: "none", display_name: "SQL Style Guide" }));
    expect(sent.find((r) => r.method === "PATCH")!.body).not.toHaveProperty("visible_from");
  });

  it("keeps the ending of a name", async () => {
    open("file-1");
    await choose(/Name, description/);
    const name = await screen.findByRole("textbox", { name: "Name" });
    fireEvent.change(name, { target: { value: "Other" } });
    fireEvent.blur(name);
    expect(await screen.findByText(/^Keep the extension “\./)).toBeTruthy();
  });

  it("does not take a time on sites that ends before it starts", async () => {
    const { sent } = open("res-004");
    await choose(/Name, description/);
    fireEvent.change(await screen.findByLabelText("Visible until"), { target: { value: "2026-01-01T09:00" } });
    expect(await screen.findByText(/This is before “Visible from”/)).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(sent.some((r) => r.method === "PATCH")).toBe(false);
  });

  it("changes its kind", async () => {
    const { sent } = open(TEXT, { query: "?tab=details" });
    fireEvent.click(await screen.findByRole("button", { name: /^Change…/ }));
    expect(await screen.findByRole("button", { name: "Save" })).toHaveProperty("ariaDisabled", "true");
    expect(sent.some((r) => r.method === "PATCH")).toBe(false);
  });

  it("goes to Trash after a question that names it, and comes back", async () => {
    open(TEXT);
    await choose(/Delete…/);
    const ask = await screen.findByRole("dialog", { name: /SQL Style Guide/ });
    fireEvent.click(within(ask).getByRole("button", { name: "Move to Trash" }));
    expect(await screen.findByText("“SQL Style Guide” is in Trash")).toBeTruthy();
    expect(trashed.has(TEXT)).toBe(true);
    fireEvent.click(screen.getByRole("button", { name: "Restore" }));
    await waitFor(() => expect(trashed.has(TEXT)).toBe(false));
  });
});

describe("A file that does not open", () => {
  it("says who stopped sharing it, and lets the reader ask again", async () => {
    open("ended");
    expect(await screen.findByText("“Budget for the opening.xlsx” is no longer shared with you")).toBeTruthy();
    expect(await screen.findByRole("button", { name: "Request access" })).toBeTruthy();
  });

  it("is not there", async () => {
    open("nothing");
    expect(await screen.findByText(/is not here|not found|no longer/i)).toBeTruthy();
  });

  it("can be tried again when the connection dropped", async () => {
    let fails = true;
    open(TEXT, { first: [http.get(`${AT}/${TEXT}`, () => (fails ? HttpResponse.json({ error: "no" }, { status: 400 }) : undefined))] });
    const again = await screen.findByRole("button", { name: "Try again" });
    fails = false;
    fireEvent.click(again);
    expect(await screen.findByRole("heading", { level: 1, name: "SQL Style Guide" })).toBeTruthy();
  });

  // A page is shown up to 32 MB and edited up to 2 MB (#3704).
  it("shows a page of 3 MB, and says why its text cannot be edited", async () => {
    Object.assign(fileNamed(TEXT)!, { mime_type: "text/html", filename: "stores.html", size_bytes: 3 * 1024 * 1024 });
    open(TEXT);
    expect(await screen.findByTitle("HTML Preview")).toBeInTheDocument();
    const edit = screen.getByRole("button", { name: /^Edit (text|HTML)$/ });
    expect(edit).toHaveAttribute("aria-disabled", "true");
    expect(edit).toHaveAccessibleDescription("This file is 3 MB. Files up to 2 MB can be edited here.");
  });
});
