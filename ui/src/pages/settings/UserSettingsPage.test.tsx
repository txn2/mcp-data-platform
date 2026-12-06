import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { render, screen, fireEvent, cleanup, within } from "@testing-library/react";
import { UserSettingsPage } from "./UserSettingsPage";
import { EMAIL_CATEGORIES, type NotificationPrefs } from "@/api/portal/hooks/notifications";

// Mock the portal hooks the page consumes. The controls are real, so the
// assertions exercise the rendered Settings > Notifications card (#2906).
vi.mock("@/api/portal/hooks", async (orig) => ({
  ...(await orig<typeof import("@/api/portal/hooks")>()),
  useNotificationPrefs: vi.fn(),
  useSetNotificationPrefs: vi.fn(),
  // The page also lists the person's own API keys; MyAPIKeys has its own tests.
  useMyAPIKeys: () => ({ data: undefined, isLoading: false, error: null, refetch: vi.fn() }),
  useCreateMyAPIKey: () => ({ mutate: vi.fn(), isPending: false }),
  useRevokeMyAPIKey: () => ({ mutate: vi.fn(), isPending: false }),
}));

// The page also lists the person's own addresses (#2883); YourAddressesCard
// has its own tests, so here the account is unread and the card renders nothing.
vi.mock("@/api/admin/hooks", () => ({
  useAccount: () => ({ data: undefined }),
  useChooseNotifyTo: () => ({ mutate: vi.fn(), isPending: false, error: null }),
}));

// The no-mail-server notice offers administrators the way to set one up.
vi.mock("@/stores/auth", () => ({
  useAuthStore: (selector: (s: { isAdmin: () => boolean }) => unknown) => selector({ isAdmin: () => admin }),
}));

let admin = false;

import { useNotificationPrefs, useSetNotificationPrefs } from "@/api/portal/hooks";

const mockUsePrefs = vi.mocked(useNotificationPrefs);
const mockUseSetPrefs = vi.mocked(useSetNotificationPrefs);

function makePrefs(overrides: Partial<NotificationPrefs> = {}): NotificationPrefs {
  return {
    categories: Object.fromEntries(EMAIL_CATEGORIES.map((c) => [c, "immediate"])) as NotificationPrefs["categories"],
    delivery_available: true,
    inbox_retention_days: 90,
    ...overrides,
  };
}

function show(prefs: NotificationPrefs | undefined, state: { isLoading?: boolean; error?: unknown } = {}) {
  mockUsePrefs.mockReturnValue({
    data: prefs,
    isLoading: state.isLoading ?? false,
    error: state.error ?? null,
    refetch,
  } as unknown as ReturnType<typeof useNotificationPrefs>);
}

const saveMutate = vi.fn();
const refetch = vi.fn();

beforeEach(() => {
  vi.clearAllMocks();
  admin = false;
  show(makePrefs());
  mockUseSetPrefs.mockReturnValue({ mutate: saveMutate, isPending: false } as unknown as ReturnType<
    typeof useSetNotificationPrefs
  >);
});

afterEach(cleanup);

