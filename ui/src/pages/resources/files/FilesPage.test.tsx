import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse, type HttpHandler } from "msw";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { trashed } from "@/mocks/data/fileStore";
import { choose, openPage, signIn } from "@/pages/assets/testLibrary";
import { FilesPage } from "./FilesPage";

const AT = "/api/v1/resources";
const open = (address: string, ...first: HttpHandler[]) => openPage(address, (at) => <FilesPage {...at} />, ...first);
const file = (name: string) => screen.findByRole("link", { name });

beforeEach(() => signIn(true));

afterEach(() => {
  cleanup();
  trashed.clear();
  localStorage.clear();
  vi.unstubAllGlobals();
});

describe("Resources", () => {
  it("starts with the libraries a person can open, and the ones only administrators have are theirs", async () => {
    open("/resources");
    expect(await file("My Resources")).toBeTruthy();
    expect(await file("Global")).toBeTruthy();
    expect(await file("Files of colleagues")).toBeTruthy();
    cleanup();
    signIn(false);
    open("/resources");
    expect(await file("Global")).toBeTruthy();
    expect(screen.queryByRole("link", { name: "Files of colleagues" })).toBeNull();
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
    fireEvent.click(within(screen.getByRole("group", { name: "Look in" })).getByRole("button", { name: "This folder" }));
    await waitFor(() => expect(screen.queryByRole("link", { name: "ETL Runbook" })).toBeNull());
  });

  it("says that a folder is gone, and leads back", async () => {
    open("/resources/lib/global/nowhere", http.get(`${AT}/list`, () => HttpResponse.json({ detail: "no folder" }, { status: 404 })));
    expect(await screen.findByText("Folder not found")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Go to the top" }));
    await waitFor(() => expect(window.location.pathname).not.toMatch(/nowhere/));
  });

  it("asks for the folder first when an upload starts at the top", async () => {
    open("/resources");
    await file("Global");
    fireEvent.click(screen.getByRole("button", { name: "Upload" }));
    const asked = await screen.findByRole("dialog", { name: "Upload into which folder?" });
    fireEvent.click(within(asked).getByRole("button", { name: "Cancel" }));
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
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
