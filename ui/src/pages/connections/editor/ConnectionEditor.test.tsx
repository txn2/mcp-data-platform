import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import { describe, expect, it } from "vitest";

import { hasUnsavedChanges } from "@/lib/navigationGuard";
import { findMockConnection } from "@/mocks/data/connectionStore";
import { enterAgain } from "@/mocks/handlers/connectionEditor";
import { box, choose, press, said, secret, type } from "@/test/doing";
import type { SentRequest } from "@/test/serve";
import { open, startWithMocks } from "../testConnections";

const AT = "/api/v1/admin/connection-instances";

startWithMocks();

const saves = (sent: SentRequest[]) => sent.filter((s) => s.method === "PUT");

describe("adding a connection", () => {
  it("starts with what to connect and what one needs for it", async () => {
    open("/new");
    expect(await screen.findByText("What do you want to connect?")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: /^S3.*access key/ }));
    expect(await box(/^Access key ID/)).toBeInTheDocument();
  });

  it("takes a pasted address apart, offers a name, tries it and saves it", async () => {
    const sent = open("/new?kind=trino");
    await type(/^Host/, "https://lake.example.com:8443/ui");
    expect(await box(/^Host/)).toHaveValue("lake.example.com");
    expect(await box(/^Port/)).toHaveValue("8443");
    await press("Use “lake”");
    expect(await screen.findByText("This name is free.")).toBeInTheDocument();
    await type(/^User/, "portal");
    await press("Check");
    expect(await screen.findByText(/3 catalogs found/)).toBeInTheDocument();
    await press("Add connection");
    expect(await screen.findByText("“lake” is added")).toBeInTheDocument();
    expect(saves(sent)[0]?.body).toEqual({ description: "", config: { ssl: true, read_only: true, standalone: true, host: "lake.example.com", port: 8443, user: "portal" } });
    expect(hasUnsavedChanges()).toBe(false);
    await press("Open the connection");
    await waitFor(() => expect(window.location.pathname).toMatch(/\/trino\/lake$/));
  });

  it("says what an API lacks without a catalog, in words for people", async () => {
    open("/new?kind=api");
    await type(/^Name/, "shop-two");
    await type(/^Address/, "https://shop-two.example.com");
    await choose(/^Signs in with/, /^No sign-in/);
    await press("Check");
    expect(await screen.findByText("No API catalog is chosen.")).toBeInTheDocument();
    expect(screen.queryByText(/api_discover/)).toBeNull();
    await press("Add connection");
    expect(await screen.findByText("“shop-two” is added")).toBeInTheDocument();
    expect(screen.getByText("No API catalog is chosen.")).toBeInTheDocument();
  });

  it("says that a name is taken while it is typed", async () => {
    open("/new?kind=trino");
    await type(/^Name/, "Warehouse");
    expect(await box(/^Name/)).toHaveValue("warehouse");
    expect(await screen.findByText(/There is already a connection of this kind/)).toBeInTheDocument();
  });

  it("goes to what is missing, and saves nothing before it is there", async () => {
    const sent = open("/new?kind=api");
    await press("Add connection");
    expect(await screen.findByText("Type a name, such as shop.")).toBeInTheDocument();
    expect(screen.getByText("Choose how it signs in.")).toBeInTheDocument();
    expect(saves(sent)).toEqual([]);
    const missing = screen.getByText("Still needed to check and to save:").parentElement!;
    fireEvent.click(within(missing).getByRole("button", { name: "Address" }));
    expect(await box(/^Address/)).toHaveFocus();
  });

  it("asks before another kind takes away what was typed", async () => {
    open("/new?kind=trino");
    await type(/^Name/, "lake");
    await type(/^User/, "portal");
    await press("Change the kind");
    expect(await screen.findByText(/is removed: User/)).toBeInTheDocument();
    await press("Choose another kind");
    fireEvent.click(await screen.findByRole("button", { name: /^MCP/ }));
    expect(await box(/^Name/)).toHaveValue("lake");
  });

  it("says which of address, certificate and sign-in is wrong", async () => {
    open("/new?kind=mcp");
    await type(/^Name/, "tools");
    await type(/^Address/, "https://certificate.example.com/mcp");
    await choose(/^Signs in with/, /^No sign-in/);
    await press("Check");
    expect(await screen.findByText("Its certificate was not accepted.")).toBeInTheDocument();
    await type(/^Address/, "https://wrong-key.example.com/mcp");
    expect(screen.queryByText("Its certificate was not accepted.")).toBeNull();
    await press("Check");
    expect(await screen.findByText("It answers, but refuses the user, key or password.")).toBeInTheDocument();
    await type(/^Address/, "https://chat2.example.com/mcp");
    await press("Check");
    expect(await screen.findByText("send_message")).toBeInTheDocument();
    await press("Show all 11");
    expect(screen.getByText("pin_message")).toBeInTheDocument();
  });

  it("allows a stored secret for the connection by saving, and says why it cannot be tried before", async () => {
    const sent = open("/new?kind=api");
    await type(/^Name/, "shop-two");
    await type(/^Address/, "https://shop-two.example.com");
    await choose(/^Signs in with/, /^Token/);
    fireEvent.click(await screen.findByRole("radio", { name: "A stored secret" }));
    await choose(/^Token/, /^shop-key/);
    expect(await screen.findByText(/a stored secret is only sent to an address that is saved/)).toBeInTheDocument();
    expect(screen.getByText(/Saving also allows this secret/)).toBeInTheDocument();
    await press("Add connection");
    await waitFor(() => expect(saves(sent)[0]?.body).toMatchObject({ allow_secrets: ["shop-key"], config: { credential: "{{secret:shop-key}}" } }));
  });

  it("explains a server that does not let the portal register", async () => {
    open("/new?kind=mcp");
    await type(/^Name/, "vendor");
    await type(/^Address/, "https://mcp.vendor.example.com/mcp");
    await choose(/^Signs in with/, /^OAuth, a person/);
    await press("Add connection");
    expect(await screen.findByText(/does not let the portal register itself/)).toBeInTheDocument();
    expect(await box(/^Name/)).toHaveValue("vendor");
  });

  it("keeps what was typed when the network drops", async () => {
    open("/new?kind=trino", http.put(`${AT}/:kind/:name`, () => { throw new TypeError("Failed to fetch"); }));
    await type(/^Name/, "lake");
    await type(/^Host/, "lake.example.com");
    await type(/^User/, "portal");
    await press("Add connection");
    expect(await screen.findByText(/It was not saved/)).toBeInTheDocument();
    expect(await box(/^Host/)).toHaveValue("lake.example.com");
    expect(hasUnsavedChanges()).toBe(true);
  });

  it("tries a sign-in for a session and lets one choose the token", async () => {
    open("/new?kind=api");
    await type(/^Address/, "https://bi.example.com/api");
    await choose(/^Signs in with/, /^Sign in for a session/);
    await press("Put in {{secret}}");
    expect(await box(/^Text that is sent/)).toHaveValue('{"password": "{{secret}}"}');
    await press("Try the sign-in");
    await press(/^body:credentials\.token/);
    expect(await box(/^Place of the token/)).toHaveValue("body:credentials.token");
  });

  it("asks before another way to sign in takes away what was entered", async () => {
    open("/new?kind=api");
    await choose(/^Signs in with/, /^User and password/);
    await type(/^User/, "me:you");
    expect(await screen.findByText(/cannot have a colon/)).toBeInTheDocument();
    await choose(/^Signs in with/, /^API key/);
    await press("Keep it");
    expect(await box(/^User/)).toHaveValue("me:you");
    await choose(/^Signs in with/, /^API key/);
    await press("Change it");
    expect(await screen.findByLabelText("API key", { selector: "input" })).toBeInTheDocument();
  });

  it("does not let a header of the sign-in be set twice", async () => {
    open("/new?kind=api");
    await press("Add a header");
    const name = await screen.findByRole("combobox", { name: /^Name of the header/ });
    fireEvent.focus(name);
    fireEvent.change(name, { target: { value: "Authorization" } });
    fireEvent.click(await screen.findByRole("option", { name: /^Add Authorization/ }));
    expect(await screen.findByText("Authorization is set by “Signs in with”.")).toBeInTheDocument();
  });

  it("shows which buckets the start of a name leaves", async () => {
    open("/new?kind=s3");
    await type(/^Name/, "files");
    await choose(/^Region/, /^eu-central-1/);
    await press("Check");
    expect(await screen.findByText("All 17 buckets can be used")).toBeInTheDocument();
    await type(/^Only buckets/, "reports-20");
    expect(await screen.findByText("2 buckets of 17 can be used")).toBeInTheDocument();
    await type(/^Only buckets/, "zzz");
    expect(await screen.findByText(/No bucket starts with/)).toBeInTheDocument();
  });

  it("fills a database in from a pasted address", async () => {
    open("/new?kind=appdb");
    await type(/^Host/, "postgresql://app:hunter@db2.example.com:5433/orders?sslmode=require");
    expect(await box(/^Host/)).toHaveValue("db2.example.com");
    expect(await box(/^Database/)).toHaveValue("orders");
    expect(await box(/^User/)).toHaveValue("app");
    expect(screen.getByRole("radio", { name: /^Encrypted, without a check/ })).toBeChecked();
    expect(screen.getByText(/runs on 2 servers, so it can use up to 10 connections/)).toBeInTheDocument();
  });
});

