import { describe, it, expect, vi, afterEach } from "vitest";
import { render, screen, cleanup, fireEvent, within } from "@testing-library/react";

vi.mock("@/api/portal/hooks/channels", () => ({
  useRunPosts: vi.fn(),
}));

import { useRunPosts } from "@/api/portal/hooks/channels";
import { optedOutText, ScriptRunPosts } from "./ScriptRunPosts";

afterEach(cleanup);

const navigate = vi.fn();

function posts(list: unknown[] | undefined) {
  vi.mocked(useRunPosts).mockReturnValue({ data: list ? { posts: list } : undefined } as unknown as ReturnType<
    typeof useRunPosts
  >);
}

describe("ScriptRunPosts", () => {
  it("lists each post with what became of it", () => {
    posts([
      { channel: "ops-alerts", title: "Feed stale", queued_at: "2026-07-29T15:10:00Z", status: "sent", deliveries: 1, sent: 1, failed: 0 },
      { channel: "ops-email", title: "Weekly", queued_at: "2026-07-29T15:10:01Z", status: "queued", deliveries: 3, sent: 2, failed: 0 },
      { channel: "hook", title: "Event", queued_at: "2026-07-29T15:10:02Z", status: "failed", deliveries: 1, sent: 0, failed: 1, last_error: "upstream answered HTTP 410 Gone" },
    ]);
    render(<ScriptRunPosts scriptId="s1" runId="r1" onNavigate={navigate} />);
    expect(screen.getByText("Posted to ops-alerts")).toBeInTheDocument();
    expect(screen.getByText("2 of 3 delivered")).toBeInTheDocument();
    expect(screen.getByText("failed")).toBeInTheDocument();
    expect(screen.getByText(/HTTP 410 Gone/)).toBeInTheDocument();
    expect(vi.mocked(useRunPosts)).toHaveBeenCalledWith("s1", "r1");
  });

  it("lists who a message reached, how, and who it did not (#3044)", () => {
    posts([
      {
        channel: "", title: "Weekly store report", queued_at: "2026-12-13T06:00:00Z", status: "failed", deliveries: 4, sent: 1, failed: 1,
        asset_id: "a1", asset_version: 12,
        recipients: [
          { person: "dana@example.com", email: "sent", access: "held" },
          { person: "priya@example.com", email: "daily", access: "given" },
          { person: "sam@example.com", email: "off", access: "held" },
          { person: "kim@example.com", email: "failed", error: "mailbox full", access: "held" },
          { person: "lou@example.com", email: "queued", access: "held" },
        ],
        not_sent: [{ person: "lee@example.com", reason: "they cannot open the asset" }],
      },
      { channel: "", title: "Hello", queued_at: "2026-12-13T06:00:01Z", status: "sent", deliveries: 1, sent: 1, failed: 0,
        recipients: [{ person: "dana@example.com", email: "sent" }] },
      { channel: "ops", title: "Feed", queued_at: "2026-12-13T06:00:02Z", status: "sent", deliveries: 1, sent: 1, failed: 0 },
    ]);
    render(<ScriptRunPosts scriptId="s1" runId="r1" onNavigate={navigate} />);
    const [report, hello] = screen.getAllByTestId("run-message");
    const rows = within(report!).getAllByRole("row").slice(1).map((r) => r.textContent);
    expect(rows).toEqual([
      "dana@example.comIn InboxEmailedAlready had access",
      "priya@example.comIn InboxIn daily digestGiven access to view",
      "sam@example.comIn InboxEmail offAlready had access",
      "kim@example.comIn InboxEmail failedmailbox fullAlready had access",
      "lou@example.comIn InboxEmail queuedAlready had access",
    ]);
    expect(within(report!).getByText("Sent to 5 people")).toBeInTheDocument();
    expect(within(report!).getByText("published, version 12")).toBeInTheDocument();
    expect(within(report!).getByTestId("run-message-not-sent").textContent).toBe(
      "Not sent to lee@example.com: they cannot open the asset.",
    );
    fireEvent.click(within(report!).getByRole("button", { name: "Weekly store report" }));
    expect(navigate).toHaveBeenCalledWith("/assets/a1");
    expect(within(hello!).getByText("Sent to 1 person")).toBeInTheDocument();
    expect(within(hello!).queryByText("Access")).not.toBeInTheDocument();
    expect(screen.getByText("Posted to ops")).toBeInTheDocument();
  });

  it("says how many of an email list opted out of a post (#2743)", () => {
    posts([
      { channel: "sales", title: "Weekly", queued_at: "2026-07-29T15:10:00Z", status: "sent", deliveries: 2, sent: 2, failed: 0, opted_out: 1 },
      { channel: "feed", title: "Weekly", queued_at: "2026-07-29T15:10:01Z", status: "sent", deliveries: 2, sent: 2, failed: 0 },
    ]);
    render(<ScriptRunPosts scriptId="s1" runId="r1" onNavigate={navigate} />);
    const lines = screen.getAllByTestId("run-post-opted-out");
    expect(lines).toHaveLength(1);
    expect(lines[0]!.textContent).toBe("1 of 3 recipients opted out of email");
    expect(optedOutText(1, 0)).toBe("1 of 1 recipient opted out of email");
  });

  it("says where replies to an email post go, and why a script's reply_to was not used (#2903)", () => {
    posts([
      { channel: "forms", title: "Pricing", queued_at: "2026-07-29T15:10:00Z", status: "sent", deliveries: 1, sent: 1, failed: 0,
        reply_to: "dana.reyes@example.org", reply_to_from: "sender" },
      { channel: "forms", title: "Hello", queued_at: "2026-07-29T15:10:01Z", status: "sent", deliveries: 1, sent: 1, failed: 0,
        reply_to: "web-team@example.com", reply_to_from: "channel", reply_to_refused: "held a line break" },
      { channel: "plain", title: "Hi", queued_at: "2026-07-29T15:10:02Z", status: "sent", deliveries: 1, sent: 1, failed: 0,
        reply_to_refused: "held more than one address" },
      { channel: "ops", title: "Feed", queued_at: "2026-07-29T15:10:03Z", status: "sent", deliveries: 1, sent: 1, failed: 0 },
    ]);
    render(<ScriptRunPosts scriptId="s1" runId="r1" onNavigate={navigate} />);
    expect(screen.getByTestId("run-post-reply-to").textContent).toBe("Reply-To dana.reyes@example.org, from the script");
    const refused = screen.getAllByTestId("run-post-reply-to-refused");
    expect(refused.map((r) => r.textContent)).toEqual([
      "The script's reply_to held a line break, so it was not used. Sent with the channel's Reply-To, web-team@example.com.",
      "The script's reply_to held more than one address, so it was not used. Replies go to the platform's sender address.",
    ]);
  });

  it("shows nothing for a run that posted nothing", () => {
    posts([]);
    render(<ScriptRunPosts scriptId="s1" runId="r1" onNavigate={navigate} />);
    expect(screen.queryByTestId("run-posts")).toBeNull();
    cleanup();
    posts(undefined);
    render(<ScriptRunPosts scriptId="s1" runId="r1" onNavigate={navigate} />);
    expect(screen.queryByTestId("run-posts")).toBeNull();
  });
});
