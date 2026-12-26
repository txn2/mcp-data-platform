import { fireEvent, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it } from "vitest";

import { findApp } from "@/mocks/data/apps";
import { act, at, begin, end, menu, open, press, said, type } from "../testPage";

beforeEach(() => begin());
afterEach(end);

const PARTS = "/applications/app-shop/parts";
const shop = () => findApp("app-shop")!;
const window = () => screen.getByRole("dialog");

describe("adding", () => {
  it("offers what is free, says why something is not, and never offers an asset", async () => {
    const sent = open(PARTS);
    await press("Add parts…");
    const box = await screen.findByRole("combobox", { name: /^Parts/ });
    fireEvent.click(box);
    fireEvent.change(box, { target: { value: "shift" } });
    const taken = await screen.findByRole("option", { name: /Shift reminders/ });
    expect(taken).toHaveTextContent("In the application shift-planner");
    fireEvent.click(taken);
    fireEvent.change(box, { target: { value: "plan deliveries" } });
    fireEvent.click(await screen.findByRole("option", { name: /Plan deliveries/ }));
    await act("Add 1 part");
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(shop().parts.some((p) => p.name === "Plan deliveries")).toBe(true);
    expect(sent.find((s) => s.path.endsWith("/parts/bulk"))?.body).toMatchObject({ action: "add", ids: ["script:free-4"] });
    expect(sent.filter((s) => s.path.includes("/candidates/list")).length).toBeGreaterThan(0);
  });

  it("tables start empty in a schema that is free, in a database that is chosen", async () => {
    open("/applications/app-intake/parts");
    await press("Add database tables…");
    const box = await screen.findByRole("combobox", { name: /^Database/ });
    fireEvent.click(box);
    fireEvent.click(await screen.findByRole("option", { name: /acme-shop/ }));
    type(/^Name of the new schema/, "stock");
    screen.getByLabelText(/^Name of the new schema/).focus();
    await act("Add tables");
    expect(screen.getByLabelText(/^Name of the new schema/)).toHaveAttribute("aria-invalid", "true");
    type(/^Name of the new schema/, "intake");
    await act("Add tables");
    await waitFor(() => expect(findApp("app-intake")!.application.schema).toBe("intake"));
  });
});

describe("a site", () => {
  it("moves with each release only once that is chosen", async () => {
    open(PARTS);
    await menu(/^More actions for shop-web.*dev/, "Change when it is updated…");
    fireEvent.click(await screen.findByRole("radio", { name: /^With each release/ }));
    expect(window()).toHaveTextContent("When a release reaches dev, the site moves to its next version at the same time.");
    await act("Save");
    await waitFor(() => expect(shop().sites.find((s) => s.part_id === "shop-web/dev")!.release_mode).toBe("coupled"));
  });

  it("that would not work is named before the interface version changes", async () => {
    const before = shop().application.contract_version!;
    shop().sites[0]!.contract = `>=1 <${before + 1}`;
    open(PARTS);
    await press(/interface version/i);
    fireEvent.click(await screen.findByRole("radio", { name: /^Yes, the sites have to change too/ }));
    expect(window()).toHaveTextContent(`The release is refused until it has a version that works with interface version ${before + 1}.`);
    await act("Save");
    await waitFor(() => expect(shop().application.contract_version).toBe(before + 1));
  });
});

describe("removing", () => {
  it("says what the part can no longer do, and keeps the part itself", async () => {
    open(PARTS);
    await menu("More actions for Order intake API", "Remove from the application…");
    const asked = await screen.findByText(/It can no longer use the tables and variables of this application\./);
    expect(asked).toHaveTextContent("The automation is kept.");
    await press("Remove part");
    await waitFor(() => expect(shop().parts.some((p) => p.name === "Order intake API")).toBe(false));
  });

  it("is an administrator's once a release holds the part", async () => {
    begin("jennifer.martinez@example.com", false);
    shop().application.owner_email = "jennifer.martinez@example.com";
    open(PARTS);
    await menu("More actions for Order intake API");
    expect(await screen.findByRole("menuitem", { name: /^Remove from the application…/ })).toHaveAttribute("aria-disabled", "true");
  });
});

it("an asset that is a part already is shown, and says that it cannot come back", async () => {
  shop().parts.push({ kind: "asset", id: "asset-9", name: "Price sheet", state: "ok", latest_version: 2, added_at: "2026-01-05T09:00:00Z" } as never);
  open(PARTS);
  await menu("More actions for Price sheet", "Remove from the application…");
  expect(await screen.findByText("It cannot be added to the application again.")).toBeInTheDocument();
});

it("finds a part by its name, and keeps what is looked for in the address", async () => {
  open(PARTS);
  const search = await screen.findByRole("searchbox", { name: "Search parts" });
  fireEvent.change(search, { target: { value: "intake" } });
  await waitFor(() => expect(at()).toContain("q=intake"));
  expect(screen.getByText("Order intake API")).toBeInTheDocument();
  expect(screen.queryByText("Daily sales report")).toBeNull();
  fireEvent.change(search, { target: { value: "nothing like it" } });
  await press("Clear the search and filters");
  await waitFor(() => expect(at()).toBe(PARTS));
  expect(said()).toBeUndefined();
});
