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
    fireEvent.click(await screen.findByRole("button", { name: /^Posted requests/ }));
    await type("Name", "Shop Orders");
    expect(await box("Name")).toHaveValue("shop-orders");
    expect(await screen.findByText("webhook_shop_orders")).toBeInTheDocument();
    await press(/^Change where/);
    fireEvent.click(await screen.findByRole("button", { name: /^A database/ }));
    expect(await box("Name")).toHaveValue("shop-orders");
  });

  it("knows a sender by a pasted request, makes a secret and saves it", async () => {
    const sent = open("/new?kind=http");
    await type("Name", "code-changes");
    await type(/^Example request/, `X-Hub-Signature-256: sha256=${HEX}\n\n{"action":"opened","pull":{"id":7}}`);
    await press("Choose GitHub as the sender");
    expect(await screen.findByText("In GitHub")).toBeInTheDocument();
    expect(await screen.findByText(/Enter the webhook secret, and the portal can tell/)).toBeInTheDocument();
    await press("Make a secret");
    expect(said()).toMatch(/Copy it now/);
    expect(await screen.findByText("It would be accepted.", {}, { timeout: 3000 })).toBeInTheDocument();
    const made = (await secret("Webhook secret") as HTMLInputElement).value;
    await choose(/^ID of the event/, /pull\.id/);
    await press("Add the source");
    expect(await screen.findByText("“code-changes” is added")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Copy the address" })).toBeInTheDocument();
    expect(saves(sent)[0]?.body).toEqual({ name: "code-changes", connection: "acme-scratch-resources", enabled: true, auth: { mode: "hmac", preset: "github", secret: made }, config: { input: "http", event_id_path: "$.pull.id" } });
    expect(hasUnsavedChanges()).toBe(false);
  });

  it("fills in the settings of an unknown signature, and says when the secret does not fit", async () => {
    const sent = open("/new?kind=http");
    await type("Name", "shop");
    await choose(/^Who sends the events/, /^Another sender/);
    await typeSecret("Secret", "the-wrong-secret");
    await type(/^Example request/, `X-Shop-Time: 1797977100\nX-Shop-Signature: sha256=${HEX}\n\n{"id":1}`);
    expect(await screen.findByText(/In X-Shop-Signature, SHA-256, hex\. Signed: time, dot, body\./)).toBeInTheDocument();
    expect(await screen.findByText("It would be refused: the signature does not fit.", {}, { timeout: 3000 })).toBeInTheDocument();
    expect(await screen.findByText(/the example would be refused/)).toBeInTheDocument();
    // What the server does not take back is what it was not asked about.
    expect(sentTo(sent, "POST", /try\/request/).every((s) => !("source" in (s.body as object)))).toBe(true);
  });

  it("takes the way that the server found to fit without another press", async () => {
    open("/new?kind=http", http.post(`${ADMIN}/webhooks/try/request`, async ({ request }) => {
      const { auth } = (await request.json()) as { auth: { signed?: string } };
      const fits = { signature_header: "X-Sig", algorithm: "sha256", encoding: "hex", signed: "{timestamp}{body}", timestamp_header: "X-Time" };
      return HttpResponse.json(auth.signed === fits.signed ? { state: "accepted", events: [], total: 0, age_checked: false } : { state: "refused", reason: "the signature does not match", fits, events: [], total: 0, age_checked: false });
    }));
    await choose(/^Who sends the events/, /^Another sender/);
    await typeSecret("Secret", "example-secret");
    await type(/^Example request/, `X-Time: 1797977100\nX-Sig: ${HEX}\n\n{"id":1}`);
    expect(await screen.findByText("It would be accepted.", {}, { timeout: 4000 })).toBeInTheDocument();
  });

  it("warns of a secret in the address, and copies it only once it is there", async () => {
    open("/new?kind=http");
    await type("Name", "old-system");
    await choose(/^Who sends the events/, /^Another sender/);
    fireEvent.click(await screen.findByRole("radio", { name: /^The secret in the address/ }));
    expect(await screen.findByText(/Whoever sees the address can send events/)).toBeInTheDocument();
    expect(screen.getByText(/Enter or make a secret first/)).toBeInTheDocument();
    await press("Make a secret");
    expect(await screen.findByRole("button", { name: "Copy the address with the secret" })).toBeInTheDocument();
  });

  it("goes to the first field that is missing, and saves nothing", async () => {
    const sent = open("/new?kind=http");
    await press("Add the source");
    expect(await screen.findByText("Type a name, such as shop-orders.")).toBeInTheDocument();
    await waitFor(async () => expect(await box("Name")).toHaveFocus());
    expect(saves(sent)).toEqual([]);
  });

  it("says that a name is taken before it is saved", async () => {
    open("/new?kind=http");
    await type("Name", "new-orders");
    expect(await screen.findByText("There is already a source called “new-orders”. Choose another name.")).toBeInTheDocument();
  });

  it("tries whether a connection can keep events, and says why not", async () => {
    open("/new?kind=http", http.post(`${ADMIN}/webhooks/connections/:name/check`, () => HttpResponse.json({ works: false, why: "Its catalog does not read the files.", details: "Access Denied" })));
    await press("Check that it can store events");
    expect(await screen.findByText("It cannot store events now.")).toBeInTheDocument();
    expect(screen.getByText("Access Denied")).toBeInTheDocument();
  });

  it("says that no connection can keep events yet", async () => {
    open("/new?kind=http", http.get(`${ADMIN}/webhooks/connections`, () => HttpResponse.json({ items: null })));
    expect(await screen.findByText("No connection can store events yet.")).toBeInTheDocument();
  });

  it("keeps what was typed when it is refused", async () => {
    open("/new?kind=http", http.post(`${ADMIN}/webhooks/sources`, () => HttpResponse.json({ status: 400, detail: "the connection cannot hold a table: denied" }, { status: 400 })));
    await type("Name", "shop");
    await choose(/^Who sends the events/, /^GitHub/);
    await press("Make a secret");
    await press("Add the source");
    expect(await screen.findByText("It was not saved.")).toBeInTheDocument();
    expect(screen.getByText(/cannot store events\. Whoever runs Trino/)).toBeInTheDocument();
    expect(await box("Name")).toHaveValue("shop");
  });
});

