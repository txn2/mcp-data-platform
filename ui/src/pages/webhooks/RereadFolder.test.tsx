import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import type { WebhookReread } from "@/api/admin/types";
import { mockWebhookSources } from "@/mocks/data/webhooks";

const h = vi.hoisted(() => ({
  mutate: vi.fn(),
  error: null as Error | null,
}));

vi.mock("@/api/admin/hooks", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@/api/admin/hooks")>();
  return {
    ...actual,
    useRereadWebhookFolder: () => ({ mutate: h.mutate, isPending: false, error: h.error }),
  };
});

import { RereadAction, RereadCard, dayAllowed, dayRange } from "./RereadFolder";

// The re-read of a mailbox source's folder (#3096): the dialog of board W1
// and the states of board W2.

const mailbox = mockWebhookSources.find((s) => s.config.input === "imap")!;
const now = new Date(2026, 11, 15, 10, 0);

beforeEach(() => {
  h.mutate.mockReset();
  h.error = null;
});
afterEach(cleanup);

const reread = (patch: Partial<WebhookReread>): WebhookReread => ({
  source: mailbox.name,
  folder: "INBOX",
  since: "2026-12-01",
  started_by: "admin@example.com",
  started_at: "2026-12-15T10:42:00Z",
  state: "finished",
  updated_at: "2026-12-15T10:44:00Z",
  finished_at: "2026-12-15T10:44:00Z",
  read: 146,
  counts: { filed: 9, already_filed: 131, not_allowed: 4, unauthenticated: 2, unreadable: 0 },
  limited: false,
  ...patch,
});

describe("the Re-read folder dialog", () => {
  it("re-reads a folder the source reads from a day", () => {
    render(<RereadAction source={mailbox} now={now} />);
    fireEvent.click(screen.getByRole("button", { name: "Re-read folder" }));
    expect(screen.getByText(`Re-read a folder of ${mailbox.name}`)).toBeInTheDocument();
    expect(screen.getByText("Up to 365 days back, at most 10,000 messages a run.")).toBeInTheDocument();
    expect(screen.getByText(/A message already filed is not filed again/)).toBeInTheDocument();
    expect(screen.getByLabelText("Folder")).toHaveValue("INBOX");
    fireEvent.change(screen.getByLabelText("From"), { target: { value: "2026-12-01" } });
    fireEvent.click(screen.getByRole("button", { name: "Re-read" }));
    expect(h.mutate.mock.calls[0]![0]).toEqual({ folder: "INBOX", since: "2026-12-01" });
  });

  it("refuses a day more than 365 days back or after today", () => {
    render(<RereadAction source={mailbox} now={now} />);
    fireEvent.click(screen.getByRole("button", { name: "Re-read folder" }));
    fireEvent.change(screen.getByLabelText("From"), { target: { value: "2025-12-01" } });
    expect(screen.getByText("Choose a day within the last 365 days.")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Re-read" })).toBeDisabled();
    fireEvent.change(screen.getByLabelText("From"), { target: { value: "2026-12-16" } });
    expect(screen.getByRole("button", { name: "Re-read" })).toBeDisabled();
  });

  it("shows the server's answer when one is already running", () => {
    h.error = new Error("A re-read of INBOX is already running. Wait for it to finish.");
    render(<RereadAction source={mailbox} now={now} />);
    fireEvent.click(screen.getByRole("button", { name: "Re-read folder" }));
    expect(screen.getByText("A re-read of INBOX is already running. Wait for it to finish.")).toBeInTheDocument();
  });

  it("is not offered on a source that is not a mailbox", () => {
    const posted = mockWebhookSources.find((s) => s.config.input !== "imap")!;
    const { container } = render(<RereadAction source={posted} now={now} />);
    expect(container).toBeEmptyDOMElement();
  });

  it("bounds the day picked to the last 365 days", () => {
    expect(dayRange(now)).toEqual({ min: "2025-12-15", max: "2026-12-15" });
    expect(dayAllowed("2025-12-15", now)).toBe(true);
    expect(dayAllowed("2025-12-14", now)).toBe(false);
    expect(dayAllowed("not a day", now)).toBe(false);
  });
});

describe("the latest re-read", () => {
  it("counts a finished re-read by reason", () => {
    render(<RereadCard reread={reread({})} />);
    expect(screen.getByText(/Re-read INBOX from Dec 1, 2026/)).toBeInTheDocument();
    for (const [label, n] of [
      ["Filed", "9"],
      ["Already filed", "131"],
      ["Held back: sender not allowed", "4"],
      ["Held back: failed sender authentication", "2"],
      ["Could not be read", "0"],
      ["Read", "146"],
    ]) {
      expect(screen.getByText(label!).nextSibling).toHaveTextContent(n!);
    }
  });

  it("says why a re-read stopped and what it filed first", () => {
    render(<RereadCard reread={reread({ state: "failed", read: 37, error: "The mailbox refused the sign-in." })} />);
    expect(screen.getByText("The re-read of INBOX stopped")).toBeInTheDocument();
    expect(screen.getByText(/The mailbox refused the sign-in\. Nothing more was filed; 37 messages read/)).toBeInTheDocument();
  });

  it("says when the folder held more than one re-read reads", () => {
    render(<RereadCard reread={reread({ limited: true })} />);
    expect(screen.getByText(/held more than 10,000 messages/)).toBeInTheDocument();
  });

  it("shows nothing before a re-read is asked for", () => {
    const { container } = render(<RereadCard />);
    expect(container).toBeEmptyDOMElement();
  });

  it("shows nothing for a mailbox source that answers reread: null (#3122)", () => {
    const { container } = render(<RereadCard reread={null} />);
    expect(container).toBeEmptyDOMElement();
  });
});
