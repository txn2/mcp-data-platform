import { describe, it, expect, vi, beforeEach } from "vitest";
import { fireEvent, render, screen, within } from "@testing-library/react";
import type { PlatformFeedbackDetail, PlatformFeedbackList, PlatformFeedbackPrompts } from "@/api/admin/hooks";

const setStatus = vi.fn();
const resend = vi.fn();
let list: PlatformFeedbackList;
let detail: PlatformFeedbackDetail;
let prompts: { data?: PlatformFeedbackPrompts; isLoading: boolean; isError: boolean };
let statusError: Error | null = null;
let enabled = true;
let lastFilter: unknown;
let lastDays: number | undefined;
const at = new Date().toISOString();

const post: PlatformFeedbackDetail = {
  id: "pfb_1", kind: "blocked", trying_to: "List the assets shared with me", blocked_by: "manage_asset has no filter for shared items",
  tool: "manage_asset", suggestion: "A shared_with_me filter", status: "open", report_count: 7, personas: 2, sessions: 3,
  created_at: at, last_reported_at: at,
  reports: [{ persona: "analyst", calls: ["mcp:call:9f3c21"], reported_at: at }],
  deliveries: [
    { channel: "ops-webhook", status: "sent", attempts: 1, sent_at: at },
    { channel: "platform-team", status: "failed", attempts: 3, last_error: "404 channel_not_found" },
  ],
};

const improvement: PlatformFeedbackDetail = {
  id: "pfb_2", kind: "improvement", trying_to: "", blocked_by: "", tool: "trino_query", suggestion: "",
  observed: "Called trino_query 12 times to page through one table", proposal: "An offset or cursor on trino_query",
  benefit: "One call in place of twelve", benefit_kind: "fewer_calls",
  status: "open", report_count: 9, personas: 4, sessions: 7, created_at: at, last_reported_at: at,
  reports: [{ persona: "finance", calls: [], reported_at: at }], deliveries: [],
};

const shipped: PlatformFeedbackDetail = {
  ...improvement, id: "pfb_3", observed: "Fetched eight assets to add the same tag to each",
  proposal: "A tag action on many assets", benefit: "One call for eight", status: "done",
  status_release: "v1.172.0", report_count: 3, personas: 3, sessions: 3,
};

vi.mock("@/api/admin/hooks", async (orig) => {
  const real = await orig<typeof import("@/api/admin/hooks")>();
  return {
    PLATFORM_FEEDBACK_STATUSES: real.PLATFORM_FEEDBACK_STATUSES,
    PLATFORM_FEEDBACK_PROMPT_PERIODS: real.PLATFORM_FEEDBACK_PROMPT_PERIODS,
    usePlatformFeedbackList: (f: unknown) => {
      lastFilter = f;
      return { data: list, isLoading: false, isError: false };
    },
    usePlatformFeedbackSettings: () => ({ data: { enabled, channels: [], personas: [], session_limit: 5, persona_daily_limit: 50 } }),
    usePlatformFeedbackPost: () => ({ data: detail, isLoading: false, error: null }),
    usePlatformFeedbackPrompts: (days: number) => {
      lastDays = days;
      return prompts;
    },
    useSetPlatformFeedbackStatus: () => ({ mutate: setStatus, isPending: false, error: statusError }),
    useResendPlatformFeedback: () => ({ mutate: resend, isPending: false, isSuccess: false, error: null }),
  };
});

import { PlatformFeedbackPage } from "./PlatformFeedbackPage";
import { PlatformFeedbackDetailPage } from "./PlatformFeedbackDetailPage";
import { AdminPlatformFeedbackRoutes } from "./AdminPlatformFeedbackRoutes";
import { statusProblem } from "./PlatformFeedbackStatusDialog";
import { benefitLabel, closedLabel, plural, postHeading, postTitle, postsPerPrompt } from "./platformFeedbackFormat";