describe("a mailbox", () => {
  const other = async () => {
    fireEvent.click(await screen.findByRole("radio", { name: /^Another one/ }));
    await type(/^Mail server/, "https://Mail.Example.com:993/");
    await type(/^User/, "invoices@example.com");
  };

  it("signs in before saving, and offers the folders it found", async () => {
    const sent = open("/new?kind=imap");
    await other();
    expect(await screen.findByText("Still needed: password.")).toBeInTheDocument();
    await typeSecret("Password", "example-password");
    await press("Sign in and look");
    expect(await screen.findByText(/6 folders found/)).toBeInTheDocument();
    expect(await box(/^Name that your mail server/)).toHaveValue("mx.example.com");
    expect(sentTo(sent, "POST", /try\/mailbox/)[0]?.body).toEqual({ username: "invoices@example.com", password: "example-password", imap: { host: "mail.example.com", folders: [], allow_senders: [] } });
    fireEvent.click(screen.getByRole("combobox", { name: /^Folders/ }));
    fireEvent.click(await screen.findByRole("option", { name: /^Invoices(?!\/)/ }));
    // Another password is another question.
    await typeSecret("Password", "other-password");
    await waitFor(() => expect(screen.queryByText(/6 folders found/)).toBeNull());
  });

  it.each([["the-wrong-password", "mail.example.com", "The mail server refused the user or the password."], ["example-password", "down.example.com", "The mail server does not answer."]])("says which part is wrong: %s at %s", async (password, host, title) => {
    open("/new?kind=imap");
    await other();
    await type(/^Mail server/, host);
    await typeSecret("Password", password);
    await press("Sign in and look");
    expect(await screen.findByText(title)).toBeInTheDocument();
  });

  it("asks for the password again for another server, and says why", async () => {
    const sent = open("/invoice-inbox/edit");
    expect(await screen.findByText("Saved with this source")).toBeInTheDocument();
    await type(/^Mail server/, "mail.example.org");
    expect(await screen.findByText(/only used with the server and the user it was entered for/)).toBeInTheDocument();
    await press("Save");
    expect(await screen.findByText("Enter the password.")).toBeInTheDocument();
    expect(saves(sent)).toEqual([]);
  });

  it("asks for the password again for another user, in the form and when only the server knows", async () => {
    const sent = open("/invoice-inbox/edit", http.put(`${ADMIN}/webhooks/sources/:name`, () => HttpResponse.json({ status: 400, detail: "the mail server or the account changed, so enter the password again: the stored one is only used with the server and the account it was entered for" }, { status: 400 })));
    const start = (await box(/^User/) as HTMLInputElement).value;
    await type(/^User/, "other@example.com");
    expect(await screen.findByText(/only used with the server and the user it was entered for/)).toBeInTheDocument();
    await press("Save");
    expect(saves(sent)).toEqual([]);
    await type(/^User/, start);
    await type(/^About|^Description|^Look for new mail/, "2");
    await press("Save");
    expect(await screen.findByText(/^The mail server or the user changed\. .* Enter it again\.$/)).toBeInTheDocument();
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
    await choose(/^Database of the application/, /^store-app/);
    await choose(/^Table/, /^shop\.outbox/);
    expect(await screen.findByText("The portal deletes each row of shop.outbox after it has taken it.")).toBeInTheDocument();
    expect(await screen.findByText("outbox-48210")).toBeInTheDocument();
    await press("Add the source");
    expect(await screen.findByText("“store-orders” is added")).toBeInTheDocument();
    expect(saves(sent)[0]?.body).toMatchObject({ auth: { mode: "" }, config: { input: "postgres", postgres: { mode: "outbox", connection: "store-app", table: "shop.outbox" } } });
  });

  it("offers to read the tables again when the database did not answer", async () => {
    let answers = false;
    open("/new?kind=postgres", http.get(`${ADMIN}/webhooks/databases/:name/tables`, () => (answers ? HttpResponse.json({ items: [], more: false }) : HttpResponse.json({ detail: "connection refused" }, { status: 503 }))));
    await choose(/^Database of the application/, /^store-app/);
    expect(await screen.findByText("The tables could not be read.")).toBeInTheDocument();
    answers = true;
    await press("Try again");
    await waitFor(() => expect(screen.queryByText("The tables could not be read.")).toBeNull());
  });
});