describe("changing a connection", () => {
  it("shows no stored secret, and asks for it again when the address changed", async () => {
    const sent = open("/trino/warehouse/edit");
    expect(await box(/^Host/)).toHaveValue("trino.example.com");
    expect(document.body.textContent).not.toContain("[REDACTED]");
    await type(/^Host/, "trino2.example.com");
    expect(await screen.findByText(/A stored value is only sent to the address it was saved for/)).toBeInTheDocument();
    await press("Save");
    expect(saves(sent)).toEqual([]);
    fireEvent.change(await secret("Password"), { target: { value: "new one" } });
    await press("Save");
    expect(await screen.findByText("“warehouse” is saved")).toBeInTheDocument();
    expect(saves(sent)[0]?.body).toMatchObject({ config: { host: "trino2.example.com", password: "new one" } });
    // The old password is gone, so there is no way back.
    expect(screen.queryByRole("button", { name: "Undo" })).toBeNull();
  });

  it("asks for what the server asks for on a save, and only as long as the address stays that way", async () => {
    let first = true;
    const sent = open("/trino/warehouse/edit", http.put(`${AT}/:kind/:name`, () => {
      if (!first) return undefined;
      first = false;
      return enterAgain(["password"], "Enter again: password.");
    }));
    await type(/^Description/, "All stores.");
    await press("Save");
    expect(await screen.findByText(/Still to enter: Password\./)).toBeInTheDocument();
    expect(screen.getByText(/The stored value cannot be used with these settings/)).toBeInTheDocument();
    expect(await secret("Password")).toHaveValue("");
    expect(document.body.textContent).not.toContain("[REDACTED]");
    await press("Save");
    expect(await screen.findByText("Type the password.")).toBeInTheDocument();
    expect(saves(sent)).toHaveLength(1);
    fireEvent.change(await secret("Password"), { target: { value: "new one" } });
    await press("Save");
    expect(await screen.findByText("“warehouse” is saved")).toBeInTheDocument();
    expect(saves(sent)[1]?.body).toMatchObject({ config: { password: "new one" } });
  });

  it("asks for a password where the default connection's would have been used, or lets it have none", async () => {
    const sent = open("/trino/warehouse-test/edit", http.put(`${AT}/:kind/:name`, async ({ request }) => {
      const { config: now } = (await request.clone().json()) as { config: { standalone?: boolean } };
      return now.standalone ? undefined : enterAgain(["password"], "It has no password.");
    }));
    await type(/^Host/, "trino2.example.com");
    await press("Save");
    expect(await screen.findByText(/only sent to the address of that connection/)).toBeInTheDocument();
    await press("Take nothing from it");
    await waitFor(() => expect(screen.queryByText(/only sent to the address of that connection/)).toBeNull());
    await press("Save");
    expect(await screen.findByText("“warehouse-test” is saved")).toBeInTheDocument();
    expect(saves(sent)[1]?.body).toMatchObject({ config: { standalone: true } });
  });

  it("asks again for each header, and for the values among the headers of a sign-in", async () => {
    const shop = findMockConnection("api", "shop")!;
    shop.config = { base_url: "https://api.shop.example.com", auth_mode: "session_login", session_login_url: "/auth", session_login_body: '{"password": "{{secret}}"}', session_login_secret: "[REDACTED]", session_token_source: "body:token", session_login_headers: { "X-Tenant": "[REDACTED]" }, static_headers: { "X-Account": "[REDACTED]" } };
    const sent = open("/api/shop/edit");
    expect(await box(/^Headers of the sign-in/)).toHaveValue("X-Tenant: (stored, not shown)");
    await type(/^Address$|^Address /, "https://api2.shop.example.com");
    expect(await secret("Value of X-Account")).toHaveValue("");
    expect(screen.getAllByText(/A stored value is only sent to the address it was saved for/)).toHaveLength(3);
    await press("Save");
    expect(await screen.findByText("Enter the value again: X-Tenant.")).toBeInTheDocument();
    expect(saves(sent)).toEqual([]);
  });

  it("asks again for a key file and for the passwords of roles, which have no other field", async () => {
    const shop = findMockConnection("api", "shop")!;
    shop.config = { base_url: "https://sheets.example.com", google_service_account_json: "[REDACTED]", oauth_scope: "https://www.googleapis.com/auth/drive.readonly" };
    open("/api/shop/edit");
    await type(/^Address$|^Address /, "https://drive.example.com");
    expect(await box(/^Key file/)).toHaveValue("");
    cleanup();
    const database = findMockConnection("appdb", "store-app")!;
    database.config = { ...database.config, password: "[REDACTED]", persona_role_passwords: { analyst: "[REDACTED]" } };
    open(`/appdb/${database.name}/edit`);
    await screen.findByRole("textbox", { name: /^Host/ });
    expect(screen.queryByLabelText("Password of the role for analyst")).toBeNull();
    await type(/^Host/, "db2.example.com");
    expect(await secret("Password of the role for analyst")).toHaveValue("");
  });

  it("does not ask again for more protection, and does not offer to undo it", async () => {
    const warehouse = findMockConnection("trino", "warehouse")!;
    warehouse.config = { ...warehouse.config, ssl_verify: false };
    open("/trino/warehouse/edit");
    fireEvent.click(await screen.findByRole("radio", { name: /the certificate is checked/ }));
    expect(screen.queryByText(/only sent/)).toBeNull();
    await press("Save");
    expect(await screen.findByText("“warehouse” is saved")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Undo" })).toBeNull();
  });

  it("keeps the stored secret beside another change, and can be undone", async () => {
    const sent = open("/trino/warehouse/edit");
    const start = (await box(/^Description/) as HTMLTextAreaElement).value;
    expect(screen.getByRole("button", { name: "Save" })).toBeDisabled();
    await type(/^Description/, "All stores.");
    expect(screen.getByText("Changed: Description")).toBeInTheDocument();
    fireEvent.keyDown(window, { key: "s", ctrlKey: true });
    await press("Undo");
    await waitFor(() => expect(findMockConnection("trino", "warehouse")?.description).toBe(start));
    expect(saves(sent)[0]?.body).toMatchObject({ config: { password: "[REDACTED]" } });
    expect(said()).toMatch(/are back/);
  });

  it("asks whose values go on when somebody saved first", async () => {
    open("/trino/warehouse/edit");
    await type(/^Description/, "Mine.");
    const theirs = findMockConnection("trino", "warehouse")!;
    Object.assign(theirs, { version: "7", description: "Theirs.", updated_at: new Date().toISOString() });
    await press("Save");
    expect(await screen.findByText("Theirs.")).toBeInTheDocument();
    await press("Keep mine");
    await press("Save");
    await waitFor(() => expect(theirs.description).toBe("Mine."));
  });

  it("takes the schema out with its catalog and brings it back", async () => {
    findMockConnection("trino", "warehouse")!.config.schema = "sales";
    open("/trino/warehouse/edit");
    await press("Check");
    await screen.findByText(/3 catalogs found/);
    await choose(/^Catalog/, /^lake/);
    expect(await screen.findByText(/The schema sales was taken out/)).toBeInTheDocument();
    await press(/^Go back to hive/);
    await waitFor(() => expect(screen.queryByText(/The schema sales was taken out/)).toBeNull());
  });

  it("has every stored OAuth setting in its field, whatever names they are stored under (#1681)", async () => {
    open("/api/acme-analytics-api/edit");
    expect(await box(/^Page to sign in on/)).toHaveValue("https://auth.acme.example.com/oauth2/authorize");
    expect(await box(/^Token address/)).toHaveValue("https://auth.acme.example.com/oauth2/token");
    expect(await box(/^Client ID/)).toHaveValue("PENDING-REPLACE-ME");
    expect(await box(/^Rights to ask for/)).toHaveValue("analytics.readonly");
    expect(document.body.textContent).not.toContain("[REDACTED]");
  });

  it("removes a setting that nothing reads, and can bring it back", async () => {
    Object.assign(findMockConnection("trino", "warehouse")!, { unused: ["time_out"] });
    findMockConnection("trino", "warehouse")!.config.time_out = "30s";
    open("/trino/warehouse/edit");
    expect(await screen.findByText("Perhaps “Longest query” was meant.")).toBeInTheDocument();
    await press("Remove time_out");
    expect(said()).toMatch(/gone after you save/);
    expect(screen.queryByText("Settings that do nothing")).toBeNull();
  });

  it("does not offer to change what the configuration file sets", async () => {
    open("/trino/finance/edit");
    expect(await screen.findByText("It cannot be changed here")).toBeInTheDocument();
    expect(screen.queryByRole("textbox")).toBeNull();
  });

  it("says that a connection is not there, and lets one try again after a failure", async () => {
    open("/trino/nobody/edit");
    expect(await screen.findByText("There is no such connection")).toBeInTheDocument();
    cleanup();
    open("/trino/warehouse/edit", http.get(`${AT}/:kind/:name/state`, () => HttpResponse.json({ detail: "no" }, { status: 500 })));
    expect(await screen.findByText(/could not be loaded/)).toBeInTheDocument();
  });

  it("keeps an address to sign in at the service with the old address in view", async () => {
    open("/api/shop/edit");
    expect(await screen.findByRole("button", { name: "Sign in again" })).toBeInTheDocument();
    await type(/^Address/, "https://api2.shop.example.com");
    expect(await screen.findByText("Someone has to sign in again after you save.")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Save and sign in again" })).toBeInTheDocument();
  });
});
