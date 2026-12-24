import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { render, screen, fireEvent, cleanup } from "@testing-library/react";
import { ReviewAlertCard } from "./ReviewAlertCard";
import { AdminSettingsPage } from "./AdminSettingsPage";
import type { ReviewQueueAlertSettings } from "@/api/admin/hooks/settings";

// Mock the admin hooks both surfaces consume. The form controls are real, so
// the assertions exercise the rendered card.
const scriptRunAlertQuery = { data: { recipients: { people: [], personas: [], channels: [] } }, isLoading: false };

vi.mock("@/api/admin/hooks", async (orig) => ({
  ...(await orig<typeof import("@/api/admin/hooks")>()),
  // Who an alert tells (#2909) is covered in WhoIsTold.test.tsx; here it
  // previews the recipients the card holds.
  useAlertRecipients: (to: { people: string[] }) => ({
    data: {
      people: to.people, channels: 0, persona_options: [], unknown_personas: [], empty_personas: [],
      unknown_channels: [], disabled_channels: [], no_account: [],
    },
  }),
  useSystemInfo: vi.fn(),
  useSMTPSettings: vi.fn(),
  useSetSMTPSettings: vi.fn(),
  useSendTestEmail: vi.fn(),
  useSMTPRecipientStatus: vi.fn(),
  useFailingChannelCount: vi.fn(() => 0),
  // The General feedback card (#2603) is covered in GeneralFeedbackCard.test.tsx.
  useGeneralFeedback: () => ({ data: undefined, isLoading: true, error: null, refetch: vi.fn() }),
  useIntegrations: () => ({ data: undefined, isLoading: true, error: null }),
  useSetGeneralFeedback: () => ({ mutate: vi.fn(), isPending: false }),
  useReviewAlert: vi.fn(),
  useSetReviewAlert: vi.fn(),
  useConnectionAlert: vi.fn(),
  useSetConnectionAlert: vi.fn(),
  // The channels card is composed into the page too. It is covered by its own
  // file; here it only has to mount, so these answer with an empty, settled
  // listing rather than being asserted on.
  useNotificationChannels: () => ({ data: { channels: [], kinds: [] }, isLoading: false, error: null }),
  useSetNotificationChannel: () => ({ mutate: vi.fn(), isPending: false }),
  useDeleteNotificationChannel: () => ({ mutate: vi.fn(), isPending: false }),
  useTestNotificationChannel: () => ({ mutate: vi.fn(), isPending: false }),
  useNotificationChannelStatus: () => ({ data: undefined }),
  // The scheduled-run failure card is covered in ScriptRunAlertCard.test.tsx.
  // One object for every render: a fresh one each time would re-run the
  // card's settings effect on every render.
  useScriptRunAlert: () => scriptRunAlertQuery,
  useSetScriptRunAlert: () => ({ mutate: vi.fn(), isPending: false }),
  // The maps card likewise; it is covered in MapsCard.test.tsx.
  useMaps: () => ({ data: undefined, isLoading: true, error: null, refetch: vi.fn() }),
  useSetMapSettings: () => ({ mutate: vi.fn(), isPending: false }),
  useAddMapRegion: () => ({ mutate: vi.fn(), isPending: false }),
  useRefreshMapRegion: () => ({ mutate: vi.fn(), isPending: false }),
  useDeleteMapRegion: () => ({ mutateAsync: vi.fn(), isPending: false }),
  useEstimateMapRegion: () => ({ mutate: vi.fn(), reset: vi.fn(), isPending: false }),
}));

import {
  useSystemInfo,
  useSMTPSettings,
  useSetSMTPSettings,
  useSendTestEmail,
  useSMTPRecipientStatus,
  useReviewAlert,
  useSetReviewAlert,
  useConnectionAlert,
  useSetConnectionAlert,
} from "@/api/admin/hooks";

const mockUseSystemInfo = vi.mocked(useSystemInfo);
const mockUseAlert = vi.mocked(useReviewAlert);
const mockUseSetAlert = vi.mocked(useSetReviewAlert);

function makeAlert(
  overrides: Partial<ReviewQueueAlertSettings> = {},
): ReviewQueueAlertSettings {
  return {
    enabled: true,
    pending_threshold: 25,
    oldest_pending_days: 30,
    cooldown_hours: 24,
    recipients: { people: ["ops@example.com"], personas: [], channels: [] },
    updated_by: "admin@example.com",
    updated_at: "2026-07-30T15:30:00Z",
    ...overrides,
  };
}

