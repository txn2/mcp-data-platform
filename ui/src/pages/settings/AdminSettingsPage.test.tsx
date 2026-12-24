import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { render, screen, fireEvent, cleanup, act } from "@testing-library/react";
import { AdminSettingsPage } from "./AdminSettingsPage";
import type { SMTPSettings } from "@/api/admin/hooks/settings";

// Mock the admin hooks the page consumes. ConfigField/ConfigToggle are real
// components, so the assertions below exercise the actual rendered form.
vi.mock("@/api/admin/hooks", async (orig) => ({
  ...(await orig<typeof import("@/api/admin/hooks")>()),
  useSystemInfo: vi.fn(),
  useSMTPSettings: vi.fn(),
  useSetSMTPSettings: vi.fn(),
  useSendTestEmail: vi.fn(),
  useSMTPRecipientStatus: vi.fn(),
  useFailingChannelCount: vi.fn(() => 0),
  useGeneralFeedback: vi.fn(() => ({ data: undefined })),
  useIntegrations: vi.fn(() => ({ data: undefined })),
}));

// The page composes independent sections. This file covers the SMTP one, so
// the alert sections are stubbed out: with all of them rendered, "the switch"
// and "the loading indicator" would name several elements each. The alert
// sections (and the page composing them) are covered in
// ReviewAlertCard.test.tsx and ConnectionAlertCard.test.tsx, and the maps
// section in MapsCard.test.tsx.
vi.mock("./ReviewAlertCard", () => ({
  ReviewAlertCard: () => null,
}));

vi.mock("./ConnectionAlertCard", () => ({
  ConnectionAlertCard: () => null,
}));

vi.mock("./NotificationChannelsCard", () => ({
  NotificationChannelsCard: () => null,
}));

vi.mock("./ScriptRunAlertCard", () => ({
  ScriptRunAlertCard: () => null,
}));

vi.mock("./MapsCard", () => ({
  MapsCard: () => null,
}));

vi.mock("./GeneralFeedbackCard", () => ({
  GeneralFeedbackCard: () => null,
}));

import {
  useSystemInfo,
  useSMTPSettings,
  useSetSMTPSettings,
  useSendTestEmail,
  useSMTPRecipientStatus,
  useFailingChannelCount,
  useGeneralFeedback,
} from "@/api/admin/hooks";

const mockUseSystemInfo = vi.mocked(useSystemInfo);
const mockUseSMTPSettings = vi.mocked(useSMTPSettings);
const mockUseSetSMTPSettings = vi.mocked(useSetSMTPSettings);
const mockUseSendTestEmail = vi.mocked(useSendTestEmail);
const mockUseSMTPRecipientStatus = vi.mocked(useSMTPRecipientStatus);

function makeSettings(overrides: Partial<SMTPSettings> = {}): SMTPSettings {
  return {
    enabled: true,
    host: "smtp.example.com",
    port: 587,
    username: "mailer@example.com",
    password_set: false,
    from: "platform@example.com",
    from_name: "Data Platform",
    tls_mode: "starttls",
    updated_by: "admin@example.com",
    updated_at: "2026-04-10T15:30:00Z",
    ...overrides,
  };
}

const saveMutate = vi.fn();
const testMutate = vi.fn();

beforeEach(() => {
  vi.clearAllMocks();
  mockUseSystemInfo.mockReturnValue({
    data: { config_mode: "database" },
  } as unknown as ReturnType<typeof useSystemInfo>);
  mockUseSMTPSettings.mockReturnValue({
    data: makeSettings(),
    isLoading: false,
    error: null,
    refetch: vi.fn(),
  } as unknown as ReturnType<typeof useSMTPSettings>);
  mockUseSetSMTPSettings.mockReturnValue({
    mutate: saveMutate,
    isPending: false,
  } as unknown as ReturnType<typeof useSetSMTPSettings>);
  mockUseSendTestEmail.mockReturnValue({
    mutate: testMutate,
    isPending: false,
  } as unknown as ReturnType<typeof useSendTestEmail>);
  mockUseSMTPRecipientStatus.mockReturnValue({
    data: undefined,
  } as unknown as ReturnType<typeof useSMTPRecipientStatus>);
  vi.mocked(useFailingChannelCount).mockReturnValue(0);
});

afterEach(() => {
  cleanup();
  vi.useRealTimers();
});

