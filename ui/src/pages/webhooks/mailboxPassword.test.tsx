import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { useState } from "react";
import type { WebhookSource } from "@/api/admin/types";
import { mockWebhookSources, mockWebhookStatus } from "@/mocks/data/webhooks";

const h = vi.hoisted(() => ({
  detail: { data: undefined as unknown, isLoading: false, error: null as unknown },
  update: vi.fn(),
}));
vi.mock("@/api/admin/hooks", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/api/admin/hooks")>()),
  useWebhookSource: () => h.detail,
  useUpdateWebhookSource: () => ({ mutate: h.update, isPending: false, error: null }),
  useCreateWebhookSource: () => ({ mutate: vi.fn(), isPending: false, error: null }),
  usePersonas: () => ({ data: { personas: [] } }),
}));
vi.mock("@/api/tables/hooks", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/api/tables/hooks")>()),
  useTableConnections: () => ({ data: { connections: [] }, isLoading: false }),
}));

import { MailboxGroup } from "./MailboxGroup";
import { MailboxPassword } from "./MailboxPassword";
import { WebhookEditor } from "./WebhookEditor";
import { EMPTY_FORM, fromSource, problems, toInput, waitsForPassword, type WebhookForm } from "./webhookForm";

const mailbox = mockWebhookSources.find((s) => s.config.input === "imap")!;
const waiting: WebhookSource = {
  ...mailbox,
  name: "team-inbox",
  enabled: false,
  auth: { ...mailbox.auth, secret_set: false, secret_setter: "lee@example.com" },
};
const set: WebhookSource = {
  ...waiting,
  auth: { ...waiting.auth, secret_set: true, secret_set_by: "lee@example.com", secret_set_at: "2026-12-16T09:14:00Z" },
};

beforeEach(() => {
  h.update.mockReset();
});
afterEach(() => cleanup());

// A mailbox source's password set by one named person (#3129, board M1).
describe("the mailbox password in the form", () => {
  const created: WebhookForm = {
    ...EMPTY_FORM,
    input: "imap",
    name: "team-inbox",
    connection: "c",
    username: "inbox@example.com",
    passwordBy: "person",
    secretSetter: "lee@example.com",
    imap: { ...EMPTY_FORM.imap, host: "imap.example.com", allowSenders: "@example.com", requireAuthPass: false },
  };

  it("names the person, sends no password and saves the source off", () => {
    expect(waitsForPassword(created, true)).toBe(true);
    const body = toInput({ ...created, enabled: true }, true);
    expect(body.enabled).toBe(false);
    expect(body.auth).toEqual({ mode: "imap", secret: undefined, username: "inbox@example.com", secret_setter: "lee@example.com" });
    expect(problems(created, true)).toEqual([]);
  });

  it("asks for the person's address in place of the password", () => {
    expect(problems({ ...created, secretSetter: "lee" }, true)).toContain(
      "Enter the email address of the person who sets the password.",
    );
    expect(problems({ ...created, passwordBy: "admin" }, true)).toContain("Enter the mailbox's password.");
  });

  it("reads a stored source's person back, and lets it be enabled once its password is set", () => {
    const form = fromSource(waiting);
    expect(form.passwordBy).toBe("person");
    expect(form.secretSetter).toBe("lee@example.com");
    expect(waitsForPassword(form, false)).toBe(true);
    expect(waitsForPassword(fromSource(set), false)).toBe(false);
    expect(fromSource(mailbox).passwordBy).toBe("admin");
  });

  it("switches between entering the password and naming the person", () => {
    function Harness() {
      const [form, setForm] = useState<WebhookForm>({ ...EMPTY_FORM, input: "imap" });
      const setter = <K extends keyof WebhookForm>(k: K) => (v: WebhookForm[K]) => setForm((f) => ({ ...f, [k]: v }));
      return <MailboxGroup form={form} creating set={setter} />;
    }
    render(<Harness />);
    expect(screen.getByRole("radio", { name: "Enter it now" })).toHaveAttribute("aria-checked", "true");
    expect(screen.getByLabelText(/^Password/, { selector: "input" })).toBeInTheDocument();
    fireEvent.click(screen.getByRole("radio", { name: "A person sets it" }));
    expect(screen.getByLabelText(/Person who sets the password/)).toBeInTheDocument();
    expect(screen.getByText(/They see a Mailbox password card on their Profile page/)).toBeInTheDocument();
    expect(screen.queryByLabelText(/^Password/, { selector: "input" })).not.toBeInTheDocument();
  });

  it("keeps a waiting source's Enabled switch off", () => {
    h.detail = { data: { source: waiting, status: mockWebhookStatus[mailbox.name] }, isLoading: false, error: null };
    render(<WebhookEditor name={waiting.name} onBack={vi.fn()} onSaved={vi.fn()} />);
    expect(screen.getByText("A mailbox source cannot be enabled until it has a password.")).toBeInTheDocument();
    expect(screen.getByRole("switch", { name: "Enabled" })).toBeDisabled();
    expect(screen.getByLabelText(/Person who sets the password/)).toHaveValue("lee@example.com");
    expect(screen.getByLabelText(/New password/)).toBeInTheDocument();
  });
});

describe("MailboxPassword on the source's page", () => {
  it("says the source waits, and holds Enable until there is a password", () => {
    render(<MailboxPassword source={waiting} onEdit={vi.fn()} />);
    expect(screen.getByText("Waiting for a password")).toBeInTheDocument();
    expect(document.body.textContent).toContain(
      "lee@example.com sets the password for this mailbox from their Profile page. Until then the source is not checked and opens no connection to imap.acme.example.",
    );
    expect(screen.getByRole("button", { name: "Enable" })).toBeDisabled();
    expect(screen.getByText("Enable: needs a password first")).toBeInTheDocument();
    expect(screen.getByText("Not set")).toBeInTheDocument();
  });

  it("says who set it and when, enables it and replaces it", () => {
    const onEdit = vi.fn();
    render(<MailboxPassword source={set} onEdit={onEdit} />);
    expect(screen.queryByText("Waiting for a password")).not.toBeInTheDocument();
    expect(document.body.textContent).toContain("Set by lee@example.com ·");
    fireEvent.click(screen.getByRole("button", { name: "Enable" }));
    expect(h.update.mock.calls[0]![0].enabled).toBe(true);
    expect(h.update.mock.calls[0]![0].auth.secret).toBeUndefined();
    fireEvent.click(screen.getByRole("button", { name: "Replace password" }));
    expect(onEdit).toHaveBeenCalled();
  });

  it("says why the source was not enabled", () => {
    h.update.mockImplementation((_b: unknown, o: { onError?: (e: Error) => void }) =>
      o.onError?.(new Error("the mailbox refused the sign-in")),
    );
    render(<MailboxPassword source={set} onEdit={vi.fn()} />);
    fireEvent.click(screen.getByRole("button", { name: "Enable" }));
    expect(screen.getByText("The source was not enabled")).toBeInTheDocument();
    expect(screen.getByText("the mailbox refused the sign-in")).toBeInTheDocument();
  });

  it("is not shown for a source whose administrator holds the password", () => {
    const { container } = render(<MailboxPassword source={mailbox} onEdit={vi.fn()} />);
    expect(container.textContent).toBe("");
  });
});
