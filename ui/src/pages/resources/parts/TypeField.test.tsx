import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import type { Resource } from "@/api/resources/types";

// Change on the Type row of Details (#3025): who sees it, what it sends, and
// what it shows while it saves, when it is refused and after.
const api = vi.hoisted(() => ({
  update: { mutate: vi.fn(), reset: vi.fn(), isPending: false, error: null as unknown },
}));
vi.mock("@/api/resources/hooks", () => ({ useUpdateResource: () => api.update }));

import { suggestedTypes, TypeField } from "./TypeField";

const LOGO: Resource = {
  id: "res-1",
  scope: "user",
  scope_id: "u-1",
  path: "icons",
  filename: "logo.svg",
  display_name: "logo",
  description: "",
  mime_type: "text/plain",
  size_bytes: 4096,
  s3_key: "k",
  uri: "mcp://user/icons/logo.svg",
  tags: [],
  uploader_sub: "u-1",
  uploader_email: "dan@example.com",
  created_at: "2026-12-09T10:00:00Z",
  updated_at: "2026-12-09T10:00:00Z",
};

beforeEach(() => {
  api.update = { mutate: vi.fn(), reset: vi.fn(), isPending: false, error: null };
});
afterEach(cleanup);

describe("a file's type", () => {
  it("offers the type its name suggests first", () => {
    expect(suggestedTypes("logo.svg")[0]).toBe("image/svg+xml");
    expect(suggestedTypes("Photo.JPG")[0]).toBe("image/jpeg");
    const none = suggestedTypes("Makefile");
    expect(none).toContain("text/plain");
    expect(new Set(none).size).toBe(none.length);
  });

  it("shows no Change to a reader who can't change the file", () => {
    render(<TypeField resource={LOGO} canModify={false} />);
    expect(screen.getByText("text/plain")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Change" })).toBeNull();
  });

  it("sends the chosen type, and shows it changed with no new version", () => {
    api.update.mutate = vi.fn((_v: unknown, opts: { onSuccess: () => void }) => opts.onSuccess());
    const { rerender } = render(<TypeField resource={LOGO} canModify />);
    fireEvent.click(screen.getByRole("button", { name: "Change" }));
    const field = screen.getByLabelText("Type") as HTMLInputElement;
    expect(field.value).toBe("image/svg+xml");
    expect(screen.getByText("The file's bytes aren't changed and no new version is made.")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(api.update.mutate).toHaveBeenCalledWith({ id: "res-1", update: { content_type: "image/svg+xml" } }, expect.anything());
    rerender(<TypeField resource={{ ...LOGO, mime_type: "image/svg+xml" }} canModify />);
    expect(screen.getByText("image/svg+xml")).toBeTruthy();
    expect(screen.getByText("Changed")).toBeTruthy();
    expect(screen.getByText("The file's bytes are unchanged; no new version was made.")).toBeTruthy();
  });

  it("holds Save while the choice is empty or the same type, and Cancel leaves it as it was", () => {
    render(<TypeField resource={{ ...LOGO, filename: "notes.txt" }} canModify />);
    fireEvent.click(screen.getByRole("button", { name: "Change" }));
    const save = screen.getByRole("button", { name: "Save" }) as HTMLButtonElement;
    expect(save.disabled).toBe(true);
    fireEvent.change(screen.getByLabelText("Type"), { target: { value: " " } });
    expect(save.disabled).toBe(true);
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    expect(screen.getByText("text/plain")).toBeTruthy();
    expect(api.update.mutate).not.toHaveBeenCalled();
  });

  it("shows Saving while it waits", () => {
    const { rerender } = render(<TypeField resource={LOGO} canModify />);
    fireEvent.click(screen.getByRole("button", { name: "Change" }));
    api.update = { ...api.update, isPending: true };
    rerender(<TypeField resource={LOGO} canModify />);
    expect((screen.getByRole("button", { name: /Saving/ }) as HTMLButtonElement).disabled).toBe(true);
    expect((screen.getByRole("button", { name: "Cancel" }) as HTMLButtonElement).disabled).toBe(true);
  });

  it("shows the server's refusal and keeps the choice open", () => {
    const { rerender } = render(<TypeField resource={{ ...LOGO, filename: "logo.png", mime_type: "image/png" }} canModify />);
    fireEvent.click(screen.getByRole("button", { name: "Change" }));
    fireEvent.change(screen.getByLabelText("Type"), { target: { value: "image/svg+xml" } });
    api.update = { ...api.update, error: new Error("logo.png is a PNG image, so it can't be filed as image/svg+xml.") };
    rerender(<TypeField resource={{ ...LOGO, filename: "logo.png", mime_type: "image/png" }} canModify />);
    expect(screen.getByText("logo.png is a PNG image, so it can't be filed as image/svg+xml.")).toBeTruthy();
    expect(screen.getByRole("button", { name: "Save" })).toBeTruthy();
    expect(screen.queryByText("Changed")).toBeNull();
  });
});
