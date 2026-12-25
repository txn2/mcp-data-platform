import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import { isValidElement, type ReactNode } from "react";
import { describe, expect, it } from "vitest";

import type { WebhookAuthView } from "@/api/admin/types";
import { findMockWebhook } from "@/mocks/data/webhookStore";
import { box, chooseIn, press, said, sentTo } from "@/test/doing";
import { ADMIN, open, startWithMocks } from "../testWebhooks";
import { checkDay, dayBefore } from "./RereadSheet";
import { proofFacts, sayLimits } from "./senderFacts";

startWithMocks();

const cardOf = async (title: string | RegExp) => (await screen.findByRole("heading", { name: title })).closest("[data-slot=card], section") as HTMLElement;

describe("one source", () => {
  it("says that nothing arrives, why, and what to do", async () => {
    open("/stock-counts");
    expect(await screen.findByText(/^Nothing arrives: all .* requests of the last 24 hours were refused\.$/)).toBeInTheDocument();
    expect(screen.getByText(/is the most frequent reason/)).toBeInTheDocument();
  });

  it("says until when the old secret works", async () => {
    open("/new-orders");
    expect(await screen.findByText(/^The old secret works until /)).toBeInTheDocument();
  });

  it("asks for its name before the events are deleted, and says how many", async () => {
    const sent = open("/new-orders");
    await screen.findByRole("heading", { name: "new-orders", level: 1 });
    await chooseIn(/^More/, "Delete…");
    const asked = await screen.findByRole("dialog");
    expect(within(asked).getByText(/About .* events \(.*\) are deleted,/)).toBeInTheDocument();
    fireEvent.click(within(asked).getByRole("button", { name: "Delete" }));
    expect(sentTo(sent, "DELETE", /new-orders$/)).toHaveLength(0);
    fireEvent.change(within(asked).getByRole("textbox"), { target: { value: "new-orders" } });
    fireEvent.click(within(asked).getByRole("button", { name: "Delete" }));
    expect(await screen.findByText(/Its events, its files and its table are gone/)).toBeInTheDocument();
    expect(findMockWebhook("new-orders")).toBeUndefined();
  });

  it("goes through the files after a restore", async () => {
    open("/supplier-prices");
    await screen.findByRole("heading", { name: "supplier-prices", level: 1 });
    await chooseIn(/^More/, /^Find missing events/);
    await press("Find them");
    await waitFor(() => expect(said()).toBe("Finished. The table has all events."));
  });

  it("says why it could not be turned on", async () => {
    open("/crm-contacts", http.put(`${ADMIN}/webhooks/sources/:name/enabled`, () => HttpResponse.json({ detail: "The table is gone." }, { status: 400 })));
    fireEvent.click((await screen.findAllByRole("button", { name: "Turn on" }))[0]!);
    expect(await screen.findByText("It was not turned on.")).toBeInTheDocument();
    expect(screen.getByText("The table is gone.")).toBeInTheDocument();
  });

  it("says that it is gone", async () => {
    open("/no-such-source");
    expect(await screen.findByText(/Someone deleted it, or the link is wrong/)).toBeInTheDocument();
  });

  it("leads to the connection of a database that does not answer", async () => {
    open("/price-notifications");
    expect(await screen.findByText("Not connected to the database.")).toBeInTheDocument();
    expect(screen.getByText(/Notifications that are sent now are lost/)).toBeInTheDocument();
    fireEvent.click((await screen.findAllByRole("button", { name: "Open the connection" }))[0]!);
    expect(window.location.pathname).toMatch(/\/admin\/connections\/appdb\/store-app$/);
  });

  it("has the attributes of the source", async () => {
    open("/email-events");
    expect(await within(await screen.findByTestId("attributes-card")).findByText("Review")).toBeInTheDocument();
  });
});

