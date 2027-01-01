import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import { describe, expect, it } from "vitest";

import { hasUnsavedChanges } from "@/lib/navigationGuard";
import { findMockConnection } from "@/mocks/data/connectionStore";
import { enterAgain } from "@/mocks/handlers/connectionEditor";
import { box, choose, press, said, secret, type, typeSecret } from "@/test/doing";
import type { SentRequest } from "@/test/serve";
import { open, startWithMocks } from "../testConnections";

const AT = "/api/v1/admin/connection-instances";

startWithMocks();

const saves = (sent: SentRequest[]) => sent.filter((s) => s.method === "PUT");

describe("adding a connection", () => {
  it("starts with what to connect and what one needs for it", async () => {
    open("/new");
    expect(await screen.findByText("Connection type")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: /^S3.*access key/ }));
    expect(await box(/^Access key ID/)).toBeInTheDocument();
  });

  it("takes a pasted address apart, offers a name, tries it and saves it", async () => {
    const sent = open("/new?kind=trino");
    await type(/^Host/, "https://lake.example.com:8443/ui");
    expect(await box(/^Host/)).toHaveValue("lake.example.com");
    expect(await box(/^Port/)).toHaveValue("8443");
    await press("Use “lake”");
    expect(await screen.findByText("This name is available.")).toBeInTheDocument();
    await type(/^Username/, "portal");
    await press("Test");
    expect(await screen.findByText(/3 catalogs found/)).toBeInTheDocument();
    await press("Add connection");
    expect(await screen.findByText("“lake” was added")).toBeInTheDocument();
    expect(saves(sent)[0]?.body).toEqual({ description: "", config: { ssl: true, read_only: true, standalone: true, host: "lake.example.com", port: 8443, user: "portal" } });
    expect(hasUnsavedChanges()).toBe(false);
    await press("Open connection");
    await waitFor(() => expect(window.location.pathname).toMatch(/\/trino\/lake$/));
  });

  it("signs in to AWS with a region, a service and a pair of keys", async () => {
    const sent = open("/new?kind=api");
    await type(/^Name/, "order-queues");
    await type(/^URL/, "https://sqs.eu-central-1.amazonaws.com");
    await choose(/^Authentication/, /^AWS/);
    await press("Add connection");
    expect(saves(sent)).toHaveLength(0);
    await choose(/^Region/, /^eu-central-1/);
    await choose(/^Service/, /^sqs/);
    await type(/^Access key ID/, "AKIAIOSFODNN7EXAMPLE");
    await typeSecret("Secret access key", "an-invented-key");
    await press("Add connection");
    expect(await screen.findByText("“order-queues” was added")).toBeInTheDocument();
    expect(saves(sent)[0]?.body).toMatchObject({ config: { auth_mode: "aws_sigv4", aws_region: "eu-central-1", aws_service: "sqs", aws_access_key_id: "AKIAIOSFODNN7EXAMPLE", aws_secret_access_key: "an-invented-key" } });
  });

  it("says what an API lacks without a catalog, in words for people", async () => {
    open("/new?kind=api");
    await type(/^Name/, "shop-two");
    await type(/^URL/, "https://shop-two.example.com");
    await choose(/^Authentication/, /^None/);
    await press("Test");
    expect(await screen.findByText("No API catalog selected.")).toBeInTheDocument();
    expect(screen.queryByText(/api_discover/)).toBeNull();
    await press("Add connection");
    expect(await screen.findByText("“shop-two” was added")).toBeInTheDocument();
    expect(screen.getByText("No API catalog selected.")).toBeInTheDocument();
  });

  it("says that a name is taken while it is typed", async () => {
    open("/new?kind=trino");
    await type(/^Name/, "Warehouse");
    expect(await box(/^Name/)).toHaveValue("warehouse");
    expect(await screen.findByText(/A connection of this type with this name already exists/)).toBeInTheDocument();
  });

  it("goes to what is missing, and saves nothing before it is there", async () => {
    const sent = open("/new?kind=api");
    await press("Add connection");
    expect(await screen.findByText("Enter a name, such as shop.")).toBeInTheDocument();
    expect(screen.getByText("Choose an authentication method.")).toBeInTheDocument();
    expect(saves(sent)).toEqual([]);
    const missing = screen.getByText("Required for testing and saving:").parentElement!;
    fireEvent.click(within(missing).getByRole("button", { name: "URL" }));
    expect(await box(/^URL/)).toHaveFocus();
  });

  it("asks before another kind takes away what was typed", async () => {
    open("/new?kind=trino");
    await type(/^Name/, "lake");
    await type(/^Username/, "portal");
    await press("Change type");
    expect(await screen.findByText(/These settings are removed: Username/)).toBeInTheDocument();
    await press("Change type");
    fireEvent.click(await screen.findByRole("button", { name: /^MCP/ }));
    expect(await box(/^Name/)).toHaveValue("lake");
  });

  it("says which of address, certificate and sign-in is wrong", async () => {
    open("/new?kind=mcp");
    await type(/^Name/, "tools");
    await type(/^URL/, "https://certificate.example.com/mcp");
    await choose(/^Authentication/, /^None/);
    await press("Test");
    expect(await screen.findByText("The certificate of the server was rejected.")).toBeInTheDocument();
    await type(/^URL/, "https://wrong-key.example.com/mcp");
    expect(screen.queryByText("The certificate of the server was rejected.")).toBeNull();
    await press("Test");
    expect(await screen.findByText("The username, key or password was rejected.")).toBeInTheDocument();
    await type(/^URL/, "https://chat2.example.com/mcp");
    await press("Test");
    expect(await screen.findByText("send_message")).toBeInTheDocument();
    await press("Show all 11");
    expect(screen.getByText("pin_message")).toBeInTheDocument();
  });

  it("allows a secret for the connection by saving, and says why it cannot be tried before", async () => {
    const sent = open("/new?kind=api");
    await type(/^Name/, "shop-two");
    await type(/^URL/, "https://shop-two.example.com");
    await choose(/^Authentication/, /^Token/);
    fireEvent.click(await screen.findByRole("radio", { name: "From Secrets" }));
    await choose(/^Token/, /^shop-key/);
    expect(await screen.findByText(/Secrets are sent only to a saved address/)).toBeInTheDocument();
    expect(screen.getByText(/is added to the allowed destinations of this secret/)).toBeInTheDocument();
    await press("Add connection");
    await waitFor(() => expect(saves(sent)[0]?.body).toMatchObject({ allow_secrets: ["shop-key"], config: { credential: "{{secret:shop-key}}" } }));
  });

  it("explains a server that does not let the portal register", async () => {
    open("/new?kind=mcp");
    await type(/^Name/, "vendor");
    await type(/^URL/, "https://mcp.vendor.example.com/mcp");
    await choose(/^Authentication/, /^OAuth \(user sign-in\)/);
    await press("Add connection");
    expect(await screen.findByText(/does not support automatic registration/)).toBeInTheDocument();
    expect(await box(/^Name/)).toHaveValue("vendor");
  });

  it("keeps what was typed when the network drops", async () => {
    open("/new?kind=trino", http.put(`${AT}/:kind/:name`, () => { throw new TypeError("Failed to fetch"); }));
    await type(/^Name/, "lake");
    await type(/^Host/, "lake.example.com");
    await type(/^Username/, "portal");
    await press("Add connection");
    expect(await screen.findByText(/The connection could not be saved/)).toBeInTheDocument();
    expect(await box(/^Host/)).toHaveValue("lake.example.com");
    expect(hasUnsavedChanges()).toBe(true);
  });

  it("tries a sign-in for a session and lets one choose the token", async () => {
    open("/new?kind=api");
    await type(/^URL/, "https://bi.example.com/api");
    await choose(/^Authentication/, /^Session sign-in/);
    await press("Insert {{secret}}");
    expect(await box(/^Request body/)).toHaveValue('{"password": "{{secret}}"}');
    await press("Test sign-in");
    await press(/^body:credentials\.token/);
    expect(await box(/^Token location/)).toHaveValue("body:credentials.token");
  });

  it("asks before another way to sign in takes away what was entered", async () => {
    open("/new?kind=api");
    await choose(/^Authentication/, /^Username and password/);
    await type(/^Username/, "me:you");
    expect(await screen.findByText(/cannot contain a colon/)).toBeInTheDocument();
    await choose(/^Authentication/, /^API key/);
    await press("Cancel");
    expect(await box(/^Username/)).toHaveValue("me:you");
    await choose(/^Authentication/, /^API key/);
    await press("Change");
    expect(await screen.findByLabelText("API key", { selector: "input" })).toBeInTheDocument();
  });

  it("does not let a header of the sign-in be set twice", async () => {
    open("/new?kind=api");
    await press("Add header");
    const name = await screen.findByRole("combobox", { name: /^Header name/ });
    fireEvent.focus(name);
    fireEvent.change(name, { target: { value: "Authorization" } });
    fireEvent.click(await screen.findByRole("option", { name: /^Add Authorization/ }));
    expect(await screen.findByText("Authorization is set by the authentication method.")).toBeInTheDocument();
  });

  it("shows which buckets the start of a name leaves", async () => {
    open("/new?kind=s3");
    await type(/^Name/, "files");
    await choose(/^Region/, /^eu-central-1/);
    await press("Test");
    expect(await screen.findByText("All 17 buckets available")).toBeInTheDocument();
    await type(/^Bucket prefix/, "reports-20");
    expect(await screen.findByText("2 buckets of 17 available")).toBeInTheDocument();
    await type(/^Bucket prefix/, "zzz");
    expect(await screen.findByText(/No bucket starts with/)).toBeInTheDocument();
  });

  it("fills a database in from a pasted address", async () => {
    open("/new?kind=appdb");
    await type(/^Host/, "postgresql://app:hunter@db2.example.com:5433/orders?sslmode=require");
    expect(await box(/^Host/)).toHaveValue("db2.example.com");
    expect(await box(/^Database/)).toHaveValue("orders");
    expect(await box(/^Username/)).toHaveValue("app");
    expect(screen.getByRole("radio", { name: /^TLS, no verification/ })).toBeChecked();
    expect(screen.getByText(/runs on 2 servers and can use up to 10 connections/)).toBeInTheDocument();
  });
});

