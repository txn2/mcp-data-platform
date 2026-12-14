import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { render, screen, fireEvent, cleanup } from "@testing-library/react";

vi.mock("@/api/admin/hooks", () => ({
  useFileScannerSettings: vi.fn(),
  useSetFileScanner: vi.fn(),
}));

import { useFileScannerSettings, useSetFileScanner } from "@/api/admin/hooks";
import type { FileScannerStatus } from "@/api/admin/types";
import { FileScannerSettingsCard } from "./FileScannerSettingsCard";

// Admin > Settings > File scanner (#3032).

const mutate = vi.fn();
const refetch = vi.fn();
const answering: FileScannerStatus = {
  address: "clamd:3310",
  timeout_seconds: 15,
  max_bytes: 25 << 20,
  status: "answering",
  status_message: "",
  updated_by: "admin@example.com",
};

function show(data: FileScannerStatus | undefined, rest: Record<string, unknown> = {}) {
  vi.mocked(useFileScannerSettings).mockReturnValue({ data, isLoading: !data, isFetching: false, error: null, refetch, ...rest } as never);
}

beforeEach(() => {
  vi.clearAllMocks();
  show(answering);
  vi.mocked(useSetFileScanner).mockReturnValue({ mutate, isPending: false } as never);
});

afterEach(cleanup);

describe("FileScannerSettingsCard", () => {
  it("shows the address, that it answers and who set it", () => {
    render(<FileScannerSettingsCard isReadOnly={false} />);
    const status = screen.getByTestId("scanner-status");
    expect(status).toHaveTextContent("clamd:3310");
    expect(status).toHaveTextContent("Answering");
    expect(screen.getByText(/Updated by admin@example.com/)).toBeInTheDocument();
    expect(screen.getByLabelText("Largest file (MiB)")).toHaveValue(25);
  });

  it("shows a scanner that is down as unreachable, why, and checks again", () => {
    show({ ...answering, status: "unreachable", status_message: "connecting: connection refused" });
    render(<FileScannerSettingsCard isReadOnly={false} />);
    const status = screen.getByTestId("scanner-status");
    expect(status).toHaveTextContent("Unreachable");
    expect(status).toHaveTextContent("connecting: connection refused. Forms with scanning on are refusing files.");
    fireEvent.click(screen.getByRole("button", { name: "Check again" }));
    expect(refetch).toHaveBeenCalled();
  });

  it("keeps an edit in progress when the scanner is checked again", () => {
    const { rerender } = render(<FileScannerSettingsCard isReadOnly={false} />);
    fireEvent.change(screen.getByLabelText("Address"), { target: { value: "other:3310" } });
    show({ ...answering, status: "unreachable", status_message: "timeout" });
    rerender(<FileScannerSettingsCard isReadOnly={false} />);
    expect(screen.getByTestId("scanner-status")).toHaveTextContent("Unreachable");
    expect(screen.getByLabelText("Address")).toHaveValue("other:3310");
  });

  it("says when no scanner is set", () => {
    show({ ...answering, address: "", status: "not_set" });
    render(<FileScannerSettingsCard isReadOnly={false} />);
    expect(screen.getByTestId("scanner-status")).toHaveTextContent("Not set");
    expect(screen.queryByRole("button", { name: "Check again" })).toBeNull();
  });

  it("saves the address trimmed and the size in bytes", () => {
    render(<FileScannerSettingsCard isReadOnly={false} />);
    fireEvent.change(screen.getByLabelText("Address"), { target: { value: " scanner.internal:3310 " } });
    fireEvent.change(screen.getByLabelText("Timeout (seconds)"), { target: { value: "20" } });
    fireEvent.change(screen.getByLabelText("Largest file (MiB)"), { target: { value: "10" } });
    fireEvent.click(screen.getByRole("button", { name: /save/i }));
    expect(mutate.mock.calls[0]![0]).toEqual({ address: "scanner.internal:3310", timeout_seconds: 20, max_bytes: 10 << 20 });
  });

  it("is read-only for a read-only administrator", () => {
    render(<FileScannerSettingsCard isReadOnly />);
    expect(screen.getByLabelText("Address")).toBeDisabled();
    expect(screen.queryByRole("button", { name: /save/i })).toBeNull();
  });

  it("says it is loading, and why the settings could not be read", () => {
    show(undefined);
    const { rerender } = render(<FileScannerSettingsCard isReadOnly={false} />);
    expect(screen.getByText("Loading...")).toBeInTheDocument();
    show(undefined, { isLoading: false, error: new Error("settings could not be read") });
    rerender(<FileScannerSettingsCard isReadOnly={false} />);
    expect(screen.getByText("settings could not be read")).toBeInTheDocument();
    expect(screen.queryByText("Loading...")).toBeNull();
  });
});