describe("AdminSettingsPage: loading and loaded states", () => {
  it("shows a loading indicator while settings load", () => {
    mockUseSMTPSettings.mockReturnValue({
      data: undefined,
      isLoading: true,
      error: null,
      refetch: vi.fn(),
    } as unknown as ReturnType<typeof useSMTPSettings>);

    render(<AdminSettingsPage route="/admin/settings" onNavigate={() => {}} />);
    expect(screen.getByText("Loading")).toBeInTheDocument();
    expect(screen.queryByDisplayValue("smtp.example.com")).not.toBeInTheDocument();
  });

  it("renders the loaded form with stored values", () => {
    render(<AdminSettingsPage route="/admin/settings" onNavigate={() => {}} />);

    expect(screen.getByText("Email (SMTP)")).toBeInTheDocument();
    expect(screen.getByDisplayValue("smtp.example.com")).toBeInTheDocument();
    expect(screen.getByDisplayValue("587")).toBeInTheDocument();
    expect(screen.getByDisplayValue("mailer@example.com")).toBeInTheDocument();
    expect(screen.getByDisplayValue("platform@example.com")).toBeInTheDocument();
    expect(screen.getByDisplayValue("Data Platform")).toBeInTheDocument();
    expect(screen.getByRole("switch")).toHaveAttribute("aria-checked", "true");
    // TLS mode rides the shared ConfigSelect, a Radix listbox: its trigger is
    // a button showing the option's label, not a native select carrying the
    // stored value.
    expect(screen.getByRole("combobox", { name: /TLS mode/ })).toHaveTextContent("STARTTLS");
    expect(screen.getByText(/Last saved by admin@example.com/)).toBeInTheDocument();
  });

  it("says the settings could not be loaded, offers to try again and no Save", () => {
    const refetch = vi.fn();
    mockUseSMTPSettings.mockReturnValue({
      data: undefined,
      isLoading: false,
      error: new Error("boom"),
      refetch,
    } as unknown as ReturnType<typeof useSMTPSettings>);

    render(<AdminSettingsPage route="/admin/settings" onNavigate={() => {}} />);
    expect(screen.getByText("These settings could not be loaded")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: /Try again/ }));
    expect(refetch).toHaveBeenCalled();
  });
});

describe("AdminSettingsPage: stored-configuration warnings (#1072)", () => {
  it("shows the plaintext-credential warning the server reports", () => {
    mockUseSMTPSettings.mockReturnValue({
      data: makeSettings({
        tls_mode: "none",
        password_set: true,
        warnings: [
          "TLS is disabled (tls_mode: none) while SMTP credentials are configured; the username and password are sent in cleartext.",
        ],
      }),
      isLoading: false,
      error: null,
      refetch: vi.fn(),
    } as unknown as ReturnType<typeof useSMTPSettings>);

    render(<AdminSettingsPage route="/admin/settings" onNavigate={() => {}} />);
    expect(screen.getByText(/sent in cleartext/)).toBeInTheDocument();
  });

  it("shows no warning banner when the server reports none", () => {
    render(<AdminSettingsPage route="/admin/settings" onNavigate={() => {}} />);
    expect(screen.queryByText(/sent in cleartext/)).not.toBeInTheDocument();
  });
});

describe("AdminSettingsPage: saving", () => {
  it("saves the edited form and shows the transient Saved state", () => {
    saveMutate.mockImplementation((_input, opts) => {
      opts?.onSuccess?.(makeSettings({ host: "mail.internal", password_set: true }));
    });

    render(<AdminSettingsPage route="/admin/settings" onNavigate={() => {}} />);

    const saveButton = screen.getByRole("button", { name: /Save/ });
    expect(saveButton).toBeDisabled();

    fireEvent.change(screen.getByDisplayValue("smtp.example.com"), {
      target: { value: "mail.internal" },
    });
    expect(screen.getByText("You have unsaved changes")).toBeInTheDocument();
    fireEvent.click(saveButton);

    expect(saveMutate).toHaveBeenCalledWith(
      {
        enabled: true,
        host: "mail.internal",
        port: 587,
        username: "mailer@example.com",
        password: "",
        from: "platform@example.com",
        from_name: "Data Platform",
        tls_mode: "starttls",
      },
      expect.anything(),
    );
    expect(screen.getByText("Saved")).toBeInTheDocument();
  });

  it("shows the error inline when the save fails", () => {
    saveMutate.mockImplementation((_input, opts) => {
      opts?.onError?.(new Error("invalid port"));
    });

    render(<AdminSettingsPage route="/admin/settings" onNavigate={() => {}} />);
    fireEvent.change(screen.getByDisplayValue("smtp.example.com"), {
      target: { value: "mail.internal" },
    });
    fireEvent.click(screen.getByRole("button", { name: /Save/ }));

    expect(screen.getByText("invalid port")).toBeInTheDocument();
    expect(screen.queryByText("Saved")).not.toBeInTheDocument();
  });
});