describe("changing a source", () => {
  it("saves with what it was based on, and can be undone", async () => {
    const sent = open("/new-orders/edit");
    await screen.findByRole("heading", { name: "Edit new-orders" });
    fireEvent.click(await screen.findByRole("switch", { name: /^Take events from now on/ }));
    expect(await screen.findByText(/Changed: Take events/)).toBeInTheDocument();
    await press("Save");
    expect(await screen.findByText("“new-orders” is saved")).toBeInTheDocument();
    expect((saves(sent)[0]?.body as { auth: object }).auth).not.toHaveProperty("secret");
    expect(findMockWebhook("new-orders")?.source.enabled).toBe(false);
    await press("Undo");
    await waitFor(() => expect(said()).toMatch(/earlier settings of “new-orders” are back/));
    expect(findMockWebhook("new-orders")?.source.enabled).toBe(true);
  });

  it("replaces a secret, and says for how long the old one is taken", async () => {
    const sent = open("/new-orders/edit");
    await press("Replace");
    await typeSecret("Secret", "another-example");
    expect(await screen.findByText(/Take the old secret too, for/)).toBeInTheDocument();
    await press("Save");
    expect(await screen.findByText("“new-orders” is saved")).toBeInTheDocument();
    expect(saves(sent)[0]?.body).toMatchObject({ auth: { secret: "another-example" }, rotation_overlap_seconds: 86_400 });
    expect(screen.queryByRole("button", { name: "Undo" })).toBeNull();
  });

  it("shows what somebody else saved first, and keeps mine on request", async () => {
    open("/new-orders/edit");
    fireEvent.click(await screen.findByRole("switch", { name: /^Take events from now on/ }));
    const theirs = findMockWebhook("new-orders")!;
    theirs.source = { ...theirs.source, version: "99", config: { ...theirs.source.config, key_path: "$.shop" } };
    await press("Save");
    expect(await screen.findByText("What it is about now")).toBeInTheDocument();
    await press("Keep mine");
    await press("Save");
    expect(await screen.findByText("“new-orders” is saved")).toBeInTheDocument();
  });

  it("says that a source is gone, and leads back", async () => {
    open("/no-such-source/edit");
    expect(await screen.findByText("There is no source with this name")).toBeInTheDocument();
    await press("Back to Webhooks");
    expect(await screen.findByRole("heading", { name: "Webhooks" })).toBeInTheDocument();
  });
});
