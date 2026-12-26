import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { findApp } from "@/mocks/data/apps";
import { act, at, begin, end, menu, open, press, said, type } from "../testPage";

beforeEach(() => begin());
afterEach(() => { end(); vi.unstubAllGlobals(); });

const HEADER = "More actions for this application";
const shop = () => findApp("app-shop")!.application;

describe("editing", () => {
  it("sends only what changed", async () => {
    const sent = open("/applications/app-shop/overview");
    await press("Edit…");
    await screen.findByLabelText(/^Description/);
    type(/^Description/, "Takes orders.");
    await act("Save");
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(sent.find((s) => s.method === "PATCH" || s.method === "PUT")?.body).toEqual({ description: "Takes orders." });
    expect(shop().description).toBe("Takes orders.");
  });

  it("keeps what was typed when somebody saved first, and shows what they changed", async () => {
    open("/applications/app-shop/overview");
    await press("Edit…");
    await screen.findByLabelText(/^Description/);
    shop().description = "Written by a colleague";
    shop().version = "later";
    type(/^Description/, "Takes orders.");
    await act("Save");
    const window = await screen.findByRole("dialog");
    expect(await within(window).findByText(/Written by a colleague/)).toBeInTheDocument();
    expect(screen.getByLabelText(/^Description/)).toHaveValue("Takes orders.");
    expect(within(window).getByRole("button", { name: "Save" })).toHaveAttribute("aria-disabled", "true");
  });

  it("gives an owner no choice of another owner", async () => {
    begin("jennifer.martinez@example.com", false);
    open("/applications/app-intake/overview");
    await press("Edit…");
    expect(await screen.findByRole("dialog", { name: "Edit description" })).toBeInTheDocument();
    expect(screen.queryByRole("combobox", { name: /Owner/ })).toBeNull();
  });
});

describe("another name", () => {
  it("says which web address changes before it does, and keeps the page open", async () => {
    open("/applications/app-shop/overview");
    await menu(HEADER, /^Rename/);
    await screen.findByLabelText(/^Name/);
    type(/^Name/, "Order System");
    expect(screen.getByLabelText(/^Name/)).toHaveValue("order-system");
    expect(await screen.findByText("This web address changes:", undefined, { timeout: 3000 })).toBeInTheDocument();
    expect(screen.getByRole("dialog")).toHaveTextContent("The old address will stop working immediately");
    await act("Rename");
    await waitFor(() => expect(shop().name).toBe("order-system"));
    expect(await screen.findByRole("heading", { level: 1, name: "order-system" })).toBeInTheDocument();
  });

  it("is refused when another application has it", async () => {
    open("/applications/app-shop/overview");
    await menu(HEADER, /^Rename/);
    await screen.findByLabelText(/^Name/);
    type(/^Name/, "warehouse");
    await waitFor(() => expect(screen.getByLabelText(/^Name/)).toHaveAttribute("aria-invalid", "true"), { timeout: 3000 });
    expect(within(screen.getByRole("dialog")).getByRole("button", { name: "Rename" })).toHaveAttribute("aria-disabled", "true");
    expect(shop().name).toBe("shop");
  });
});

it("deletes one that people use only once its name is typed, after saying what is lost and what is kept", async () => {
  open("/applications/app-shop/overview");
  await menu(HEADER, /^Delete/);
  const asked = await screen.findByRole("dialog", { name: "Delete “shop”?" });
  expect(asked).toHaveTextContent("Its releases, environments, variables and secrets are deleted permanently.");
  expect(asked).toHaveTextContent("Its automations and sites are kept.");
  const yes = within(asked).getByRole("button", { name: "Delete application" });
  fireEvent.click(yes);
  expect(findApp("app-shop")).toBeDefined();
  fireEvent.change(within(asked).getByRole("textbox"), { target: { value: "shop" } });
  fireEvent.click(yes);
  await waitFor(() => expect(findApp("app-shop")).toBeUndefined());
  await waitFor(() => expect(at()).toBe("/applications"));
  expect(said()).toBe("shop was deleted");
});

