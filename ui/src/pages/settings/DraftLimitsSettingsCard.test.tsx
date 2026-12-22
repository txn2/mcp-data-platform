import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { render, screen, fireEvent, cleanup } from "@testing-library/react";

vi.mock("@/api/admin/hooks", () => ({
  useDraftLimits: vi.fn(),
  useSetDraftLimits: vi.fn(),
  usePersonas: () => ({
    data: { personas: [{ name: "analyst" }, { name: "data-eng" }], total: 2 },
  }),
}));

import {
  useDraftLimits,
  useSetDraftLimits,
  type DraftLimitsResponse,
} from "@/api/admin/hooks";
import { DraftLimitsSettingsCard, rowError } from "./DraftLimitsSettingsCard";

// Admin > Settings > Access > Draft limits (#3246).

const mutate = vi.fn();
const empty: DraftLimitsResponse = {
  personas: [],
  max_seconds: 900,
  default_seconds: 60,
};

function show(data: DraftLimitsResponse) {
  vi.mocked(useDraftLimits).mockReturnValue({
    data,
    isLoading: false,
    error: null,
    refetch: vi.fn(),
  } as never);
}

beforeEach(() => {
  vi.clearAllMocks();
  show(empty);
  vi.mocked(useSetDraftLimits).mockReturnValue({
    mutate,
    isPending: false,
  } as never);
});

afterEach(cleanup);

describe("DraftLimitsSettingsCard", () => {
  it("says only administrators run longer drafts when no persona is listed", () => {
    render(<DraftLimitsSettingsCard isReadOnly={false} />);
    expect(
      screen.getByText(
        /Only administrators can run drafts longer than 60 seconds/,
      ),
    ).toBeInTheDocument();
    expect(screen.getByText(/900 seconds/)).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: /Add persona/ }),
    ).toBeInTheDocument();
  });

  it("lists each persona's limit and saves them", () => {
    show({
      ...empty,
      personas: [
        { persona: "analyst", seconds: 300 },
        { persona: "data-eng", seconds: 600 },
      ],
    });
    render(<DraftLimitsSettingsCard isReadOnly={false} />);
    const fields = screen.getAllByLabelText("Limit (seconds)");
    expect(fields.map((f) => (f as HTMLInputElement).value)).toEqual([
      "300",
      "600",
    ]);
    fireEvent.change(fields[1]!, { target: { value: "700" } });
    fireEvent.click(screen.getByRole("button", { name: /save/i }));
    expect(mutate.mock.calls[0]![0]).toEqual({
      personas: [
        { persona: "analyst", seconds: 300 },
        { persona: "data-eng", seconds: 700 },
      ],
    });
  });

  it("refuses a limit above the ceiling, naming it, and does not save", () => {
    show({
      ...empty,
      max_seconds: 300,
      personas: [{ persona: "analyst", seconds: 300 }],
    });
    render(<DraftLimitsSettingsCard isReadOnly={false} />);
    fireEvent.change(screen.getByLabelText("Limit (seconds)"), {
      target: { value: "600" },
    });
    expect(
      screen.getByText(
        "600 seconds is more than the ceiling of 300 set by scripts.draft.max_seconds.",
      ),
    ).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: /save/i }));
    expect(mutate).not.toHaveBeenCalled();
  });

  it("reads a row's limit", () => {
    expect(rowError({ persona: "a", seconds: "" }, 300, 60)).toBe(
      "A whole number of seconds.",
    );
    expect(rowError({ persona: "a", seconds: "60" }, 300, 60)).toContain(
      "More than 60",
    );
    expect(rowError({ persona: "a", seconds: "120" }, 300, 60)).toBeNull();
  });
});
