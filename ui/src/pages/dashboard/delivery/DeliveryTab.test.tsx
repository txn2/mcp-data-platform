import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import { hushToast, useToastState } from "@/lib/toast";
import { mockDeliveries, mockDeliveryFacts } from "@/mocks/data/deliveries";
import { signIn } from "@/test/applicationHarness";
import { ADMIN, answers, openDashboard, press, where } from "../testPage";

beforeEach(() => signIn("sarah.chen@example.com", true));
afterEach(() => {
  cleanup();
  hushToast();
  vi.unstubAllGlobals();
  localStorage.removeItem("mock-persona");
});

const HISTORY = "/admin/audit/delivery";
const one = (test: (d: ReturnType<typeof mockDeliveries>[number]) => boolean) => mockDeliveries().find(test)!;
const open = (test: Parameters<typeof one>[0]) => openDashboard(`${HISTORY}?open=${one(test).id}`);
const sheet = () => screen.findByRole("dialog", { name: /^Message to/ });
const page = (item: object) => [answers("/notifications/list", { items: [], total: 0, all: 0, filters: {}, page: 1, per_page: 50, ...mockDeliveryFacts() }), answers("/notifications/:id/page", { ...item, place: { position: 1, total: 1 } })];

it("says what happened to each message", async () => {
  openDashboard(HISTORY);
  expect(await screen.findByText(/The channel was deleted/)).toBeInTheDocument();
  expect(screen.getByText(/Being sent/)).toBeInTheDocument();
  expect(screen.getByText(/Second attempt: /)).toBeInTheDocument();
  expect(screen.getByText(/In the daily summary: /)).toBeInTheDocument();
  expect(screen.getByText("Direct messages are kept for 90 days, channel messages for 30 days.")).toBeInTheDocument();
});

it("puts failures with one cause in one card, and shows them", async () => {
  openDashboard(HISTORY);
  expect(await screen.findByText("52 messages were not sent for the same reason: the mail server did not respond")).toBeInTheDocument();
  await press("button", "View messages");
  expect(where()).toBe(`${HISTORY}?f.why=no_answer`);
  expect(screen.queryByRole("button", { name: "View messages" })).toBeNull();
  await press("button", "Open email settings");
  expect(where()).toBe("/admin/settings/email");
});

it("says that emails wait for a mail server", async () => {
  localStorage.setItem("mock-persona", "no-database");
  openDashboard(HISTORY);
  expect(await screen.findByText("No mail server is configured, so emails are not sent")).toBeInTheDocument();
  expect((await screen.findAllByText(/Waiting for a mail server/)).length).toBeGreaterThan(0);
});

it("says why a message failed, what helps, and whether the person has it", async () => {
  open((d) => d.reason === "address");
  const box = await sheet();
  expect(await within(box).findByText("The mail server rejected the recipient address.")).toBeInTheDocument();
  expect(within(box).getByText("This address has no account, so the message was sent only by email.")).toBeInTheDocument();
  expect(within(box).getByText(/“/, { selector: "span.min-w-0" })).toHaveTextContent("“Returns by reason”, deleted");
  fireEvent.click(within(box).getByRole("button", { name: "Show error details" }));
  expect(within(box).getByText("The mail server rejected the recipient address of the person.")).toBeInTheDocument();
});

it("says why a message to a channel cannot be sent again", async () => {
  open((d) => d.reason === "channel_gone");
  const box = await sheet();
  expect(await within(box).findByText("This message cannot be sent again: Its channel was deleted.")).toBeInTheDocument();
  expect(within(box).queryByRole("button", { name: "Send again…" })).toBeNull();
  expect(within(box).getByRole("button", { name: "View channels" })).toBeInTheDocument();
});

it("says what “Sent” means, and how many repeats were left out", async () => {
  open((d) => d.status === "sent" && Boolean(d.to));
  expect(await screen.findByText(/^The mail server accepted the email\. The platform cannot check whether it reached the mailbox\./)).toBeInTheDocument();
  cleanup();
  open((d) => d.repeats === 3);
  expect(await screen.findByText("3 repeats were not sent before this one")).toBeInTheDocument();
  expect(screen.getByText("The channel accepted the message.")).toBeInTheDocument();
});

it("says how many tries a waiting message has left", async () => {
  open((d) => d.status === "pending" && d.tries === 2);
  expect(await screen.findByText(/^The last attempt failed: The mail server did not respond\. There are 3 attempts left\.$/)).toBeInTheDocument();
  expect(screen.getByText("kevin.mobile@example.com")).toBeInTheDocument();
});

