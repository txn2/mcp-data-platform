import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, expect, it } from "vitest";

import { hushToast, useToastState } from "@/lib/toast";
import { changeInsight, mockInsight } from "@/mocks/data/insights";
import { insightHandlers } from "@/mocks/handlers/insights";
import { signIn } from "@/test/applicationHarness";
import { openKnowledge } from "@/test/knowledge";

// Somebody corrects an insight while it is being read. Nothing may be decided
// about the new text before it was on the screen.

let undo: (() => void)[] = [];

beforeEach(() => signIn("sarah.chen@example.com", true));
afterEach(() => {
  cleanup();
  hushToast();
  undo.reverse().forEach((back) => back());
  undo = [];
});

const NEW = "Store 17 is closed on Mondays, and since May on Sundays too.";
const correct = (id: string, text = NEW) => { undo.push(changeInsight(id, { text })); };
const open = (address: string) => openKnowledge(`/knowledge/insights${address}`, ...insightHandlers);
const button = (name: string | RegExp) => screen.findByRole("button", { name });
const decisions = (sent: ReturnType<typeof open>) => sent.filter((s) => s.path.endsWith("/decision"));
const said = () => useToastState.getState().shown?.text;
const status = (id: string) => mockInsight(id)!.status;
const keep = (id: string) => { undo.push(changeInsight(id, {})); };

it("approves the text that was read, and asks anew about a newer one", async () => {
  keep("insight-2");
  const sent = open("/insight-2?of=review");
  await screen.findByRole("heading", { level: 1, name: /^Store 17 has no sales/ });
  correct("insight-2");
  fireEvent.click(await button("Approve"));
  expect(await screen.findByText(/This insight was edited while you were viewing it\. The latest text is shown\./)).toBeInTheDocument();
  expect(await screen.findByRole("heading", { level: 1, name: /since May on Sundays too/ })).toBeInTheDocument();
  expect(status("insight-2")).toBe("waiting");
  // Nothing was sent by itself, and it is not the same decision again.
  expect(decisions(sent)).toHaveLength(1);
  expect(screen.queryByRole("button", { name: "Try again" })).toBeNull();
  fireEvent.click(await button("Approve"));
  await waitFor(() => expect(status("insight-2")).toBe("approved"));
});

it("shows the new text in the form for a no, and keeps the reason", async () => {
  keep("insight-2");
  open("/insight-2?of=review");
  await screen.findByRole("heading", { level: 1, name: /^Store 17 has no sales/ });
  fireEvent.click(await button("Decline…"));
  const form = within(await screen.findByRole("dialog", { name: "Reason for declining" }));
  fireEvent.change(form.getByRole("textbox"), { target: { value: "It is open on Mondays since May." } });
  correct("insight-2");
  fireEvent.click(form.getByRole("button", { name: "Decline" }));
  expect(await form.findByText(/This insight was edited\. Latest text:/)).toBeInTheDocument();
  expect(form.getByText(NEW)).toBeInTheDocument();
  expect(form.getByRole("textbox")).toHaveValue("It is open on Mondays since May.");
  expect(status("insight-2")).toBe("waiting");
  fireEvent.click(form.getByRole("button", { name: "Decline" }));
  await waitFor(() => expect(status("insight-2")).toBe("declined"));
});

it("decides about many as they were when they were chosen, and shows the ones that changed", async () => {
  keep("insight-1");
  keep("insight-2");
  const read = mockInsight("insight-2")!.version;
  const sent = open("?of=review");
  const boxOf = async (name: RegExp) => (await screen.findAllByRole("checkbox", { name }))[0]!;
  fireEvent.click(await boxOf(/The column amount/));
  fireEvent.click(await boxOf(/Store 17 has no sales/));
  correct("insight-2");
  fireEvent.click(await button("Approve"));
  fireEvent.click(within(await screen.findByRole("alertdialog", { name: "Approve 2 insights?" }).catch(() => screen.findByRole("dialog", { name: "Approve 2 insights?" }))).getByRole("button", { name: "Approve" }));
  const question = within(await screen.findByRole("dialog", { name: "This insight was edited since you opened it" }).catch(() => screen.findByRole("alertdialog", { name: /This insight was edited\. Latest text:/ })));
  expect(sent.find((s) => s.path.endsWith("/bulk"))?.body).toMatchObject({ action: "approve", versions: { "insight-2": read } });
  expect(question.getByText(NEW)).toBeInTheDocument();
  expect(status("insight-1")).toBe("approved");
  expect(status("insight-2")).toBe("waiting");
  fireEvent.click(question.getByRole("button", { name: "Approve" }));
  await waitFor(() => expect(status("insight-2")).toBe("approved"));
  expect(said()).toMatch(/^1 insight approved/);
});

it("says when somebody else decided meanwhile", async () => {
  keep("insight-2");
  open("/insight-2?of=review");
  await screen.findByRole("heading", { level: 1, name: /^Store 17 has no sales/ });
  undo.push(changeInsight("insight-2", { status: "declined", decision: { by: "lisa.chang@example.com", at: new Date().toISOString(), note: "It is open." } }));
  fireEvent.click(await button("Approve"));
  await waitFor(() => expect(said()).toMatch(/Someone else already decided on “Store 17.*”\. Status: Declined/));
  expect(status("insight-2")).toBe("declined");
});

it("says when another note replaced it meanwhile, and names no decision", async () => {
  keep("insight-2");
  open("/insight-2?of=review");
  await screen.findByRole("heading", { level: 1, name: /^Store 17 has no sales/ });
  undo.push(changeInsight("insight-2", { status: "outdated", replaced_by: { reference: "mcp:insight:insight-1", kind: "insight", name: "Store 17 is closed on Sundays" } }));
  fireEvent.click(await button("Approve"));
  await waitFor(() => expect(said()).toMatch(/^“Store 17.*” was replaced before you decided: “Store 17 is closed on Sundays”$/));
});
