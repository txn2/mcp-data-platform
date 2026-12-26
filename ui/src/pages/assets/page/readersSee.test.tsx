import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse, type HttpHandler } from "msw";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import type { Asset } from "@/api/portal/types";
import { addVersion } from "@/mocks/data/assetHistory";
import { assetNamed } from "@/mocks/data/assetStore";
import { handlers } from "@/mocks/handlers";
import { useAuthStore } from "@/stores/auth";
import { renderAt, serve } from "@/test/serve";
import { AssetPage } from "./AssetPage";

// A share may be open to people without an account, so readers are shown the
// version that was looked at and never one that was saved a moment later.

const ID = "ast-002";
const LATEST = `/api/v1/portal/assets/${ID}/published-version/latest`;
let asset: Asset;
let was: Asset;

const open = (address = `/assets/${ID}`, ...first: HttpHandler[]) => {
  const sent = serve(...first, ...(handlers as HttpHandler[]));
  renderAt(address, (at) => <AssetPage id={ID} {...at} />);
  return () => sent.filter((r) => r.path === LATEST).map((r) => r.body);
};

beforeEach(() => {
  useAuthStore.setState({ user: { user_id: "sarah.chen@example.com", email: "sarah.chen@example.com", roles: ["admin"], is_admin: true } as never });
  asset = assetNamed(ID)!;
  was = { ...asset };
  addVersion(asset, "one", { by: "sarah.chen@example.com" });
  asset.published_version = 1;
});

afterEach(() => {
  cleanup();
  Object.assign(asset, { published_version: undefined }, was);
  vi.unstubAllGlobals();
});

describe("Show a version to readers", () => {
  it("sends the version that is on the page", async () => {
    const sent = open();
    const now = asset.current_version;
    fireEvent.click(await screen.findByRole("button", { name: `Show version ${now} to readers` }));
    await waitFor(() => expect(asset.published_version).toBe(now));
    expect(sent()).toEqual([{ version: now }]);
    await waitFor(() => expect(screen.queryByText("Readers see version 1.")).toBeNull());
  });

  it("publishes nothing when a version was saved in between, shows it, and lets the reader decide again", async () => {
    const sent = open();
    const looked = asset.current_version;
    const button = await screen.findByRole("button", { name: `Show version ${looked} to readers` });
    addVersion(asset, "two", { by: "marcus.johnson@example.com" });
    fireEvent.click(button);

    const note = await screen.findByRole("alert");
    expect(note.textContent).toContain(`Nothing was changed, because version ${looked + 1} was saved in the meantime. You were viewing version ${looked}.`);
    expect(note.textContent).toContain("Readers currently see version 1.");
    expect(asset.published_version).toBe(1);
    expect(sent()).toEqual([{ version: looked }]);

    fireEvent.click(await within(note).findByRole("button", { name: "See the changes" }));
    const compared = await screen.findByRole("dialog", { name: "Compare versions" });
    fireEvent.click(within(compared).getAllByRole("button", { name: "Close" })[0]!);
    expect(asset.published_version).toBe(1);

    fireEvent.click(await screen.findByRole("button", { name: `Show version ${looked + 1} to readers` }));
    await waitFor(() => expect(asset.published_version).toBe(looked + 1));
    expect(sent()).toEqual([{ version: looked }, { version: looked + 1 }]);
    await waitFor(() => expect(screen.queryByRole("alert")).toBeNull());
  });

  it("does not offer the newest version until it is on the page", async () => {
    let fails = false;
    const looked = asset.current_version;
    open(undefined, http.get(`/api/v1/portal/assets/${ID}`, () => (fails ? HttpResponse.json({ detail: "no" }, { status: 400 }) : undefined)));
    const button = await screen.findByRole("button", { name: `Show version ${looked} to readers` });
    addVersion(asset, "two", { by: "marcus.johnson@example.com" });
    fails = true;
    fireEvent.click(button);
    const look = await screen.findByRole("button", { name: `View version ${looked + 1}` });
    expect(screen.queryByRole("button", { name: /to readers/ })).toBeNull();
    fails = false;
    fireEvent.click(look);
    expect(await screen.findByRole("button", { name: `Show version ${looked + 1} to readers` })).toBeTruthy();
  });

  it("is not offered while an earlier version is on the page", async () => {
    open(`/assets/${ID}?version=1`);
    expect(await screen.findByText("Readers see version 1.")).toBeTruthy();
    expect(screen.queryByRole("button", { name: /to readers/ })).toBeNull();
  });
});
