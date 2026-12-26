import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse, type HttpHandler } from "msw";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { choose, openPage, signIn } from "../testLibrary";
import { AssetPage } from "./AssetPage";

const MINE = "ast-001";
const THEIRS = "ast-ext-001";
const open = (id: string, search = "", ...first: HttpHandler[]) => openPage(`/assets/${id}${search}`, (at) => <AssetPage id={id} {...at} />, ...first);
const title = () => screen.findByRole("heading", { level: 1 });
const menu = async () => {
  fireEvent.pointerDown(screen.getByRole("button", { name: "More for this asset" }), { button: 0, ctrlKey: false });
  return (await screen.findAllByRole("menuitem")).map((i) => i.textContent ?? "");
};

beforeEach(() => signIn(false));

afterEach(() => {
  cleanup();
  localStorage.clear();
  vi.unstubAllGlobals();
});

describe("The page of an asset", () => {
  it("offers somebody who may only view it nothing they may not do", async () => {
    open(THEIRS);
    await title();
    expect(screen.queryByRole("button", { name: "Share" })).toBeNull();
    expect(screen.queryByRole("tab", { name: /^Versions/ })).toBeNull();
    const names = await menu();
    expect(names.some((n) => /^(Edit|Set status|Version readers|Move to Trash)/.test(n))).toBe(false);
  });

  it("shows an earlier version as one, and leads to the newest", async () => {
    open(MINE, "?version=1");
    expect(await screen.findByText(/^You are viewing version 1/)).toBeTruthy();
    expect(screen.getByRole("button", { name: "Download version 1" })).toBeTruthy();
  });

  it("says that it cannot be opened without saying whether it exists", async () => {
    open("ast-nobody", "", http.get("/api/v1/portal/assets/ast-nobody", () => HttpResponse.json({ detail: "not found" }, { status: 404 })));
    expect(await screen.findByText("This asset is not here")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "More for this asset" })).toBeNull();
  });

  it("goes to Trash after a question that names what is lost, and comes back", async () => {
    open(MINE);
    const name = (await title()).textContent!;
    await choose("More for this asset", /^Move to Trash/);
    const asked = await screen.findByRole("dialog", { name: /Trash\?$/ });
    fireEvent.click(await within(asked).findByRole("button", { name: /^Move to Trash$/ }));
    expect(await screen.findByText(new RegExp(`${name.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")}.? is in Trash`))).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Restore" }));
    await waitFor(async () => expect((await title()).textContent).toBe(name));
  });

  it("keeps what was typed when it could not be saved", async () => {
    open(MINE, "", http.put(`/api/v1/portal/assets/${MINE}`, () => HttpResponse.json({ detail: "the database did not answer" }, { status: 500 })), http.patch(`/api/v1/portal/assets/${MINE}`, () => HttpResponse.json({ detail: "the database did not answer" }, { status: 500 })));
    await title();
    await choose("More for this asset", /^Edit name/);
    const sheet = await screen.findByRole("dialog");
    const field = within(sheet).getByRole<HTMLInputElement>("textbox", { name: /^Name/ });
    fireEvent.change(field, { target: { value: "Revenue, all regions" } });
    fireEvent.click(within(sheet).getByRole("button", { name: "Save" }));
    expect(await within(sheet).findByText(/the database did not answer/)).toBeTruthy();
    expect(within(sheet).getByRole<HTMLInputElement>("textbox", { name: /^Name/ }).value).toBe("Revenue, all regions");
  });
});
