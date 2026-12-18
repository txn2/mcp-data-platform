import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { render, screen, fireEvent, cleanup } from "@testing-library/react";

vi.mock("@/api/admin/hooks", () => ({
  useResourceSettings: vi.fn(),
  useSetResourceSettings: vi.fn(),
}));

import { useResourceSettings, useSetResourceSettings, type ResourceSettingsResponse } from "@/api/admin/hooks";
import { ResourcesSettingsCard } from "./ResourcesSettingsCard";

// Admin > Settings > Resources: how large a folder's zip may be (#3153).

const GIB = 2 ** 30;
const mutate = vi.fn();
const refetch = vi.fn();
const unset: ResourceSettingsResponse = { zip_max_bytes: 0, default_zip_max_bytes: 10 * GIB };

function show(data: ResourceSettingsResponse | undefined, rest: Record<string, unknown> = {}) {
  vi.mocked(useResourceSettings).mockReturnValue({ data, isLoading: !data, error: null, refetch, ...rest } as never);
}

beforeEach(() => {
  vi.clearAllMocks();
  show(unset);
  vi.mocked(useSetResourceSettings).mockReturnValue({ mutate, isPending: false } as never);
});

afterEach(cleanup);

describe("ResourcesSettingsCard", () => {
  it("shows the default when none is set, and saves a new limit in bytes", () => {
    render(<ResourcesSettingsCard isReadOnly={false} />);
    const field = screen.getByLabelText("Largest folder zip (GB)");
    expect(field).toHaveValue(10);
    expect(screen.getByText(/The default is 10 GB/)).toBeInTheDocument();
    fireEvent.change(field, { target: { value: "25" } });
    fireEvent.click(screen.getByRole("button", { name: /save/i }));
    expect(mutate.mock.calls[0]![0]).toEqual({ zip_max_bytes: 25 * GIB });
  });

  it("shows a saved limit and who set it, and saves nothing that is not a size", () => {
    show({ ...unset, zip_max_bytes: 2.5 * GIB, updated_by: "admin@example.com" });
    render(<ResourcesSettingsCard isReadOnly={false} />);
    expect(screen.getByLabelText("Largest folder zip (GB)")).toHaveValue(2.5);
    expect(screen.getByText(/Updated by admin@example.com/)).toBeInTheDocument();
    fireEvent.change(screen.getByLabelText("Largest folder zip (GB)"), { target: { value: "0" } });
    expect(screen.getByRole("button", { name: /save/i })).toBeDisabled();
  });

  it("is read-only for a reader, and says when the settings could not be read", () => {
    show(undefined, { isLoading: false, error: new Error("forbidden") });
    render(<ResourcesSettingsCard isReadOnly />);
    expect(screen.getByText("forbidden")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /save/i })).toBeNull();
  });
});
