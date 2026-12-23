import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { confirmLeave, hasUnsavedChanges } from "@/lib/navigationGuard";
import { CollectionEditorPage } from "./CollectionEditorPage";

// #3552: the collection editor asks before unsaved work is lost, and saves the
// whole page in one request, so a save that fails has stored none of it.

vi.mock("@/components/MarkdownEditor", () => ({
  MarkdownEditor: ({ value, onChange }: { value: string; onChange: (v: string) => void }) => (
    <textarea aria-label="Description" value={value} onChange={(e) => onChange(e.target.value)} />
  ),
}));

const STORED = {
  id: "c1", name: "Store reports", description: "Weekly", config: { thumbnail_size: "small" },
  sections: [{ id: "s1", title: "First", description: "", items: [{ id: "i1", asset_id: "a1", asset_name: "Sales" }] }],
  is_owner: true, can_edit: true, can_manage: true, owner_email: "owner@example.com",
};

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });

let writes: { url: string; method: string; body: unknown }[];
let answer: () => Response;
let load: () => Response;

beforeEach(() => {
  writes = [];
  answer = () => json(STORED);
  load = () => json(STORED);
  vi.stubGlobal("fetch", vi.fn(async (url: string, init?: RequestInit) => {
    if (init?.method && init.method !== "GET") {
      writes.push({ url, method: init.method, body: init.body ? JSON.parse(init.body as string) : undefined });
      return answer();
    }
    if (url.includes("/collections/c1")) return load();
    return json({ data: [], total: 0 });
  }));
});

afterEach(() => vi.unstubAllGlobals());

async function openEditor() {
  const onBack = vi.fn();
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <CollectionEditorPage collectionId="c1" onBack={onBack} onNavigate={vi.fn()} />
    </QueryClientProvider>,
  );
  return onBack;
}

const nameField = () => screen.findByLabelText("Name");

describe("CollectionEditorPage (#3552)", () => {
  it("has nothing unsaved until something changes, and again once it is put back", async () => {
    await openEditor();
    fireEvent.change(await nameField(), { target: { value: "Store reports 2" } });
    expect(hasUnsavedChanges()).toBe(true);
    fireEvent.change(await nameField(), { target: { value: "Store reports" } });
    expect(hasUnsavedChanges()).toBe(false);
    fireEvent.click(screen.getAllByRole("button", { name: "Add Section" })[0]!);
    expect(hasUnsavedChanges()).toBe(true);
  });

  it("saves every part in one request and leaves without asking", async () => {
    const onBack = await openEditor();
    fireEvent.change(await nameField(), { target: { value: "Renamed" } });
    let unsavedOnLeaving = true;
    onBack.mockImplementation(() => { unsavedOnLeaving = hasUnsavedChanges(); });
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(onBack).toHaveBeenCalled());
    expect(unsavedOnLeaving).toBe(false);
    expect(writes).toEqual([
      {
        url: expect.stringMatching(/\/collections\/c1$/),
        method: "PUT",
        body: {
          name: "Renamed", description: "Weekly", config: { thumbnail_size: "small" },
          sections: [{ title: "First", description: "", items: [{ asset_id: "a1" }] }],
        },
      },
    ]);
  });

  it("says a failed save stored nothing, keeps the edit, and finishes on the next save", async () => {
    const onBack = await openEditor();
    fireEvent.change(await nameField(), { target: { value: "Renamed" } });
    answer = () => json({ detail: "failed to update collection" }, 500);
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    const alert = await screen.findByRole("alert");
    expect(alert).toHaveTextContent("The collection was not saved");
    expect(alert).toHaveTextContent("None of your changes are stored.");
    expect(onBack).not.toHaveBeenCalled();
    expect(await nameField()).toHaveValue("Renamed");
    vi.spyOn(window, "confirm").mockReturnValue(false);
    expect(confirmLeave()).toBe(false);

    answer = () => json(STORED);
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(onBack).toHaveBeenCalled());
    expect(writes[1]).toEqual(writes[0]);
  });

  it("shows no form over a collection that could not be read", async () => {
    load = () => json({ detail: "down" }, 500);
    await openEditor();
    expect(await screen.findByText("This collection could not be loaded")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Save" })).toBeNull();
    load = () => json(STORED);
    fireEvent.click(screen.getByRole("button", { name: "Retry" }));
    expect(await nameField()).toHaveValue("Store reports");
  });
});