describe("Settings > Notifications (#2906)", () => {
  it("shows a loading line while preferences load", () => {
    show(undefined, { isLoading: true });
    render(<UserSettingsPage />);
    expect(screen.getByText("Loading...")).toBeInTheDocument();
    expect(screen.queryByRole("radiogroup")).not.toBeInTheDocument();
  });

  it("says everything reaches the Inbox and for how long", () => {
    render(<UserSettingsPage />);
    expect(screen.getByText(/Everything you are told stays in your Inbox for 90 days/)).toBeInTheDocument();
  });

  it("lists every kind with its own choice, and Account always emailed", () => {
    render(<UserSettingsPage />);
    for (const label of [
      "Shares",
      "Feedback",
      "Mentions",
      "Approvals",
      "Alerts",
      "Automations",
      "Connections",
      "Knowledge review",
      "Verification",
      "Channels",
    ]) {
      const group = screen.getByRole("radiogroup", { name: label });
      expect(within(group).getByRole("radio", { name: "Immediately" })).toHaveAttribute("aria-checked", "true");
    }
    expect(screen.getByText("Account")).toBeInTheDocument();
    expect(screen.queryByRole("radiogroup", { name: "Account" })).not.toBeInTheDocument();
  });

  it("marks Every kind only when every kind agrees", () => {
    show(makePrefs({ categories: { ...makePrefs().categories, mention: "off" } }));
    render(<UserSettingsPage />);
    const every = screen.getByRole("radiogroup", { name: "Every kind" });
    for (const r of within(every).getAllByRole("radio")) expect(r).toHaveAttribute("aria-checked", "false");
  });

  it("saves one kind's change alone and shows Saved", () => {
    saveMutate.mockImplementation((_input, opts) => opts?.onSuccess?.());
    render(<UserSettingsPage />);
    fireEvent.click(within(screen.getByRole("radiogroup", { name: "Mentions" })).getByRole("radio", { name: "Daily digest" }));
    expect(saveMutate).toHaveBeenCalledWith({ categories: { mention: "daily" } }, expect.anything());
    expect(screen.getByText("Saved")).toBeInTheDocument();
  });

  it("sets every kind at once", () => {
    render(<UserSettingsPage />);
    fireEvent.click(within(screen.getByRole("radiogroup", { name: "Every kind" })).getByRole("radio", { name: "Off" }));
    const sent = saveMutate.mock.calls[0]?.[0] as { categories: Record<string, string> };
    expect(Object.keys(sent.categories).sort()).toEqual([...EMAIL_CATEGORIES].sort());
    expect(new Set(Object.values(sent.categories))).toEqual(new Set(["off"]));
  });

  it("names the change that was not saved and what it is back to", () => {
    saveMutate.mockImplementation((_input, opts) => opts?.onError?.(new Error("store unavailable")));
    render(<UserSettingsPage />);
    fireEvent.click(within(screen.getByRole("radiogroup", { name: "Shares" })).getByRole("radio", { name: "Off" }));
    expect(screen.getByText("Your change to Shares was not saved. It is back to Immediately. Try again.")).toBeInTheDocument();
    expect(screen.queryByText("Saved")).not.toBeInTheDocument();
  });

  it("reports a load failure with a retry", () => {
    show(undefined, { error: new Error("boom") });
    render(<UserSettingsPage />);
    expect(screen.getByText("Notification settings could not be loaded.")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: /Retry|Try again/ }));
    expect(refetch).toHaveBeenCalled();
  });
});

// With no mail server the choices stay visible, greyed, and nothing is stored
// (#1099): they would describe an intent the platform cannot act on.
describe("Settings > Notifications: no mail server", () => {
  function renderUnavailable(onNavigate?: (path: string) => void) {
    show(makePrefs({ delivery_available: false }));
    render(<UserSettingsPage onNavigate={onNavigate} />);
  }

  it("greys every choice and says everything still reaches the Inbox", () => {
    renderUnavailable();
    for (const r of screen.getAllByRole("radio")) expect(r).toBeDisabled();
    expect(screen.getByTestId("no-delivery-notice")).toBeInTheDocument();
    expect(screen.getByText(/Everything still reaches your Inbox/)).toBeInTheDocument();
    expect(screen.getByTestId("notification-categories")).toHaveAttribute("aria-disabled", "true");
  });

  it("leaves the choices live when a mail server is set up", () => {
    render(<UserSettingsPage />);
    for (const r of screen.getAllByRole("radio")) expect(r).toBeEnabled();
    expect(screen.queryByTestId("no-delivery-notice")).not.toBeInTheDocument();
  });

  it("gives an administrator the way to set up email", () => {
    admin = true;
    const onNavigate = vi.fn();
    renderUnavailable(onNavigate);
    fireEvent.click(screen.getByRole("button", { name: /Set up email/ }));
    expect(onNavigate).toHaveBeenCalledWith("/admin/settings/email");
  });

  it("offers someone else no setup link", () => {
    renderUnavailable();
    expect(screen.queryByRole("button", { name: /Set up email/ })).not.toBeInTheDocument();
  });
});