describe("AdminSettingsPage: read-only file mode", () => {
  it("shows the read-only banner and hides the save and test actions", () => {
    mockUseSystemInfo.mockReturnValue({
      data: { config_mode: "file" },
    } as unknown as ReturnType<typeof useSystemInfo>);

    render(<AdminSettingsPage route="/admin/settings" onNavigate={() => {}} />);

    expect(screen.getByText("Nothing here can be changed.")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /Save/ })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /Send test/ })).not.toBeInTheDocument();
  });
});

describe("AdminSettingsPage: write-only password", () => {
  it("shows the (unchanged) placeholder when a password is stored and the field is empty", () => {
    mockUseSMTPSettings.mockReturnValue({
      data: makeSettings({ password_set: true }),
      isLoading: false,
      error: null,
      refetch: vi.fn(),
    } as unknown as ReturnType<typeof useSMTPSettings>);

    render(<AdminSettingsPage route="/admin/settings" onNavigate={() => {}} />);
    const password = screen.getByPlaceholderText("(unchanged)");
    expect(password).toHaveAttribute("type", "password");
    expect(password).toHaveValue("");
  });

  it("has no placeholder when no password is stored", () => {
    render(<AdminSettingsPage route="/admin/settings" onNavigate={() => {}} />);
    expect(screen.queryByPlaceholderText("(unchanged)")).not.toBeInTheDocument();
  });
});

describe("AdminSettingsPage: send test email", () => {
  it("sends to the entered recipient and shows the confirmation", () => {
    testMutate.mockImplementation((to, opts) => {
      opts?.onSuccess?.({ status: "sent", to });
    });

    render(<AdminSettingsPage route="/admin/settings" onNavigate={() => {}} />);

    const sendButton = screen.getByRole("button", { name: /Send test/ });
    expect(sendButton).toBeDisabled();

    fireEvent.change(screen.getByPlaceholderText("recipient@example.com"), {
      target: { value: "user@example.com" },
    });
    fireEvent.click(sendButton);

    expect(testMutate).toHaveBeenCalledWith("user@example.com", expect.anything());
    expect(screen.getByText("Test email sent to user@example.com")).toBeInTheDocument();
  });

  it("shows the API error detail inline when the send fails", () => {
    testMutate.mockImplementation((_to, opts) => {
      opts?.onError?.(new Error("SMTP connection refused"));
    });

    render(<AdminSettingsPage route="/admin/settings" onNavigate={() => {}} />);
    fireEvent.change(screen.getByPlaceholderText("recipient@example.com"), {
      target: { value: "user@example.com" },
    });
    fireEvent.click(screen.getByRole("button", { name: /Send test/ }));

    expect(screen.getByText("SMTP connection refused")).toBeInTheDocument();
  });

  it("disables the button while a send is pending", () => {
    mockUseSendTestEmail.mockReturnValue({
      mutate: testMutate,
      isPending: true,
    } as unknown as ReturnType<typeof useSendTestEmail>);

    render(<AdminSettingsPage route="/admin/settings" onNavigate={() => {}} />);
    fireEvent.change(screen.getByPlaceholderText("recipient@example.com"), {
      target: { value: "user@example.com" },
    });
    expect(screen.getByRole("button", { name: /Sending/ })).toBeDisabled();
  });
});

describe("AdminSettingsPage: test-send opt-out notice (#1022)", () => {
  const OPT_OUT_NOTICE = /opted out of notification emails; the test will still send/;

  it("shows the informational notice for an opted-out target", () => {
    vi.useFakeTimers();
    mockUseSMTPRecipientStatus.mockReturnValue({
      data: { to: "optedout@example.com", opted_out: true },
    } as unknown as ReturnType<typeof useSMTPRecipientStatus>);

    render(<AdminSettingsPage route="/admin/settings" onNavigate={() => {}} />);
    // Mixed case in the input must still match the canonical status address.
    fireEvent.change(screen.getByPlaceholderText("recipient@example.com"), {
      target: { value: "OptedOut@example.com" },
    });
    act(() => {
      vi.advanceTimersByTime(500);
    });

    expect(screen.getByText(OPT_OUT_NOTICE)).toBeInTheDocument();
    // Informational only: the send action stays enabled.
    expect(screen.getByRole("button", { name: /Send test/ })).toBeEnabled();
  });

  it("shows no notice when the target has not opted out", () => {
    vi.useFakeTimers();
    mockUseSMTPRecipientStatus.mockReturnValue({
      data: { to: "user@example.com", opted_out: false },
    } as unknown as ReturnType<typeof useSMTPRecipientStatus>);

    render(<AdminSettingsPage route="/admin/settings" onNavigate={() => {}} />);
    fireEvent.change(screen.getByPlaceholderText("recipient@example.com"), {
      target: { value: "user@example.com" },
    });
    act(() => {
      vi.advanceTimersByTime(500);
    });

    expect(screen.queryByText(OPT_OUT_NOTICE)).not.toBeInTheDocument();
  });

  it("shows no stale notice for a different address than the status answers", () => {
    vi.useFakeTimers();
    mockUseSMTPRecipientStatus.mockReturnValue({
      data: { to: "optedout@example.com", opted_out: true },
    } as unknown as ReturnType<typeof useSMTPRecipientStatus>);

    render(<AdminSettingsPage route="/admin/settings" onNavigate={() => {}} />);
    fireEvent.change(screen.getByPlaceholderText("recipient@example.com"), {
      target: { value: "other@example.com" },
    });
    act(() => {
      vi.advanceTimersByTime(500);
    });

    expect(screen.queryByText(OPT_OUT_NOTICE)).not.toBeInTheDocument();
  });
});

