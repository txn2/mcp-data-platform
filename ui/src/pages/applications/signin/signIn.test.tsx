import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it } from "vitest";

import { findApp } from "@/mocks/data/apps";
import { appData } from "@/mocks/data/appData";
import { act, begin, end, menu, open, pick, press, type } from "../testPage";

beforeEach(() => begin());
afterEach(end);

const window = () => screen.getByRole("dialog");

describe("the sign-in service", () => {
  it("shows the addresses to register, checks the one that is typed, and saves the name of the secret only", async () => {
    const sent = open("/applications/app-shop/overview");
    await menu("More actions for prod", /sign-in service…/i);
    const addresses = await screen.findByRole("list", { name: "Addresses for the sign-in service" });
    expect(addresses).toHaveTextContent("/_auth/app/callback");

    type(/^Address\b/, "https://nowhere.example.com");
    expect(await screen.findByText(/No sign-in service answers at this address\./, undefined, { timeout: 4000 })).toBeInTheDocument();
    type(/^Address\b/, "https://login.partner.example.com");
    type(/^Client ID/, "shop-prod");
    await pick(/^Client secret/, /partner-sign-in/);
    expect(within(window()).getByRole("button", { name: "Test the connection" })).toHaveAttribute("aria-disabled", "true");
    type(/^Secret for the test/, "partner-typed-secret");
    await act("Test the connection");
    expect(await within(window()).findByText(/The sign-in service refused the secret you typed\./)).toBeInTheDocument();
    expect(sent.find((s) => s.path.endsWith("/sign-in/test"))!.body).toEqual({ issuer: "https://login.partner.example.com", client_id: "shop-prod", typed_secret: "partner-typed-secret" });
    expect(screen.getByLabelText(/^Secret for the test/)).toHaveValue("");

    await pick(/^Client secret/, /shop-dev-oidc/);
    expect(within(window()).queryByText(/refused the secret you typed/)).toBeNull();
    await act("Save");
    await waitFor(() => expect(appData.services["shop/prod"]).toBeDefined());
    const put = sent.find((s) => s.method === "PUT")!;
    expect(put.path).toMatch(/\/environments\/prod\/identity$/);
    expect(put.body).toMatchObject({ issuer: "https://login.partner.example.com", client_id: "shop-prod", client_secret: "shop-dev-oidc" });
    expect(JSON.stringify(put.body)).not.toContain("typed");
  });

  it("is tested with its stored secret once it is saved, and with a typed one when it is not any more", async () => {
    const sent = open("/applications/app-shop/overview");
    await menu("More actions for dev", /sign-in service…/i);
    await screen.findByLabelText(/^Client ID/);
    expect(screen.queryByLabelText(/^Secret for the test/)).toBeNull();
    const { client_secret } = appData.services["shop/dev"]!;
    await act("Test the connection");
    expect(await within(window()).findByText(/^The connection works\./)).toBeInTheDocument();
    expect(sent.find((s) => s.path.endsWith("/sign-in/test"))!.body).toMatchObject({ client_secret });
    delete appData.services["shop/dev"];
    await act("Test the connection");
    expect(await within(window()).findByText(/the stored secret was not sent to it/)).toBeInTheDocument();
    expect(screen.getByLabelText(/^Secret for the test/)).toBeInTheDocument();
  });

  it("says what somebody else saved meanwhile, and keeps what was typed until the person decides", async () => {
    open("/applications/app-shop/overview");
    await menu("More actions for dev", /sign-in service…/i);
    await screen.findByLabelText(/^Client ID/);
    type(/^Client ID/, "shop-new");
    appData.services["shop/dev"] = { ...appData.services["shop/dev"]!, client_id: "shop-theirs", session_seconds: 7200, claim_name: "full_name" };
    await act("Save");
    const note = (await within(window()).findByText("Client ID now")).closest<HTMLElement>("[role=alert]")!;
    expect(note).toHaveTextContent("shop-theirs");
    expect(note).toHaveTextContent("Longest time now2 h");
    expect(note).toHaveTextContent("Other settings now");
    expect(screen.getByLabelText(/^Client ID/)).toHaveValue("shop-new");
    await act("Use my values");
    await act("Save");
    await waitFor(() => expect(appData.services["shop/dev"]!.client_id).toBe("shop-new"));
  });

  it("goes to an administrator where only people may release, and says what stays as it is", async () => {
    begin("sarah.chen@example.com", false);
    findApp("app-shop")!.application.environments[0]!.who_may_release = "people";
    open("/applications/app-shop/overview");
    await menu("More actions for dev", /sign-in service…/i);
    await screen.findByLabelText(/^Client ID/);
    expect(screen.queryByRole("button", { name: "Test the connection" })).toBeNull();
    type(/^Client ID/, "shop-new");
    await act("Request approval");
    expect(await screen.findByRole("dialog", { name: "This change needs approval" })).toHaveTextContent("Until then, people sign in as before.");
    expect(appData.services["shop/dev"]!.client_id).toBe("shop-dev");
  });

  it("is taken out after saying who is signed out", async () => {
    open("/applications/app-shop/overview");
    await menu("More actions for dev", /^Remove .*sign-in/i);
    expect(await screen.findByText(/3 people are signed out at once\./)).toBeInTheDocument();
    await press("Remove sign-in service");
    await waitFor(() => expect(appData.services["shop/dev"]).toBeUndefined());
  });
});