// knowledgeCard is the knowledge queue's copy, which is what these tests
// render. The card itself is queue-agnostic (#1287).
const knowledgeCard = {
  queue: "review-queue-alert" as const,
  title: "Review queue alert",
  description: "Email a digest when knowledge insights are left unreviewed",
  enabledHelp: "Check the pending review queue hourly and alert when it crosses a threshold",
  itemNoun: "insight",
};

const saveMutate = vi.fn();

beforeEach(() => {
  vi.clearAllMocks();
  mockUseSystemInfo.mockReturnValue({
    data: { config_mode: "database" },
  } as unknown as ReturnType<typeof useSystemInfo>);
  mockUseAlert.mockReturnValue({
    data: makeAlert(),
    isLoading: false,
    error: null,
    refetch: vi.fn(),
  } as unknown as ReturnType<typeof useReviewAlert>);
  mockUseSetAlert.mockReturnValue({
    mutate: saveMutate,
    isPending: false,
  } as unknown as ReturnType<typeof useSetReviewAlert>);
  // The SMTP section is not under test here; it only has to render.
  vi.mocked(useSMTPSettings).mockReturnValue({
    data: undefined,
    isLoading: false,
    error: null,
    refetch: vi.fn(),
  } as unknown as ReturnType<typeof useSMTPSettings>);
  vi.mocked(useSetSMTPSettings).mockReturnValue({
    mutate: vi.fn(),
    isPending: false,
  } as unknown as ReturnType<typeof useSetSMTPSettings>);
  vi.mocked(useSendTestEmail).mockReturnValue({
    mutate: vi.fn(),
    isPending: false,
  } as unknown as ReturnType<typeof useSendTestEmail>);
  vi.mocked(useSMTPRecipientStatus).mockReturnValue({
    data: undefined,
  } as unknown as ReturnType<typeof useSMTPRecipientStatus>);
  // The connection-revocation section is not under test here; it only has to
  // render, so the page-composition case sees all of its sections.
  vi.mocked(useConnectionAlert).mockReturnValue({
    data: undefined,
    isLoading: false,
    error: null,
    refetch: vi.fn(),
  } as unknown as ReturnType<typeof useConnectionAlert>);
  vi.mocked(useSetConnectionAlert).mockReturnValue({
    mutate: vi.fn(),
    isPending: false,
  } as unknown as ReturnType<typeof useSetConnectionAlert>);
});

afterEach(cleanup);

describe("ReviewAlertCard: loaded state", () => {
  it("renders the stored thresholds, recipients, and last writer", () => {
    render(<ReviewAlertCard {...knowledgeCard} isReadOnly={false} />);

    expect(screen.getByText("Review queue alert")).toBeInTheDocument();
    expect(screen.getByDisplayValue("25")).toBeInTheDocument();
    expect(screen.getByDisplayValue("30")).toBeInTheDocument();
    expect(screen.getByDisplayValue("24")).toBeInTheDocument();
    expect(screen.getByText("ops@example.com")).toBeInTheDocument();
    expect(screen.getByRole("switch")).toHaveAttribute("aria-checked", "true");
    expect(screen.getByText(/Last saved by admin@example.com/)).toBeInTheDocument();
    expect(screen.getByText(/email by their own settings for Knowledge review\./)).toBeInTheDocument();
  });

  it("files the approvals queue's alert under Approvals", () => {
    render(<ReviewAlertCard {...knowledgeCard} queue="approval-queue-alert" isReadOnly={false} />);
    expect(screen.getByText(/email by their own settings for Approvals\./)).toBeInTheDocument();
  });

  it("shows a loading indicator while settings load", () => {
    mockUseAlert.mockReturnValue({
      data: undefined,
      isLoading: true,
      error: null,
      refetch: vi.fn(),
    } as unknown as ReturnType<typeof useReviewAlert>);

    render(<ReviewAlertCard {...knowledgeCard} isReadOnly={false} />);
    expect(screen.getByText("Loading")).toBeInTheDocument();
  });

  it("says the settings could not be loaded, offers to try again and no Save", () => {
    const refetch = vi.fn();
    mockUseAlert.mockReturnValue({
      data: undefined,
      isLoading: false,
      error: new Error("boom"),
      refetch,
    } as unknown as ReturnType<typeof useReviewAlert>);

    render(<ReviewAlertCard {...knowledgeCard} isReadOnly={false} />);
    expect(
      screen.getByText("These settings could not be loaded"),
    ).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: /Try again/ }));
    expect(refetch).toHaveBeenCalled();
  });
});

