import { describe, it, expect, vi, afterEach } from "vitest";
import { cleanup, render, screen, within } from "@testing-library/react";
import type { Resource } from "@/api/resources/types";

// Details names a file by the name it was given and, when that differs, the
// lowercased address it is found at (#3026). The panels below Details read
// their own data and are not what is checked here.
vi.mock("@/components/tables/TablesPanel", () => ({ TablesPanel: () => null }));
vi.mock("@/components/thumbnail/ThumbnailPanel", () => ({ ThumbnailPanel: () => null }));
vi.mock("@/components/projects/ItemProjectsLine", () => ({ ItemProjectsLine: () => null }));
vi.mock("@/components/producers/ProducersPanel", () => ({ ProducersPanel: () => null }));
vi.mock("@/components/references/UsedByAssets", () => ({ UsedByAssets: () => null }));
vi.mock("@/components/attributes/AttributesCard", () => ({ AttributesCard: () => null }));
vi.mock("./ServedAt", () => ({ ServedAt: () => null }));
vi.mock("./UsedByPrompts", () => ({ UsedByPrompts: () => null }));
vi.mock("./UsagePanel", () => ({ UsagePanel: () => null }));
vi.mock("./VersionsPanel", () => ({ VersionsPanel: () => null, HeadIncompleteNotice: () => null }));
vi.mock("@/api/resources/hooks", () => ({ useUpdateResource: () => ({ mutate: vi.fn(), reset: vi.fn(), isPending: false, error: null }) }));

import { ResourceSidebar } from "./ResourceSidebar";

const SKILL: Resource = {
  id: "res-2",
  scope: "user",
  scope_id: "u-1",
  path: "skills",
  filename: "skill.md",
  original_filename: "SKILL.md",
  display_name: "SKILL",
  description: "",
  mime_type: "text/markdown",
  size_bytes: 3277,
  s3_key: "k",
  uri: "mcp://user/skills/skill.md",
  tags: [],
  uploader_sub: "u-1",
  uploader_email: "dan@example.com",
  created_at: "2026-12-11T10:00:00Z",
  updated_at: "2026-12-11T10:00:00Z",
};

afterEach(cleanup);

const row = (label: string) => screen.queryByText(label, { selector: "dt" })?.parentElement ?? null;

describe("Details", () => {
  it("shows the name a file was given and the address it is found at", () => {
    render(<ResourceSidebar resource={SKILL} canModify />);
    expect(within(row("Name")!).getByText("SKILL.md")).toBeTruthy();
    expect(within(row("Address")!).getByText("skill.md")).toBeTruthy();
    expect(within(row("Type")!).getByRole("button", { name: "Change" })).toBeTruthy();
  });

  it("shows a file filed before names were recorded by its address, with no Address row", () => {
    render(<ResourceSidebar resource={{ ...SKILL, filename: "report-q3.pdf", original_filename: undefined, mime_type: "application/pdf" }} canModify={false} />);
    expect(within(row("Name")!).getByText("report-q3.pdf")).toBeTruthy();
    expect(row("Address")).toBeNull();
    expect(within(row("Type")!).queryByRole("button", { name: "Change" })).toBeNull();
  });
});

// When sites show the file (#3253).
describe("On sites", () => {
  const day = 86_400_000;
  const inDays = (n: number) => new Date(Date.now() + n * day).toISOString();

  it("says nothing of sites for a file none makes a page from", () => {
    render(<ResourceSidebar resource={SKILL} canModify />);
    expect(row("On sites")).toBeNull();
  });

  it("says a file with no times is always shown", () => {
    render(<ResourceSidebar resource={{ ...SKILL, on_sites: { names: ["autumn-fair"], others: false } }} canModify />);
    expect(within(row("On sites")!).getByText("Always shown")).toBeTruthy();
    expect(screen.queryByTestId("not-on-sites-yet")).toBeNull();
  });

  it("says when a waiting file shows and who sees it until then", () => {
    render(<ResourceSidebar resource={{ ...SKILL, visible_from: inDays(2), visible_until: inDays(9) }} canModify />);
    expect(within(row("On sites")!).getByText(/^Shows /)).toBeTruthy();
    expect(row("Until")).toBeTruthy();
    expect(screen.getByTestId("not-on-sites-yet").textContent).toContain("Nobody can see this file's page, title or address on a site before");
  });

  it("says since when an ended file is hidden and when it was shown from", () => {
    render(<ResourceSidebar resource={{ ...SKILL, visible_from: inDays(-9), visible_until: inDays(-2) }} canModify />);
    expect(within(row("On sites")!).getByText(/^Hidden since /)).toBeTruthy();
    expect(row("Shown from")).toBeTruthy();
    expect(screen.queryByTestId("not-on-sites-yet")).toBeNull();
  });
});