describe("signed-in people", () => {
  it("are signed out one by one, after a question", async () => {
    open("/applications/app-shop/overview");
    await menu("More actions for dev", /^Signed-in people/);
    const list = await screen.findByRole("list", { name: "Signed-in people" });
    expect(within(list).getAllByRole("listitem")).toHaveLength(3);
    fireEvent.click(within(list).getByRole("button", { name: "Sign out Ana Ruiz" }));
    expect(await screen.findByText("Sign out Ana Ruiz?")).toBeInTheDocument();
    expect(appData.signedIn["shop/dev"]).toHaveLength(3);
    await press("Sign out");
    await waitFor(() => expect(within(screen.getByRole("list", { name: "Signed-in people" })).getAllByRole("listitem")).toHaveLength(2));
  });

  it("are all signed out at once", async () => {
    open("/applications/app-stock/overview");
    await menu("More actions for prod", /^Signed-in people/);
    await press(/Sign everyone out…/);
    expect(await screen.findByText("Sign out 64 people?")).toBeInTheDocument();
    await press("Sign everyone out");
    expect(await screen.findByText("No one is signed in")).toBeInTheDocument();
  });
});

describe("preparing for a second environment", () => {
  it("is not saved from an old reading, and is read again", async () => {
    const app = findApp("app-warehouse")!;
    open("/applications/app-warehouse/overview");
    await press(/Review the changes|Prepare/);
    fireEvent.click(await screen.findByRole("switch"));
    app.prepare = { ...app.prepare!, migrations: 0 };
    await act(/^Save changes to \d files?/);
    expect(await within(window()).findByText(/The files were changed since you opened this window\./)).toBeInTheDocument();
    expect(within(window()).getByRole("button", { name: /^Save changes to 4 files/ })).toHaveAttribute("aria-disabled", "true");
    await act("Read the changes again");
    expect(await within(window()).findByRole("button", { name: /^Save changes to 3 files/ })).toBeInTheDocument();
  });

  it("shows each change, wants the texts checked, and says what is left to do", async () => {
    const sent = open("/applications/app-warehouse/overview");
    await press(/Review the changes|Prepare/);
    const files = await screen.findByRole("list", { name: "Files that change" });
    expect(within(files).getByText("Load orders")).toBeInTheDocument();
    expect(files).toHaveTextContent("Tested with 2 recorded runs. The results are the same.");
    expect(files).toHaveTextContent("A migration is not tested here.");
    const save = within(window()).getByRole("button", { name: /^Save changes to \d files?/ });
    expect(save).toHaveAttribute("aria-disabled", "true");
    fireEvent.click(within(window()).getByRole("switch", { name: "I checked the text above" }));
    fireEvent.click(save);
    expect(await screen.findByRole("dialog", { name: "Next steps" })).toHaveTextContent("They do not run yet.");
    expect(sent.find((s) => s.method === "POST" && s.path.endsWith("/prepare"))).toBeDefined();
  });
});