// Leaving SMTP unset or disabled is not inert: triggers keep queueing rows
// that expire undelivered, and users see their preferences go inert. State
// that consequence next to the section that causes it (#1099).
describe("AdminSettingsPage: no delivery path", () => {
  function renderWith(overrides: Partial<SMTPSettings>) {
    mockUseSMTPSettings.mockReturnValue({
      data: makeSettings(overrides),
      isLoading: false,
      error: null,
      refetch: vi.fn(),
    } as unknown as ReturnType<typeof useSMTPSettings>);
    render(<AdminSettingsPage route="/admin/settings" onNavigate={() => {}} />);
  }

  it("states the queue-expiry consequence when SMTP is disabled", () => {
    renderWith({ enabled: false });
    expect(screen.getByText(/expire undelivered after 7 days/)).toBeInTheDocument();
  });

  it("states it when SMTP is enabled with no host", () => {
    renderWith({ enabled: true, host: "" });
    expect(screen.getByText(/expire undelivered after 7 days/)).toBeInTheDocument();
  });

  it("stays silent once SMTP is enabled with a host", () => {
    renderWith({ enabled: true, host: "smtp.example.com" });
    expect(screen.queryByText(/expire undelivered after 7 days/)).not.toBeInTheDocument();
  });

  it("stays silent while settings are still loading", () => {
    mockUseSMTPSettings.mockReturnValue({
      data: undefined,
      isLoading: true,
      error: null,
      refetch: vi.fn(),
    } as unknown as ReturnType<typeof useSMTPSettings>);
    render(<AdminSettingsPage route="/admin/settings" onNavigate={() => {}} />);
    expect(screen.queryByText(/expire undelivered after 7 days/)).not.toBeInTheDocument();
  });
});

describe("AdminSettingsPage: sections (#2093)", () => {
  it("navigates to a section from the nav and from the narrow-screen picker", () => {
    const onNavigate = vi.fn();
    render(<AdminSettingsPage route="/admin/settings" onNavigate={onNavigate} />);
    fireEvent.click(screen.getByRole("button", { name: "Maps" }));
    expect(onNavigate).toHaveBeenLastCalledWith("/admin/settings/maps");
    fireEvent.change(screen.getByLabelText("Section"), { target: { value: "run-failures" } });
    expect(onNavigate).toHaveBeenLastCalledWith("/admin/settings/run-failures");
  });

  it("marks an email server not configured and a channel whose delivery failed", () => {
    mockUseSMTPSettings.mockReturnValue({
      data: makeSettings({ host: "" }), isLoading: false, error: null, refetch: vi.fn(),
    } as unknown as ReturnType<typeof useSMTPSettings>);
    vi.mocked(useFailingChannelCount).mockReturnValue(2);
    vi.mocked(useGeneralFeedback).mockReturnValue({
      data: { warnings: ["reaches_nobody"] },
    } as unknown as ReturnType<typeof useGeneralFeedback>);
    render(<AdminSettingsPage route="/admin/settings/channels" onNavigate={() => {}} />);
    expect(screen.getByLabelText("Not configured")).toBeInTheDocument();
    expect(screen.getByLabelText("2 channels' last delivery failed")).toBeInTheDocument();
    expect(screen.getAllByLabelText("A new post reaches nobody").length).toBeGreaterThan(0);
  });

  it("says the settings are read-only in file mode", () => {
    mockUseSystemInfo.mockReturnValue({
      data: { config_mode: "file" },
    } as unknown as ReturnType<typeof useSystemInfo>);
    render(<AdminSettingsPage route="/admin/settings" onNavigate={() => {}} />);
    expect(screen.getByText("Read-only: no database configured")).toBeInTheDocument();
  });
});