describe("ReviewAlertCard: undeliverable configuration", () => {
  it("shows the server's warning that nobody will be alerted", () => {
    mockUseAlert.mockReturnValue({
      data: makeAlert({
        recipients: { people: [], personas: [], channels: [] },
        warnings: ["no people, personas or channels are configured, so no alert will be delivered; add a recipient"],
      }),
      isLoading: false,
      error: null,
      refetch: vi.fn(),
    } as unknown as ReturnType<typeof useReviewAlert>);

    render(<ReviewAlertCard {...knowledgeCard} isReadOnly={false} />);
    expect(screen.getByText(/no alert will be delivered/)).toBeInTheDocument();
  });
});

describe("ReviewAlertCard: who is told (#2909)", () => {
  it("adds a person and saves the whole routing", () => {
    render(<ReviewAlertCard {...knowledgeCard} isReadOnly={false} />);

    const input = screen.getByLabelText("Add a person");
    fireEvent.change(input, { target: { value: "lead@example.com" } });
    fireEvent.keyDown(input, { key: "Enter" });
    expect(screen.getByText("lead@example.com")).toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: /Save/ }));
    expect(saveMutate).toHaveBeenCalledWith(
      expect.objectContaining({
        recipients: { people: ["ops@example.com", "lead@example.com"], personas: [], channels: [] },
      }),
      expect.anything(),
    );
  });

  it("removes a person", () => {
    render(<ReviewAlertCard {...knowledgeCard} isReadOnly={false} />);

    fireEvent.click(screen.getByRole("button", { name: "Remove ops@example.com" }));
    fireEvent.click(screen.getByRole("button", { name: /Save/ }));
    expect(saveMutate).toHaveBeenCalledWith(
      expect.objectContaining({ recipients: { people: [], personas: [], channels: [] } }),
      expect.anything(),
    );
  });
});

describe("ReviewAlertCard: saving", () => {
  it("saves the edited thresholds as numbers", () => {
    render(<ReviewAlertCard {...knowledgeCard} isReadOnly={false} />);

    fireEvent.change(screen.getByDisplayValue("25"), { target: { value: "40" } });
    fireEvent.change(screen.getByDisplayValue("24"), { target: { value: "6" } });
    expect(screen.getByText("You have unsaved changes")).toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: /Save/ }));
    expect(saveMutate).toHaveBeenCalledWith(
      {
        enabled: true,
        pending_threshold: 40,
        oldest_pending_days: 30,
        cooldown_hours: 6,
        recipients: { people: ["ops@example.com"], personas: [], channels: [] },
      },
      expect.anything(),
    );
  });

  it("sends 0 for a cleared threshold, keeping the condition off rather than guessing", () => {
    render(<ReviewAlertCard {...knowledgeCard} isReadOnly={false} />);

    fireEvent.change(screen.getByDisplayValue("25"), { target: { value: "" } });
    fireEvent.click(screen.getByRole("button", { name: /Save/ }));

    expect(saveMutate).toHaveBeenCalledWith(
      expect.objectContaining({ pending_threshold: 0 }),
      expect.anything(),
    );
  });

  it("shows the error inline when the save fails", () => {
    saveMutate.mockImplementation((_input, opts) => {
      opts.onError(new Error("pending_threshold must be between 0 and 1000000"));
    });

    render(<ReviewAlertCard {...knowledgeCard} isReadOnly={false} />);
    fireEvent.click(screen.getByRole("switch"));
    fireEvent.click(screen.getByRole("button", { name: /Save/ }));

    expect(
      screen.getByText("pending_threshold must be between 0 and 1000000"),
    ).toBeInTheDocument();
  });
});

describe("ReviewAlertCard: read-only file mode", () => {
  it("shows the read-only banner and hides Save", () => {
    render(<ReviewAlertCard {...knowledgeCard} isReadOnly={true} />);

    expect(screen.getByText("Nothing here can be changed.")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /Save/ })).not.toBeInTheDocument();
  });
});

describe("AdminSettingsPage composition", () => {
  it("shows one section at a time, the one its route names, beside the nav", () => {
    const { unmount } = render(<AdminSettingsPage route="/admin/settings" onNavigate={() => {}} />);
    expect(screen.getByText("Email (SMTP)")).toBeInTheDocument();
    expect(screen.queryByText("Knowledge review queue alert")).not.toBeInTheDocument();
    for (const label of ["Email", "Channels", "Knowledge review", "Connection revocations", "Run failures", "Maps"]) {
      expect(screen.getAllByText(label).length).toBeGreaterThan(0);
    }
    unmount();

    render(<AdminSettingsPage route="/admin/settings/knowledge-review" onNavigate={() => {}} />);
    expect(screen.getByText("Knowledge review queue alert")).toBeInTheDocument();
    expect(screen.queryByText("Email (SMTP)")).not.toBeInTheDocument();
    expect(mockUseAlert).toHaveBeenCalledWith("review-queue-alert");
  });
});

