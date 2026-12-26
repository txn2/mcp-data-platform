import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { choose, openPage, signIn } from "../testLibrary";
import { CollectionPage } from "./CollectionPage";
import { CollectionsPage } from "./CollectionsPage";
import { CollectionEditor } from "./editor/CollectionEditor";

const ID = "col-001";
const AT = `/api/v1/portal/collections/${ID}`;

beforeEach(() => signIn(true));

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

const edit = (...first: Parameters<typeof openPage>[2][]) => openPage(`/collections/${ID}/edit`, (at) => <CollectionEditor id={ID} {...at} />, ...first);
const nameField = async () => (await screen.findByRole("textbox", { name: /^Name/ })) as HTMLInputElement;

describe("Collections", () => {
  it("makes one and goes on to fill it", async () => {
    const sent = openPage("/collections", (at) => <CollectionsPage {...at} />);
    fireEvent.click(await screen.findByRole("button", { name: "New collection" }));
    fireEvent.change(await screen.findByRole("textbox", { name: /^Name/ }), { target: { value: "For Friday" } });
    fireEvent.click(screen.getByRole("button", { name: "Create" }));
    await waitFor(() => expect(window.location.pathname).toMatch(/\/collections\/[^/]+\/edit$/));
    expect(sent.find((r) => r.method === "POST" && r.path === "/api/v1/portal/collections")?.body).toMatchObject({ name: "For Friday" });
  });

  it("shows a collection with the assets that are in it", async () => {
    openPage(`/collections/${ID}`, (at) => <CollectionPage id={ID} {...at} />);
    expect(await screen.findByRole("heading", { level: 1 })).toBeTruthy();
    await waitFor(() => expect(screen.getAllByRole("link").some((l) => /\/collections\/col-001\/assets\/|\/assets\//.test(l.getAttribute("href") ?? ""))).toBe(true));
  });
});

describe("Editing a collection", () => {
  it("saves nothing until something changed, then only once", async () => {
    const sent = edit();
    const name = await nameField();
    const save = screen.getByRole("button", { name: "Save" });
    expect(save.getAttribute("aria-disabled") ?? String((save as HTMLButtonElement).disabled)).toBe("true");
    fireEvent.change(name, { target: { value: "A name that is kept" } });
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(sent.filter((r) => r.method === "PUT")).toHaveLength(1));
    expect(sent.find((r) => r.method === "PUT")?.body).toMatchObject({ name: "A name that is kept" });
  });

  it("keeps what is written when somebody else saved first, and lets the reader decide", async () => {
    edit(http.put(AT, () => HttpResponse.json({ type: "urn:mcp-data-platform:problem:changed-since", changed_by: "marcus.johnson@example.com", changed_at: new Date().toISOString() }, { status: 412 })));
    fireEvent.change(await nameField(), { target: { value: "Another name" } });
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(await screen.findByRole("button", { name: "Save my version" })).toBeTruthy();
    expect(screen.getByRole("button", { name: /^Discard my changes and show the version by/ })).toBeTruthy();
    expect((await nameField()).value).toBe("Another name");
  });

  it("gives back discarded changes", async () => {
    edit();
    const was = (await nameField()).value;
    fireEvent.change(await nameField(), { target: { value: "Another name" } });
    fireEvent.click(screen.getByRole("button", { name: "Discard changes" }));
    await waitFor(async () => expect((await nameField()).value).toBe(was));
    fireEvent.click(await screen.findByRole("button", { name: "Undo" }));
    await waitFor(async () => expect((await nameField()).value).toBe("Another name"));
  });

  it("asks before a collection goes to Trash", async () => {
    const sent = edit();
    await choose("More actions", "Move to Trash…");
    expect(await screen.findByRole("dialog", { name: /to Trash\?$/ })).toBeTruthy();
    expect(sent.filter((r) => r.method !== "GET" && /bulk|trash/.test(r.path))).toEqual([]);
  });
});