describe("changing a connection", () => {
  it("shows no secret, and asks for it again when the address changed", async () => {
    const sent = open("/trino/warehouse/edit");
    expect(await box(/^Host/)).toHaveValue("trino.example.com");
    expect(document.body.textContent).not.toContain("[REDACTED]");
    await type(/^Host/, "trino2.example.com");
    expect(await screen.findByText(/Stored values are sent only to the address they were saved for/)).toBeInTheDocument();
    await press("Save");
    expect(saves(sent)).toEqual([]);
    fireEvent.change(await secret("Password"), { target: { value: "new one" } });
    await press("Save");
    expect(await screen.findByText("“warehouse” was saved")).toBeInTheDocument();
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
    expect(await screen.findByText(/Missing: Password\./)).toBeInTheDocument();
    expect(screen.getByText(/The stored value cannot be used with these settings/)).toBeInTheDocument();
    expect(await secret("Password")).toHaveValue("");
    expect(document.body.textContent).not.toContain("[REDACTED]");
    await press("Save");
    expect(await screen.findByText("Enter the password.")).toBeInTheDocument();
    expect(saves(sent)).toHaveLength(1);
    fireEvent.change(await secret("Password"), { target: { value: "new one" } });
    await press("Save");
    expect(await screen.findByText("“warehouse” was saved")).toBeInTheDocument();
    expect(saves(sent)[1]?.body).toMatchObject({ config: { password: "new one" } });
  });

  it("asks for a password where the default connection's would have been used, or lets it have none", async () => {
    const sent = open("/trino/warehouse-test/edit", http.put(`${AT}/:kind/:name`, async ({ request }) => {
      const { config: now } = (await request.clone().json()) as { config: { standalone?: boolean } };
      return now.standalone ? undefined : enterAgain(["password"], "The connection has no password.");
    }));
    await type(/^Host/, "trino2.example.com");
    await press("Save");
    expect(await screen.findByText(/is sent only to that server/)).toBeInTheDocument();
    await press("Do not use its settings");
    await waitFor(() => expect(screen.queryByText(/is sent only to that server/)).toBeNull());
    await press("Save");
    expect(await screen.findByText("“warehouse-test” was saved")).toBeInTheDocument();
    expect(saves(sent)[1]?.body).toMatchObject({ config: { standalone: true } });
  });

  it("asks again for each header, and for the values among the headers of a sign-in", async () => {
    const shop = findMockConnection("api", "shop")!;
    shop.config = { base_url: "https://api.shop.example.com", auth_mode: "session_login", session_login_url: "/auth", session_login_body: '{"password": "{{secret}}"}', session_login_secret: "[REDACTED]", session_token_source: "body:token", session_login_headers: { "X-Tenant": "[REDACTED]" }, static_headers: { "X-Account": "[REDACTED]" } };
    const sent = open("/api/shop/edit");
    expect(await box(/^Sign-in headers/)).toHaveValue("X-Tenant: (stored, hidden)");
    await type(/^URL/, "https://api2.shop.example.com");
    expect(await secret("Value of X-Account")).toHaveValue("");
    expect(screen.getAllByText(/Stored values are sent only to the address they were saved for/)).toHaveLength(3);
    await press("Save");
    expect(await screen.findByText("Enter the value again: X-Tenant.")).toBeInTheDocument();
    expect(saves(sent)).toEqual([]);
  });

  it("asks again for a key file and for the passwords of roles, which have no other field", async () => {
    const shop = findMockConnection("api", "shop")!;
    shop.config = { base_url: "https://sheets.example.com", google_service_account_json: "[REDACTED]", oauth_scope: "https://www.googleapis.com/auth/drive.readonly" };
    open("/api/shop/edit");
    await type(/^URL/, "https://drive.example.com");
    expect(await box(/^Service account key file/)).toHaveValue("");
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
    fireEvent.click(await screen.findByRole("radio", { name: /^TLS, verify certificate/ }));
    expect(screen.queryByText(/are sent only|are used only/)).toBeNull();
    await press("Save");
    expect(await screen.findByText("“warehouse” was saved")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Undo" })).toBeNull();
  });

  it("keeps the secret beside another change, and can be undone", async () => {
    const sent = open("/trino/warehouse/edit");
    const start = (await box(/^Description/) as HTMLTextAreaElement).value;
    expect(screen.getByRole("button", { name: "Save" })).toBeDisabled();
    await type(/^Description/, "All stores.");
    expect(screen.getByText("Changed: Description")).toBeInTheDocument();
    fireEvent.keyDown(window, { key: "s", ctrlKey: true });
    await press("Undo");
    await waitFor(() => expect(findMockConnection("trino", "warehouse")?.description).toBe(start));
    expect(saves(sent)[0]?.body).toMatchObject({ config: { password: "[REDACTED]" } });
    expect(said()).toMatch(/were restored/);
  });

  it("asks whose values go on when somebody saved first", async () => {
    open("/trino/warehouse/edit");
    await type(/^Description/, "Mine.");
    const theirs = findMockConnection("trino", "warehouse")!;
    Object.assign(theirs, { version: "7", description: "Theirs.", updated_at: new Date().toISOString() });
    await press("Save");
    expect(await screen.findByText("Theirs.")).toBeInTheDocument();
    await press("Use my values");
    await press("Save");
    await waitFor(() => expect(theirs.description).toBe("Mine."));
  });

  it("takes the schema out with its catalog and brings it back", async () => {
    findMockConnection("trino", "warehouse")!.config.schema = "sales";
    open("/trino/warehouse/edit");
    await press("Test");
    await screen.findByText(/3 catalogs found/);
    await choose(/^Catalog/, /^lake/);
    expect(await screen.findByText(/The schema sales was removed/)).toBeInTheDocument();
    await press(/^Restore hive/);
    await waitFor(() => expect(screen.queryByText(/The schema sales was removed/)).toBeNull());
  });

  it("has every stored OAuth setting in its field, whatever names they are stored under (#1681)", async () => {
    open("/api/acme-analytics-api/edit");
    expect(await box(/^Authorization URL/)).toHaveValue("https://auth.acme.example.com/oauth2/authorize");
    expect(await box(/^Token URL/)).toHaveValue("https://auth.acme.example.com/oauth2/token");
    expect(await box(/^Client ID/)).toHaveValue("PENDING-REPLACE-ME");
    expect(await box(/^Scopes/)).toHaveValue("analytics.readonly");
    expect(document.body.textContent).not.toContain("[REDACTED]");
  });

  it("removes a setting that nothing reads, and can bring it back", async () => {
    Object.assign(findMockConnection("trino", "warehouse")!, { unused: ["time_out"] });
    findMockConnection("trino", "warehouse")!.config.time_out = "30s";
    open("/trino/warehouse/edit");
    expect(await screen.findByText("Did you mean “Query timeout”?")).toBeInTheDocument();
    await press("Remove time_out");
    expect(said()).toMatch(/is deleted when you save/);
    expect(screen.queryByText("Unused settings")).toBeNull();
  });

  it("does not offer to change what the configuration file sets", async () => {
    open("/trino/finance/edit");
    expect(await screen.findByText("Cannot be changed in the portal")).toBeInTheDocument();
    expect(screen.queryByRole("textbox")).toBeNull();
  });

  it("says that a connection is not there, and lets one try again after a failure", async () => {
    open("/trino/nobody/edit");
    expect(await screen.findByText("Connection not found")).toBeInTheDocument();
    cleanup();
    open("/trino/warehouse/edit", http.get(`${AT}/:kind/:name/state`, () => HttpResponse.json({ detail: "no" }, { status: 500 })));
    expect(await screen.findByText(/could not be loaded/)).toBeInTheDocument();
  });

  it("keeps an address to sign in at the service with the old address in view", async () => {
    open("/api/shop/edit");
    expect(await screen.findByRole("button", { name: "Sign in again" })).toBeInTheDocument();
    await type(/^URL/, "https://api2.shop.example.com");
    expect(await screen.findByText("Someone must sign in again after you save.")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Save and sign in again" })).toBeInTheDocument();
  });
});