const stats = { open: 6, improvements_open: 4, reports_this_week: 19, refused_this_week: 2, delivery_failures: 1, blocked_failed: 1, improvements_failed: 0, prompts_this_week: 212 };
const zero = { open: 0, improvements_open: 0, reports_this_week: 0, refused_this_week: 0, delivery_failures: 0, blocked_failed: 0, improvements_failed: 0, prompts_this_week: 0 };
const facets = { open: 6, planned: 2, done: 30, declined: 4, tools: ["manage_asset", "notify"] };
const noFacets = { open: 0, planned: 0, done: 0, declined: 0, tools: [] };

// choose picks an option of one of the page's filters.
function choose(label: string, option: string) {
  fireEvent.click(screen.getByRole("combobox", { name: label }));
  fireEvent.click(screen.getByRole("option", { name: option }));
}

function openTab(name: RegExp) {
  // Radix tabs switch on mouse down, as a pointer does.
  fireEvent.mouseDown(screen.getByRole("tab", { name }), { button: 0 });
}

describe("Platform feedback pages (#2820, #2885)", () => {
  beforeEach(() => {
    setStatus.mockReset();
    resend.mockReset();
    statusError = null;
    enabled = true;
    detail = post;
    list = { posts: [post], total: 1, stats, facets };
    prompts = {
      data: {
        days: 7,
        personas: [
          { persona: "analyst", prompts: { refusal: 48, missing: 21, gate: 6, pattern: 37 }, shown: 112, posts: 14 },
          { persona: "ingest-service", prompts: { refusal: 0, missing: 0, gate: 0, pattern: 0 }, shown: 0, posts: 0 },
        ],
      },
      isLoading: false,
      isError: false,
    };
    lastDays = undefined;
  });

  it("lists open blocked posts with their count and status, and opens one", () => {
    const onNavigate = vi.fn();
    render(<PlatformFeedbackPage onNavigate={onNavigate} />);
    expect(lastFilter).toMatchObject({ kind: "blocked", status: "open", rank: false });
    expect(screen.getByText("19 reports this week")).toBeInTheDocument();
    expect(screen.getByText("7 reports")).toBeInTheDocument();
    expect(screen.getByText("1 post")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Next page" })).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "List the assets shared with me" }));
    expect(onNavigate).toHaveBeenCalledWith("/admin/platform-feedback/pfb_1");
  });

  it("counts each kind on its tab and each status on its button", () => {
    render(<PlatformFeedbackPage onNavigate={vi.fn()} />);
    expect(screen.getByRole("tab", { name: "Blocked 6" })).toBeInTheDocument();
    expect(screen.getByRole("tab", { name: "Improvements 4" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Open 6" })).toHaveAttribute("aria-pressed", "true");
    fireEvent.click(screen.getByRole("button", { name: "Planned 2" }));
    expect(lastFilter).toMatchObject({ status: "planned" });
    fireEvent.click(screen.getByRole("button", { name: "All 42" }));
    expect(lastFilter).toMatchObject({ status: "" });
  });

  it("shows refusals and failed deliveries only when there are any", () => {
    const { unmount } = render(<PlatformFeedbackPage onNavigate={vi.fn()} />);
    expect(screen.getByText("2 refused this week")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "1 delivery failed" }));
    expect(lastFilter).toMatchObject({ kind: "blocked", deliveryFailed: true, status: "" });
    fireEvent.click(screen.getByRole("button", { name: /Delivery failed, remove/ }));
    expect(lastFilter).toMatchObject({ deliveryFailed: false });
    unmount();
    list = { ...list, stats: { ...stats, blocked_failed: 0, improvements_failed: 2, delivery_failures: 2 } };
    const other = render(<PlatformFeedbackPage onNavigate={vi.fn()} />);
    fireEvent.click(screen.getByRole("button", { name: "2 deliveries failed" }));
    expect(lastFilter).toMatchObject({ kind: "improvement", deliveryFailed: true });
    other.unmount();
    list = { ...list, stats: zero };
    render(<PlatformFeedbackPage onNavigate={vi.fn()} />);
    expect(screen.queryByText(/refused/)).toBeNull();
    expect(screen.queryByText(/deliver/)).toBeNull();
  });

  it("offers every tool the server names", async () => {
    render(<PlatformFeedbackPage onNavigate={vi.fn()} />);
    choose("Tool", "notify");
    expect(lastFilter).toMatchObject({ tool: "notify" });
    fireEvent.click(screen.getByRole("combobox", { name: "Tool" }));
    expect(screen.getAllByRole("option").map((o) => o.textContent)).toEqual(["All tools", "manage_asset", "notify"]);
  });

  it("pages when there is more than one page, and leaves a page that emptied", () => {
    list = { ...list, total: 51 };
    const { rerender } = render(<PlatformFeedbackPage onNavigate={vi.fn()} />);
    fireEvent.click(screen.getByRole("button", { name: "Next page" }));
    expect(lastFilter).toMatchObject({ offset: 50 });
    list = { ...list, posts: [], total: 0 };
    rerender(<PlatformFeedbackPage onNavigate={vi.fn()} />);
    expect(lastFilter).toMatchObject({ offset: 0 });
  });

  it("changes a status from the list, asking for a release or a reason", () => {
    render(<PlatformFeedbackPage onNavigate={vi.fn()} />);
    const pick = (name: RegExp) => {
      fireEvent.keyDown(screen.getByRole("button", { name: /Change status/ }), { key: "Enter" });
      fireEvent.click(screen.getByRole("menuitem", { name }));
    };
    pick(/^Open/);
    expect(setStatus).not.toHaveBeenCalled();
    pick(/Planned/);
    expect(setStatus).toHaveBeenCalledWith({ status: "planned" });
    pick(/Shipped/);
    const dialog = screen.getByRole("dialog");
    expect(within(dialog).getByRole("radio", { name: /Shipped/ })).toBeChecked();
    fireEvent.change(within(dialog).getByLabelText("Release"), { target: { value: "v1.176.0" } });
    fireEvent.click(within(dialog).getByRole("button", { name: "Save status" }));
    expect(setStatus).toHaveBeenLastCalledWith({ status: "done", release: "v1.176.0" }, expect.anything());
  });

  it("shows a status the server refused on its row", () => {
    statusError = new Error("the change could not be made");
    render(<PlatformFeedbackPage onNavigate={vi.fn()} />);
    expect(screen.getByRole("alert")).toHaveTextContent("the change could not be made");
  });

  it("lists improvements ranked by demand, with their benefit, personas and sessions", () => {
    list = { posts: [improvement, shipped, { ...improvement, id: "pfb_4", benefit_kind: "", personas: 1, sessions: 1 }], total: 3, stats, facets };
    const onNavigate = vi.fn();
    render(<PlatformFeedbackPage onNavigate={onNavigate} />);
    openTab(/^Improvements/);
    expect(lastFilter).toMatchObject({ kind: "improvement", status: "open", rank: true });
    const row = within(screen.getByTestId("post-pfb_2"));
    expect(row.getByText("An offset or cursor on trino_query")).toBeInTheDocument();
    expect(row.getByText("Benefit: fewer calls · 4 personas, 7 sessions")).toBeInTheDocument();
    expect(within(screen.getByTestId("post-pfb_4")).getByText("1 persona, 1 session")).toBeInTheDocument();
    expect(screen.getByText("Shipped in v1.172.0")).toBeInTheDocument();
    fireEvent.click(row.getByRole("button", { name: improvement.observed }));
    expect(onNavigate).toHaveBeenCalledWith("/admin/platform-feedback/pfb_2");
    choose("Order", "Last reported");
    expect(lastFilter).toMatchObject({ kind: "improvement", rank: false });
  });

  it("says nothing is open and offers what is shipped", () => {
    list = { posts: [], total: 0, stats: zero, facets: { ...noFacets, done: 6, declined: 1 } };
    render(<PlatformFeedbackPage onNavigate={vi.fn()} />);
    expect(screen.getByText("Nothing is open.")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Show all 7" })).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Show 6 shipped" }));
    expect(lastFilter).toMatchObject({ status: "done" });
  });

  it("says when no post matches, and clears the filters", () => {
    list = { posts: [], total: 0, stats, facets };
    render(<PlatformFeedbackPage onNavigate={vi.fn()} />);
    fireEvent.change(screen.getByLabelText("Search posts"), { target: { value: "workbook" } });
    expect(screen.getByText("No open post matches.")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Clear filters" }));
    expect(lastFilter).toMatchObject({ q: "", status: "open" });
  });

  it("says when nothing was posted yet, or the feature is off", () => {
    list = { posts: [], total: 0, stats: zero, facets: noFacets };
    const { unmount } = render(<PlatformFeedbackPage onNavigate={vi.fn()} />);
    expect(screen.getByText("No agent has reported anything yet.")).toBeInTheDocument();
    openTab(/^Improvements/);
    expect(screen.getByText(/No agent has proposed an improvement yet/)).toBeInTheDocument();
    unmount();
    enabled = false;
    const onNavigate = vi.fn();
    render(<PlatformFeedbackPage onNavigate={onNavigate} />);
    expect(screen.getByText(/Platform feedback is off: agents are not told about it/)).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Turn it on in Settings" }));
    expect(onNavigate).toHaveBeenCalledWith("/admin/settings/platform-feedback");
  });

  it("shows prompts and posts per persona for the period chosen", () => {
    render(<PlatformFeedbackPage onNavigate={vi.fn()} />);
    openTab(/Prompts and posts/);
    expect(lastDays).toBe(7);
    expect(screen.queryByLabelText("Search posts")).toBeNull();
    const table = screen.getByRole("table");
    const analyst = within(table).getByText("analyst").closest("tr")!;
    expect(within(analyst).getByText("48")).toBeInTheDocument();
    expect(within(analyst).getByText("112")).toBeInTheDocument();
    expect(within(analyst).getByText("13%")).toBeInTheDocument();
    const ingest = within(table).getByText("ingest-service").closest("tr")!;
    expect(within(ingest).getByText("-")).toBeInTheDocument();
    expect(screen.getByText(/112 prompts · 14 posts · 13%/)).toBeInTheDocument();
    choose("Period", "Last 30 days");
    expect(lastDays).toBe(30);
  });

  it("opens Prompts and posts from its figure", () => {
    render(<PlatformFeedbackPage onNavigate={vi.fn()} />);
    fireEvent.click(screen.getByRole("button", { name: "212 prompts this week" }));
    expect(screen.getByLabelText("Period")).toBeInTheDocument();
  });

  it("says when no prompts were shown, when the feature is off, and when counting failed", () => {
    prompts = { data: { days: 7, personas: [] }, isLoading: false, isError: false };
    const onNavigate = vi.fn();
    const { unmount } = render(<PlatformFeedbackPage onNavigate={onNavigate} />);
    openTab(/Prompts and posts/);
    expect(screen.getByText("No prompts were shown in the last 7 days.")).toBeInTheDocument();
    unmount();

    enabled = false;
    const off = render(<PlatformFeedbackPage onNavigate={onNavigate} />);
    openTab(/Prompts and posts/);
    fireEvent.click(screen.getByRole("button", { name: "Turn it on in Settings" }));
    expect(onNavigate).toHaveBeenCalledWith("/admin/settings/platform-feedback");
    off.unmount();

    prompts = { isLoading: false, isError: true };
    render(<PlatformFeedbackPage onNavigate={onNavigate} />);
    openTab(/Prompts and posts/);
    expect(screen.getByText("Prompts could not be counted.")).toBeInTheDocument();
  });

  it("shows a post's reports and deliveries and sends a failed delivery again", () => {
    render(<PlatformFeedbackDetailPage id="pfb_1" onBack={vi.fn()} />);
    expect(screen.getByText("mcp:call:9f3c21")).toBeInTheDocument();
    expect(screen.getByText(/404 channel_not_found/)).toBeInTheDocument();
    expect(screen.getByText(/from 2 personas in 3 sessions/)).toBeInTheDocument();
    expect(screen.getAllByRole("button", { name: "Send again" })).toHaveLength(1);
    fireEvent.click(screen.getByRole("button", { name: "Send again" }));
    expect(resend).toHaveBeenCalledWith("platform-team");
  });

  it("shows an improvement's observation, proposal and benefit", () => {
    detail = improvement;
    render(<PlatformFeedbackDetailPage id="pfb_2" onBack={vi.fn()} />);
    expect(screen.getByRole("heading", { name: "Improvement to trino_query" })).toBeInTheDocument();
    expect(screen.getAllByText(improvement.observed!)).toHaveLength(1);
    expect(screen.getByText("Proposal")).toBeInTheDocument();
    expect(screen.getByText("An offset or cursor on trino_query")).toBeInTheDocument();
    expect(screen.getByText("fewer calls")).toBeInTheDocument();
    expect(screen.getByText("One call in place of twelve")).toBeInTheDocument();
  });

  it("shows what closed a post", () => {
    detail = shipped;
    const { unmount } = render(<PlatformFeedbackDetailPage id="pfb_3" onBack={vi.fn()} />);
    expect(screen.getByText("Shipped in v1.172.0", { selector: "[data-slot=badge]" })).toBeInTheDocument();
    expect(screen.getByText(/told which release has it/)).toBeInTheDocument();
    unmount();
    detail = { ...post, status: "declined", status_reason: "Results past 100,000 rows belong in trino_export." };
    render(<PlatformFeedbackDetailPage id="pfb_1" onBack={vi.fn()} />);
    expect(screen.getByText(/Results past 100,000 rows belong in trino_export/)).toBeInTheDocument();
  });

  it("asks for the release before marking a post shipped", () => {
    render(<PlatformFeedbackDetailPage id="pfb_1" onBack={vi.fn()} />);
    fireEvent.click(screen.getByRole("button", { name: "Change status" }));
    const dialog = screen.getByRole("dialog");
    const save = within(dialog).getByRole("button", { name: "Save status" });
    expect(save).toBeDisabled();
    fireEvent.click(within(dialog).getByRole("radio", { name: /Shipped/ }));
    fireEvent.click(save);
    expect(within(dialog).getByText("Shipped needs the release it went out in.")).toBeInTheDocument();
    expect(setStatus).not.toHaveBeenCalled();
    fireEvent.change(within(dialog).getByLabelText("Release"), { target: { value: " v1.172.0 " } });
    fireEvent.click(save);
    expect(setStatus).toHaveBeenCalledWith({ status: "done", release: "v1.172.0" }, expect.anything());
  });

  it("asks for a reason before declining a post, and sends a plain status alone", () => {
    render(<PlatformFeedbackDetailPage id="pfb_1" onBack={vi.fn()} />);
    fireEvent.click(screen.getByRole("button", { name: "Change status" }));
    const dialog = screen.getByRole("dialog");
    fireEvent.click(within(dialog).getByRole("radio", { name: /Declined/ }));
    fireEvent.click(within(dialog).getByRole("button", { name: "Save status" }));
    expect(within(dialog).getByText("Declined needs a reason.")).toBeInTheDocument();
    fireEvent.change(within(dialog).getByLabelText("Reason"), { target: { value: "Covered by trino_export." } });
    fireEvent.click(within(dialog).getByRole("button", { name: "Save status" }));
    expect(setStatus).toHaveBeenLastCalledWith({ status: "declined", reason: "Covered by trino_export." }, expect.anything());
    fireEvent.click(within(dialog).getByRole("radio", { name: /Planned/ }));
    fireEvent.click(within(dialog).getByRole("button", { name: "Save status" }));
    expect(setStatus).toHaveBeenLastCalledWith({ status: "planned" }, expect.anything());
  });

  it("closes the dialog once saved, and shows the server's refusal", () => {
    setStatus.mockImplementation((_c, opts: { onSuccess: () => void }) => opts.onSuccess());
    const { unmount } = render(<PlatformFeedbackDetailPage id="pfb_1" onBack={vi.fn()} />);
    fireEvent.click(screen.getByRole("button", { name: "Change status" }));
    fireEvent.click(within(screen.getByRole("dialog")).getByRole("radio", { name: /Planned/ }));
    fireEvent.click(within(screen.getByRole("dialog")).getByRole("button", { name: "Save status" }));
    expect(screen.queryByRole("dialog")).toBeNull();
    unmount();

    statusError = new Error("release: required when a post is marked shipped");
    render(<PlatformFeedbackDetailPage id="pfb_1" onBack={vi.fn()} />);
    fireEvent.click(screen.getByRole("button", { name: "Change status" }));
    expect(within(screen.getByRole("dialog")).getByText(statusError.message)).toBeInTheDocument();
    fireEvent.click(within(screen.getByRole("dialog")).getByRole("button", { name: "Cancel" }));
    expect(screen.queryByRole("dialog")).toBeNull();
  });

  it("routes the list and one post", () => {
    const { rerender } = render(<AdminPlatformFeedbackRoutes route="/admin/platform-feedback" onNavigate={vi.fn()} onBack={vi.fn()} />);
    expect(screen.getByLabelText("Search posts")).toBeInTheDocument();
    rerender(<AdminPlatformFeedbackRoutes route="/admin/platform-feedback/pfb_1" onNavigate={vi.fn()} onBack={vi.fn()} />);
    expect(screen.getByText("Deliveries")).toBeInTheDocument();
    rerender(<AdminPlatformFeedbackRoutes route="/admin/platform-feedback/a/b" onNavigate={vi.fn()} onBack={vi.fn()} />);
    expect(screen.queryByText("Deliveries")).toBeNull();
  });
});

describe("platform feedback wording (#2885)", () => {
  it("checks a status change as the server does", () => {
    expect(statusProblem("open", "", "")).toBe("");
    expect(statusProblem("done", "  ", "")).toMatch(/needs the release/);
    expect(statusProblem("done", "v".repeat(101), "")).toMatch(/at most 100/);
    expect(statusProblem("done", "v1.172.0", "")).toBe("");
    expect(statusProblem("declined", "", "")).toMatch(/needs a reason/);
    expect(statusProblem("declined", "", "r".repeat(1001))).toMatch(/at most 1000/);
    expect(statusProblem("declined", "", "covered")).toBe("");
  });

  it("reads kinds, benefits and closed statuses", () => {
    expect(benefitLabel("fewer_tokens")).toBe("fewer tokens");
    expect(benefitLabel("")).toBe("");
    expect(benefitLabel("other")).toBe("other");
    expect(closedLabel({ status: "done", status_release: "v1.2.0" })).toBe("Shipped in v1.2.0");
    expect(closedLabel({ status: "done" })).toBe("Shipped");
    expect(closedLabel({ status: "declined" })).toBe("Declined");
    expect(postTitle({ kind: "improvement", observed: "Saw it", trying_to: "" })).toBe("Saw it");
    expect(postTitle({ kind: "blocked", trying_to: "Do it" })).toBe("Do it");
    expect(postHeading({ kind: "improvement", tool: "" })).toBe("Improvement");
    expect(postHeading({ kind: "blocked", tool: "fetch" })).toBe("Blocked on fetch");
    expect(postHeading({ kind: "blocked", tool: "" })).toBe("Blocked");
    expect(plural(1, "post")).toBe("1 post");
    expect(postsPerPrompt(14, 112)).toBe("13%");
    expect(postsPerPrompt(0, 0)).toBe("");
  });
});
