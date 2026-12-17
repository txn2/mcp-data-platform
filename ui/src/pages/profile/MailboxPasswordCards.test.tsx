import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { render, screen, fireEvent, cleanup } from "@testing-library/react";
import type { MailboxPasswordCard } from "@/api/portal/hooks/mailboxPasswords";
import { useAuthStore } from "@/stores/auth";
import { MailboxPasswordCards } from "./MailboxPasswordCards";

const { state } = vi.hoisted(() => ({
  state: { cards: [] as MailboxPasswordCard[], mutate: vi.fn(), pending: false },
}));
vi.mock("@/api/portal/hooks/mailboxPasswords", () => ({
  useMailboxPasswords: () => ({ data: { cards: state.cards } }),
  useSetMailboxPassword: () => ({ mutate: state.mutate, isPending: state.pending }),
}));

const waiting: MailboxPasswordCard = { source: "team-inbox", username: "inbox@example.com", host: "imap.example.com", enabled: false, set: false };

// The Mailbox password card on the Profile page (#3129, board M2).
describe("MailboxPasswordCards", () => {
  beforeEach(() => {
    state.mutate.mockReset();
    state.pending = false;
    useAuthStore.setState({ user: { user_id: "u-1", email: "lee@example.com", roles: [], is_admin: false } });
  });
  afterEach(() => cleanup());

  it("shows nothing to a person no source names", () => {
    state.cards = [];
    const { container } = render(<MailboxPasswordCards />);
    expect(container.textContent).toBe("");
  });

  it("takes the password and never shows it again", () => {
    state.cards = [waiting];
    state.mutate.mockImplementation((_v: string, o: { onSuccess?: () => void }) => o.onSuccess?.());
    render(<MailboxPasswordCards />);
    expect(screen.getByText("Mailbox password")).toBeTruthy();
    expect(document.body.textContent).toContain("reads inbox@example.com on imap.example.com");
    const input = screen.getByLabelText("Password") as HTMLInputElement;
    expect(input.type).toBe("password");
    expect(screen.getByRole("button", { name: "Save password" })).toHaveProperty("disabled", true);
    fireEvent.change(input, { target: { value: "app-pass-123" } });
    fireEvent.click(screen.getByRole("button", { name: "Save password" }));
    expect(state.mutate).toHaveBeenCalledWith("app-pass-123", expect.anything());
    expect(input.value).toBe("");
  });

  it("says who set it and that the source waits, and replaces it", () => {
    state.cards = [{ ...waiting, set: true, set_by: "lee@example.com", set_at: "2026-12-16T09:14:00Z" }];
    render(<MailboxPasswordCards />);
    expect(document.body.textContent).toContain("Password set by you ·");
    expect(screen.getByText("Waiting for an administrator to enable it")).toBeTruthy();
    expect(screen.queryByLabelText("New password")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Replace password" }));
    expect(screen.getByText("Replacing it takes effect at the next check.")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    expect(screen.queryByLabelText("New password")).toBeNull();
  });

  it("names an administrator who set it, and says when saving is refused", () => {
    state.cards = [{ ...waiting, enabled: true, set: true, set_by: "admin@example.com", set_at: "2026-12-16T09:14:00Z" }];
    state.mutate.mockImplementation((_v: string, o: { onError?: (e: Error) => void }) =>
      o.onError?.(new Error("You are no longer the person who sets the password for team-inbox. Ask an administrator.")),
    );
    render(<MailboxPasswordCards />);
    expect(document.body.textContent).toContain("Password set by admin@example.com");
    expect(screen.queryByText("Waiting for an administrator to enable it")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Replace password" }));
    fireEvent.change(screen.getByLabelText("New password"), { target: { value: "x" } });
    fireEvent.click(screen.getByRole("button", { name: "Save password" }));
    expect(screen.getByText("The password was not saved")).toBeTruthy();
    expect(document.body.textContent).toContain("Ask an administrator.");
  });

  it("says it is saving", () => {
    state.cards = [waiting];
    state.pending = true;
    render(<MailboxPasswordCards />);
    expect(screen.getByRole("button", { name: "Saving…" })).toBeTruthy();
  });
});
