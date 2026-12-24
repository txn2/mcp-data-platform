import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { render, screen, fireEvent, cleanup } from "@testing-library/react";

vi.mock("@/api/admin/hooks", () => ({
  useResourceSettings: vi.fn(),
  useSetResourceSettings: vi.fn(),
}));

import { useResourceSettings, useSetResourceSettings, type ResourceLimit, type ResourceSettings, type ResourceSettingsResponse } from "@/api/admin/hooks";
import { ResourcesSettingsCard } from "./ResourcesSettingsCard";

// Admin > Settings > Resources: how large an upload, an extracted archive and
// a folder's zip may be (#3153, #3572).

const MIB = 2 ** 20;
const GIB = 2 ** 30;
const mutate = vi.fn();
const refetch = vi.fn();

const none: ResourceSettings = {
  zip_max_bytes: 0,
  max_upload_bytes: 0,
  extract_max_members: 0,
  extract_max_member_bytes: 0,
  extract_max_total_bytes: 0,
};

function limit(saved: number, unset: number, min: number, max: number, key?: string): ResourceLimit {
  const unset_source = key === "resources.managed.max_upload_bytes" ? "config" : "default";
  return { value: saved || unset, source: saved ? "settings" : unset_source, unset_value: unset, unset_source, min, max, config_key: key };
}

// The configuration file sets the largest upload to 200 MB and nothing else.
function answer(saved: Partial<ResourceSettings> = {}, rest: Partial<ResourceSettingsResponse> = {}): ResourceSettingsResponse {
  const s = { ...none, ...saved };
  return {
    ...s,
    default_zip_max_bytes: 10 * GIB,
    limits: {
      zip_max_bytes: limit(s.zip_max_bytes, 10 * GIB, MIB, 1024 * GIB),
      max_upload_bytes: limit(s.max_upload_bytes, 200 * MIB, MIB, 50 * GIB, "resources.managed.max_upload_bytes"),
      extract_max_members: limit(s.extract_max_members, 100_000, 1, 500_000, "resources.managed.extract.max_members"),
      extract_max_member_bytes: limit(s.extract_max_member_bytes, 2 * GIB, MIB, 50 * GIB, "resources.managed.extract.max_member_bytes"),
      extract_max_total_bytes: limit(s.extract_max_total_bytes, 4 * GIB, MIB, 1024 * GIB, "resources.managed.extract.max_total_bytes"),
    },
    ...rest,
  };
}

function show(data: ResourceSettingsResponse | undefined, rest: Record<string, unknown> = {}) {
  vi.mocked(useResourceSettings).mockReturnValue({ data, isLoading: !data, error: null, refetch, ...rest } as never);
}

const save = () => screen.getByRole("button", { name: /save/i });
const type = (label: string, value: string) => fireEvent.change(screen.getByLabelText(label), { target: { value } });

beforeEach(() => {
  vi.clearAllMocks();
  show(answer());
  vi.mocked(useSetResourceSettings).mockReturnValue({ mutate, isPending: false } as never);
});

afterEach(cleanup);

describe("ResourcesSettingsCard", () => {
  it("shows each limit in force and where it comes from", () => {
    show(answer({ extract_max_members: 20_000 }, { updated_by: "admin@example.com" }));
    render(<ResourcesSettingsCard isReadOnly={false} />);
    expect(screen.getByLabelText("Largest upload (MB)")).toHaveValue(null);
    expect(screen.getByText("In force: 200 MB, from the configuration file (resources.managed.max_upload_bytes).")).toBeInTheDocument();
    expect(screen.getByLabelText("Most files in an archive")).toHaveValue(20_000);
    expect(screen.getByText("In force: 20,000, set here. If cleared: the default, 100,000.")).toBeInTheDocument();
    expect(screen.getByText("In force: 2 GB, the default.")).toBeInTheDocument();
    expect(screen.getByText("In force: 10 GB, the default.")).toBeInTheDocument();
    expect(screen.getByText(/Last saved by admin@example.com/)).toBeInTheDocument();
  });

  it("names the proxy's own limit", () => {
    render(<ResourcesSettingsCard isReadOnly={false} />);
    expect(screen.getByRole("alert")).toHaveTextContent("A proxy in front of the platform has an upload limit of its own.");
  });

  it("saves only the limits that changed, in bytes and in files", () => {
    render(<ResourcesSettingsCard isReadOnly={false} />);
    type("Largest upload (MB)", "20");
    type("Extracted files in total (GB)", "2.5");
    type("Most files in an archive", "50");
    fireEvent.click(save());
    expect(mutate.mock.calls[0]![0]).toEqual({ max_upload_bytes: 20 * MIB, extract_max_total_bytes: 2.5 * GIB, extract_max_members: 50 });
  });

  it("clears a limit that is emptied, and says what applies then", () => {
    show(answer({ max_upload_bytes: 20 * MIB }));
    render(<ResourcesSettingsCard isReadOnly={false} />);
    expect(screen.getByText("In force: 20 MB, set here. If cleared: the configuration file's 200 MB.")).toBeInTheDocument();
    type("Largest upload (MB)", "");
    fireEvent.click(save());
    expect(mutate.mock.calls[0]![0]).toEqual({ max_upload_bytes: 0 });
  });

  it.each([
    ["Largest upload (MB)", "0", "From 1 MB to 50 GB."],
    ["Largest upload (MB)", "51201", "From 1 MB to 50 GB."],
    ["Most files in an archive", "500001", "From 1 to 500,000."],
    ["Most files in an archive", "1.5", "From 1 to 500,000."],
    ["Largest folder zip (GB)", "-1", "From 1 MB to 1 TB."],
  ])("refuses %s of %s with its range", (label, value, range) => {
    render(<ResourcesSettingsCard isReadOnly={false} />);
    type(label, value);
    expect(screen.getByText(range)).toBeInTheDocument();
    expect(screen.getByLabelText(label)).toHaveAttribute("aria-invalid", "true");
    expect(save()).toBeDisabled();
  });

  it("cannot be changed by a reader", () => {
    render(<ResourcesSettingsCard isReadOnly />);
    expect(screen.getByLabelText("Largest upload (MB)")).toBeDisabled();
    expect(screen.queryByRole("button", { name: /save/i })).toBeNull();
  });

  it("says when the settings could not be read", () => {
    show(undefined, { isLoading: false, error: new Error("forbidden") });
    render(<ResourcesSettingsCard isReadOnly={false} />);
    expect(screen.getByText("forbidden")).toBeInTheDocument();
    expect(screen.queryByText("Loading...")).toBeNull();
  });
});