it("says what a file holds before it is made", async () => {
  open("/applications/app-shop/releases");
  await menu("More actions for release 14", /^Export/);
  const asked = await screen.findByRole("dialog", { name: "Export release 14" });
  expect(asked).toHaveTextContent("It does not contain variables, secrets or sites.");
  expect(asked).toHaveTextContent("these can contain rows of your data");
});

describe("environments", () => {
  it("adds one between the others, with a schema of its own", async () => {
    const sent = open("/applications/app-shop/overview");
    await press("Add environment…");
    await screen.findByLabelText(/^Name\b(?! of)/);
    type(/^Name\b(?! of)/, "prod");
    screen.getByLabelText(/^Name\b(?! of)/).focus();
    await act("Add environment");
    expect(await screen.findByText("This application has an environment called prod.")).toBeInTheDocument();
    type(/^Name\b(?! of)/, "Staging");
    expect(within(screen.getByRole("list", { name: "Environment order" })).getAllByRole("listitem").map((l) => l.textContent)).toEqual(["dev", "staging", "prod"]);
    await act("Add environment");
    await waitFor(() => expect(shop().environments.map((e) => e.name)).toEqual(["dev", "staging", "prod"]));
    expect(sent.find((s) => s.method === "POST" && s.path.endsWith("/environments"))?.body).toEqual({ name: "staging", after: "dev", who_may_release: "anyone", released_only: false });
  });

  it("holds a second one back until the code no longer names the first one's tables", async () => {
    open("/applications/app-warehouse/overview");
    await press("Add environment…");
    const window = await screen.findByRole("dialog");
    expect(window).toHaveTextContent("In a second environment, they would change the data of the first one.");
    expect(within(window).getByRole("button", { name: "Add environment" })).toHaveAttribute("aria-disabled", "true");
  });

  it("changes who releases into one, and names what would stop", async () => {
    const sent = open("/applications/app-shop/overview");
    await menu("More actions for dev", "Settings…");
    const window = await screen.findByRole("dialog", { name: "Settings of dev" });
    fireEvent.click(within(window).getByRole("radio", { name: /^People only/ }));
    fireEvent.click(within(window).getByRole("radio", { name: /^Do not run them/ }));
    expect(await within(window).findByText(/^\d automations? stops? in dev until they are in a release|in dev until it is in a release/)).toBeInTheDocument();
    await act("Save");
    await waitFor(() => expect(shop().environments[0]).toMatchObject({ who_may_release: "people", released_only: true }));
    expect(sent.some((s) => s.method === "GET" && s.path.endsWith("/applications/app-shop"))).toBe(true);
  });

  it("is not removed while a site uses it, and never when it is the last", async () => {
    open("/applications/app-shop/overview");
    await menu("More actions for dev", "Remove…");
    expect(await screen.findByText("dev cannot be removed yet")).toBeInTheDocument();
    expect(screen.getByText(/The site “shop-web” uses it\. Remove that site from the application first\./)).toBeInTheDocument();
    await press("Open Parts");
    await waitFor(() => expect(at()).toBe("/applications/app-shop/parts"));
  });

  it("is removed after saying that its variables go and its tables stay", async () => {
    open("/applications/app-stock/overview");
    await menu("More actions for test", "Remove…");
    expect(await screen.findByText("Its tables are kept because another environment uses them.")).toBeInTheDocument();
    await press("Remove environment");
    await waitFor(() => expect(findApp("app-stock")!.application.environments.map((e) => e.name)).toEqual(["dev", "prod"]));
    expect(said()).toBe("test was removed");
  });

  it("gets tables of its own, once it is said that they are empty", async () => {
    open("/applications/app-stock/overview");
    await press("Create separate tables…");
    expect(await screen.findByText("Create separate tables for “test”?")).toBeInTheDocument();
    expect(screen.getByText(/are empty\. Data in prod is not changed\./)).toBeInTheDocument();
    await press("Create the tables");
    await waitFor(() => expect(said()).toBe("Separate tables were created for test"));
  });
});