describe("a mailbox", () => {
  it("shows who has the password and never the password", async () => {
    open("/invoice-inbox");
    const card = await cardOf("Mailbox");
    expect(within(card).getByText(/^Entered/)).toBeInTheDocument();
    fireEvent.click(within(card).getByRole("button", { name: "Replace the password" }));
    await waitFor(() => expect(window.location.search).toBe("?at=password"));
  });

  it("reminds the one who has the password, once an hour", async () => {
    const sent = open("/team-inbox");
    await press(/^Remind /);
    await waitFor(() => expect(said()).toMatch(/gets a message in the portal and by email$/));
    expect(sentTo(sent, "POST", /remind$/)).toHaveLength(1);
    expect(await screen.findByRole("button", { name: "Reminded" })).toBeDisabled();
  });

  it("reads a folder again from a day, and can stop", async () => {
    const sent = open("/invoice-inbox");
    await press("Read a folder again");
    await press("Last month");
    expect(await screen.findByText(/^There are 5,[0-9]+ messages from this day on\.$/)).toBeInTheDocument();
    await press("Read it");
    await waitFor(() => expect(said()).toBe("INBOX is being read again"));
    expect(sentTo(sent, "POST", /reread$/)[0]?.body).toEqual({ folder: "INBOX", since: dayBefore(30) });
    await press("Stop");
    expect(await screen.findByText(/Stopped/)).toBeInTheDocument();
  });

  it("does not take a day that is not possible", async () => {
    const sent = open("/invoice-inbox");
    await press("Read a folder again");
    const from = await box(/^From/).catch(() => screen.getByLabelText(/^From/));
    fireEvent.change(from, { target: { value: "2099-01-01" } });
    fireEvent.blur(from);
    await press("Read it");
    expect(sentTo(sent, "POST", /reread$/)).toEqual([]);
    expect(checkDay("2099-01-01")).toMatch(/not later than today/);
    expect(checkDay(dayBefore(366))).toMatch(/or later/);
    expect(checkDay(dayBefore(365))).toBe("");
  });
});

/** The text of a fact, whatever it is made of. */
function textOf(node: ReactNode): string {
  if (Array.isArray(node)) return node.map(textOf).join("");
  if (typeof node === "string" || typeof node === "number") return String(node);
  if (!isValidElement<{ children?: ReactNode }>(node)) return "";
  return typeof node.type === "function" ? textOf((node.type as (p: object) => ReactNode)(node.props)) : textOf(node.props.children);
}

describe("how a sender proves itself, in words", () => {
  const said = (a: Partial<WebhookAuthView>) => Object.fromEntries(proofFacts(a as WebhookAuthView).map(([label, says]) => [label, textOf(says)]));

  it.each<[Partial<WebhookAuthView>, Record<string, string>]>([
    [{ mode: "hmac", signature_header: "X-S", algorithm: "sha256", encoding: "hex", prefix: "sha256=" }, { Signature: "In the header X-S, after sha256=" }],
    [{ mode: "hmac", signature_header: "X-S", header_pattern: "t={timestamp};s={signature}", algorithm: "sha1", encoding: "base64" }, { Signature: "In the header X-S, written as t={timestamp};s={signature}" }],
    [{ mode: "hmac", signature_header: "S", timestamp_header: "X-T", tolerance_seconds: 600 }, { Time: "In the header X-T. Requests older than 10 minutes are refused" }],
    [{ mode: "hmac", signature_header: "S", timestamp_path: "sent.at" }, { Time: "In the field sent.at of the body. Requests older than 5 minutes are refused" }],
    [{ mode: "header_token", header: "X-Token" }, { "Where the secret is": "In the header X-Token" }],
    [{ mode: "body_token", token_path: "token" }, { "Where the secret is": "In the field token of the body" }],
    [{ mode: "basic", username: "billing" }, { User: "billing" }],
    [{ mode: "path_token" }, { "Where the secret is": "In the address, after a slash" }],
    [{ mode: "jwt" }, { "Where the token is": "In the header Authorization. It is signed with the secret (JWT, HS256)" }],
  ])("%j", (auth, facts) => expect(said(auth)).toMatchObject(facts));

  it("says the limits", () => {
    expect(sayLimits({ input: "http" })).toBe("Up to 1 MB for each request");
    expect(sayLimits({ input: "http", rate_limit_per_minute: 3000, max_body_bytes: 2_097_152 })).toBe("3,000 requests in a minute, up to 2 MB each");
  });
});
