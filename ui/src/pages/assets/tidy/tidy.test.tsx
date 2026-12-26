import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import type { TrashRow } from "@/api/portal/hooks/trash";
import { choose, openPage, signIn } from "../testLibrary";
import { DuplicatesPage } from "./DuplicatesPage";
import { TrashPage } from "./TrashPage";
import { whatIsLost } from "./trashWords";
import { UnusedPage } from "./UnusedPage";

beforeEach(() => signIn(true));

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

const bulkOf = (sent: { method: string; path: string; body: unknown }[], path: string) => sent.filter((r) => r.method === "POST" && r.path === path).map((r) => r.body);

describe("Trash", () => {
  const open = (query = "", ...first: Parameters<typeof openPage>[2][]) => openPage(`/trash${query}`, (at) => <TrashPage {...at} />, ...first);
  const FIRST = "Old pricing model";

  it("opens with an item that has no record of who deleted it", async () => {
    open("?q=Reports+of+last+spring");
    const row = (await screen.findByRole("button", { name: "Restore Reports of last spring" })).closest("tr")!;
    expect(within(row).getByText("Unknown")).toBeTruthy();
  });

  it("restores in one press and says where the thing is again", async () => {
    const sent = open();
    fireEvent.click(await screen.findByRole("button", { name: `Restore ${FIRST}` }));
    expect(await screen.findByText(`“${FIRST}” was restored to Assets.`)).toBeTruthy();
    expect(bulkOf(sent, "/api/v1/portal/trash/bulk")).toEqual([expect.objectContaining({ action: "restore", ids: ["asset:asset-trash-1"] })]);
    fireEvent.click(await screen.findByRole("button", { name: "Undo" }));
    await waitFor(() => expect(bulkOf(sent, "/api/v1/portal/assets/bulk")).toEqual([expect.objectContaining({ action: "delete", asset_ids: ["asset-trash-1"] })]));
  });

  it("deletes nothing for good before the question that names it is answered", async () => {
    const sent = open("?q=Support+trend");
    await choose(/^Actions for Support trend draft/, "Delete permanently…");
    const asked = await screen.findByRole("dialog", { name: "Permanently delete “Support trend draft”?" });
    expect(within(asked).getByText("This cannot be undone.")).toBeTruthy();
    fireEvent.click(within(asked).getByRole("button", { name: "Cancel" }));
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(bulkOf(sent, "/api/v1/portal/trash/bulk")).toEqual([]);
  });

  it("keeps the question open, and says why, when nothing could be deleted", async () => {
    open("?q=Support+trend", http.post("/api/v1/portal/trash/bulk", () => HttpResponse.json({ action: "purge", requested: 1, applied: [], skipped: [{ id: "asset:asset-trash-3", reason: "A project still uses it" }] })));
    await choose(/^Actions for Support trend draft/, "Delete permanently…");
    fireEvent.click(await screen.findByRole("button", { name: "Delete permanently" }));
    expect(await screen.findByText(/Nothing was deleted: A project still uses it/)).toBeTruthy();
    expect(screen.getByRole("dialog")).toBeTruthy();
  });

  it("empties what a search hides too, and says so before", async () => {
    open("?q=Support+trend");
    await screen.findByRole("button", { name: "Restore Support trend draft" });
    fireEvent.click(screen.getByRole("button", { name: "Empty Trash…" }));
    const asked = await screen.findByRole("dialog", { name: /^Permanently delete all \d+ items in Trash\?$/ });
    expect(asked.textContent).toMatch(/\d+ items are hidden by your search or filters/);
  });

  it("offers no Empty Trash for the trash of everybody", async () => {
    open("?everyone=true");
    await screen.findAllByRole("button", { name: /^Restore/ });
    expect(screen.queryByRole("button", { name: "Empty Trash…" })).toBeNull();
  });
});

describe("What is lost for good", () => {
  const row = (more: Partial<TrashRow>): TrashRow => ({ kind: "asset", id: "a", name: "A", deleted_by: "", deleted_at: "", purge_at: "", days_left: 3, may_restore: true, ...more });

  it("counts the versions of one asset and what links to it", () => {
    expect(whatIsLost([row({ versions: 4, links: 2 })])).toEqual(["Its 4 versions, comments and share links are also deleted.", "2 other items link to it. Those links will stop working."]);
  });

  it("says that the assets of a collection stay", () => {
    expect(whatIsLost([row({ kind: "collection", assets: 8 })])).toEqual(["The assets that were in this collection are not deleted."]);
  });
});

describe("Possible duplicates", () => {
  const open = () => openPage("/duplicates", (at) => <DuplicatesPage {...at} />);

  it("marks the others with the one that is kept, never the kept one", async () => {
    const sent = open();
    const [radios] = await screen.findAllByRole("table", { name: "Asset to keep" });
    const all = within(radios!).getAllByRole("radio") as HTMLInputElement[];
    fireEvent.click(all[1]!);
    fireEvent.click(screen.getAllByRole("button", { name: /^Mark .* as outdated$/ })[0]!);
    await waitFor(() => expect(bulkOf(sent, "/api/v1/portal/assets/bulk")).toHaveLength(1));
    const [{ ids, args, ...rest }] = bulkOf(sent, "/api/v1/portal/assets/bulk") as [{ ids?: string[]; asset_ids?: string[]; args?: { replaced_by?: string }; replaced_by?: string }];
    const given = ids ?? rest.asset_ids!;
    const kept = args?.replaced_by ?? rest.replaced_by!;
    expect(given).toHaveLength(all.length - 1);
    expect(given).not.toContain(kept);
  });

  it("says the facts of each under their headings, with its picture", async () => {
    open();
    const [table] = await screen.findAllByRole("table", { name: "Asset to keep" });
    expect(within(table!).getAllByRole("columnheader").map((h) => h.textContent)).toEqual(["Keep", "Preview", "Name", "Changed", "Version", "Views"]);
    expect(within(table!).getAllByRole("row")).toHaveLength(within(table!).getAllByRole("radio").length + 1);
  });
});

describe("Unused", () => {
  it("lists assets that nobody opened, and opens one from the list", async () => {
    openPage("/unused", (at) => <UnusedPage {...at} />);
    const links = await screen.findAllByRole("link");
    expect(links.some((l) => /\/assets\//.test(l.getAttribute("href") ?? ""))).toBe(true);
  });
});
