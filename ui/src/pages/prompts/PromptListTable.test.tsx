import { afterEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";
import type { Prompt } from "@/api/admin/types";
import { PromptListTable } from "./PromptListTable";

function setWidth(w: number) {
  Object.defineProperty(window, "innerWidth", { configurable: true, value: w });
}

const prompt: Prompt = {
  id: "p1",
  name: "weekly-summary",
  display_name: "My Weekly Summary",
  description: "Personal weekly data activity summary",
  content: "",
  arguments: [],
  category: "productivity",
  scope: "personal",
  personas: [],
  tags: [],
  status: "approved",
  owner_email: "sarah.chen@example.com",
  source: "user",
  enabled: true,
  created_at: "2026-11-01T00:00:00Z",
  updated_at: "2026-11-01T00:00:00Z",
};

function renderList(onOpen = vi.fn()) {
  render(
    <PromptListTable
      rows={[{ prompt, sharedBy: "alice@example.com" }]}
      showCollection={false}
      sortable
      showStatus
      sortBy="name"
      sortDir="asc"
      onSort={() => {}}
      usageMap={{ p1: { run_count: 9 } }}
      usageReady
      collectionById={new Map()}
      onOpen={onOpen}
    />,
  );
  return onOpen;
}

// #2463: on a phone the five-column table read as a description one word a
// line, so each prompt is a card.
describe("PromptListTable at a phone's width", () => {
  afterEach(() => setWidth(1024));

  it("lists each prompt as a card with its name, description and use, opened by a tap", () => {
    setWidth(375);
    const onOpen = renderList();
    expect(screen.queryByRole("table")).not.toBeInTheDocument();
    expect(screen.getByTestId("prompt-cards")).toBeInTheDocument();
    expect(screen.getByText("Personal weekly data activity summary")).toBeInTheDocument();
    expect(screen.getByText(/9 runs/)).toBeInTheDocument();
    expect(screen.getByText(/Shared by alice@example.com/)).toBeInTheDocument();
    fireEvent.click(screen.getByText("My Weekly Summary"));
    expect(onOpen).toHaveBeenCalledWith(prompt);
  });

  it("keeps the table on a wider screen", () => {
    setWidth(1280);
    renderList();
    expect(screen.getByRole("table")).toBeInTheDocument();
    expect(screen.queryByTestId("prompt-cards")).not.toBeInTheDocument();
  });
});
