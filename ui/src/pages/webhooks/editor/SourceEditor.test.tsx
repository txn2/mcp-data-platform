import { fireEvent, screen, waitFor } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import { describe, expect, it } from "vitest";

import { hasUnsavedChanges } from "@/lib/navigationGuard";
import { findMockWebhook } from "@/mocks/data/webhookStore";
import { box, choose, press, said, secret, sentTo, type, typeSecret } from "@/test/doing";
import { ADMIN, open, startWithMocks } from "../testWebhooks";

startWithMocks();

const HEX = "9f0c2b7a41d84e6fa3b1509d7c62e8f4b0a7135ce9d2468f71b3c5a08e4d6f92";
const saves = (sent: Parameters<typeof sentTo>[0]) => sent.filter((s) => /\/webhooks\/sources/.test(s.path) && s.method !== "GET");

describe("adding a source", () => {
  it("starts with where the events come from, and keeps the name when that changes", async () => {
    open("/new");
    fireEvent.click(await screen.findByRole("button", { name: /^HTTP requests/ }));
    await type("Name", "Shop Orders");
    expect(await box("Name")).toHaveValue("shop-orders");
    expect(await screen.findByText("webhook_shop_orders")).toBeInTheDocument();
    await press("Change source type");
    fireEvent.click(await screen.findByRole("button", { name: /^Database/ }));
    expect(await box("Name")).toHaveValue("shop-orders");
  });

  it("knows a sender by a pasted request, makes a secret and saves it", async () => {
    const sent = open("/new?kind=http");
    await type("Name", "code-changes");
    await type(/^Example request/, `X-Hub-Signature-256: sha256=${HEX}\n\n{"action":"opened","pull":{"id":7}}`);
    await press("Choose GitHub as the sender");
    expect(await screen.findByText("In GitHub")).toBeInTheDocument();
    expect(await screen.findByText(/Enter the webhook secret to check whether this request would be accepted/)).toBeInTheDocument();
    await press("Create secret");
    expect(said()).toMatch(/Copy it now/);
    expect(await screen.findByText("The request would be accepted.", {}, { timeout: 3000 })).toBeInTheDocument();
    const made = (await secret("Webhook secret") as HTMLInputElement).value;
    await choose(/^Event ID/, /pull\.id/);
    await press("Add source");
    expect(await screen.findByText("“code-changes” was added")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Copy URL" })).toBeInTheDocument();
    expect(saves(sent)[0]?.body).toEqual({ name: "code-changes", connection: "acme-scratch-resources", enabled: true, auth: { mode: "hmac", preset: "github", secret: made }, config: { input: "http", event_id_path: "$.pull.id" } });
    expect(hasUnsavedChanges()).toBe(false);
  });

  it("fills in the settings of an unknown signature, and says when the secret does not fit", async () => {
    const sent = open("/new?kind=http");
    await type("Name", "shop");
    await choose(/^Sender/, /^Other sender/);
    await typeSecret("Secret", "the-wrong-secret");
    await type(/^Example request/, `X-Shop-Time: 1797977100\nX-Shop-Signature: sha256=${HEX}\n\n{"id":1}`);
    expect(await screen.findByText(/In X-Shop-Signature, SHA-256, hex\. Signed: timestamp, dot, body\./)).toBeInTheDocument();
    expect(await screen.findByText("The request would be rejected: the signature does not match.", {}, { timeout: 3000 })).toBeInTheDocument();
    expect(await screen.findByText(/the example request would be rejected/)).toBeInTheDocument();
    // What the server does not take back is what it was not asked about.
    expect(sentTo(sent, "POST", /try\/request/).every((s) => !("source" in (s.body as object)))).toBe(true);
  });

  it("takes the way that the server found to fit without another press", async () => {
    open("/new?kind=http", http.post(`${ADMIN}/webhooks/try/request`, async ({ request }) => {
      const { auth } = (await request.json()) as { auth: { signed?: string } };
      const fits = { signature_header: "X-Sig", algorithm: "sha256", encoding: "hex", signed: "{timestamp}{body}", timestamp_header: "X-Time" };
      return HttpResponse.json(auth.signed === fits.signed ? { state: "accepted", events: [], total: 0, age_checked: false } : { state: "refused", reason: "the signature does not match", fits, events: [], total: 0, age_checked: false });
    }));
    await choose(/^Sender/, /^Other sender/);
    await typeSecret("Secret", "example-secret");
    await type(/^Example request/, `X-Time: 1797977100\nX-Sig: ${HEX}\n\n{"id":1}`);
    expect(await screen.findByText("The request would be accepted.", {}, { timeout: 4000 })).toBeInTheDocument();
  });

  it("warns of a secret in the address, and copies it only once it is there", async () => {
    open("/new?kind=http");
    await type("Name", "old-system");
    await choose(/^Sender/, /^Other sender/);
    fireEvent.click(await screen.findByRole("radio", { name: /^Secret in the URL/ }));
    expect(await screen.findByText(/Anyone who knows the URL can send events/)).toBeInTheDocument();
    expect(screen.getByText(/Enter or create a secret first/)).toBeInTheDocument();
    await press("Create secret");
    expect(await screen.findByRole("button", { name: "Copy URL with the secret" })).toBeInTheDocument();
  });

  it("goes to the first field that is missing, and saves nothing", async () => {
    const sent = open("/new?kind=http");
    await press("Add source");
    expect(await screen.findByText("Enter a name, such as shop-orders.")).toBeInTheDocument();
    await waitFor(async () => expect(await box("Name")).toHaveFocus());
    expect(saves(sent)).toEqual([]);
  });

  it("says that a name is taken before it is saved", async () => {
    open("/new?kind=http");
    await type("Name", "new-orders");
    expect(await screen.findByText("A source named “new-orders” already exists. Choose another name.")).toBeInTheDocument();
  });

  it("tries whether a connection can keep events, and says why not", async () => {
    open("/new?kind=http", http.post(`${ADMIN}/webhooks/connections/:name/check`, () => HttpResponse.json({ works: false, why: "Its catalog does not read the files.", details: "Access Denied" })));
    await press("Check event storage");
    expect(await screen.findByText("Events cannot be stored.")).toBeInTheDocument();
    expect(screen.getByText("Access Denied")).toBeInTheDocument();
  });

  it("says that no connection can keep events yet", async () => {
    open("/new?kind=http", http.get(`${ADMIN}/webhooks/connections`, () => HttpResponse.json({ items: null })));
    expect(await screen.findByText("No connection can store events.")).toBeInTheDocument();
  });

  it("keeps what was typed when it is refused", async () => {
    open("/new?kind=http", http.post(`${ADMIN}/webhooks/sources`, () => HttpResponse.json({ status: 400, detail: "the connection cannot hold a table: denied" }, { status: 400 })));
    await type("Name", "shop");
    await choose(/^Sender/, /^GitHub/);
    await press("Create secret");
    await press("Add source");
    expect(await screen.findByText("The source could not be saved.")).toBeInTheDocument();
    expect(screen.getByText(/cannot store events\. Contact the administrator of Trino/)).toBeInTheDocument();
    expect(await box("Name")).toHaveValue("shop");
  });
});

describe("a mailbox", () => {
  const other = async () => {
    fireEvent.click(await screen.findByRole("radio", { name: /^Other/ }));
    await type(/^Mail server/, "https://Mail.Example.com:993/");
    await type(/^Username/, "invoices@example.com");
  };

  it("signs in before saving, and offers the folders it found", async () => {
    const sent = open("/new?kind=imap");
    await other();
    expect(await screen.findByText("Still needed: password.")).toBeInTheDocument();
    await typeSecret("Password", "example-password");
    await press("Test the connection");
    expect(await screen.findByText(/6 folders found/)).toBeInTheDocument();
    expect(await box(/^Authentication server name/)).toHaveValue("mx.example.com");
    expect(sentTo(sent, "POST", /try\/mailbox/)[0]?.body).toEqual({ username: "invoices@example.com", password: "example-password", imap: { host: "mail.example.com", folders: [], allow_senders: [] } });
    fireEvent.click(screen.getByRole("combobox", { name: /^Folders/ }));
    fireEvent.click(await screen.findByRole("option", { name: /^Invoices(?!\/)/ }));
    // Another password is another question.
    await typeSecret("Password", "other-password");
    await waitFor(() => expect(screen.queryByText(/6 folders found/)).toBeNull());
  });

  it.each([["the-wrong-password", "mail.example.com", "The mail server rejected the username or the password."], ["example-password", "down.example.com", "The mail server does not respond."]])("says which part is wrong: %s at %s", async (password, host, title) => {
    open("/new?kind=imap");
    await other();
    await type(/^Mail server/, host);
    await typeSecret("Password", password);
    await press("Test the connection");
    expect(await screen.findByText(title)).toBeInTheDocument();
  });

  it("asks for the password again for another server, and says why", async () => {
    const sent = open("/invoice-inbox/edit");
    expect(await screen.findByText("Saved with this source")).toBeInTheDocument();
    await type(/^Mail server/, "mail.example.org");
    expect(await screen.findByText(/used only with the server and username it was entered for/)).toBeInTheDocument();
    await press("Save");
    expect(await screen.findByText("Enter the password.")).toBeInTheDocument();
    expect(saves(sent)).toEqual([]);
  });

  it("asks for the password again for another user, in the form and when only the server knows", async () => {
    const sent = open("/invoice-inbox/edit", http.put(`${ADMIN}/webhooks/sources/:name`, () => HttpResponse.json({ status: 400, detail: "the mail server or the account changed, so enter the password again: the stored one is only used with the server and the account it was entered for" }, { status: 400 })));
    const start = (await box(/^Username/) as HTMLInputElement).value;
    await type(/^Username/, "other@example.com");
    expect(await screen.findByText(/used only with the server and username it was entered for/)).toBeInTheDocument();
    await press("Save");
    expect(saves(sent)).toEqual([]);
    await type(/^Username/, start);
    await type(/^Check for new mail/, "2");
    await press("Save");
    expect(await screen.findByText(/^The mail server or the username was changed\. Enter the password again\./)).toBeInTheDocument();
  });

  it("starts at the password for somebody who came to replace it", async () => {
    open("/invoice-inbox/edit?at=password");
    await waitFor(() => expect(screen.getByRole("button", { name: "Replace" })).toHaveFocus());
  });
});

describe("a database", () => {
  it("shows which tables can be used and what happens to the rows", async () => {
    const sent = open("/new?kind=postgres");
    await type("Name", "store-orders");
    await choose(/^Application database/, /^store-app/);
    await choose(/^Table/, /^shop\.outbox/);
    expect(await screen.findByText("The portal deletes each row of shop.outbox after it is stored.")).toBeInTheDocument();
    expect(await screen.findByText("outbox-48210")).toBeInTheDocument();
    await press("Add source");
    expect(await screen.findByText("“store-orders” was added")).toBeInTheDocument();
    expect(saves(sent)[0]?.body).toMatchObject({ auth: { mode: "" }, config: { input: "postgres", postgres: { mode: "outbox", connection: "store-app", table: "shop.outbox" } } });
  });

  it("offers to read the tables again when the database did not answer", async () => {
    let answers = false;
    open("/new?kind=postgres", http.get(`${ADMIN}/webhooks/databases/:name/tables`, () => (answers ? HttpResponse.json({ items: [], more: false }) : HttpResponse.json({ detail: "connection refused" }, { status: 503 }))));
    await choose(/^Application database/, /^store-app/);
    expect(await screen.findByText("The tables could not be loaded.")).toBeInTheDocument();
    answers = true;
    await press("Try again");
    await waitFor(() => expect(screen.queryByText("The tables could not be loaded.")).toBeNull());
  });
});

describe("changing a source", () => {
  it("saves with what it was based on, and can be undone", async () => {
    const sent = open("/new-orders/edit");
    await screen.findByRole("heading", { name: "Edit new-orders" });
    fireEvent.click(await screen.findByRole("switch", { name: /^Receive events/ }));
    expect(await screen.findByText(/Changed: Receive events/)).toBeInTheDocument();
    await press("Save");
    expect(await screen.findByText("“new-orders” was saved")).toBeInTheDocument();
    expect((saves(sent)[0]?.body as { auth: object }).auth).not.toHaveProperty("secret");
    expect(findMockWebhook("new-orders")?.source.enabled).toBe(false);
    await press("Undo");
    await waitFor(() => expect(said()).toMatch(/previous settings of “new-orders” were restored/));
    expect(findMockWebhook("new-orders")?.source.enabled).toBe(true);
  });

  it("replaces a secret, and says for how long the old one is taken", async () => {
    const sent = open("/new-orders/edit");
    await press("Replace");
    await typeSecret("Secret", "another-example");
    expect(await screen.findByText(/Keep the old secret valid for/)).toBeInTheDocument();
    await press("Save");
    expect(await screen.findByText("“new-orders” was saved")).toBeInTheDocument();
    expect(saves(sent)[0]?.body).toMatchObject({ auth: { secret: "another-example" }, rotation_overlap_seconds: 86_400 });
    expect(screen.queryByRole("button", { name: "Undo" })).toBeNull();
  });

  it("shows what somebody else saved first, and keeps mine on request", async () => {
    open("/new-orders/edit");
    fireEvent.click(await screen.findByRole("switch", { name: /^Receive events/ }));
    const theirs = findMockWebhook("new-orders")!;
    theirs.source = { ...theirs.source, version: "99", config: { ...theirs.source.config, key_path: "$.shop" } };
    await press("Save");
    expect(await screen.findByText("Subject now")).toBeInTheDocument();
    await press("Use my values");
    await press("Save");
    expect(await screen.findByText("“new-orders” was saved")).toBeInTheDocument();
  });

  it("says that a source is gone, and leads back", async () => {
    open("/no-such-source/edit");
    expect(await screen.findByText("Source not found")).toBeInTheDocument();
    await press("Back to Webhooks");
    expect(await screen.findByRole("heading", { name: "Webhooks" })).toBeInTheDocument();
  });
});
