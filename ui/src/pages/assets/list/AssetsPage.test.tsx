import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { AdminAssetsPage } from "../admin/AdminAssetsPage";
import { choose, openPage, signIn } from "../testLibrary";
import { AssetsPage } from "./AssetsPage";

const LIST = "/api/v1/portal/assets/list";
const open = (query = "", ...first: Parameters<typeof openPage>[2][]) => openPage(`/assets${query}`, (at) => <AssetsPage {...at} />, ...first);

beforeEach(() => signIn(true));

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe("Assets", () => {
  it("asks the server for what is typed, and keeps it in the address", async () => {
    const sent = open();
    await screen.findByRole("link", { name: "Weekly Inventory Report" });
    fireEvent.change(screen.getByRole("searchbox"), { target: { value: "inventory report" } });
    await waitFor(() => expect(sent.some((r) => r.path.startsWith(LIST) && r.path.includes("q=inventory+report"))).toBe(true));
    await waitFor(() => expect(window.location.search).toContain("q=inventory+report"));
  });

  it("reads the filters of an address made before", async () => {
    const sent = open("?starred=1&project=p1&sub=0");
    await waitFor(() => expect(sent.some((r) => r.path.startsWith(LIST))).toBe(true));
    const asked = new URLSearchParams(sent.find((r) => r.path.startsWith(LIST))!.path.split("?")[1]);
    expect(asked.get("f.starred")).toBe("yes");
    expect(asked.get("f.project")).toBe("only:p1");
  });

  it("says when a filter of the link is gone instead of showing an empty list", async () => {
    open("?f.project=gone");
    expect(await screen.findByText("One filter was removed")).toBeTruthy();
    expect(screen.getByText(/a project that was deleted or is not shared with you/)).toBeTruthy();
  });

  it("moves to Trash after a question, and Undo brings it back", async () => {
    const sent = open("?q=inventory+report");
    await choose("Actions for Weekly Inventory Report", /Trash/);
    fireEvent.click(await screen.findByRole("button", { name: "Move to Trash" }));
    await waitFor(() => expect(screen.queryByRole("link", { name: "Weekly Inventory Report" })).toBeNull());
    fireEvent.click(await screen.findByRole("button", { name: "Undo" }));
    expect(await screen.findByRole("link", { name: "Weekly Inventory Report" })).toBeTruthy();
    expect(sent.filter((r) => r.method === "POST" && /trash\/bulk/.test(r.path))).toHaveLength(1);
  });

  it("invites a first asset, and never says so when the list could not be read", async () => {
    open("", http.get(LIST, () => HttpResponse.json({ items: [], total: 0, page: 1, per_page: 25, filters: {}, names: {} })));
    expect(await screen.findByText("No assets yet")).toBeTruthy();
    cleanup();
    open("", http.get(LIST, () => HttpResponse.json({ detail: "away" }, { status: 503 })));
    expect(await screen.findByText("Assets could not be loaded")).toBeTruthy();
    expect(screen.queryByText("No assets yet")).toBeNull();
  });

  it("offers no change of owner to someone who is not an administrator", async () => {
    signIn(false);
    open("?q=inventory+report");
    fireEvent.pointerDown(await screen.findByRole("button", { name: "Actions for Weekly Inventory Report" }), { button: 0, ctrlKey: false });
    await screen.findAllByRole("menuitem");
    expect(screen.queryByRole("menuitem", { name: /owner/i })).toBeNull();
  });
});

describe("Assets of everybody", () => {
  it("opens an asset under the administrators' address", async () => {
    openPage("/admin/assets?q=inventory+report", (at) => <AdminAssetsPage {...at} />);
    const link = await screen.findByRole("link", { name: "Weekly Inventory Report" });
    expect(link.getAttribute("href")).toContain("/admin/assets/ast-003");
  });
});
