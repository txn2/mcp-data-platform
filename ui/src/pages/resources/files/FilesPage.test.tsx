import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse, type HttpHandler } from "msw";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { trashed } from "@/mocks/data/fileStore";
import { choose, openPage, signIn } from "@/pages/assets/testLibrary";
import { FilesPage } from "./FilesPage";
import { endJob } from "./uploading";

const AT = "/api/v1/resources";
const open = (address: string, ...first: HttpHandler[]) => openPage(address, (at) => <FilesPage {...at} />, ...first);
const file = (name: string) => screen.findByRole("link", { name });

beforeEach(() => signIn(true));

afterEach(() => {
  cleanup();
  endJob();
  trashed.clear();
  localStorage.clear();
  vi.unstubAllGlobals();
});

describe("Resources", () => {
  it("starts with the libraries a person can open, and the ones only administrators have are theirs", async () => {
    open("/resources");
    expect(await file("My Resources")).toBeTruthy();
    expect(await file("Global")).toBeTruthy();
    expect(await file("Personal libraries")).toBeTruthy();
    cleanup();
    signIn(false);
    open("/resources");
    expect(await file("Global")).toBeTruthy();
    expect(screen.queryByRole("link", { name: "Personal libraries" })).toBeNull();
  });

  it("offers no change to a person who may only read the folder", async () => {
    signIn(false);
    open("/resources/lib/global/documentation");
    await file("SQL Style Guide");
    expect(screen.queryByRole("button", { name: "Upload" })).toBeNull();
    expect(screen.queryByRole("button", { name: "New folder" })).toBeNull();
    fireEvent.pointerDown(screen.getByRole("button", { name: "Actions for SQL Style Guide" }), { button: 0, ctrlKey: false });
    const names = (await screen.findAllByRole("menuitem")).map((i) => i.textContent ?? "");
    expect(names.some((n) => n.startsWith("Download"))).toBe(true);
    expect(names.some((n) => /Delete|Move to|Name, description/.test(n))).toBe(false);
  });

  it("looks in every library, or in this one alone when that is asked", async () => {
    open("/resources/lib/global/documentation?q=runbook");
    expect(await file("ETL Runbook")).toBeTruthy();
    fireEvent.click(within(screen.getByRole("group", { name: "Search in" })).getByRole("button", { name: "This folder" }));
    await waitFor(() => expect(screen.queryByRole("link", { name: "ETL Runbook" })).toBeNull());
  });

  it("says that a folder is gone, and leads back", async () => {
    open("/resources/lib/global/nowhere", http.get(`${AT}/list`, () => HttpResponse.json({ detail: "no folder" }, { status: 404 })));
    expect(await screen.findByText("Folder not found")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Go to top level" }));
    await waitFor(() => expect(window.location.pathname).not.toMatch(/nowhere/));
  });

  /** The upload's request, which jsdom cannot send with a file in it, as a fetch that the handlers answer. */
  class Sent {
    status = 0;
    statusText = "";
    responseText = "";
    withCredentials = false;
    upload = {};
    onload = () => {};
    private to = "";
    open(_: string, url: string) { this.to = url; }
    setRequestHeader() {}
    abort() {}
    send(body: FormData) {
      void fetch(this.to, { method: "POST", body }).then(async (res) => {
        this.status = res.status;
        this.responseText = await res.text();
        this.onload();
      });
    }
  }

  const asked = (name: string | RegExp) => screen.findByRole("dialog", { name });
  const upload = () => fireEvent.click(screen.getByRole("button", { name: "Upload" }));
  const give = (box: HTMLElement, ...names: string[]) =>
    fireEvent.change(box.querySelector<HTMLInputElement>("input[type=file]:not([webkitdirectory])")!, { target: { files: names.map((n) => new File([`about ${n}`], n, { type: "text/plain" })) } });

  it("uploads to the top level of a library without asking for a folder, and marks the files", async () => {
    vi.stubGlobal("XMLHttpRequest", Sent);
    const sent = open("/resources/lib/global");
    await file("documentation");
    upload();
    const sheet = await asked("Upload to “Global”");
    give(sheet, "one.txt", "two.txt");
    fireEvent.click(await within(sheet).findByRole("button", { name: "Upload 2 files" }));
    const row = (await file("one.txt")).closest("tr")!;
    expect(await file("two.txt")).toBeTruthy();
    expect(within(row).getByText("New")).toBeTruthy();
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(window.location.pathname).toMatch(/\/lib\/global$/);
    expect(sent.some((r) => r.method === "POST" && r.path.endsWith("/folders"))).toBe(false);
  });

  it("goes to another existing folder when that is chosen, and offers no new one", async () => {
    open("/resources/lib/global");
    await file("documentation");
    upload();
    fireEvent.click(within(await asked("Upload to “Global”")).getByRole("button", { name: "Change folder…" }));
    const places = await asked("Change folder");
    expect((await within(places).findByRole<HTMLInputElement>("radio", { name: "Global" })).checked).toBe(true);
    fireEvent.change(within(places).getByRole("searchbox", { name: "Search folders" }), { target: { value: "no such folder" } });
    expect(await within(places).findByText("No folder with this name.")).toBeTruthy();
    expect(within(places).queryByText(/create|new folder/i)).toBeNull();
    fireEvent.change(within(places).getByRole("searchbox", { name: "Search folders" }), { target: { value: "documentation" } });
    fireEvent.click(await within(places).findByRole("radio", { name: /^documentation/ }));
    fireEvent.click(within(places).getByRole("button", { name: "Use this folder" }));
    expect(await asked("Upload to “documentation”")).toBeTruthy();
  });

  it("asks where the files go only where no place is open", async () => {
    open("/resources/lib/all");
    await screen.findAllByRole("link", { name: "Global" });
    upload();
    const places = await asked("Where do the files go?");
    fireEvent.click(await within(places).findByRole("radio", { name: "My Resources" }));
    fireEvent.click(within(places).getByRole("button", { name: "Continue" }));
    expect(await asked("Upload to “My Resources”")).toBeTruthy();
  });

  it("offers a person with rights to some folders those folders alone", async () => {
    signIn(false);
    open("/resources/lib/global");
    await file("documentation");
    expect(screen.queryByRole("button", { name: "New folder" })).toBeNull();
    upload();
    const places = await asked("Where do the files go?");
    const names = (await within(places).findAllByRole("radio")).map((r) => r.closest("label")!.textContent);
    expect(names.length).toBeGreaterThan(0);
    expect(names.every((n) => n!.startsWith("Global › "))).toBe(true);
  });

  it("names what uses a file before it goes to Trash, and brings it back", async () => {
    const sent = open("/resources/lib/global/documentation");
    await file("SQL Style Guide");
    await choose("Actions for SQL Style Guide", /^Delete/);
    const asked = await screen.findByRole("dialog", { name: /Move “?SQL Style Guide”? to Trash\?/ });
    fireEvent.click(await within(asked).findByRole("button", { name: "Move to Trash" }));
    await waitFor(() => expect(screen.queryByRole("link", { name: "SQL Style Guide" })).toBeNull());
    expect(sent.some((r) => r.method !== "GET" && r.path.startsWith(AT))).toBe(true);
    fireEvent.click(await screen.findByRole("button", { name: "Undo" }));
    expect(await file("SQL Style Guide")).toBeTruthy();
  });

  it("keeps what was typed when the folder could not be made", async () => {
    open("/resources/lib/global/documentation", http.post(`${AT}/folders`, () => HttpResponse.json({ detail: "a folder with this name exists" }, { status: 409 })));
    await file("SQL Style Guide");
    fireEvent.click(screen.getByRole("button", { name: "New folder" }));
    const sheet = await screen.findByRole("dialog", { name: "New folder" });
    fireEvent.change(within(sheet).getByRole("textbox", { name: /^Name/ }), { target: { value: "Contracts 2026" } });
    fireEvent.click(within(sheet).getByRole("button", { name: "Create folder" }));
    expect(await within(sheet).findByText(/a folder with this name exists/i)).toBeTruthy();
    expect(within(sheet).getByRole<HTMLInputElement>("textbox", { name: /^Name/ }).value).toBe("Contracts 2026");
  });
});