it("says that a summary goes out once a day, and that a message is being sent", async () => {
  open((d) => d.digest === true && d.status === "pending");
  expect(await screen.findByText("This person receives this type of email once a day.")).toBeInTheDocument();
  cleanup();
  open((d) => d.status === "sending");
  expect(await screen.findByText(/is being sent to the mail server or channel/)).toBeInTheDocument();
});

it("shows a message whose reason nobody recorded", async () => {
  openDashboard(`${HISTORY}?open=1`, ...page({ ...one((d) => d.reason === "address"), id: "1", reason: undefined, reason_name: undefined, error: undefined, about: { kind: "asset", id: "x", name: "", gone: true } }));
  expect(await screen.findByText("The reason was not recorded.")).toBeInTheDocument();
  expect(screen.getByText("An item that was deleted")).toBeInTheDocument();
});

it("leaves chosen messages alone that did not fail", async () => {
  openDashboard(`${HISTORY}?f.st=sent`);
  fireEvent.click(await screen.findByRole("checkbox", { name: "Select all on this page" }));
  fireEvent.click(within(await screen.findByRole("region", { name: /^Selected in/ })).getByRole("button", { name: "Send again…" }));
  expect(await screen.findByRole("dialog", { name: "These messages cannot be sent again" })).toBeInTheDocument();
  await press("button", "Show failed messages");
  await waitFor(() => expect(where()).toBe(`${HISTORY}?f.st=failed`));
});

it("asks before one message is sent again, and says when that failed", async () => {
  const failing = http.post(`${ADMIN}/notifications/resend`, () => HttpResponse.json({ detail: "The database did not answer." }, { status: 500 }));
  openDashboard(`${HISTORY}?f.why=address`, failing);
  fireEvent.keyDown(await screen.findByRole("button", { name: /^Actions for marcus/ }), { key: "Enter" });
  await press("menuitem", "Send again…");
  const ask = await screen.findByRole("dialog", { name: "Send 1 message again?" });
  expect(ask).toHaveTextContent("Recipient: sam.old@example.com.");
  await press("button", "Send again");
  expect(await screen.findByText("No messages were sent again: The database did not answer.")).toBeInTheDocument();
});

it("sends every failure with one cause again, and says what came of them", async () => {
  const sent = openDashboard(HISTORY);
  await press("button", "Send again…");
  expect(await screen.findByRole("dialog", { name: "Send 52 messages again?" })).toHaveTextContent("If the cause was not fixed, they will fail again.");
  await press("button", "Send 52");
  expect(await screen.findByText("52 messages are being sent again")).toBeInTheDocument();
  expect(sent.find((s) => s.method === "POST" && s.path.endsWith("/resend"))?.body).toEqual({ reason: "no_answer" });
  await press("button", "View waiting messages");
  expect(where()).toMatch(/f\.batch=batch-\d+&f\.st=pending/);
  await press("button", "Dismiss");
  expect(screen.queryByText("52 messages are being sent again")).toBeNull();
});

it.each([
  [{ total: 3, sending: 0, waiting: 2, retrying: 2, sent: 1, failed: 0 }, "2 messages are waiting for the next attempt"],
  [{ total: 3, sending: 0, waiting: 0, retrying: 0, sent: 3, failed: 0 }, "3 messages were sent again"],
  [{ total: 3, sending: 0, waiting: 0, retrying: 0, sent: 0, failed: 3 }, "3 messages failed again"],
])("says what came of messages sent again: %o", async (state, says) => {
  const again = http.post(`${ADMIN}/notifications/resend`, () => HttpResponse.json({ action: "resend", requested: 3, applied: ["1", "2", "3"], skipped: [{ id: "4", reason: "The message did not fail." }], batch: "b1" }));
  openDashboard(`${HISTORY}?f.why=address`, again, answers("/notification-batches/b1", { batch: "b1", resent_at: new Date().toISOString(), ...state }));
  fireEvent.keyDown(await screen.findByRole("button", { name: /^Actions for marcus/ }), { key: "Enter" });
  await press("menuitem", "Send again…");
  await press("button", "Send again");
  expect(await screen.findByText(says)).toBeInTheDocument();
  expect(useToastState.getState().shown?.text).toContain("The message did not fail.");
});

it("says that it is not known what came of them", async () => {
  const again = http.post(`${ADMIN}/notifications/resend`, () => HttpResponse.json({ action: "resend", requested: 1, applied: ["1"], skipped: [], batch: "b2" }));
  openDashboard(`${HISTORY}?f.why=address`, again, answers("/notification-batches/b2", { detail: "gone" }, 404));
  fireEvent.keyDown(await screen.findByRole("button", { name: /^Actions for marcus/ }), { key: "Enter" });
  await press("menuitem", "Send again…");
  await press("button", "Send again");
  expect(await screen.findByText("The status of these messages is unknown")).toBeInTheDocument();
});
