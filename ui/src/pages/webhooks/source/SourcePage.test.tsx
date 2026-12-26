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
    expect(await screen.findByText(/^No events are received: all .* requests in the last 24 hours were rejected\.$/)).toBeInTheDocument();
    expect(screen.getByText(/^Most frequent reason:/)).toBeInTheDocument();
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
    expect(within(asked).getByText(/About .* events \(.*\) will be deleted,/)).toBeInTheDocument();
    fireEvent.click(within(asked).getByRole("button", { name: "Delete" }));
    expect(sentTo(sent, "DELETE", /new-orders$/)).toHaveLength(0);
    fireEvent.change(within(asked).getByRole("textbox"), { target: { value: "new-orders" } });
    fireEvent.click(within(asked).getByRole("button", { name: "Delete" }));
    expect(await screen.findByText(/Its events, files and table were deleted/)).toBeInTheDocument();
    expect(findMockWebhook("new-orders")).toBeUndefined();
  });

  it("goes through the files after a restore", async () => {
    open("/supplier-prices");
    await screen.findByRole("heading", { name: "supplier-prices", level: 1 });
    await chooseIn(/^More/, /^Restore missing events/);
    await press("Restore");
    await waitFor(() => expect(said()).toBe("Check completed. The table contains all events."));
  });

  it("says why it could not be turned on", async () => {
    open("/crm-contacts", http.put(`${ADMIN}/webhooks/sources/:name/enabled`, () => HttpResponse.json({ detail: "The table is gone." }, { status: 400 })));
    fireEvent.click((await screen.findAllByRole("button", { name: "Turn on" }))[0]!);
    expect(await screen.findByText("The source could not be turned on.")).toBeInTheDocument();
    expect(screen.getByText("The table is gone.")).toBeInTheDocument();
  });

  it("says that it is gone", async () => {
    open("/no-such-source");
    expect(await screen.findByText(/It was deleted, or the link is incorrect/)).toBeInTheDocument();
  });

  it("leads to the connection of a database that does not answer", async () => {
    open("/price-notifications");
    expect(await screen.findByText("Not connected to the database.")).toBeInTheDocument();
    expect(screen.getByText(/Notifications sent now are lost/)).toBeInTheDocument();
    fireEvent.click((await screen.findAllByRole("button", { name: "Open connection" }))[0]!);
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
    fireEvent.click(within(card).getByRole("button", { name: "Replace password" }));
    await waitFor(() => expect(window.location.search).toBe("?at=password"));
  });

  it("reminds the one who has the password, once an hour", async () => {
    const sent = open("/team-inbox");
    await press(/^Remind /);
    await waitFor(() => expect(said()).toMatch(/was notified in the portal and by email$/));
    expect(sentTo(sent, "POST", /remind$/)).toHaveLength(1);
    expect(await screen.findByRole("button", { name: "Reminder sent" })).toBeDisabled();
  });

  it("reads a folder again from a day, and can stop", async () => {
    const sent = open("/invoice-inbox");
    await press("Import from a folder again");
    await press("Last month");
    expect(await screen.findByText(/^5,[0-9]+ messages since this date\.$/)).toBeInTheDocument();
    await press("Import");
    await waitFor(() => expect(said()).toBe("Import from INBOX started"));
    expect(sentTo(sent, "POST", /reread$/)[0]?.body).toEqual({ folder: "INBOX", since: dayBefore(30) });
    await press("Stop");
    expect(await screen.findByText(/Stopped/)).toBeInTheDocument();
  });

  it("does not take a day that is not possible", async () => {
    const sent = open("/invoice-inbox");
    await press("Import from a folder again");
    const from = await box(/^From/).catch(() => screen.getByLabelText(/^From/));
    fireEvent.change(from, { target: { value: "2099-01-01" } });
    fireEvent.blur(from);
    await press("Import");
    expect(sentTo(sent, "POST", /reread$/)).toEqual([]);
    expect(checkDay("2099-01-01")).toMatch(/Choose today or an earlier date/);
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
    [{ mode: "hmac", signature_header: "X-S", algorithm: "sha256", encoding: "hex", prefix: "sha256=" }, { Signature: "Header X-S, after sha256=" }],
    [{ mode: "hmac", signature_header: "X-S", header_pattern: "t={timestamp};s={signature}", algorithm: "sha1", encoding: "base64" }, { Signature: "Header X-S, in the format t={timestamp};s={signature}" }],
    [{ mode: "hmac", signature_header: "S", timestamp_header: "X-T", tolerance_seconds: 600 }, { Timestamp: "Header X-T. Requests older than 10 minutes are rejected" }],
    [{ mode: "hmac", signature_header: "S", timestamp_path: "sent.at" }, { Timestamp: "Body field sent.at. Requests older than 5 minutes are rejected" }],
    [{ mode: "header_token", header: "X-Token" }, { "Location of the secret": "Header X-Token" }],
    [{ mode: "body_token", token_path: "token" }, { "Location of the secret": "Body field token" }],
    [{ mode: "basic", username: "billing" }, { Username: "billing" }],
    [{ mode: "path_token" }, { "Location of the secret": "In the URL, after a slash" }],
    [{ mode: "jwt" }, { "Location of the token": "Header Authorization, signed with the secret (JWT, HS256)" }],
  ])("%j", (auth, facts) => expect(said(auth)).toMatchObject(facts));

  it("says the limits", () => {
    expect(sayLimits({ input: "http" })).toBe("Up to 1 MB per request");
    expect(sayLimits({ input: "http", rate_limit_per_minute: 3000, max_body_bytes: 2_097_152 })).toBe("3,000 requests per minute, up to 2 MB each");
  });
});
